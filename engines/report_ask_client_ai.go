package engines

// Item 496.12 (ask 496, smarter ERP phase 6; owner's decision D1, 2026-12-09):
// Ask falls back to the client's own AI key.
//
// When Ask's rules (and the operator's own model, report_ask_brain.go) cannot
// read a question, and the client has switched Reports › "Ask uses our AI key"
// on, the question goes to the AI portal with the client's OpenRouter key -
// the one saved on PIM › AI Photos, so a client keeps one portal
// account and one bill. The AI is shown only the question, today's date, the
// user's own store names and the reports this user's role may run (id, name,
// filters); it never sees a figure. It names one report and its filters; the
// ERP checks both against that list and runs the report as the user, so role,
// store limits and hidden money columns hold exactly as on the Reports page.
// Any failure, refusal, timeout or odd reply falls back to what Ask does
// without it (the closest reports). Off by default: nothing leaves the ERP
// until the client switches it on.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"
)

const (
	SettingAskAI      = "reports.ask_ai"
	SettingAskAIModel = "reports.ask_ai_model"

	askAIDefaultModel = "openai/gpt-4o-mini"
	askAITimeout      = 12 * time.Second // the Ask request has 30; the report keeps the rest
	askAIMaxTokens    = 200
	askAIMaxStores    = 60
	askAIMaxValue     = 100 // runes in one filter value
)

func init() {
	RegisterSetting(SettingDefinition{
		Key: SettingAskAI, Module: "Reports",
		Label: "Ask uses our AI key", Type: SettingTypeBool, Default: "false",
		Description: "When Ask cannot read a question, send the question to the AI portal with your own OpenRouter key (PIM › AI Photos) to pick a report and its filters. Only the question, your store names and report names are sent, never a figure; the report runs with the asker's own rights. Off: nothing is sent (496.12).",
	})
	RegisterSetting(SettingDefinition{
		Key: SettingAskAIModel, Module: "Reports",
		Label: "Ask's AI model", Type: SettingTypeString, Default: askAIDefaultModel,
		Description: "The OpenRouter model Ask uses when Ask uses our AI key is on, as maker/model (496.12).",
	})
}

// askAIPick is the report the AI chose and its filters, already checked.
type askAIPick struct {
	def    ReportDefinition
	params map[string]string
}

// askAIKey is the client's OpenRouter key when Ask may use it, else "".
func askAIKey(tenantID string) string {
	if !GetSettingBool(tenantID, SettingAskAI) || ExternalSideEffectsKilled() {
		return ""
	}
	s, err := loadAIPhotos(tenantID)
	if err != nil || s == nil {
		return ""
	}
	return strings.TrimSpace(s.APIKey)
}

func askAIModel(tenantID string) string {
	m := strings.TrimSpace(GetSettingString(tenantID, SettingAskAIModel))
	if !aiPhotoModelRe.MatchString(m) {
		return askAIDefaultModel
	}
	return m
}

// askAIReports are the reports this user may run, by id.
func (q *askQuery) askAIReports() ([]ReportDefinition, map[string]ReportDefinition) {
	var list []ReportDefinition
	byID := map[string]ReportDefinition{}
	modules := map[string]bool{}
	for _, def := range ListReportDefinitions() {
		if !ReportAllowedForRole(def, q.role) {
			continue
		}
		on, seen := modules[def.ModuleKey]
		if !seen {
			on, _ = IsModuleEnabled(q.tenantID, def.ModuleKey)
			modules[def.ModuleKey] = on
		}
		if on {
			list = append(list, def)
			byID[def.ID] = def
		}
	}
	return list, byID
}

// askAIPrompt is the system message: the rules, the user's stores and the
// report list. No figure is in it.
func (q *askQuery) askAIPrompt(reports []ReportDefinition) string {
	var b strings.Builder
	b.WriteString("You pick the one report that best answers a shop owner's question, from the list below. ")
	b.WriteString(`Reply with JSON only: {"report":"<id>","params":{"<filter key>":"<value>"}}. `)
	b.WriteString("Use only report ids and filter keys from the list. Dates are YYYY-MM-DD. ")
	fmt.Fprintf(&b, "Today is %s; the financial year starts on 1 April. ", q.today.Format("2006-01-02"))
	b.WriteString("Leave a filter out when the question does not say it. For a store filter use the store code. ")
	b.WriteString(`If no report fits, or the question is not about the business, reply {"report":""}.`)
	if len(q.stores) > 0 {
		b.WriteString("\nStores (code = name): ")
		for i, s := range q.stores {
			if i == askAIMaxStores {
				break
			}
			if i > 0 {
				b.WriteString("; ")
			}
			fmt.Fprintf(&b, "%s = %s", s.Code, s.Name)
		}
	}
	b.WriteString("\nReports (id | name | filters):")
	for _, def := range reports {
		fmt.Fprintf(&b, "\n%s | %s |", def.ID, def.Label)
		for i, p := range def.Params {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, " %s (%s", p.Key, p.Type)
			if p.Type == "select" && strings.Contains(p.Options, ",") {
				fmt.Fprintf(&b, ": %s", strings.Trim(p.Options, ","))
			}
			b.WriteString(")")
		}
	}
	return b.String()
}

// askAIPickReport asks the client's AI for a report. nil when it is off,
// fails, or names nothing usable.
func (q *askQuery) askAIPickReport(question string) *askAIPick {
	key := askAIKey(q.tenantID)
	if key == "" {
		return nil
	}
	reports, byID := q.askAIReports()
	if len(reports) == 0 {
		return nil
	}
	body, err := json.Marshal(map[string]interface{}{
		"model": askAIModel(q.tenantID),
		"messages": []map[string]string{
			{"role": "system", "content": q.askAIPrompt(reports)},
			{"role": "user", "content": question},
		},
		"temperature": 0,
		"max_tokens":  askAIMaxTokens,
	})
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(q.ctx, askAITimeout)
	defer cancel()
	raw, err := openRouterDo(ctx, q.tenantID, http.MethodPost, "/chat/completions", key, body)
	if err != nil {
		log.Printf("[496.12] ask AI for %s: %v", q.tenantID, err)
		return nil
	}
	var reply struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &reply); err != nil || len(reply.Choices) == 0 {
		log.Printf("[496.12] ask AI for %s: no reply", q.tenantID)
		return nil
	}
	return askAICheckPick(reply.Choices[0].Message.Content, byID)
}

var askAIJSON = regexp.MustCompile(`(?s)\{.*\}`)

// askAICheckPick reads the AI's reply and keeps it only when the report is on
// the user's list; filters it does not have, and values that are not valid,
// are dropped.
func askAICheckPick(content string, byID map[string]ReportDefinition) *askAIPick {
	content = askBrainThink.ReplaceAllString(content, "")
	var got struct {
		Report string                 `json:"report"`
		Params map[string]interface{} `json:"params"`
	}
	if err := json.Unmarshal([]byte(askAIJSON.FindString(content)), &got); err != nil {
		return nil
	}
	def, ok := byID[strings.TrimSpace(got.Report)]
	if !ok {
		return nil
	}
	pick := &askAIPick{def: def, params: map[string]string{}}
	for _, p := range def.Params {
		v, ok := got.Params[p.Key]
		if !ok || v == nil {
			continue
		}
		val := strings.TrimSpace(fmt.Sprint(v))
		if val == "" || len([]rune(val)) > askAIMaxValue || strings.IndexFunc(val, unicode.IsControl) >= 0 {
			continue
		}
		switch {
		case p.Type == "date":
			if _, err := time.Parse("2006-01-02", val); err != nil {
				continue
			}
		case p.Type == "select" && strings.Contains(p.Options, ","):
			match := ""
			for _, o := range strings.Split(p.Options, ",") {
				if o != "" && strings.EqualFold(o, val) {
					match = o
				}
			}
			if match == "" {
				continue
			}
			val = match
		}
		pick.params[p.Key] = val
	}
	return pick
}

// answerAIPick runs the report the AI chose, as the user, and shows its first
// rows with the filters it was read as.
func (q *askQuery) answerAIPick(a *AskAnswer, pick *askAIPick) {
	a.Understood = append(a.Understood, AskChip{"Picked by AI", pick.def.Label})
	for _, p := range pick.def.Params {
		if v, ok := pick.params[p.Key]; ok {
			label := strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(p.Label, "(optional)"), "(blank = all)"))
			if label == "" {
				label = p.Key
			}
			a.Understood = append(a.Understood, AskChip{label, v})
		}
	}
	r, ok := q.run(a, pick.def.ID, pick.params)
	if !ok {
		return
	}
	if len(r.rows) == 0 {
		a.Answer = fmt.Sprintf("Nothing in %s for that.", r.def.Label)
		return
	}
	n := q.limit
	if n <= 0 {
		n = askDefaultRows
	}
	keys := make([]string, 0, len(r.def.Columns))
	for _, c := range r.def.Columns {
		keys = append(keys, c.Key)
	}
	a.Columns = askColumns(r.def, nil, keys...)
	a.Rows = askHead(r.rows, n)
	a.Answer = fmt.Sprintf("%s: %s rows.", r.def.Label, askQty(float64(r.total)))
}
