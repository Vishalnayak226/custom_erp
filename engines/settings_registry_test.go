package engines

import (
	"testing"
	"wholeops_erp/db"
)

// TestSettingsRegistry (Stage 28.1) proves the three properties the config
// framework rests on: value validation per type, default fallback for an unset
// key, and a set/get round-trip whose override survives a subsequent rejected
// write. Cleans the shared dev DB before and after (the documented shared-DB
// test-pollution gotcha) so it's idempotent across reruns.
func TestSettingsRegistry(t *testing.T) {
	connStr := testConnStr()
	db.InitDB(connStr)

	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("get schema: %v", err)
	}

	t.Run("validation", func(t *testing.T) {
		cases := []struct {
			key, val string
			wantErr  bool
		}{
			{"loyalty.point_expiry_days", "365", false},
			{"loyalty.point_expiry_days", "0", true},               // below Min 1
			{"loyalty.point_expiry_days", "abc", true},             // not an int
			{"security.loyalty_otp_validity_minutes", "999", true}, // above Max 60
			{"loyalty.recompute_tier_on_earn", "true", false},
			{"loyalty.recompute_tier_on_earn", "maybe", true},
			{"security.default_idle_timeout_minutes", "30", false},
			{"security.default_idle_timeout_minutes", "720", false},
			{"security.default_idle_timeout_minutes", "7", true}, // not an allowed option
			{"does.not.exist", "1", true},                        // unregistered key
		}
		for _, c := range cases {
			err := ValidateSetting(c.key, c.val)
			if (err != nil) != c.wantErr {
				t.Fatalf("ValidateSetting(%q,%q): wantErr=%v got err=%v", c.key, c.val, c.wantErr, err)
			}
		}
	})

	t.Run("default fallback and set/get round-trip", func(t *testing.T) {
		key := "loyalty.point_expiry_days"
		clear := func() {
			db.DB.Exec("DELETE FROM "+schema+".system_settings WHERE key = $1", key)
			settingsCacheMu.Lock()
			delete(settingsCache, settingsCacheKey(schema, key))
			settingsCacheMu.Unlock()
		}
		clear()
		defer clear()

		if got := GetSettingInt(tenantID, key); got != 365 {
			t.Fatalf("expected registered default 365 when unset, got %d", got)
		}
		// 370.10: the list says who saved a setting and when; a default has neither.
		changed := func() (string, string) {
			for _, s := range ListSettingsWithValues(tenantID) {
				if s.Key == key {
					return s.ChangedBy, s.ChangedAt
				}
			}
			t.Fatalf("%s missing from the list", key)
			return "", ""
		}
		if by, at := changed(); by != "" || at != "" {
			t.Fatalf("an unsaved setting must not name a changer: %q %q", by, at)
		}
		if err := SetSetting(tenantID, key, "180", "test"); err != nil {
			t.Fatalf("set: %v", err)
		}
		if got := GetSettingInt(tenantID, key); got != 180 {
			t.Fatalf("expected 180 after override, got %d", got)
		}
		if by, at := changed(); by != "test" || len(at) != 10 {
			t.Fatalf("a saved setting must name who saved it and the day: %q %q", by, at)
		}
		// 496.18: on a cold cache the list reads the saved value in its one read.
		settingsCacheMu.Lock()
		delete(settingsCache, settingsCacheKey(schema, key))
		settingsCacheMu.Unlock()
		for _, s := range ListSettingsWithValues(tenantID) {
			if s.Key == key && s.Value != "180" {
				t.Fatalf("list on a cold cache: %s = %q, want the saved 180", key, s.Value)
			}
		}
		if got := GetSettingIntForSchema(schema, key); got != 180 {
			t.Fatalf("expected schema-scoped read to see 180, got %d", got)
		}
		if err := SetSetting(tenantID, key, "0", "test"); err == nil {
			t.Fatalf("expected below-min write to be rejected")
		}
		if got := GetSettingInt(tenantID, key); got != 180 {
			t.Fatalf("expected 180 to survive a rejected write, got %d", got)
		}
	})
}
