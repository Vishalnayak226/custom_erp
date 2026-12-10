package engines

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"wholeops_erp/db"
)

// Item 370.18: add-ons installed from a versioned manifest.
//
// A partner's add-on is described by a manifest (JSON): who made it, which
// modules it reads or changes, the events it wants and where they go, and
// where it shows on screens. An admin pastes it on Settings › Add-ons and runs
// Test install, which checks it and lists what it would change - nothing is
// made. Send for approval files an AddonInstall request; another admin
// approves it in Approvals (dual control), and only then is the add-on's API
// key (handed over by developer link) and webhook made, or changed for an
// upgrade or a rollback. Pause stops the key and the webhook without losing
// anything; Revoke ends both for good. Every applied version is kept for
// rollback and for the export.
//
// The add-on's key is an ordinary module key (api_access_keys.go), owned by
// the admin who sent the first request and held to that person's rights. It is
// changed only here: API access refuses to edit its modules, webhooks or
// secret (refuseAddonKeyChange), so nothing reaches past the second person.

// AddonInstallDoctype is the request record decided in Approvals.
const AddonInstallDoctype = "AddonInstall"

// AddonManifestVersion is the manifest format this server reads.
const AddonManifestVersion = 1

const (
	addonMaxManifestBytes = 64 << 10
	addonMaxPlacements    = 5
)

// Add-on states.
const (
	AddonPending  = "Pending"
	AddonActive   = "Active"
	AddonPaused   = "Paused"
	AddonRevoked  = "Revoked"
	AddonRejected = "Rejected"
	AddonFailed   = "Failed"
)

// Request actions.
const (
	AddonActionInstall  = "install"
	AddonActionUpgrade  = "upgrade"
	AddonActionRollback = "rollback"
)

var (
	addonIDPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{2,63}$`)
	addonVersionPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$`)
)

func init() {
	RegisterApprovalDecisionHook(AddonInstallDoctype, true, applyAddonDecision)
}

// AddonManifest is manifest_version 1.
type AddonManifest struct {
	ManifestVersion int               `json:"manifest_version"`
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Version         string            `json:"version"`
	Publisher       string            `json:"publisher"`
	Description     string            `json:"description,omitempty"`
	Requires        AddonRequires     `json:"requires"`
	Permissions     map[string]string `json:"permissions"`
	Stores          []string          `json:"stores,omitempty"`
	Events          []string          `json:"events,omitempty"`
	WebhookURL      string            `json:"webhook_url,omitempty"`
	Placements      []AddonPlacement  `json:"placements,omitempty"`
}

// AddonRequires is what the company must have for the add-on to work.
type AddonRequires struct {
	Modules       []string `json:"modules,omitempty"`
	EventContract int      `json:"event_contract,omitempty"`
}

// AddonPlacement is a panel the add-on shows on a document type's screen.
type AddonPlacement struct {
	Doctype string `json:"doctype"`
	Title   string `json:"title"`
}

// AddonChange is one difference between the installed version and the new one.
type AddonChange struct {
	Kind  string `json:"kind"` // permission | event | store | webhook | placement
	What  string `json:"what"`
	From  string `json:"from"`
	To    string `json:"to"`
	Wider bool   `json:"wider"`
}

// AddonCheck is the answer to Test install. Nothing is made.
type AddonCheck struct {
	OK               bool           `json:"ok"`
	Problems         []string       `json:"problems"`
	Manifest         *AddonManifest `json:"manifest,omitempty"`
	Action           string         `json:"action,omitempty"`
	InstalledVersion string         `json:"installed_version,omitempty"`
	InstalledStatus  string         `json:"installed_status,omitempty"`
	Changes          []AddonChange  `json:"changes"`
	Wider            bool           `json:"wider"`
}

// AddonRow is one add-on on the list and its detail page.
type AddonRow struct {
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	Publisher      string         `json:"publisher"`
	Version        string         `json:"version"`
	Status         string         `json:"status"`
	KeyState       string         `json:"key_state"` // waiting_developer | active | revoked | ""
	CredentialID   string         `json:"credential_id,omitempty"`
	WebhookID      string         `json:"webhook_id,omitempty"`
	PendingRequest string         `json:"pending_request,omitempty"`
	InstalledBy    string         `json:"installed_by"`
	LastError      string         `json:"last_error,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
	Manifest       *AddonManifest `json:"manifest,omitempty"`
	Versions       []AddonVersion `json:"versions,omitempty"`
	Requests       []AddonRequest `json:"requests,omitempty"`
	RollbackTo     string         `json:"rollback_to,omitempty"`
}

// AddonVersion is one applied version.
type AddonVersion struct {
	Version     string         `json:"version"`
	RequestID   string         `json:"request_id"`
	RequestedBy string         `json:"requested_by"`
	ApprovedBy  string         `json:"approved_by"`
	AppliedAt   time.Time      `json:"applied_at"`
	Manifest    *AddonManifest `json:"manifest,omitempty"`
}

// AddonRequest is one AddonInstall record.
type AddonRequest struct {
	ID          string             `json:"id"`
	Action      string             `json:"action"`
	Version     string             `json:"version"`
	Status      string             `json:"status"`
	RequestedBy string             `json:"requested_by"`
	CreatedAt   time.Time          `json:"created_at"`
	Approvals   []ApprovalLogEntry `json:"approvals,omitempty"`
}

// AddonHandover is what the admin sends the partner: the developer link for
// the key, and the webhook's signing secret.
type AddonHandover struct {
	DeveloperLink string    `json:"developer_link"`
	ExpiresAt     time.Time `json:"expires_at"`
	WebhookSecret string    `json:"webhook_secret,omitempty"`
}

func addonErr(code, msg string) error { return &ValidationError{Code: code, Message: msg} }

// ParseAddonManifest reads a manifest strictly: an unknown field is a problem,
// so a manifest written for a newer server is not half-read.
func ParseAddonManifest(raw []byte) (*AddonManifest, []string) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, []string{"paste the add-on's manifest (JSON)"}
	}
	if len(raw) > addonMaxManifestBytes {
		return nil, []string{"the manifest is larger than 64 KB"}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var m AddonManifest
	if err := dec.Decode(&m); err != nil {
		return nil, []string{"the manifest is not valid JSON for manifest_version 1: " + err.Error()}
	}
	if dec.More() {
		return nil, []string{"the manifest holds more than one JSON object"}
	}
	m.ID = strings.TrimSpace(m.ID)
	m.Name = strings.TrimSpace(m.Name)
	m.Version = strings.TrimSpace(m.Version)
	m.Publisher = strings.TrimSpace(m.Publisher)
	m.WebhookURL = strings.TrimSpace(m.WebhookURL)
	m.Stores = cleanKeyStoreList(m.Stores)
	return &m, nil
}

// addonManifestProblems checks a manifest against this company and against
// role, the rights of the person the key will answer to. Every problem is
// listed, not just the first.
func addonManifestProblems(tenantID, role, userID string, m *AddonManifest) []string {
	var out []string
	add := func(format string, a ...interface{}) { out = append(out, fmt.Sprintf(format, a...)) }
	if m.ManifestVersion != AddonManifestVersion {
		add("manifest_version must be %d", AddonManifestVersion)
	}
	if !addonIDPattern.MatchString(m.ID) {
		add("id: 3-64 characters of a-z, 0-9, dot and dash, starting with a letter or digit")
	}
	if m.Name == "" || len([]rune(m.Name)) > 80 {
		add("name: up to 80 characters")
	}
	if !addonVersionPattern.MatchString(m.Version) {
		add("version: use major.minor.patch, for example 1.0.0")
	}
	if m.Publisher == "" || len([]rune(m.Publisher)) > 120 {
		add("publisher: up to 120 characters")
	}
	if m.Requires.EventContract > WebhookContractVersion {
		add("requires.event_contract %d: this server sends version %d", m.Requires.EventContract, WebhookContractVersion)
	}
	for _, mod := range m.Requires.Modules {
		if on, err := IsModuleEnabled(tenantID, mod); err != nil || !on {
			add("requires.modules: %s is not turned on for this company", mod)
		}
	}
	if len(m.Permissions) == 0 {
		add("permissions: name at least one module, as read or write")
	}
	mods, err := APIAccessModules(tenantID, role)
	if err != nil {
		add("permissions: could not read the modules: %v", err)
	}
	byKey := map[string]APIAccessModule{}
	for _, mod := range mods {
		byKey[mod.Key] = mod
	}
	for _, key := range addonPermKeys(m.Permissions) {
		level := m.Permissions[key]
		mod, known := byKey[key]
		switch {
		case level != "read" && level != "write":
			add("permissions.%s: use read or write", key)
		case !known:
			add("permissions.%s: no such module", key)
		case !mod.InPlan:
			add("permissions.%s: not in this company's plan", key)
		case level == "write" && !mod.CanChange:
			add("permissions.%s: the key's owner cannot change this module", key)
		case !mod.CanView:
			add("permissions.%s: the key's owner cannot view this module", key)
		}
	}
	if len(m.Stores) > 0 && userID != "" {
		if state, err := ResolveLiveUserState(tenantID, userID); err == nil {
			for _, s := range m.Stores {
				if !state.Access.Allows(s) {
					add("stores: the key's owner does not work at store %s", s)
				}
			}
		}
	}
	if len(m.Events) > 0 || m.WebhookURL != "" {
		if len(m.Events) == 0 {
			add("events: name the events to send to webhook_url")
		}
		if m.WebhookURL == "" {
			add("webhook_url: an https address is needed for the events")
		} else if err := validateWebhookURL(m.WebhookURL); err != nil {
			add("webhook_url: %v", err)
		}
		cred := &APICredential{Scopes: APIKeyScopesFor(m.Permissions)}
		for _, e := range m.Events {
			if _, err := ValidateKeyWebhookEvents(cred, []string{e}); err != nil {
				add("events: %s", strings.TrimPrefix(err.Error(), APIKeyInvalidRequest+": "))
			}
		}
	}
	if len(m.Placements) > addonMaxPlacements {
		add("placements: up to %d", addonMaxPlacements)
	}
	for i, p := range m.Placements {
		title := strings.TrimSpace(p.Title)
		if title == "" || len([]rune(title)) > 60 {
			add("placements[%d].title: up to 60 characters", i)
		}
		module, err := ModuleForDoctype(tenantID, p.Doctype)
		if err != nil || module == "" {
			add("placements[%d].doctype: %s is not a document type", i, p.Doctype)
			continue
		}
		if _, ok := m.Permissions[module]; !ok {
			add("placements[%d]: %s is in module %s, which the add-on is not given", i, p.Doctype, module)
		}
	}
	return out
}

func addonPermKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// compareAddonVersions is -1, 0 or 1 for a < b, a == b, a > b.
func compareAddonVersions(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

var addonLevelRank = map[string]int{"": 0, "read": 1, "write": 2}

// addonChanges lists what moves from the installed manifest (nil for a fresh
// install) to the new one, each marked wider when it reaches further.
func addonChanges(old, m *AddonManifest) []AddonChange {
	if old == nil {
		old = &AddonManifest{}
	}
	out := []AddonChange{}
	mods := map[string]bool{}
	for k := range old.Permissions {
		mods[k] = true
	}
	for k := range m.Permissions {
		mods[k] = true
	}
	keys := make([]string, 0, len(mods))
	for k := range mods {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		from, to := old.Permissions[k], m.Permissions[k]
		if from != to {
			out = append(out, AddonChange{Kind: "permission", What: k, From: from, To: to, Wider: addonLevelRank[to] > addonLevelRank[from]})
		}
	}
	oldEvents, newEvents := stringSet(old.Events), stringSet(m.Events)
	for _, e := range sortedSet(newEvents) {
		if !oldEvents[e] {
			out = append(out, AddonChange{Kind: "event", What: e, To: "sent", Wider: true})
		}
	}
	for _, e := range sortedSet(oldEvents) {
		if !newEvents[e] {
			out = append(out, AddonChange{Kind: "event", What: e, From: "sent"})
		}
	}
	if old.WebhookURL != m.WebhookURL {
		out = append(out, AddonChange{Kind: "webhook", What: "webhook_url", From: old.WebhookURL, To: m.WebhookURL, Wider: m.WebhookURL != ""})
	}
	storesLabel := func(s []string) string {
		if len(s) == 0 {
			return "all stores"
		}
		return strings.Join(s, ", ")
	}
	if storesLabel(old.Stores) != storesLabel(m.Stores) {
		wider := false
		oldStores := stringSet(old.Stores)
		if len(m.Stores) == 0 {
			wider = len(old.Stores) > 0 || old.ID == ""
		}
		for _, s := range m.Stores {
			if len(old.Stores) > 0 && !oldStores[s] {
				wider = true
			}
		}
		if old.ID == "" {
			wider = true
		}
		out = append(out, AddonChange{Kind: "store", What: "stores", From: storesLabel(old.Stores), To: storesLabel(m.Stores), Wider: wider})
	}
	placement := func(p AddonPlacement) string { return p.Doctype + ": " + strings.TrimSpace(p.Title) }
	oldPl, newPl := map[string]bool{}, map[string]bool{}
	for _, p := range old.Placements {
		oldPl[placement(p)] = true
	}
	for _, p := range m.Placements {
		newPl[placement(p)] = true
	}
	for _, p := range sortedSet(newPl) {
		if !oldPl[p] {
			out = append(out, AddonChange{Kind: "placement", What: p, To: "shown"})
		}
	}
	for _, p := range sortedSet(oldPl) {
		if !newPl[p] {
			out = append(out, AddonChange{Kind: "placement", What: p, From: "shown"})
		}
	}
	return out
}

func stringSet(list []string) map[string]bool {
	out := map[string]bool{}
	for _, s := range list {
		out[s] = true
	}
	return out
}

func sortedSet(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

type addonState struct {
	exists         bool
	status         string
	version        string
	credentialID   string
	webhookID      string
	pendingRequest string
	installedBy    string
	manifest       *AddonManifest
}

// installed is true while the add-on has a key in use (Active or Paused).
func (s addonState) installed() bool {
	return s.exists && (s.status == AddonActive || s.status == AddonPaused) && s.credentialID != ""
}

type addonQueryRower interface {
	QueryRow(query string, args ...interface{}) *sql.Row
}

func loadAddonState(q addonQueryRower, schema, id string, lock bool) (addonState, error) {
	var s addonState
	var cred, hook, pending sql.NullString
	var raw []byte
	query := fmt.Sprintf(`SELECT status, version, credential_id, webhook_id, pending_request, installed_by, manifest FROM %s.addons WHERE id = $1`, schema)
	if lock {
		query += " FOR UPDATE"
	}
	err := q.QueryRow(query, id).Scan(&s.status, &s.version, &cred, &hook, &pending, &s.installedBy, &raw)
	if err == sql.ErrNoRows {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	s.exists = true
	s.credentialID, s.webhookID, s.pendingRequest = cred.String, hook.String, pending.String
	var m AddonManifest
	if json.Unmarshal(raw, &m) == nil && m.ID != "" {
		s.manifest = &m
	}
	return s, nil
}

// CheckAddon is Test install: the manifest's problems and, when it is sound,
// what installing it would change. It makes nothing.
func CheckAddon(tenantID string, actor APIKeyActor, raw []byte) (*AddonCheck, error) {
	m, problems := ParseAddonManifest(raw)
	out := &AddonCheck{Problems: []string{}, Changes: []AddonChange{}}
	if len(problems) > 0 {
		out.Problems = problems
		return out, nil
	}
	out.Manifest = m
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	state := addonState{}
	if addonIDPattern.MatchString(m.ID) {
		if state, err = loadAddonState(db.DB, schema, m.ID, false); err != nil {
			return nil, err
		}
	}
	// The key answers to its owner: the first installer for an add-on in use,
	// the person asking for a fresh one.
	role, owner := actor.Role, actor.UserID
	if state.installed() {
		if id, err := APIKeyOwnerID(tenantID, state.credentialID); err == nil && id != "" {
			owner = id
			if live, err := ResolveLiveUserState(tenantID, id); err == nil {
				role = live.Role
			} else {
				out.Problems = append(out.Problems, "the add-on key's owner is no longer active: take the key over on API access first")
			}
		}
	}
	out.Problems = append(out.Problems, addonManifestProblems(tenantID, role, owner, m)...)
	out.Action = AddonActionInstall
	var installed *AddonManifest
	if state.exists {
		out.InstalledStatus = state.status
	}
	if state.installed() {
		out.InstalledVersion = state.version
		installed = state.manifest
		switch compareAddonVersions(m.Version, state.version) {
		case 1:
			out.Action = AddonActionUpgrade
		case -1:
			out.Action = AddonActionRollback
		default:
			out.Problems = append(out.Problems, "version "+m.Version+" is installed already: raise the version for a change")
		}
	}
	if state.pendingRequest != "" {
		out.Problems = append(out.Problems, "a request for this add-on is waiting in Approvals ("+state.pendingRequest+")")
	}
	out.Changes = addonChanges(installed, m)
	for _, c := range out.Changes {
		if c.Wider {
			out.Wider = true
		}
	}
	out.OK = len(out.Problems) == 0
	return out, nil
}

// addonRequestLabel is what Approvals shows: the act, the add-on and its reach.
func addonRequestLabel(action string, check *AddonCheck) string {
	m := check.Manifest
	verb := map[string]string{AddonActionInstall: "Install", AddonActionUpgrade: "Upgrade", AddonActionRollback: "Roll back"}[action]
	label := fmt.Sprintf("%s add-on %s %s", verb, m.Name, m.Version)
	if check.InstalledVersion != "" {
		label = fmt.Sprintf("%s add-on %s %s to %s", verb, m.Name, check.InstalledVersion, m.Version)
	}
	parts := []string{}
	for _, k := range addonPermKeys(m.Permissions) {
		parts = append(parts, k+" "+m.Permissions[k])
	}
	label += " (" + strings.Join(parts, ", ")
	if check.Wider && action != AddonActionInstall {
		label += "; wider"
	}
	label += ")"
	if r := []rune(label); len(r) > 120 {
		label = string(r[:117]) + "..."
	}
	return label
}

// RequestAddon sends an install, upgrade or rollback for approval. Another
// admin decides it in Approvals; nothing changes until then.
func RequestAddon(tenantID string, actor APIKeyActor, raw []byte) (string, *AddonCheck, error) {
	if !HasFullAccess(actor.Role) {
		return "", nil, apiNotAllowed("only an administrator installs add-ons")
	}
	check, err := CheckAddon(tenantID, actor, raw)
	if err != nil {
		return "", nil, err
	}
	if !check.OK {
		return "", check, addonErr(APIKeyAddonManifest, strings.Join(check.Problems, "; "))
	}
	m := check.Manifest
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", nil, err
	}
	// The rule the approval engine routes on, put in place by the first request.
	if _, err := db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.approval_rules (doctype, min_amount, max_amount, required_role)
		VALUES ($1, 0, NULL, $2) ON CONFLICT (doctype, min_amount) DO NOTHING`, schema), AddonInstallDoctype, RoleAdmin); err != nil {
		return "", nil, err
	}
	docID := NewDocID("ADDON")
	manifestJSON, _ := json.Marshal(m)
	tx, err := db.DB.Begin()
	if err != nil {
		return "", nil, err
	}
	defer tx.Rollback()
	inserted := false
	res, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.addons (id, name, publisher, version, status, manifest, installed_by)
		VALUES ($1, $2, $3, '', 'Pending', '{}'::jsonb, $4) ON CONFLICT (id) DO NOTHING`, schema), m.ID, m.Name, m.Publisher, actor.UserID)
	if err != nil {
		return "", nil, err
	}
	if n, _ := res.RowsAffected(); n == 1 {
		inserted = true
	}
	state, err := loadAddonState(tx, schema, m.ID, true)
	if err != nil {
		return "", nil, err
	}
	// Read again under the lock: a request sent a moment ago, or a version
	// applied since Test install, changes the answer.
	if state.pendingRequest != "" {
		return "", check, addonErr(APIKeyAddonConflict, "a request for this add-on is waiting in Approvals ("+state.pendingRequest+")")
	}
	if state.installed() != (check.InstalledVersion != "") || (state.installed() && state.version != check.InstalledVersion) {
		return "", check, addonErr(APIKeyAddonConflict, "the add-on changed since Test install: run it again")
	}
	data, _ := json.Marshal(map[string]interface{}{
		"name": addonRequestLabel(check.Action, check), "addon_id": m.ID, "version": m.Version,
		"action": check.Action, "manifest": json.RawMessage(manifestJSON), "requested_by": actor.UserID,
		"wider": check.Wider, "status": "Draft",
	})
	if _, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Draft', $4)`, schema),
		docID, AddonInstallDoctype, data, actor.UserID); err != nil {
		return "", nil, err
	}
	if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.addons SET pending_request = $2, updated_at = CURRENT_TIMESTAMP WHERE id = $1`, schema), m.ID, docID); err != nil {
		return "", nil, err
	}
	if err := tx.Commit(); err != nil {
		return "", nil, err
	}
	if err := SubmitForApproval(tenantID, AddonInstallDoctype, docID, actor.UserID, actor.Role); err != nil {
		_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET status = 'Failed' WHERE doctype = $1 AND id = $2`, schema), AddonInstallDoctype, docID)
		if inserted {
			_, _ = db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.addons WHERE id = $1 AND pending_request = $2`, schema), m.ID, docID)
		} else {
			_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.addons SET pending_request = NULL WHERE id = $1 AND pending_request = $2`, schema), m.ID, docID)
		}
		return "", nil, err
	}
	LogAuditEvent(tenantID, actor.UserID, "ADDON", "REQUESTED", fmt.Sprintf("%s add-on %s %s sent for approval (%s)", check.Action, m.ID, m.Version, docID))
	return docID, check, nil
}

// RequestAddonRollback asks to go back to the version applied before the
// current one.
func RequestAddonRollback(tenantID string, actor APIKeyActor, addonID string) (string, *AddonCheck, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", nil, err
	}
	state, err := loadAddonState(db.DB, schema, addonID, false)
	if err != nil {
		return "", nil, err
	}
	if !state.installed() {
		return "", nil, addonErr(APIKeyAddonConflict, "only an add-on in use can be rolled back")
	}
	raw, _, err := previousAddonVersion(schema, addonID, state.version)
	if err != nil {
		return "", nil, err
	}
	return RequestAddon(tenantID, actor, raw)
}

// previousAddonVersion is the manifest applied most recently before the
// current version, other than the current version itself.
func previousAddonVersion(schema, addonID, current string) ([]byte, string, error) {
	var raw []byte
	var version string
	err := db.DB.QueryRow(fmt.Sprintf(`SELECT manifest, version FROM %s.addon_versions WHERE addon_id = $1 AND version <> $2
		ORDER BY id DESC LIMIT 1`, schema), addonID, current).Scan(&raw, &version)
	if err == sql.ErrNoRows {
		return nil, "", addonErr(APIKeyAddonConflict, "there is no earlier version to roll back to")
	}
	return raw, version, err
}

// applyAddonDecision runs once the second admin decides. It never fails the
// decision: a problem is written to the add-on's last_error and the audit log.
func applyAddonDecision(tenantID, docID, decision, actorUserID string) {
	data, _, _, err := fetchDocument(tenantID, AddonInstallDoctype, docID)
	if err != nil {
		return
	}
	addonID, _ := data["addon_id"].(string)
	action, _ := data["action"].(string)
	requester, _ := data["requested_by"].(string)
	rawManifest, _ := json.Marshal(data["manifest"])
	var m AddonManifest
	if addonID == "" || json.Unmarshal(rawManifest, &m) != nil || m.ID != addonID {
		LogAuditEvent(tenantID, actorUserID, "ADDON", "FAILED", "request "+docID+" holds no readable manifest")
		return
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return
	}
	// Claim the request once: a stale request (revoked or replaced since)
	// changes nothing.
	tx, err := db.DB.Begin()
	if err != nil {
		return
	}
	defer tx.Rollback()
	state, err := loadAddonState(tx, schema, addonID, true)
	if err != nil || !state.exists || state.pendingRequest != docID {
		LogAuditEvent(tenantID, actorUserID, "ADDON", "IGNORED", fmt.Sprintf("request %s for add-on %s is no longer the open one", docID, addonID))
		return
	}
	if decision != "Approved" {
		_, _ = tx.Exec(fmt.Sprintf(`UPDATE %s.addons SET pending_request = NULL, updated_at = CURRENT_TIMESTAMP,
			status = CASE WHEN status = 'Pending' THEN 'Rejected' ELSE status END WHERE id = $1`, schema), addonID)
		if tx.Commit() == nil {
			LogAuditEvent(tenantID, actorUserID, "ADDON", "REJECTED", fmt.Sprintf("%s add-on %s %s rejected (%s)", action, addonID, m.Version, docID))
		}
		return
	}
	if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.addons SET pending_request = NULL, updated_at = CURRENT_TIMESTAMP WHERE id = $1`, schema), addonID); err != nil {
		return
	}
	if err := tx.Commit(); err != nil {
		return
	}
	if state.installed() {
		err = applyAddonChange(tenantID, schema, state, &m)
	} else {
		err = applyAddonInstall(tenantID, schema, requester, &m)
	}
	if err != nil {
		_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.addons SET last_error = $2, updated_at = CURRENT_TIMESTAMP,
			status = CASE WHEN status IN ('Active', 'Paused') AND credential_id IS NOT NULL THEN status ELSE 'Failed' END WHERE id = $1`, schema),
			addonID, err.Error())
		LogAuditEvent(tenantID, actorUserID, "ADDON", "FAILED", fmt.Sprintf("%s add-on %s %s approved (%s) but not applied: %v", action, addonID, m.Version, docID, err))
		return
	}
	manifestJSON, _ := json.Marshal(m)
	_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.addons SET name = $2, publisher = $3, version = $4, manifest = $5, last_error = '', updated_at = CURRENT_TIMESTAMP
		WHERE id = $1`, schema), addonID, m.Name, m.Publisher, m.Version, manifestJSON)
	_, _ = db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.addon_versions (addon_id, version, manifest, request_id, requested_by, approved_by)
		VALUES ($1, $2, $3, $4, $5, $6)`, schema), addonID, m.Version, manifestJSON, docID, requester, actorUserID)
	LogAuditEvent(tenantID, actorUserID, "ADDON", "APPLIED", fmt.Sprintf("%s add-on %s %s applied (%s, requested by %s)", action, addonID, m.Version, docID, requester))
}

// applyAddonInstall makes the add-on's key (waiting for its developer link)
// and webhook. A webhook that cannot be made takes the key back with it.
func applyAddonInstall(tenantID, schema, requester string, m *AddonManifest) error {
	live, err := ResolveLiveUserState(tenantID, requester)
	if err != nil {
		return fmt.Errorf("the admin who asked for it is no longer active")
	}
	created, err := CreateAPIKey(tenantID, APIKeyActor{UserID: requester, Role: live.Role}, CreateAPIKeyInput{
		Name: "Add-on " + m.Name, Grant: APIKeyGrant{Modules: m.Permissions}, Stores: m.Stores, Deliver: "developer_link",
	})
	if err != nil {
		return err
	}
	credID := created.Credential.ID
	webhookID := ""
	if len(m.Events) > 0 {
		hook, err := createKeyWebhook(tenantID, credID, requester, m.WebhookURL, m.Events)
		if err != nil {
			_ = RevokeAPICredential(tenantID, credID)
			return err
		}
		webhookID = hook.ID
	}
	_, err = db.DB.Exec(fmt.Sprintf(`UPDATE %s.addons SET status = 'Active', credential_id = $2, webhook_id = NULLIF($3, ''), installed_by = $4
		WHERE id = $1`, schema), m.ID, credID, webhookID, requester)
	return err
}

// applyAddonChange moves an add-on in use to another version: the key's
// modules and stores, then its webhook. If the webhook cannot follow, the key
// is put back as it was.
func applyAddonChange(tenantID, schema string, state addonState, m *AddonManifest) error {
	row, err := loadAPIKeyRow(schema, state.credentialID)
	if err != nil {
		return err
	}
	oldGrant := APIKeyGrant{Modules: row.Modules, Doctypes: row.Doctypes, CanApprove: row.CanApprove}
	oldStores := row.Stores
	if err := updateAPIKeyModules(tenantID, state.credentialID, APIKeyGrant{Modules: m.Permissions}); err != nil {
		return err
	}
	setStores := func(stores []string) error {
		b, _ := json.Marshal(nonNilList(stores))
		_, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.api_credentials SET stores = $2::jsonb WHERE id = $1`, schema), state.credentialID, b)
		return err
	}
	restore := func(cause error) error {
		_ = updateAPIKeyModules(tenantID, state.credentialID, oldGrant)
		_ = setStores(oldStores)
		return cause
	}
	if err := setStores(m.Stores); err != nil {
		return restore(err)
	}
	hookStatus := "Active"
	if state.status == AddonPaused {
		hookStatus = "Paused"
	}
	webhookID := state.webhookID
	switch {
	case len(m.Events) == 0 && webhookID != "":
		if err := deleteKeyWebhook(tenantID, state.credentialID, webhookID); err != nil {
			return restore(err)
		}
		webhookID = ""
	case len(m.Events) > 0 && webhookID == "":
		hook, err := createKeyWebhook(tenantID, state.credentialID, state.installedBy, m.WebhookURL, m.Events)
		if err != nil {
			return restore(err)
		}
		webhookID = hook.ID
		if hookStatus == "Paused" {
			_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET status = 'Paused' WHERE id = $1 AND doctype = 'WebhookSubscription'`, schema), webhookID)
		}
	case len(m.Events) > 0:
		events, _ := json.Marshal(m.Events)
		if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = data || jsonb_build_object('url', $2::text, 'events', $3::jsonb),
			updated_at = CURRENT_TIMESTAMP WHERE id = $1 AND doctype = 'WebhookSubscription'`, schema), webhookID, m.WebhookURL, events); err != nil {
			return restore(err)
		}
	}
	forgetSubscriptionProbe(schema)
	_, err = db.DB.Exec(fmt.Sprintf(`UPDATE %s.addons SET webhook_id = NULLIF($2, '') WHERE id = $1`, schema), m.ID, webhookID)
	return err
}

// PauseAddon stops the add-on's key and webhook until it is resumed. Events
// while it is paused are not sent; the partner reads the records on resume.
func PauseAddon(tenantID, actorID, addonID string) error {
	return setAddonPaused(tenantID, actorID, addonID, true)
}

// ResumeAddon undoes PauseAddon.
func ResumeAddon(tenantID, actorID, addonID string) error {
	return setAddonPaused(tenantID, actorID, addonID, false)
}

func setAddonPaused(tenantID, actorID, addonID string, pause bool) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	from, to, keyPaused, hookFrom, hookTo := AddonActive, AddonPaused, "CURRENT_TIMESTAMP", "Active", "Paused"
	if !pause {
		from, to, keyPaused, hookFrom, hookTo = AddonPaused, AddonActive, "NULL", "Paused", "Active"
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	state, err := loadAddonState(tx, schema, addonID, true)
	if err != nil {
		return err
	}
	if !state.exists {
		return addonErr("GLOBAL-0004", "add-on not found")
	}
	if state.status != from || state.credentialID == "" {
		return addonErr(APIKeyAddonConflict, fmt.Sprintf("the add-on is %s, not %s", state.status, from))
	}
	if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.addons SET status = $2, updated_at = CURRENT_TIMESTAMP WHERE id = $1`, schema), addonID, to); err != nil {
		return err
	}
	if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.api_credentials SET paused_at = %s WHERE id = $1`, schema, keyPaused), state.credentialID); err != nil {
		return err
	}
	if state.webhookID != "" {
		if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET status = $2, updated_at = CURRENT_TIMESTAMP
			WHERE id = $1 AND doctype = 'WebhookSubscription' AND status = $3 AND deleted_at IS NULL`, schema), state.webhookID, hookTo, hookFrom); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	forgetSubscriptionProbe(schema)
	LogAuditEvent(tenantID, actorID, "ADDON", strings.ToUpper(to), "add-on "+addonID+" "+strings.ToLower(to))
	return nil
}

// RevokeAddon ends the add-on for good: its key is revoked, its webhook
// removed, and a request still waiting in Approvals is withdrawn. The add-on's
// history is kept. Installing it again needs a new approval and a new key.
func RevokeAddon(tenantID, actorID, addonID string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	state, err := loadAddonState(tx, schema, addonID, true)
	if err != nil {
		return err
	}
	if !state.exists {
		return addonErr("GLOBAL-0004", "add-on not found")
	}
	if state.status == AddonRevoked {
		return addonErr(APIKeyAddonConflict, "the add-on is revoked already")
	}
	if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.addons SET status = 'Revoked', pending_request = NULL, updated_at = CURRENT_TIMESTAMP WHERE id = $1`, schema), addonID); err != nil {
		return err
	}
	if state.pendingRequest != "" {
		if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET status = 'Cancelled', updated_at = CURRENT_TIMESTAMP
			WHERE id = $1 AND doctype = $2 AND status IN ('Draft', 'Pending Approval')`, schema), state.pendingRequest, AddonInstallDoctype); err != nil {
			return err
		}
	}
	if state.webhookID != "" {
		if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET status = 'Disabled', deleted_at = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP
			WHERE id = $1 AND doctype = 'WebhookSubscription' AND deleted_at IS NULL`, schema), state.webhookID); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	forgetSubscriptionProbe(schema)
	if state.credentialID != "" {
		if err := RevokeAPICredential(tenantID, state.credentialID); err != nil {
			if ve, ok := err.(*ValidationError); !ok || ve.Code != "GLOBAL-0004" {
				return err
			}
		}
	}
	LogAuditEvent(tenantID, actorID, "ADDON", "REVOKED", "add-on "+addonID+" revoked")
	return nil
}

// HandOverAddon gives the admin a fresh developer link for the add-on's key
// (the one made at approval is never shown) and the webhook's signing secret.
// It works only until the developer opens the link; any earlier link stops.
func HandOverAddon(tenantID, actorID, addonID string) (*AddonHandover, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	state, err := loadAddonState(db.DB, schema, addonID, false)
	if err != nil {
		return nil, err
	}
	if !state.exists {
		return nil, addonErr("GLOBAL-0004", "add-on not found")
	}
	if !state.installed() {
		return nil, addonErr(APIKeyAddonConflict, "the add-on is "+state.status+": nothing to hand over")
	}
	token, tokenHash, err := newClaimToken()
	if err != nil {
		return nil, err
	}
	expires := time.Now().Add(48 * time.Hour)
	res, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.api_credentials SET claim_token_hash = $2, claim_expires_at = $3
		WHERE id = $1 AND status = 'Active' AND claim_state = 'pending'`, schema), state.credentialID, tokenHash, expires)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, addonErr(APIKeyAddonConflict, "the developer opened the link already; for a new key, revoke the add-on and install it again")
	}
	out := &AddonHandover{DeveloperLink: "/api-claim.html?t=" + tenantID + "." + token, ExpiresAt: expires}
	if state.webhookID != "" {
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>'secret', '') FROM %s.documents WHERE id = $1 AND doctype = 'WebhookSubscription'`, schema),
			state.webhookID).Scan(&out.WebhookSecret)
	}
	LogAuditEvent(tenantID, actorID, "ADDON", "HANDED_OVER", "developer link for add-on "+addonID+" issued")
	return out, nil
}

// RenewAddonWebhookSecret (370.18, approved 2026-12-10) gives an add-on's
// webhook a new signing secret and returns it once. The old one stops at
// once: every send reads the secret at send time (134.2), so the developer
// verifies with the new one from the next delivery. The secret is never logged.
func RenewAddonWebhookSecret(tenantID, actorID, addonID string) (string, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", err
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	// The audit row names who renewed it; 502.1's trigger shows the secret's
	// old and new values as "(hidden)".
	if err := SetAuditActorTx(tx, actorID); err != nil {
		return "", err
	}
	state, err := loadAddonState(tx, schema, addonID, true)
	if err != nil {
		return "", err
	}
	if !state.exists {
		return "", addonErr("GLOBAL-0004", "add-on not found")
	}
	if !state.installed() {
		return "", addonErr(APIKeyAddonConflict, "the add-on is "+state.status+": no secret to renew")
	}
	if state.webhookID == "" {
		return "", addonErr(APIKeyAddonConflict, "the add-on has no webhook: its manifest lists no events")
	}
	secret, err := newWebhookSecret()
	if err != nil {
		return "", err
	}
	res, err := tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = data || jsonb_build_object('secret', $2::text), updated_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND doctype = 'WebhookSubscription' AND deleted_at IS NULL`, schema), state.webhookID, secret)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", addonErr(APIKeyAddonConflict, "the add-on's webhook was removed")
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	LogAuditEvent(tenantID, actorID, "ADDON", "SECRET_RENEWED", "webhook secret for add-on "+addonID+" renewed")
	return secret, nil
}

// refuseAddonKeyChange keeps an add-on's key out of API access's edits: its
// modules, webhooks and secret change only through an approved request here.
func refuseAddonKeyChange(tenantID, credentialID string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	var name string
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT name FROM %s.addons WHERE credential_id = $1 AND status IN ('Active', 'Paused')`, schema), credentialID).Scan(&name)
	if err == sql.ErrNoRows || isUndefinedTable(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return addonErr(APIKeyAddonConflict, "this key belongs to add-on "+name+"; change it on Settings › Add-ons")
}

const addonRowColumns = `a.id, a.name, a.publisher, a.version, a.status, COALESCE(a.credential_id, ''), COALESCE(a.webhook_id, ''),
	COALESCE(a.pending_request, ''), a.installed_by, a.last_error, a.created_at, a.updated_at, a.manifest,
	COALESCE(c.status, ''), COALESCE(to_jsonb(c)->>'claim_state', '')`

func scanAddonRow(rows interface{ Scan(...interface{}) error }) (AddonRow, error) {
	var r AddonRow
	var raw []byte
	var keyStatus, claim string
	if err := rows.Scan(&r.ID, &r.Name, &r.Publisher, &r.Version, &r.Status, &r.CredentialID, &r.WebhookID,
		&r.PendingRequest, &r.InstalledBy, &r.LastError, &r.CreatedAt, &r.UpdatedAt, &raw, &keyStatus, &claim); err != nil {
		return r, err
	}
	switch {
	case r.CredentialID == "":
	case keyStatus == "Revoked":
		r.KeyState = "revoked"
	case claim == "pending":
		r.KeyState = "waiting_developer"
	default:
		r.KeyState = "active"
	}
	var m AddonManifest
	if json.Unmarshal(raw, &m) == nil && m.ID != "" {
		r.Manifest = &m
	}
	return r, nil
}

// ListAddons lists every add-on, newest change first.
func ListAddons(tenantID string) ([]AddonRow, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT %s FROM %s.addons a LEFT JOIN %s.api_credentials c ON c.id::text = a.credential_id
		ORDER BY a.updated_at DESC, a.id`, addonRowColumns, schema, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AddonRow{}
	for rows.Next() {
		r, err := scanAddonRow(rows)
		if err != nil {
			return nil, err
		}
		r.Manifest = nil
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetAddon is one add-on with its manifest, versions and requests.
func GetAddon(tenantID, addonID string) (*AddonRow, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	r, err := scanAddonRow(db.DB.QueryRow(fmt.Sprintf(`SELECT %s FROM %s.addons a LEFT JOIN %s.api_credentials c ON c.id::text = a.credential_id
		WHERE a.id = $1`, addonRowColumns, schema, schema), addonID))
	if err == sql.ErrNoRows {
		return nil, addonErr("GLOBAL-0004", "add-on not found")
	}
	if err != nil {
		return nil, err
	}
	vrows, err := db.DB.Query(fmt.Sprintf(`SELECT version, request_id, requested_by, approved_by, applied_at, manifest
		FROM %s.addon_versions WHERE addon_id = $1 ORDER BY id DESC`, schema), addonID)
	if err != nil {
		return nil, err
	}
	defer vrows.Close()
	r.Versions = []AddonVersion{}
	for vrows.Next() {
		var v AddonVersion
		var raw []byte
		if err := vrows.Scan(&v.Version, &v.RequestID, &v.RequestedBy, &v.ApprovedBy, &v.AppliedAt, &raw); err != nil {
			return nil, err
		}
		var m AddonManifest
		if json.Unmarshal(raw, &m) == nil {
			v.Manifest = &m
		}
		r.Versions = append(r.Versions, v)
	}
	if err := vrows.Err(); err != nil {
		return nil, err
	}
	qrows, err := db.DB.Query(fmt.Sprintf(`SELECT id, COALESCE(data->>'action', ''), COALESCE(data->>'version', ''), status,
		COALESCE(data->>'requested_by', ''), created_at FROM %s.documents WHERE doctype = $1 AND data->>'addon_id' = $2
		ORDER BY created_at DESC, id DESC LIMIT 50`, schema), AddonInstallDoctype, addonID)
	if err != nil {
		return nil, err
	}
	defer qrows.Close()
	r.Requests = []AddonRequest{}
	for qrows.Next() {
		var q AddonRequest
		if err := qrows.Scan(&q.ID, &q.Action, &q.Version, &q.Status, &q.RequestedBy, &q.CreatedAt); err != nil {
			return nil, err
		}
		r.Requests = append(r.Requests, q)
	}
	if err := qrows.Err(); err != nil {
		return nil, err
	}
	if (r.Status == AddonActive || r.Status == AddonPaused) && r.CredentialID != "" {
		if _, v, err := previousAddonVersion(schema, addonID, r.Version); err == nil {
			r.RollbackTo = v
		}
	}
	return &r, nil
}

// ExportAddon is the add-on's whole record as JSON: its state and manifest,
// every version, every request with its approval trail, the latest webhook
// deliveries and every note it wrote (370.20). No secret is in it.
func ExportAddon(tenantID, addonID string) (map[string]interface{}, error) {
	r, err := GetAddon(tenantID, addonID)
	if err != nil {
		return nil, err
	}
	for i := range r.Requests {
		if log, err := ListApprovalLog(tenantID, AddonInstallDoctype, r.Requests[i].ID); err == nil {
			r.Requests[i].Approvals = log
		}
	}
	out := map[string]interface{}{
		"exported_at": time.Now().UTC().Format(time.RFC3339), "addon": r,
	}
	if r.CredentialID != "" {
		if d, err := ListKeyWebhookDeliveries(tenantID, r.CredentialID, 200); err == nil {
			out["deliveries"] = d
		}
	}
	if notes, err := listAddonNoteRecords(tenantID, addonID); err == nil { // 370.20
		out["notes"] = notes
	}
	return out, nil
}
