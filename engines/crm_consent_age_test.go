package engines

import (
	"testing"
	"time"
)

// 471.2: a customer under 18 by date of birth gets no offers. The age is read
// on the day: 18 today is an adult, 18 tomorrow is not. No date, a date that
// does not read, or a date after today counts as an adult.
func TestCustomerUnder18Boundaries(t *testing.T) {
	day := time.Date(2026, 12, 5, 15, 30, 0, 0, time.Local)
	for _, c := range []struct {
		dob  interface{}
		want bool
	}{
		{"2010-01-01", true},
		{"2008-12-06", true},  // turns 18 tomorrow
		{"2008-12-05", false}, // 18 today
		{"2026-12-05", true},  // born today
		{"1990-06-15", false},
		{"2008-12-05T00:00:00Z", false},
		{"", false},
		{nil, false},
		{"15/08/2010", false}, // does not read as a date
		{"2030-01-01", false}, // after today: a typing slip, not a child
	} {
		if got := customerUnder18(map[string]interface{}{"date_of_birth": c.dob}, day); got != c.want {
			t.Errorf("date_of_birth %v on %s: under 18 = %v, want %v", c.dob, day.Format("2006-01-02"), got, c.want)
		}
	}
	leap := map[string]interface{}{"date_of_birth": "2008-02-29"}
	if !customerUnder18(leap, time.Date(2026, 2, 28, 12, 0, 0, 0, time.UTC)) || customerUnder18(leap, time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)) {
		t.Error("born 29 Feb 2008: under 18 on 28 Feb 2026, adult on 1 Mar 2026")
	}
}

// The gate skips an offer to a 16-year-old who ticked consent, logs it as
// UNDER_18, and still sends them a service message; an adult's offer goes.
// The campaign waterfall, the Home tile and the older birthday campaign count
// the same way.
func TestCRMUnder18GetsNoOffers(t *testing.T) {
	e := newCRMTestEnv(t)
	e.mockSender(CRMChannelSMS, "accept")
	offer := e.template(CRMChannelSMS, CRMPurposeMarketing, "Hi {{customer.first_name|there}}, new arrivals are in.")
	service := e.template(CRMChannelSMS, CRMPurposeService, "Your bill is ready.")
	now := time.Now()
	// -16 and -28 years keep today's month and day, 29 Feb included.
	child, childPhone := e.customer("Kiran Child", map[string]interface{}{"date_of_birth": now.AddDate(-16, 0, 0).Format("2006-01-02"), "consent_sms": true})
	adult, adultPhone := e.customer("Asha Adult", map[string]interface{}{"date_of_birth": now.AddDate(-28, 0, 0).Format("2006-01-02"), "consent_sms": true})
	e.allow(e.e164(childPhone), e.e164(adultPhone))

	states, err := CRMConsentFor(e.tenantID, child)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range states {
		if s.Channel != CRMChannelSMS {
			continue
		}
		if s.Purpose == CRMPurposeMarketing && (s.Reachable || s.Reason != "UNDER_18") {
			t.Fatalf("a 16-year-old's offer consent: %+v, want not reachable, UNDER_18", s)
		}
		if s.Purpose == CRMPurposeService && !s.Reachable {
			t.Fatalf("service messages still reach a 16-year-old: %+v", s)
		}
	}

	childOffer := e.queue(CRMSendRequest{RunKind: "campaign", RunID: "RUN-U18", CustomerID: child, Channel: CRMChannelSMS, Purpose: CRMPurposeMarketing, TemplateID: offer})
	adultOffer := e.queue(CRMSendRequest{RunKind: "campaign", RunID: "RUN-U18", CustomerID: adult, Channel: CRMChannelSMS, Purpose: CRMPurposeMarketing, TemplateID: offer})
	childBill := e.queue(CRMSendRequest{RunKind: "staff", RunID: "MSG-U18", CustomerID: child, Channel: CRMChannelSMS, Purpose: CRMPurposeService, TemplateID: service})
	for _, id := range []string{childOffer, adultOffer, childBill} {
		if _, err := crmDispatchNext(e.schema, id); err != nil {
			t.Fatalf("dispatch %s: %v", id, err)
		}
	}
	if st, r := e.sendStatus(childOffer); st != crmSendSuppress || r != "UNDER_18" {
		t.Fatalf("offer to a 16-year-old: %s/%s, want Suppressed/UNDER_18", st, r)
	}
	if st, r := e.sendStatus(adultOffer); st != crmSendAccepted {
		t.Fatalf("offer to an adult: %s/%s, want Accepted", st, r)
	}
	if st, r := e.sendStatus(childBill); st != crmSendAccepted {
		t.Fatalf("service message to a 16-year-old: %s/%s, want Accepted", st, r)
	}
	if CRMReasonLabels["UNDER_18"] == "" {
		t.Fatal("UNDER_18 has no label for the send log")
	}

	d, err := GetCRMDashboard(e.tenantID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Reachable[CRMChannelSMS] != 1 {
		t.Fatalf("Reachable by SMS = %d, want 1 (the adult only)", d.Reachable[CRMChannelSMS])
	}
	cnt, err := CountCRMSegment(e.tenantID, "Admin", CRMSegmentGroup{Op: "and", Rules: []CRMSegmentRule{{Field: "birthday_month", Value: 0.0}}}, CRMChannelSMS)
	if err != nil {
		t.Fatal(err)
	}
	if cnt.Matched != 2 || cnt.NoConsent != 1 || cnt.Final != 1 {
		t.Fatalf("campaign waterfall: matched %d, no consent %d, final %d - want 2, 1, 1", cnt.Matched, cnt.NoConsent, cnt.Final)
	}

	// The older birthday campaign (campaign.go) picks the adult only.
	matches, err := birthdayCampaignMatches(e.schema, ConsentChannelSMS, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 || matches[0].id != adult {
		t.Fatalf("birthday campaign picked %+v, want only %s", matches, adult)
	}
}
