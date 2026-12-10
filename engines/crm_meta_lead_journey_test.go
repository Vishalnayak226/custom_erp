package engines

import (
	"encoding/json"
	"strings"
	"testing"
)

// Item 486.5: journeys start on a Meta lead. The ready-made "Meta lead
// follow-up" sends a WhatsApp at once, waits 2 hours for a reply, then gives
// the lead's owner a call task; it ends when the lead is converted. A journey
// for one campaign starts only on that campaign's leads; a campaign on any
// other trigger is refused.
func TestCRMMetaLeadJourney(t *testing.T) {
	e := newCRMTestEnv(t)
	if !metaTablesReady(e.schema) || !firstTouchReady(e.schema) {
		t.Skip("the 486.4 / 486.11 migrations are not applied to this database")
	}
	e.mockSender(CRMChannelWhatsApp, "accept")
	e.set("crm.public_link_base", "https://shop.example.com") // the template's preference link
	var ready *crmReadyJourney
	for i := range crmReadyJourneys {
		if crmReadyJourneys[i].Key == "meta_lead_followup" {
			ready = &crmReadyJourneys[i]
		}
	}
	if ready == nil {
		t.Fatal("no ready-made Meta lead follow-up")
	}
	start := func(name string, def CRMJourneyDefinition) string {
		t.Helper()
		j, err := SaveCRMJourney(e.tenantID, "", name, "", def, "test")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := PublishCRMJourney(e.tenantID, j.ID, "test"); err != nil {
			t.Fatal(err)
		}
		if _, err := SetCRMJourneyEnabled(e.tenantID, j.ID, true, false, "test"); err != nil {
			t.Fatal(err)
		}
		return j.ID
	}
	tpl := e.template(CRMChannelWhatsApp, CRMPurposeMarketing, ready.Template.Body)
	follow := start("Meta follow-up", ready.Def(tpl))
	holi := ready.Def(tpl)
	holi.Trigger.Campaign = "Holi"
	holiID := start("Holi leads only", holi)
	byID := ready.Def(tpl)
	byID.Trigger.Campaign = " C1 "
	byIDID := start("Campaign C1 by id", byID)

	// A campaign on another trigger is refused.
	bad := ready.Def(tpl)
	bad.Trigger.Event, bad.Trigger.Campaign = CRMEventCustomerCreated, "Holi"
	if j, err := SaveCRMJourney(e.tenantID, "", "Bad", "", bad, "test"); err != nil {
		t.Fatal(err)
	} else if _, err := PublishCRMJourney(e.tenantID, j.ID, "test"); err == nil || !strings.Contains(err.Error(), "campaign") {
		t.Errorf("a campaign on a new-customer journey is refused at publish: %v", err)
	}

	acct := &MetaAdAccount{AdAccountID: "123456789", PageID: metaLeadPage, schema: e.schema}
	lead := func(id, name, phone string) (leadID, customerID string) {
		t.Helper()
		var l map[string]interface{} // as Meta's JSON arrives
		raw, _ := json.Marshal(metaFakeLead(id, name, phone, "", true, nil))
		_ = json.Unmarshal(raw, &l)
		if ok, err := metaTakeLead(e.schema, acct, l, "Diwali form"); err != nil || !ok {
			t.Fatalf("lead %s: %v %v", id, ok, err)
		}
		leadID = e.str(`SELECT lead_id FROM {s}.crm_lead_ads WHERE meta_lead_id = $1`, id)
		customerID = e.str(`SELECT COALESCE(customer_id, '') FROM {s}.crm_leads WHERE id = $1`, leadID)
		e.exec(`UPDATE {s}.crm_leads SET owner = 'rep.anita' WHERE id = $1`, leadID)
		return
	}
	runOf := func(journey, customer string) (id, state string) {
		t.Helper()
		rows := e.str(`SELECT COALESCE(string_agg(id || '|' || state, ','), '') FROM {s}.crm_journey_runs WHERE journey_id = $1 AND customer_id = $2`, journey, customer)
		if rows == "" {
			return "", ""
		}
		p := strings.SplitN(strings.Split(rows, ",")[0], "|", 2)
		return p[0], p[1]
	}

	// A lead from campaign C1 (Diwali): the follow-up and the C1 journey start; the Holi one does not.
	_, cust := lead("880001", "Priya", "+919876512345")
	if cust == "" {
		t.Fatal("the new person's lead has no customer to run the journey for")
	}
	crmProcessEvents(e.schema)
	crmAdvanceJourneys(e.schema)
	run, state := runOf(follow, cust)
	if state != "Waiting" {
		t.Fatalf("the follow-up run is %q, want Waiting for a reply", state)
	}
	if n := e.count(`SELECT COUNT(*) FROM {s}.crm_sends WHERE run_kind = 'journey' AND run_id LIKE $1 || ':%' AND channel = $2`, run, CRMChannelWhatsApp); n != 1 {
		t.Errorf("the WhatsApp went out at once: %d queued", n)
	}
	if _, st := runOf(byIDID, cust); st == "" {
		t.Errorf("the journey for campaign C1 (by its id) starts")
	}
	if _, st := runOf(holiID, cust); st != "" {
		t.Errorf("the Holi journey does not start on a Diwali lead: %s", st)
	}

	// No reply in 2 hours: a call task for the lead's owner.
	e.exec(`UPDATE {s}.crm_journey_runs SET wait_until = LOCALTIMESTAMP - interval '1 minute' WHERE id = $1`, run)
	crmAdvanceJourneys(e.schema)
	if got := e.str(`SELECT COALESCE(owner, '') || '|' || kind || '|' || title FROM {s}.crm_tasks WHERE customer_id = $1 AND ref_doctype = 'CRMJourneyRun'`, cust); !strings.HasPrefix(got, "rep.anita|call|Call Priya") {
		t.Errorf("the call task: %q", got)
	}

	// Another lead converts while the follow-up waits: the run ends on its goal.
	lead2, cust2 := lead("880002", "Kiran", "+919876554321")
	crmProcessEvents(e.schema)
	crmAdvanceJourneys(e.schema)
	run2, st2 := runOf(follow, cust2)
	if st2 != "Waiting" {
		t.Fatalf("second run is %q", st2)
	}
	if _, err := ConvertCRMLead(e.tenantID, lead2, "", 0, "", "test"); err != nil {
		t.Fatal(err)
	}
	crmProcessEvents(e.schema)
	if got := e.str(`SELECT state || '|' || COALESCE(exit_reason, '') FROM {s}.crm_journey_runs WHERE id = $1`, run2); got != "Exited|goal" {
		t.Errorf("converting the lead ends the follow-up: %s", got)
	}
}
