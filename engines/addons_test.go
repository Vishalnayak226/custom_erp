package engines

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"wholeops_erp/db"
)

// 370.18: an add-on goes in only after a second admin approves it, its key
// is changed only through the add-on, pause and resume stop and restart the
// key and its webhook, New secret replaces the webhook's signing secret (only
// while it has a webhook), an upgrade and a rollback move the key between
// versions, a request overtaken by a revoke changes nothing, and the export
// carries the whole trail without a secret.
func TestAddonInstallApproveUpgradeRollbackRevoke(t *testing.T) {
	db.InitDB(testConnStr())
	modA, docA, modB, _ := apiAccessPick(t)
	stamp := time.Now().UnixNano()
	maker := fmt.Sprintf("__addon_m_%d__", stamp)
	checker := fmt.Sprintf("__addon_c_%d__", stamp)
	seedLifecycleUser(t, maker, RoleSuperAdmin, "Active")
	seedLifecycleUser(t, checker, RoleSuperAdmin, "Active")
	addonID := fmt.Sprintf("test.addon-%d", stamp)
	var creds []string
	t.Cleanup(func() {
		for _, id := range creds {
			db.DB.Exec(`DELETE FROM tenant_default.documents WHERE doctype = 'WebhookSubscription' AND data->>'api_credential_id' = $1`, id)
			db.DB.Exec(`DELETE FROM tenant_default.api_credentials WHERE id = $1`, id)
		}
		db.DB.Exec(`DELETE FROM tenant_default.approval_log WHERE doctype = $1 AND document_id IN
			(SELECT id FROM tenant_default.documents WHERE doctype = $1 AND data->>'addon_id' = $2)`, AddonInstallDoctype, addonID)
		db.DB.Exec(`DELETE FROM tenant_default.documents WHERE doctype = $1 AND data->>'addon_id' = $2`, AddonInstallDoctype, addonID)
		db.DB.Exec(`DELETE FROM tenant_default.addon_versions WHERE addon_id = $1`, addonID)
		db.DB.Exec(`DELETE FROM tenant_default.addons WHERE id = $1`, addonID)
		forgetSubscriptionProbe("tenant_default")
	})
	makerActor := APIKeyActor{UserID: maker, Role: RoleSuperAdmin}
	event := modA + "." + docA + ".cancelled"
	manifest := func(version string, perms map[string]string, events []string) []byte {
		m := map[string]interface{}{
			"manifest_version": 1, "id": addonID, "name": "Packaging check", "version": version, "publisher": "Test partner",
			"requires": map[string]interface{}{"event_contract": WebhookContractVersion}, "permissions": perms,
			"placements": []map[string]string{{"doctype": docA, "title": "Packaging"}},
		}
		if len(events) > 0 {
			m["events"], m["webhook_url"] = events, "https://example.com/h"
		}
		b, _ := json.Marshal(m)
		return b
	}
	addon := func() *AddonRow {
		t.Helper()
		r, err := GetAddon("default", addonID)
		if err != nil {
			t.Fatalf("get add-on: %v", err)
		}
		return r
	}
	approve := func(reqID string) {
		t.Helper()
		if err := DecideApproval("default", AddonInstallDoctype, reqID, maker, RoleSuperAdmin, "", "Approved", "mine"); err == nil {
			t.Fatal("the admin who asked approved their own add-on request")
		}
		if err := DecideApproval("default", AddonInstallDoctype, reqID, checker, RoleSuperAdmin, "", "Approved", "ok"); err != nil {
			t.Fatalf("second admin approves: %v", err)
		}
	}
	webhookStatus := func(id string) string {
		var s string
		db.DB.QueryRow(`SELECT status FROM tenant_default.documents WHERE id = $1`, id).Scan(&s)
		return s
	}

	// Test install lists every problem and makes nothing.
	bad := []byte(`{"manifest_version":1,"id":"X","name":"","version":"1.0","publisher":"p","permissions":{"no_such_module":"write"},"colour":"red"}`)
	if c, err := CheckAddon("default", makerActor, bad); err != nil || c.OK || len(c.Problems) == 0 {
		t.Fatalf("unknown field: %+v %v", c, err)
	}
	bad = []byte(`{"manifest_version":1,"id":"X","name":"","version":"1.0","publisher":"p","permissions":{"no_such_module":"write"},"events":["` + event + `"]}`)
	c, err := CheckAddon("default", makerActor, bad)
	if err != nil || c.OK || len(c.Problems) < 5 {
		t.Fatalf("a bad manifest must list each problem: %+v %v", c, err)
	}
	c, err = CheckAddon("default", makerActor, manifest("1.0.0", map[string]string{modA: "read"}, []string{event}))
	if err != nil || !c.OK || c.Action != AddonActionInstall || !c.Wider {
		t.Fatalf("sound manifest: %+v %v", c, err)
	}
	if _, err := GetAddon("default", addonID); err == nil {
		t.Fatal("Test install made an add-on")
	}

	// Install: nothing is made until a second admin approves.
	reqID, _, err := RequestAddon("default", makerActor, manifest("1.0.0", map[string]string{modA: "read"}, []string{event}))
	if err != nil {
		t.Fatalf("request install: %v", err)
	}
	if a := addon(); a.Status != AddonPending || a.CredentialID != "" || a.PendingRequest != reqID {
		t.Fatalf("before approval: %+v", a)
	}
	if _, _, err := RequestAddon("default", makerActor, manifest("1.0.0", map[string]string{modA: "read"}, []string{event})); err == nil {
		t.Fatal("a second request went in while the first waits")
	}
	approve(reqID)
	a := addon()
	if a.Status != AddonActive || a.CredentialID == "" || a.WebhookID == "" || a.Version != "1.0.0" || a.KeyState != "waiting_developer" || len(a.Versions) != 1 {
		t.Fatalf("after approval: %+v", a)
	}
	credID, firstHook := a.CredentialID, a.WebhookID
	creds = append(creds, credID)

	// The key changes only through the add-on.
	err = UpdateAPIKeyModules("default", credID, APIKeyGrant{Modules: map[string]string{modA: "write"}})
	if ve, ok := err.(*ValidationError); !ok || ve.Code != APIKeyAddonConflict {
		t.Fatalf("API access changed an add-on's key: %v", err)
	}
	if _, err := RotateAPIKey("default", credID, checker, 0); err == nil {
		t.Fatal("API access rotated an add-on's key")
	}
	if err := DeleteKeyWebhook("default", credID, firstHook); err == nil {
		t.Fatal("API access removed an add-on's webhook")
	}

	// Handover: the developer link works once; the key answers after it.
	ho, err := HandOverAddon("default", maker, addonID)
	if err != nil || ho.WebhookSecret == "" || !strings.Contains(ho.DeveloperLink, "?t=") {
		t.Fatalf("handover: %+v %v", ho, err)
	}
	claimed, err := ClaimAPIKey("default", ho.DeveloperLink[strings.Index(ho.DeveloperLink, "?t=")+3:])
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if _, err := HandOverAddon("default", maker, addonID); err == nil {
		t.Fatal("a second link was issued after the developer opened the first")
	}
	call := func(doctype, action string) *APIRefusal {
		t.Helper()
		// As the middleware does: the credential behind the raw key, then its access.
		cred, err := AuthenticateAPICredential("default", claimed.APIKey)
		if err != nil {
			t.Fatalf("the claimed key does not authenticate: %v", err)
		}
		access, err := LoadAPIKeyAccess("default", cred.ID)
		if err != nil {
			t.Fatal(err)
		}
		InvalidateLiveUserState("default", maker)
		r, err := CheckAPIKeyCall("default", cred, access, doctype, action, "203.0.113.5")
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := call(docA, "read"); r != nil {
		t.Fatalf("claimed add-on key refused a read: %+v", r)
	}

	// Pause stops the key and the webhook; resume starts both again.
	if err := PauseAddon("default", maker, addonID); err != nil {
		t.Fatal(err)
	}
	if r := call(docA, "read"); r == nil || r.Code != APIKeyAddonPaused {
		t.Fatalf("paused add-on key: %+v", r)
	}
	if s := webhookStatus(firstHook); s != "Paused" {
		t.Fatalf("paused add-on's webhook is %q", s)
	}
	if err := PauseAddon("default", maker, addonID); err == nil {
		t.Fatal("paused twice")
	}
	if err := ResumeAddon("default", maker, addonID); err != nil {
		t.Fatal(err)
	}
	if r := call(docA, "read"); r != nil {
		t.Fatalf("resumed add-on key: %+v", r)
	}
	if s := webhookStatus(firstHook); s != "Active" {
		t.Fatalf("resumed add-on's webhook is %q", s)
	}

	// 370.18 New secret: the webhook signs with a new secret from now on.
	secret, err := RenewAddonWebhookSecret("default", maker, addonID)
	if err != nil || !strings.HasPrefix(secret, "whsec_") || secret == ho.WebhookSecret {
		t.Fatalf("new secret: %q %v", secret, err)
	}
	var stored string
	db.DB.QueryRow(`SELECT COALESCE(data->>'secret', '') FROM tenant_default.documents WHERE id = $1`, firstHook).Scan(&stored)
	if stored != secret {
		t.Fatal("the webhook still signs with the old secret")
	}
	// 502.1: the renewal's audit row names the change and who made it, never the secrets.
	var leaks, named int
	db.DB.QueryRow(`SELECT count(*) FILTER (WHERE details LIKE '%' || $2 || '%' OR details LIKE '%' || $3 || '%'),
		count(*) FILTER (WHERE user_id = $4 AND details LIKE '%(hidden)%')
		FROM tenant_default.audit_logs WHERE entity_id = $1`, firstHook, secret, ho.WebhookSecret, maker).Scan(&leaks, &named)
	if leaks != 0 || named != 1 {
		t.Fatalf("audit rows for the renewed webhook: %d hold a secret, %d name the renewer with it hidden", leaks, named)
	}

	// Upgrade: wider access, the webhook dropped; the key follows on approval only.
	up := manifest("1.1.0", map[string]string{modA: "write", modB: "read"}, nil)
	if c, err := CheckAddon("default", makerActor, up); err != nil || !c.OK || c.Action != AddonActionUpgrade || !c.Wider || c.InstalledVersion != "1.0.0" {
		t.Fatalf("upgrade check: %+v %v", c, err)
	}
	reqID, _, err = RequestAddon("default", makerActor, up)
	if err != nil {
		t.Fatal(err)
	}
	if r := call(docA, "create"); r == nil {
		t.Fatal("the key widened before approval")
	}
	approve(reqID)
	a = addon()
	if a.Version != "1.1.0" || a.WebhookID != "" || a.RollbackTo != "1.0.0" || len(a.Versions) != 2 {
		t.Fatalf("after upgrade: %+v", a)
	}
	if r := call(docA, "create"); r != nil {
		t.Fatalf("upgraded key refused a write: %+v", r)
	}
	if s := webhookStatus(firstHook); s != "Disabled" {
		t.Fatalf("dropped webhook is %q", s)
	}
	if _, err := RenewAddonWebhookSecret("default", maker, addonID); err == nil {
		t.Fatal("a new secret was made for an add-on with no webhook")
	}

	// Rollback: a rejection changes nothing; an approval goes back to 1.0.0.
	reqID, c, err = RequestAddonRollback("default", makerActor, addonID)
	if err != nil || c.Action != AddonActionRollback {
		t.Fatalf("rollback request: %+v %v", c, err)
	}
	if err := DecideApproval("default", AddonInstallDoctype, reqID, checker, RoleSuperAdmin, "", "Rejected", "not now"); err != nil {
		t.Fatal(err)
	}
	if a = addon(); a.Version != "1.1.0" || a.Status != AddonActive || a.PendingRequest != "" {
		t.Fatalf("after a rejected rollback: %+v", a)
	}
	reqID, _, err = RequestAddonRollback("default", makerActor, addonID)
	if err != nil {
		t.Fatal(err)
	}
	approve(reqID)
	a = addon()
	if a.Version != "1.0.0" || a.WebhookID == "" || a.WebhookID == firstHook || len(a.Versions) != 3 {
		t.Fatalf("after rollback: %+v", a)
	}
	if r := call(docA, "create"); r == nil {
		t.Fatal("rolled-back key still writes")
	}

	// A request overtaken by a revoke changes nothing.
	reqID, _, err = RequestAddon("default", makerActor, manifest("1.2.0", map[string]string{modA: "write"}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if err := RevokeAddon("default", maker, addonID); err != nil {
		t.Fatal(err)
	}
	applyAddonDecision("default", reqID, "Approved", checker)
	a = addon()
	if a.Status != AddonRevoked || a.Version != "1.0.0" || a.KeyState != "revoked" || len(a.Versions) != 3 {
		t.Fatalf("after revoke and a stale approval: %+v", a)
	}
	if s := webhookStatus(a.WebhookID); s != "Disabled" {
		t.Fatalf("revoked add-on's webhook is %q", s)
	}

	// The export holds the whole trail and no secret.
	out, err := ExportAddon("default", addonID)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	if strings.Contains(string(b), "whsec_") || strings.Contains(string(b), ho.WebhookSecret) {
		t.Fatal("the export carries the webhook secret")
	}
	ex := out["addon"].(*AddonRow)
	approvals := 0
	for _, q := range ex.Requests {
		approvals += len(q.Approvals)
	}
	if len(ex.Versions) != 3 || len(ex.Requests) != 5 || approvals == 0 {
		t.Fatalf("export: %d versions, %d requests, %d approval entries", len(ex.Versions), len(ex.Requests), approvals)
	}

	// A revoked add-on installs again with a new key; the old key stays revoked.
	reqID, c, err = RequestAddon("default", makerActor, manifest("1.0.0", map[string]string{modA: "read"}, nil))
	if err != nil || c.Action != AddonActionInstall {
		t.Fatalf("install again after a revoke: %+v %v", c, err)
	}
	approve(reqID)
	a = addon()
	if a.CredentialID != "" {
		creds = append(creds, a.CredentialID)
	}
	if a.Status != AddonActive || a.CredentialID == "" || a.CredentialID == credID || a.KeyState != "waiting_developer" {
		t.Fatalf("after installing again: %+v", a)
	}
	var revokedAt *time.Time
	db.DB.QueryRow(`SELECT revoked_at FROM tenant_default.api_credentials WHERE id = $1`, credID).Scan(&revokedAt)
	if revokedAt == nil {
		t.Fatal("the first key is no longer revoked after the fresh install")
	}
}
