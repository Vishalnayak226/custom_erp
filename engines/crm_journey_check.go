package engines

import (
	"errors"
	"fmt"
	"strings"
)

// 396.5: a journey says, step by step, whether it can send - on its own page,
// before it is switched on, not after a customer's message fails. Each line is
// something the send gate would refuse; Switch on (and Publish while it is on)
// is refused while any line is red.
//
// 396.4: Test sends every message step to one customer on the test list now,
// through the real sender, waits skipped. Nothing new is stored: the sends are
// ordinary test sends, so they show on Messages and the customer's timeline.

// CRMJourneyCheck is a journey's whole answer.
type CRMJourneyCheck struct {
	Ready  bool                `json:"ready"`
	Checks []CRMReadinessCheck `json:"checks"`
}

func (c *CRMJourneyCheck) problems() string {
	var p []string
	for _, l := range c.Checks {
		if !l.OK {
			p = append(p, l.Name+": "+l.Detail)
		}
	}
	return strings.Join(p, "; ")
}

// CheckCRMJourney checks the journey as it is being edited (its draft, else
// the published version).
func CheckCRMJourney(tenantID, id string) (*CRMJourneyCheck, error) {
	schema, err := crmSchema(tenantID)
	if err != nil {
		return nil, err
	}
	j, err := GetCRMJourney(tenantID, id)
	if err != nil {
		return nil, err
	}
	return crmCheckJourney(schema, crmJourneyEditing(j)), nil
}

func crmJourneyEditing(j *CRMJourney) *CRMJourneyDefinition {
	if j.Draft != nil {
		return j.Draft
	}
	return j.Published
}

func crmCheckJourney(schema string, def *CRMJourneyDefinition) *CRMJourneyCheck {
	out := &CRMJourneyCheck{Ready: true}
	add := func(name string, ok bool, detail string) {
		out.Checks = append(out.Checks, CRMReadinessCheck{Name: name, OK: ok, Detail: detail})
		out.Ready = out.Ready && ok
	}
	if def == nil {
		add("Steps", false, "add a step")
		return out
	}
	if err := crmValidateJourney(schema, def); err != nil {
		var ve *ValidationError
		if errors.As(err, &ve) {
			add("Steps", false, ve.Message)
		} else {
			add("Steps", false, err.Error())
		}
		return out
	}
	add("Steps", true, fmt.Sprintf("%d step(s)", len(def.Steps)))
	senders := map[string]*crmSenderRow{}
	for i, step := range def.Steps {
		for k, s := range crmJourneyMessages(step) {
			ch := crmChannel(s.Channel)
			snd, seen := senders[ch]
			if !seen {
				snd, _ = crmActiveSender(schema, ch)
				senders[ch] = snd
			}
			tpl, _ := crmGetTemplate(schema, s.TemplateID) // crmValidateJourney found it
			problem := crmJourneySendProblem(schema, s, snd, tpl)
			add(crmJourneyStepName(i, s, tpl)+crmJourneyFallbackLabel(k), problem == "", firstNonEmpty(problem, "ready"))
		}
	}
	return out
}

// crmJourneyMessages is every message a step can send: its own, then the SMS
// sent if its WhatsApp message fails (396.3).
func crmJourneyMessages(s CRMJourneyStep) []CRMJourneyStep {
	if s.Type != "send" {
		return nil
	}
	out := []CRMJourneyStep{s}
	if s.FallbackTemplateID != "" {
		fb := s
		fb.Channel, fb.TemplateID, fb.FallbackTemplateID = CRMChannelSMS, s.FallbackTemplateID, ""
		out = append(out, fb)
	}
	return out
}

// crmJourneyFallbackLabel names the k-th of crmJourneyMessages.
func crmJourneyFallbackLabel(k int) string {
	if k > 0 {
		return " (if WhatsApp fails)"
	}
	return ""
}

func crmJourneyStepName(i int, s CRMJourneyStep, tpl *CRMTemplate) string {
	name := fmt.Sprintf("Step %d · %s", i+1, crmChannel(s.Channel))
	if tpl != nil {
		name += " · " + tpl.Name
	}
	return name
}

// crmJourneySendProblem is the first thing that would stop a journey's send
// step, in plain words with where to fix it; "" when nothing would.
func crmJourneySendProblem(schema string, s CRMJourneyStep, snd *crmSenderRow, tpl *CRMTemplate) string {
	if snd == nil {
		return fmt.Sprintf("no active %s sender - CRM › Settings › Senders", crmChannel(s.Channel))
	}
	if p := crmSenderProblems(snd.Provider, snd.Channel, snd.Config, snd.secret); len(p) > 0 {
		return "the sender needs " + strings.Join(p, "; ") + " - CRM › Settings › Senders"
	}
	if tpl == nil || tpl.Status != "Active" {
		return "the template is off - CRM › Templates"
	}
	v := tpl.Current
	if v == nil {
		return "the template has no text - CRM › Templates"
	}
	// The mock sender calls no one, so it needs no Meta or DLT approval.
	switch {
	case snd.Provider == CRMProviderWhatsApp && v.WATemplateName == "":
		return "add its WhatsApp template name: a journey writes first, and WhatsApp takes only an approved template then - CRM › Templates"
	case snd.Provider == CRMProviderWhatsApp && !strings.EqualFold(v.WAStatus, "APPROVED"):
		return "WhatsApp has not approved it yet (" + firstNonEmpty(v.WAStatus, "not checked") + ") - CRM › Templates › Check approval with WhatsApp"
	case snd.Provider == CRMProviderSMS && v.DLTTemplateID == "":
		return "add its DLT template ID - CRM › Templates"
	}
	// Render with every sample except what this step can never fill: a
	// required value left blank is a message the gate would hold.
	vals := map[string]string{}
	for _, sv := range CRMTemplateVariables {
		vals[sv.Name] = sv.Sample
	}
	delete(vals, "message.text")
	if len(s.Voucher) == 0 {
		delete(vals, "voucher.code")
		delete(vals, "voucher.value")
		delete(vals, "voucher.expiry")
	}
	if crmPublicBase(schema) == "" {
		delete(vals, "link.preferences")
		delete(vals, "link.feedback")
	}
	for _, m := range crmRender(v, vals).Missing {
		switch {
		case strings.HasPrefix(m, "voucher."):
			return "the message has {{" + m + "}} but this step gives no voucher - set Voucher % off"
		case strings.HasPrefix(m, "link."):
			return "the message has a link, which needs the web address - Configuration › CRM"
		case m == "message.text":
			return "the message has {{message.text}}, which only staff fill - choose another template"
		}
	}
	return ""
}

// CRMJourneyTestSend is one message step of a test.
type CRMJourneyTestSend struct {
	Step int      `json:"step"`
	Name string   `json:"name"`
	Send *CRMSend `json:"send"`
}

// CRMJourneyTest is what a test found and sent.
type CRMJourneyTest struct {
	Check *CRMJourneyCheck     `json:"check"`
	Sends []CRMJourneyTestSend `json:"sends"`
}

// SendCRMJourneyTest sends each message step of the journey (as edited) to
// one customer now, with the SMS a step sends if WhatsApp fails (396.3).
// Test sends reach only the test list; the trigger's own data (bill, item,
// voucher...) is filled with sample values.
func SendCRMJourneyTest(tenantID, id, customerID, actor string) (*CRMJourneyTest, error) {
	schema, err := crmSchema(tenantID)
	if err != nil {
		return nil, err
	}
	j, err := GetCRMJourney(tenantID, id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(customerID) == "" {
		return nil, crmErr(CRMCodeJourney, "choose a customer on the test list")
	}
	def := crmJourneyEditing(j)
	out := &CRMJourneyTest{Check: crmCheckJourney(schema, def), Sends: []CRMJourneyTestSend{}}
	if !out.Check.Ready {
		return out, nil
	}
	for i, step := range def.Steps {
		for k, s := range crmJourneyMessages(step) {
			vars := map[string]string{}
			for _, sv := range CRMTemplateVariables {
				n := sv.Name
				if strings.HasPrefix(n, "bill.") || strings.HasPrefix(n, "item.") || strings.HasPrefix(n, "appointment.") ||
					n == "points.expiring" || n == "points.expiry_date" || (strings.HasPrefix(n, "voucher.") && len(s.Voucher) > 0) {
					vars[n] = sv.Sample
				}
			}
			if len(s.Voucher) > 0 {
				vars["voucher.code"] = "TESTCODE"
			}
			snd, err := SendCRMStaffMessage(tenantID, actor, CRMStaffMessage{CustomerID: customerID, Channel: s.Channel,
				Purpose: firstNonEmpty(s.Purpose, CRMPurposeMarketing), TemplateID: s.TemplateID, Vars: vars, Test: true})
			if err != nil {
				return nil, err
			}
			tpl, _ := crmGetTemplate(schema, s.TemplateID)
			out.Sends = append(out.Sends, CRMJourneyTestSend{Step: i + 1, Name: crmJourneyStepName(i, s, tpl) + crmJourneyFallbackLabel(k), Send: snd})
		}
	}
	LogAuditEvent(tenantID, actor, "CRM_JOURNEY_TESTED", "SUCCESS", fmt.Sprintf("%s to %s, %d message(s)", id, customerID, len(out.Sends)))
	return out, nil
}
