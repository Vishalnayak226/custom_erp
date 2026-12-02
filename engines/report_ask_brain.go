package engines

// Ask's optional model (item 348.3, owner 2026-11-29: "We can take help of
// github repo where ai brain is there, we can use that in erp's brain to help
// user"). Off unless the operator points ERP_ASK_MODEL_URL and ERP_ASK_MODEL at
// a self-hosted open-source model (Ollama or llama.cpp's server, both of which
// answer /v1/chat/completions), on a machine of its own: the ERP server is too
// small to run one. No paid service and no tokens.
//
// The model never supplies a figure. It is used only when the rules in
// report_ask.go cannot read a question: it rewords the question into the
// words the rules know, the rules read that, and the answer comes from the
// reports as always. It may then reword that answer's line, which is kept only
// when it holds exactly the same numbers. Questions the rules read on their
// own never reach the model. Any failure, timeout or odd reply falls back to
// what Ask does without a model.
//
// The address is the operator's own setting, never typed by a client, so the
// call goes through the plain 5-second client of the ops-alert webhook
// (alerting.go), as security_test_alert.go does. The emergency switch
// (ERP_DISABLE_EXTERNAL_SIDE_EFFECTS=1) turns the model off too.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	askBrainTimeout   = 5 * time.Second // opsAlertHTTPClient's own limit
	askBrainMaxTokens = 120
	askBrainMaxReply  = 64 << 10
)

type askBrainConfig struct{ url, model string }

// askBrainFromEnv is the operator's switch: both settings, an http(s) address,
// and the emergency switch not on. Read on each question.
func askBrainFromEnv() *askBrainConfig {
	u := strings.TrimRight(strings.TrimSpace(os.Getenv("ERP_ASK_MODEL_URL")), "/")
	m := strings.TrimSpace(os.Getenv("ERP_ASK_MODEL"))
	if u == "" || m == "" || ExternalSideEffectsKilled() || !(strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")) {
		return nil
	}
	return &askBrainConfig{url: u, model: m}
}

// askBrainQuestion rewords a question the rules could not read. It returns ""
// when the model is off, fails, or has nothing better.
func askBrainQuestion(ctx context.Context, question string) string {
	cfg := askBrainFromEnv()
	if cfg == nil {
		return ""
	}
	system := "You turn a shop owner's question into one short question that an ERP can read. " +
		"Use the wording of one of these examples where one fits: " + strings.Join(askExamples, "; ") +
		"; Who are our top customers?; Margin this month; Returns last week; GST this month; Open orders. " +
		"Keep any store name, item name and dates from the question. Reply with the question only. " +
		"If it is not about the business, reply NONE."
	out, err := cfg.chat(ctx, system, question)
	if err != nil {
		log.Printf("ask model: question not reworded: %v", err)
		return ""
	}
	read := askBrainLine(out, askMaxQuestion)
	if read == "" || strings.EqualFold(strings.Trim(read, "."), "none") || askNormalise(read) == askNormalise(question) {
		return ""
	}
	return read
}

// askBrainAnswer rewords an answer line for the question as asked. The engine's
// line is kept unless the rewording has exactly the same numbers.
func askBrainAnswer(ctx context.Context, question, answer string) string {
	cfg := askBrainFromEnv()
	if cfg == nil || strings.TrimSpace(answer) == "" {
		return answer
	}
	system := "Reword the ERP's answer in plain words for the person who asked. Keep every number exactly as written. " +
		"Add no number, no fact and no advice. One or two short sentences. Reply with the answer only."
	out, err := cfg.chat(ctx, system, "Question: "+question+"\nAnswer: "+answer)
	if err != nil {
		log.Printf("ask model: answer not reworded: %v", err)
		return answer
	}
	said := askBrainLine(out, 2*len([]rune(answer))+120)
	if said == "" || !askSameNumbers(answer, said) {
		return answer
	}
	return said
}

func (c *askBrainConfig) chat(ctx context.Context, system, user string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, askBrainTimeout)
	defer cancel()
	body, err := json.Marshal(map[string]interface{}{
		"model": c.model,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
		"temperature": 0,
		"max_tokens":  askBrainMaxTokens,
		"stream":      false,
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := opsAlertHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, askBrainMaxReply))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s answered %d", c.url, resp.StatusCode)
	}
	var reply struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &reply); err != nil {
		return "", err
	}
	if len(reply.Choices) == 0 {
		return "", fmt.Errorf("%s sent no reply", c.url)
	}
	return reply.Choices[0].Message.Content, nil
}

var askBrainThink = regexp.MustCompile(`(?s)<think>.*?</think>`)

// askBrainLine is the model's reply as one line: a reasoning model's <think>
// block dropped, the first non-empty line, quotes trimmed. Too long is "".
func askBrainLine(out string, max int) string {
	out = askBrainThink.ReplaceAllString(out, "")
	for _, line := range strings.Split(out, "\n") {
		line = strings.Trim(strings.TrimSpace(line), "\"'`")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len([]rune(line)) > max {
			return ""
		}
		return line
	}
	return ""
}

var askBrainNumber = regexp.MustCompile(`\d[\d,]*(?:\.\d+)?`)

// askSameNumbers reports whether two texts hold the same numbers, ignoring the
// grouping commas (12,34,567 and 1,234,567 are one number).
func askSameNumbers(a, b string) bool {
	nums := func(s string) []string {
		var out []string
		for _, n := range askBrainNumber.FindAllString(s, -1) {
			out = append(out, strings.ReplaceAll(n, ",", ""))
		}
		sort.Strings(out)
		return out
	}
	x, y := nums(a), nums(b)
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}
