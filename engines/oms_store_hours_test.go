package engines

import (
	"testing"
	"time"

	"wholeops_erp/db"
)

// 332.15 Store hours: the setting's form, the open-minute count, and the
// acceptance timer timing a store in open minutes only.

func TestStoreHoursParse(t *testing.T) {
	m, bad := parseStoreHours("HO=10-21, BLR=9:30-20:30; *=10-21")
	if bad != "" || len(m) != 3 {
		t.Fatalf("good setting: %v bad %q", m, bad)
	}
	if h := m["blr"]; h.open != 9*60+30 || h.close != 20*60+30 {
		t.Fatalf("BLR hours: %+v", h)
	}
	if h, ok := hoursFor(m, "Pune"); !ok || h.open != 600 {
		t.Fatalf("an unnamed store takes *: %+v %v", h, ok)
	}
	if _, ok := hoursFor(map[string]storeHours{"ho": {600, 1260}}, "Pune"); ok {
		t.Fatal("no * entry: an unnamed store keeps the wall clock")
	}
	for _, s := range []string{"HO=21-10", "HO=10-25", "HO=10:60-21", "HO", "=10-21", "HO=10"} {
		if _, bad := parseStoreHours(s); bad == "" {
			t.Fatalf("%q should be refused", s)
		}
	}
	if err := settingChangeHooks[SettingStoreHours]("", "", "HO=21-10", ""); err == nil {
		t.Fatal("the save should refuse close before open")
	}
	if err := settingChangeHooks[SettingStoreHours]("", "", "", ""); err != nil {
		t.Fatalf("empty is allowed: %v", err)
	}
}

func TestStoreHoursOpenMinutes(t *testing.T) {
	loc := time.FixedZone("IST", 5*3600+1800)
	h := storeHours{open: 10 * 60, close: 21 * 60}
	none := parseClosedDays("")
	mon := time.Date(2026, 11, 23, 20, 50, 0, 0, loc) // a Monday, ten minutes before closing
	tue := time.Date(2026, 11, 24, 10, 5, 0, 0, loc)
	if !openMinutesReach(mon, tue, h, none, 15) || openMinutesReach(mon, tue, h, none, 16) {
		t.Fatal("Mon 20:50 to Tue 10:05 is 15 open minutes")
	}
	// Tuesday closed: Wednesday 10:05 is still 15 open minutes.
	wed := time.Date(2026, 11, 25, 10, 5, 0, 0, loc)
	if !openMinutesReach(mon, wed, h, parseClosedDays("Tue"), 15) || openMinutesReach(mon, wed, h, parseClosedDays("Tue"), 16) {
		t.Fatal("a closed day adds no open minutes")
	}
	if openMinutesReach(time.Date(2026, 11, 23, 22, 0, 0, 0, loc), time.Date(2026, 11, 24, 9, 59, 0, 0, loc), h, none, 1) {
		t.Fatal("overnight, before opening, is no open minute")
	}
	if !openMinutesReach(tue, tue, h, none, 0) {
		t.Fatal("no limit is always reached")
	}
}

func TestOMSHopAcceptanceTimerStoreHours(t *testing.T) {
	h := newHop332(t)
	const sku = "T332-S15"
	h.stock(sku, "T332-A", 1)
	h.stock(sku, "T332-B", 1)
	_, _, tasks := h.order("Web", hopLine{sku, "T332-A", 1})
	// Ten years old, against a five-year limit (no other test's task qualifies).
	if _, err := db.DB.Exec("UPDATE "+h.schema+".documents SET created_at = now() - interval '10 years' WHERE id = $1", tasks[0]); err != nil {
		t.Fatal(err)
	}
	limit := 5 * 365 * 24 * 60
	// One open hour a day: ten years is about five months of open time.
	h.set(SettingStoreHours, "T332-A=10-11")
	if _, err := expireUnacceptedTasks(h.tenant, h.schema, limit); err != nil {
		t.Fatal(err)
	}
	if st, _ := h.doc(tasks[0]); st != "Pending" {
		t.Fatalf("a store open one hour a day has not had five years: %s", st)
	}
	// Open all day: the open minutes pass the limit and the task hops.
	h.set(SettingStoreHours, "T332-A=0-24")
	if _, err := expireUnacceptedTasks(h.tenant, h.schema, limit); err != nil {
		t.Fatal(err)
	}
	if st, d := h.doc(tasks[0]); st != "Rejected" || strField(d, "reject_reason") != HopReasonTimeout {
		t.Fatalf("open all day, the task times out: %s %v", st, d)
	}
}
