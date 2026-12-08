package main

// tenantctl - Stage 49.1.5's operator entry point for the tenant lifecycle:
// provision, inspect, suspend, resume, deprovision, purge, and prove that a
// purged tenant left nothing behind.
//
// Why a CLI and not an admin route. Creating and destroying tenants is
// platform-level authority, not tenant-level authority: there is no role
// inside the product that should be able to reach it, and putting it behind a
// route would mean putting an authenticated, internet-reachable path in front
// of DROP SCHEMA. Host-shell access to the database box is already an
// unpreventable privilege (whoever has it could run the SQL by hand), so the
// job here is the same one cmd/reset_mfa took: make the privileged action
// scoped, refusable, dry-run by default, and permanently evidenced.
//
// Everything destructive requires -yes; without it the command prints exactly
// what it would do and changes nothing. Every state change requires -reason
// and records it, with the actor, in public.tenant_lifecycle_events.

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"wholeops_erp/db"
	"wholeops_erp/engines"
)

const usage = `tenantctl - tenant provisioning and deprovisioning (Stage 49.1.5)

Usage: tenantctl <command> [flags]

Inspect
  list                                     every registered tenant and its lifecycle state
  show      -tenant <id>                   one tenant in full, including bootstrap state
  events    -tenant <id> [-limit N]        the tenant's evidence trail
  verify    -tenant <id> [-schema <name>]  prove nothing of this tenant remains
  db-privilege [-schema <name>]            least-privilege posture of the app's database role

Provision
  provision -tenant <id> [-schema <name>] [-app-version <v>] -reason <text> -actor <who> -yes
  rotate-bootstrap -tenant <id> [-user admin] -reason <text> -actor <who> -yes

Lifecycle
  suspend   -tenant <id> -reason <text> -actor <who> -yes
  resume    -tenant <id> -reason <text> -actor <who> -yes
  deprovision -tenant <id> -reason <text> -actor <who> [-retention-days N] -yes
  legal-hold  -tenant <id> -on|-off -reason <text> -actor <who> -yes
  purge     -tenant <id> -backup-ref <where the data was preserved> -request <id> -actor <who> -yes

Portable export and import (50.12 / BLD-030) - move one client to a new client
  export    -tenant <id> -dir <new folder> -reason <text> -actor <who> [-allow-pending-queue]
                                            read-only; writes a manifest and one file per table
  import    -dir <export folder> -tenant <new id> [-schema <name>] -reason <text> -actor <who> -yes
                                            into a NEW client only; refuses a damaged, partial
                                            or newer-format export; one transaction, then reconcile;
                                            dry run without -yes
  reconcile -dir <export folder> -tenant <id>
                                            recount and rehash a client against an export

Second person (Stage 49.10.6b) - a purge or a reset needs one
  request-removal -tenant <id> -action reset|purge -reason <text> -actor <your login>
                                            files the request in the operator's own client
                                            (-actor: your admin login there); another admin
                                            approves it in Approvals; then pass its id to
                                            purge / reset-data with -request

Clean slate (Stage 91)
  reset-data -tenant <id> -reason <text> -request <id> -actor <who> -yes
                                            empty the client back to a fresh one: every record,
                                            stock, ledger, setting and integration goes; logins
                                            (password hashes untouched), permissions, shipped
                                            reference records and evidence stay; numbering
                                            restarts from 1. Needs the client suspended, a
                                            backup from the last 24 hours and an approved
                                            request-removal. Prints the plan first.

Sandbox (Stage 47.12.6) - a client flagged a sandbox: synthetic data, nothing leaves the server
  sandbox-create [-shape small] [-seed N] [-ttl-days N] -actor <who> -yes
                                            a new sandbox client filled with synthetic data;
                                            prints its one-time admin password
  sandbox-reset  -tenant <id> -reason <text> [-shape small] [-seed N] -actor <who> -yes
                                            empty the sandbox and fill it again from the seed.
                                            Refuses any client that is not a sandbox
  sandbox-effects -tenant <id> [-limit N]   what the sandbox's outside calls would have sent
  sandbox-copy   -from <id> -tenant <id>    always refused: no client's data goes into a sandbox
  sandbox-masked-copy -from <id> [-ttl-days N] -actor <who> -yes
                                            new sandbox with this client copied, personal fields masked

Key rotation (Stage 49.6.5)
  reencrypt-channel-credentials -tenant <id> -reason <text> -actor <who> -yes
                                            re-seal every stored connector credential under
                                            the CURRENT CHANNEL_CREDENTIAL_KEY(_<n>) signing
                                            key - the step that actually retires an old key
                                            after a rotation window (see docs/security/README.md)

DATABASE_URL selects the database; without it the same local default the rest
of the tooling uses applies. Nothing destructive happens without -yes.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(2)
	}
	command := os.Args[1]
	args := os.Args[2:]

	switch command {
	case "-h", "--help", "help":
		fmt.Print(usage)
		return
	}

	db.InitDB(db.ConnStringFromEnv())

	var err error
	switch command {
	case "list":
		err = cmdList(args)
	case "show":
		err = cmdShow(args)
	case "events":
		err = cmdEvents(args)
	case "verify":
		err = cmdVerify(args)
	case "db-privilege":
		err = cmdDBPrivilege(args)
	case "provision":
		err = cmdProvision(args)
	case "rotate-bootstrap":
		err = cmdRotateBootstrap(args)
	case "suspend":
		err = cmdTransition(args, "suspend")
	case "resume":
		err = cmdTransition(args, "resume")
	case "deprovision":
		err = cmdDeprovision(args)
	case "legal-hold":
		err = cmdLegalHold(args)
	case "purge":
		err = cmdPurge(args)
	case "export":
		err = cmdExport(args)
	case "import":
		err = cmdImport(args)
	case "reconcile":
		err = cmdReconcile(args)
	case "request-removal":
		err = cmdRequestRemoval(args)
	case "reset-data":
		err = cmdResetData(args)
	case "reencrypt-channel-credentials":
		err = cmdReencryptChannelCredentials(args)
	case "sandbox-create":
		err = cmdSandboxCreate(args)
	case "sandbox-reset":
		err = cmdSandboxReset(args)
	case "sandbox-effects":
		err = cmdSandboxEffects(args)
	case "sandbox-copy":
		err = cmdSandboxCopy(args)
	case "sandbox-masked-copy":
		err = cmdSandboxMaskedCopy(args)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", command, usage)
		os.Exit(2)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "tenantctl %s: %v\n", command, err)
		os.Exit(1)
	}
}

// ---------------------------------------------------------------------------
// Inspect
// ---------------------------------------------------------------------------

func cmdList(args []string) error {
	fs := flag.NewFlagSet("list", flag.ExitOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	tenants, err := engines.ListTenantLifecycles()
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "TENANT\tSCHEMA\tSTATUS\tSANDBOX\tBOOTSTRAP\tLEGAL HOLD\tRETENTION UNTIL")
	for _, t := range tenants {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			t.TenantID, t.SchemaName, statusLabel(t), yesNo(t.IsSandbox), bootstrapLabel(t), yesNo(t.LegalHold), stamp(t.RetentionUntil))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Printf("\n%d tenant(s).\n", len(tenants))
	return nil
}

func cmdShow(args []string) error {
	fs := flag.NewFlagSet("show", flag.ExitOnError)
	tenant := fs.String("tenant", "", "Tenant id (required).")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tenant == "" {
		return fmt.Errorf("-tenant is required")
	}
	t, err := engines.GetTenantLifecycle(*tenant)
	if err != nil {
		return err
	}
	fmt.Printf("tenant            %s\n", t.TenantID)
	fmt.Printf("schema            %s\n", t.SchemaName)
	fmt.Printf("status            %s\n", statusLabel(t))
	if t.Reason != "" {
		fmt.Printf("status reason     %s\n", t.Reason)
	}
	fmt.Printf("sandbox           %s\n", yesNo(t.IsSandbox))
	fmt.Printf("provisioned       %s\n", stamp(t.ProvisionedAt))
	fmt.Printf("status changed    %s\n", stamp(t.ChangedAt))
	fmt.Printf("legal hold        %s", yesNo(t.LegalHold))
	if t.LegalHold && t.LegalHoldReason != "" {
		fmt.Printf(" (%s)", t.LegalHoldReason)
	}
	fmt.Println()
	fmt.Printf("retention until   %s\n", stamp(t.RetentionUntil))
	fmt.Printf("bootstrap         %s\n", bootstrapLabel(t))
	fmt.Printf("  issued          %s\n", stamp(t.BootstrapIssuedAt))
	fmt.Printf("  expires         %s\n", stamp(t.BootstrapExpiresAt))
	fmt.Printf("  rotated         %s\n", stamp(t.BootstrapConsumedAt))
	return nil
}

func cmdEvents(args []string) error {
	fs := flag.NewFlagSet("events", flag.ExitOnError)
	tenant := fs.String("tenant", "", "Tenant id (required). Works for purged tenants too - the trail outlives the registry row.")
	limit := fs.Int("limit", 50, "How many events to show, newest first.")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tenant == "" {
		return fmt.Errorf("-tenant is required")
	}
	events, err := engines.TenantLifecycleEvents(*tenant, *limit)
	if err != nil {
		return err
	}
	if len(events) == 0 {
		fmt.Printf("No lifecycle events recorded for %s.\n", *tenant)
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "WHEN\tEVENT\tACTOR\tDETAIL")
	for _, e := range events {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", e.OccurredAt.Format(time.RFC3339), e.Event, e.Actor, e.Detail)
	}
	return w.Flush()
}

func cmdVerify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	tenant := fs.String("tenant", "", "Tenant id (required).")
	schema := fs.String("schema", "", "Schema name to check when the registry row is already gone (purged tenants).")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tenant == "" {
		return fmt.Errorf("-tenant is required")
	}
	rep, err := engines.VerifyTenantResidue(*tenant, *schema)
	if err != nil {
		return err
	}
	printResidue(rep)
	if !rep.Clean {
		return fmt.Errorf("residue remains for %s", *tenant)
	}
	return nil
}

func cmdDBPrivilege(args []string) error {
	fs := flag.NewFlagSet("db-privilege", flag.ExitOnError)
	schema := fs.String("schema", "", "Optional schema whose owner should be reported.")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, err := engines.TenantDatabasePrivilegeReport(*schema)
	if err != nil {
		return err
	}
	fmt.Printf("connected role    %s\n", p.ConnectedRole)
	fmt.Printf("superuser         %s\n", yesNo(p.IsSuperuser))
	fmt.Printf("createrole        %s\n", yesNo(p.CanCreateRole))
	fmt.Printf("createdb          %s\n", yesNo(p.CanCreateDB))
	if *schema != "" {
		owner := p.SchemaOwner
		if owner == "" {
			owner = "(schema does not exist)"
		}
		fmt.Printf("owner of %-8s %s\n", *schema, owner)
	}
	if len(p.Findings) == 0 {
		fmt.Println("\nNo least-privilege findings.")
		return nil
	}
	fmt.Println()
	for _, f := range p.Findings {
		fmt.Printf("FINDING  %s\n", f)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Provision
// ---------------------------------------------------------------------------

func cmdProvision(args []string) error {
	fs := flag.NewFlagSet("provision", flag.ExitOnError)
	tenant := fs.String("tenant", "", "Tenant id to create (required).")
	schema := fs.String("schema", "", "Schema name. Defaults to tenant_<id> with non-identifier characters replaced by _.")
	appVersion := fs.String("app-version", "", "Application version to stamp on the registry row.")
	reason, actor, confirm := commonFlags(fs, "Why this tenant is being provisioned")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tenant == "" {
		return fmt.Errorf("-tenant is required")
	}
	if *reason == "" {
		return fmt.Errorf("-reason is required and is recorded in the tenant's evidence trail")
	}
	schemaName := *schema
	if schemaName == "" {
		schemaName = defaultSchemaName(*tenant)
	}

	if !*confirm {
		fmt.Printf("DRY RUN - would provision tenant %q into schema %q.\n", *tenant, schemaName)
		fmt.Println("Re-run with -yes to actually create it.")
		return nil
	}

	password, err := engines.ProvisionTenantSchema(*tenant, schemaName, *appVersion)
	if err != nil {
		return err
	}
	if err := engines.RecordTenantLifecycleEvent(*tenant, engines.TenantEventProvisioned, *actor, *reason); err != nil {
		fmt.Fprintf(os.Stderr, "warning: tenant created but the operator reason could not be recorded: %v\n", err)
	}

	life, err := engines.GetTenantLifecycle(*tenant)
	if err != nil {
		return err
	}
	fmt.Printf("Provisioned %s (schema %s).\n\n", *tenant, schemaName)
	fmt.Printf("  one-time admin password : %s\n", password)
	fmt.Printf("  username                : admin\n")
	fmt.Printf("  valid until             : %s\n", stamp(life.BootstrapExpiresAt))
	fmt.Println()
	fmt.Println("This password is shown once and is stored only as a hash. It is refused")
	fmt.Println("after the expiry above unless it has been rotated; reissue one with")
	fmt.Println("`tenantctl rotate-bootstrap`. The admin role is MFA-mandatory, so the")
	fmt.Println("first login goes straight into TOTP enrollment before any session is issued.")
	return nil
}

func cmdRotateBootstrap(args []string) error {
	fs := flag.NewFlagSet("rotate-bootstrap", flag.ExitOnError)
	tenant := fs.String("tenant", "", "Tenant id (required).")
	user := fs.String("user", "admin", "Username whose credential is reissued.")
	reason, actor, confirm := commonFlags(fs, "Why a new one-time credential is needed, e.g. an incident or handover reference")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tenant == "" {
		return fmt.Errorf("-tenant is required")
	}
	if *reason == "" {
		return fmt.Errorf("-reason is required and is recorded in the tenant's evidence trail")
	}
	if !*confirm {
		fmt.Printf("DRY RUN - would issue a new one-time password for %s in tenant %s, invalidating the current one.\n", *user, *tenant)
		fmt.Println("Re-run with -yes to actually rotate it.")
		return nil
	}
	password, err := engines.RotateTenantBootstrapCredential(*tenant, *user, *actor, *reason)
	if err != nil {
		return err
	}
	life, err := engines.GetTenantLifecycle(*tenant)
	if err != nil {
		return err
	}
	fmt.Printf("Reissued the one-time credential for %s in %s.\n\n", *user, *tenant)
	fmt.Printf("  one-time password : %s\n", password)
	fmt.Printf("  valid until       : %s\n", stamp(life.BootstrapExpiresAt))
	return nil
}

// ---------------------------------------------------------------------------
// Lifecycle
// ---------------------------------------------------------------------------

func cmdTransition(args []string, kind string) error {
	fs := flag.NewFlagSet(kind, flag.ExitOnError)
	tenant := fs.String("tenant", "", "Tenant id (required).")
	reason, actor, confirm := commonFlags(fs, "Why this tenant is being "+kind+"ed")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tenant == "" {
		return fmt.Errorf("-tenant is required")
	}
	if *reason == "" {
		return fmt.Errorf("-reason is required and is recorded in the tenant's evidence trail")
	}
	if !*confirm {
		switch kind {
		case "suspend":
			fmt.Printf("DRY RUN - would suspend %s: every login and every live session for it stops. Nothing is deleted.\n", *tenant)
		case "resume":
			fmt.Printf("DRY RUN - would return %s to service.\n", *tenant)
		}
		fmt.Println("Re-run with -yes to apply it.")
		return nil
	}
	var err error
	if kind == "suspend" {
		err = engines.SuspendTenant(*tenant, *actor, *reason)
	} else {
		err = engines.ResumeTenant(*tenant, *actor, *reason)
	}
	if err != nil {
		return err
	}
	if kind == "suspend" {
		fmt.Printf("%s is now suspended. Its logins and live sessions stop within AUTH_STATE_CACHE_SECONDS.\n", *tenant)
	} else {
		fmt.Printf("%s is active again.\n", *tenant)
	}
	return nil
}

func cmdDeprovision(args []string) error {
	fs := flag.NewFlagSet("deprovision", flag.ExitOnError)
	tenant := fs.String("tenant", "", "Tenant id (required).")
	retentionDays := fs.Int("retention-days", engines.UseDefaultRetention,
		"Days the data must be kept before a purge is permitted. -1 uses the policy default (TENANT_RETENTION_DAYS, else 30). 0 means an agreed zero-retention offboarding.")
	reason, actor, confirm := commonFlags(fs, "Why this tenant is being offboarded, e.g. a contract or ticket reference")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tenant == "" {
		return fmt.Errorf("-tenant is required")
	}
	if *reason == "" {
		return fmt.Errorf("-reason is required and is recorded in the tenant's evidence trail")
	}
	if !*confirm {
		fmt.Printf("DRY RUN - would start deprovisioning %s: logins and live sessions stop immediately and the\n", *tenant)
		fmt.Println("retention clock starts. No data is deleted by this step; `purge` is a separate act.")
		fmt.Println("Re-run with -yes to apply it.")
		return nil
	}
	until, err := engines.RequestTenantDeprovision(*tenant, *actor, *reason, *retentionDays)
	if err != nil {
		return err
	}
	fmt.Printf("%s is deprovisioning. Purge is not permitted before %s.\n", *tenant, until.Format(time.RFC3339))
	return nil
}

func cmdLegalHold(args []string) error {
	fs := flag.NewFlagSet("legal-hold", flag.ExitOnError)
	tenant := fs.String("tenant", "", "Tenant id (required).")
	on := fs.Bool("on", false, "Place a hold: no purge of this tenant is permitted regardless of retention.")
	off := fs.Bool("off", false, "Lift the hold.")
	reason, actor, confirm := commonFlags(fs, "The matter this hold is for, or why it is being lifted")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tenant == "" {
		return fmt.Errorf("-tenant is required")
	}
	if *on == *off {
		return fmt.Errorf("pass exactly one of -on or -off")
	}
	if *reason == "" {
		return fmt.Errorf("-reason is required and is recorded in the tenant's evidence trail")
	}
	if !*confirm {
		state := "lift the legal hold on"
		if *on {
			state = "place a legal hold on"
		}
		fmt.Printf("DRY RUN - would %s %s.\nRe-run with -yes to apply it.\n", state, *tenant)
		return nil
	}
	if err := engines.SetTenantLegalHold(*tenant, *on, *actor, *reason); err != nil {
		return err
	}
	if *on {
		fmt.Printf("Legal hold placed on %s. No purge will be permitted until it is lifted.\n", *tenant)
	} else {
		fmt.Printf("Legal hold lifted on %s.\n", *tenant)
	}
	return nil
}

// cmdReencryptChannelCredentials (Stage 49.6.5) completes a
// CHANNEL_CREDENTIAL_KEY rotation: engines.ReencryptChannelCredentials
// decrypts every stored connector credential under whichever key wrote it
// (legacy or any still-configured CHANNEL_CREDENTIAL_KEY_<n>) and re-saves it
// under the current signing key. Deploy the new key alongside the old one
// (CHANNEL_CREDENTIAL_KEY_<n>), run this, then retire the old key - the same
// three-step rotation deploy/erp.env.example already documents for
// JWT_SECRET_<n>. No HTTP route: this is platform-adjacent credential
// material, not a tenant-facing action, matching this file's header.
func cmdReencryptChannelCredentials(args []string) error {
	fs := flag.NewFlagSet("reencrypt-channel-credentials", flag.ExitOnError)
	tenant := fs.String("tenant", "", "Tenant id (required).")
	reason, actor, confirm := commonFlags(fs, "Why this rotation is being completed now")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tenant == "" {
		return fmt.Errorf("-tenant is required")
	}
	if *reason == "" {
		return fmt.Errorf("-reason is required and is recorded in the tenant's audit log")
	}
	if !*confirm {
		fmt.Printf("DRY RUN - would re-encrypt every stored channel credential for %s under the current signing key.\nRe-run with -yes to apply it.\n", *tenant)
		return nil
	}
	migrated, err := engines.ReencryptChannelCredentials(*tenant)
	if err != nil {
		return err
	}
	engines.LogAuditEvent(*tenant, *actor, "channel_credentials_reencrypted", "Success",
		fmt.Sprintf("migrated %d stored credential(s) to the current CHANNEL_CREDENTIAL_KEY signing key (reason: %s)", migrated, *reason))
	fmt.Printf("Re-encrypted %d stored channel credential(s) for %s under the current signing key.\n", migrated, *tenant)
	return nil
}

func cmdPurge(args []string) error {
	fs := flag.NewFlagSet("purge", flag.ExitOnError)
	tenant := fs.String("tenant", "", "Tenant id (required).")
	backupRef := fs.String("backup-ref", "",
		"Where this tenant's data has been preserved - a dump filename, backup id or archive location (required, recorded permanently).")
	request := fs.String("request", "", "The purge request another admin approved (tenantctl request-removal; required with -yes).")
	reason, actor, confirm := commonFlags(fs, "Not used by purge; the backup reference and the deprovisioning reason are the record")
	_ = reason
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tenant == "" {
		return fmt.Errorf("-tenant is required")
	}
	if strings.TrimSpace(*backupRef) == "" {
		return fmt.Errorf("-backup-ref is required: a purge must record where the tenant's data was preserved")
	}

	life, err := engines.GetTenantLifecycle(*tenant)
	if err != nil {
		return err
	}
	if !*confirm {
		fmt.Printf("DRY RUN - would PERMANENTLY drop schema %s and delete the registry row for %s.\n", life.SchemaName, *tenant)
		fmt.Printf("  current status  : %s\n", life.Status)
		fmt.Printf("  legal hold      : %s\n", yesNo(life.LegalHold))
		fmt.Printf("  retention until : %s\n", stamp(life.RetentionUntil))
		if strings.TrimSpace(*request) == "" {
			fmt.Printf("A second admin approves it first: tenantctl request-removal -tenant %s -action purge -reason <why> -actor <your login>, then -request <id>.\n", *tenant)
		}
		fmt.Println("Re-run with -yes to destroy it. This cannot be undone from here - only from the backup above.")
		return nil
	}

	rep, err := engines.PurgeTenant(*tenant, *actor, *backupRef, *request)
	if err != nil {
		return err
	}
	fmt.Printf("Purged %s.\n\n", *tenant)
	printResidue(rep)
	if !rep.Clean {
		return fmt.Errorf("purge completed but residue remains - see above")
	}
	return nil
}

// ---------------------------------------------------------------------------
// Shared
// ---------------------------------------------------------------------------

// cmdResetData (Stage 91.1) prints what a clean-slate reset removes and keeps
// - table by table, and records by type - and with -yes applies it.
func cmdResetData(args []string) error {
	fs := flag.NewFlagSet("reset-data", flag.ExitOnError)
	tenant := fs.String("tenant", "", "Tenant id (required).")
	reason, actor, confirm := commonFlags(fs, "Why this client is being reset to a clean slate")
	request := fs.String("request", "", "The reset request another admin approved (tenantctl request-removal; required with -yes).")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tenant == "" {
		return fmt.Errorf("-tenant is required")
	}
	plan, err := engines.PlanTenantDataReset(*tenant)
	if err != nil {
		return err
	}
	printResetPlan(plan)
	if !*confirm {
		fmt.Println()
		if len(plan.Blockers) > 0 {
			fmt.Println("DRY RUN - and it would be refused as things stand:")
			for _, b := range plan.Blockers {
				fmt.Println("  - " + b)
			}
			return nil
		}
		fmt.Println("DRY RUN - nothing changed. Re-run with -yes, -reason and -request to reset this client.")
		if strings.TrimSpace(*request) == "" {
			fmt.Printf("A second admin approves it first: tenantctl request-removal -tenant %s -action reset -reason <why> -actor <your login>, then -request <id>.\n", *tenant)
		}
		return nil
	}
	if *reason == "" {
		return fmt.Errorf("-reason is required and is recorded in the client's evidence trail")
	}
	done, err := engines.ResetTenantData(*tenant, *actor, *reason, *request)
	if err != nil {
		return err
	}
	fmt.Printf("\n%s is reset to a clean slate. %d login(s) kept, unchanged. Resume it with: tenantctl resume -tenant %s -reason \"clean slate ready\" -yes\n",
		*tenant, done.Users, *tenant)
	return nil
}

// cmdRequestRemoval (Stage 49.10.6b) files a reset or purge request for a
// second admin of the operator's client to approve in Approvals. It changes
// nothing in the client it names.
func cmdRequestRemoval(args []string) error {
	fs := flag.NewFlagSet("request-removal", flag.ExitOnError)
	tenant := fs.String("tenant", "", "Tenant id (required).")
	action := fs.String("action", "", "reset or purge (required).")
	reason := fs.String("reason", "", "Why (required - recorded in the evidence trail).")
	actor := fs.String("actor", "", "Your admin login on the operator's client (required) - the approver must be another one.")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tenant == "" || *action == "" || *reason == "" || *actor == "" {
		return fmt.Errorf("-tenant, -action, -reason and -actor are required")
	}
	id, err := engines.RequestClientDataRemoval(*tenant, *action, *reason, *actor)
	if err != nil {
		return err
	}
	fmt.Printf("Request %s filed: %s of %s.\nAnother admin of %s approves it in Approvals; then run tenantctl %s -tenant %s ... -request %s -yes (good for %d days after approval).\n",
		id, *action, *tenant, engines.ClientRemovalTenant(), map[string]string{"reset": "reset-data", "purge": "purge"}[strings.ToLower(*action)], *tenant, id, engines.ClientRemovalValidDays)
	return nil
}

func printResetPlan(plan *engines.TenantResetPlan) {
	fmt.Printf("Client %s (schema %s, %s)\n", plan.TenantID, plan.Schema, plan.Status)
	fmt.Printf("Backup: %s\n\n", plan.Backup.Note)
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ACTION\tTABLE\tROWS\tWHAT")
	for _, t := range plan.Tables {
		fmt.Fprintf(w, "%s\t%s\t%d\t%s\n", t.Action, t.Table, t.Rows, t.What)
	}
	w.Flush()
	if len(plan.DocumentsRemoved) > 0 {
		fmt.Println("\nRecords removed, by type:")
		w = tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		for _, k := range sortedKeys(plan.DocumentsRemoved) {
			fmt.Fprintf(w, "  %s\t%d\n", k, plan.DocumentsRemoved[k])
		}
		w.Flush()
	}
	if len(plan.DocumentsKept) > 0 {
		fmt.Println("\nShipped reference records kept:")
		w = tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		for _, k := range sortedKeys(plan.DocumentsKept) {
			fmt.Fprintf(w, "  %s\t%d\n", k, plan.DocumentsKept[k])
		}
		w.Flush()
	}
}

func sortedKeys(m map[string]int64) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func commonFlags(fs *flag.FlagSet, reasonHelp string) (reason, actor *string, confirm *bool) {
	reason = fs.String("reason", "", reasonHelp+" (required - recorded in the evidence trail).")
	actor = fs.String("actor", defaultActor(), "Who is performing this, recorded in the evidence trail.")
	confirm = fs.Bool("yes", false, "Actually perform the action. Without this the command only prints what it would do.")
	return reason, actor, confirm
}

func defaultActor() string {
	for _, key := range []string{"TENANTCTL_ACTOR", "USERNAME", "USER"} {
		if v := os.Getenv(key); v != "" {
			return v
		}
	}
	return "operator"
}

// defaultSchemaName mirrors the tenant_<id> convention the rest of the product
// uses, with anything that is not a legal identifier character replaced so the
// result is always something ProvisionTenantSchema will accept.
func defaultSchemaName(tenantID string) string {
	var b strings.Builder
	b.WriteString("tenant_")
	for _, c := range strings.ToLower(tenantID) {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			b.WriteRune(c)
		default:
			b.WriteRune('_')
		}
	}
	return b.String()
}

func printResidue(rep engines.TenantResidueReport) {
	fmt.Printf("residue check for %s (schema %s)\n", rep.TenantID, rep.SchemaName)
	fmt.Printf("  registry row      %s\n", presentAbsent(rep.RegistryRow))
	fmt.Printf("  schema            %s", presentAbsent(rep.SchemaExists))
	if rep.SchemaExists {
		fmt.Printf(" (%d table(s))", rep.SchemaTables)
	}
	fmt.Println()
	fmt.Printf("  hostname mapping  %s\n", presentAbsentString(rep.HostSlug))
	if len(rep.PublicRows) == 0 {
		fmt.Printf("  public rows       absent\n")
	} else {
		for table, n := range rep.PublicRows {
			fmt.Printf("  public.%-12s %d row(s) STILL PRESENT\n", table, n)
		}
	}
	fmt.Printf("  cached session    %s\n", presentAbsent(rep.CachedState))
	if rep.Clean {
		fmt.Println("  => CLEAN: no route, worker, hostname, session or row can still address this tenant.")
	} else {
		fmt.Println("  => RESIDUE REMAINS: this tenant is still addressable in at least one way.")
	}
}

func statusLabel(t engines.TenantLifecycle) string {
	if t.LegalHold {
		return t.Status + " +hold"
	}
	return t.Status
}

func bootstrapLabel(t engines.TenantLifecycle) string {
	switch {
	case t.BootstrapExpired:
		return "EXPIRED (unrotated)"
	case t.BootstrapOutstanding:
		return "outstanding"
	case t.BootstrapConsumedAt != nil:
		return "rotated"
	default:
		return "-"
	}
}

func stamp(t *time.Time) string {
	if t == nil {
		return "-"
	}
	return t.Format(time.RFC3339)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func presentAbsent(b bool) string {
	if b {
		return "PRESENT"
	}
	return "absent"
}

func presentAbsentString(s string) string {
	if s == "" {
		return "absent"
	}
	return "PRESENT (" + s + ")"
}

// ---------------------------------------------------------------------------
// Sandbox (Stage 47.12.6)
// ---------------------------------------------------------------------------

// sandboxQuiet makes sure nothing these commands run can reach the outside,
// whatever ENV says: a sandbox rehearsal is the one run that must not send.
func sandboxQuiet() { os.Setenv("ERP_DISABLE_EXTERNAL_SIDE_EFFECTS", "1") }

func cmdSandboxCreate(args []string) error {
	fs := flag.NewFlagSet("sandbox-create", flag.ExitOnError)
	shape := fs.String("shape", "small", "Size of the synthetic data: small (anywhere), or 10k/100k/1m on a scratch database only.")
	seed := fs.Uint64("seed", 1, "Seed; one seed always builds the same data.")
	ttl := fs.Int("ttl-days", 0, "Days until the sandbox expires (default 30).")
	appVersion := fs.String("app-version", "", "Application version to stamp on the registry row.")
	confirm := fs.Bool("yes", false, "Actually create it.")
	actor := fs.String("actor", defaultActor(), "Who is performing this.")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !*confirm {
		fmt.Printf("DRY RUN - would create a sandbox client and fill it with synthetic data (shape %s, seed %d).\nRe-run with -yes.\n", *shape, *seed)
		return nil
	}
	sandboxQuiet()
	id, password, res, err := engines.CreateSyntheticSandbox(*appVersion, *ttl, engines.SandboxSeed{Shape: *shape, Seed: *seed, Log: os.Stderr})
	if err != nil {
		if id != "" {
			fmt.Fprintf(os.Stderr, "created %s (one-time admin password %s) but: ", id, password)
		}
		return err
	}
	_ = engines.RecordTenantLifecycleEvent(id, "sandbox_created", *actor, fmt.Sprintf("synthetic sandbox, shape %s, seed %d", *shape, *seed))
	fmt.Printf("Sandbox %s created and filled (shape %s, seed %d, checksum %s).\n\n", id, res.Shape.Name, res.Seed, res.Checksum)
	fmt.Printf("  username                : admin\n  one-time admin password : %s\n\n", password)
	fmt.Println("Shown once, stored only as a hash. Nothing this client does leaves the server;")
	fmt.Printf("see what would have gone out with: tenantctl sandbox-effects -tenant %s\n", id)
	return nil
}

func cmdSandboxReset(args []string) error {
	fs := flag.NewFlagSet("sandbox-reset", flag.ExitOnError)
	tenant := fs.String("tenant", "", "Sandbox tenant id (required).")
	shape := fs.String("shape", "small", "Size of the synthetic data to fill it with again.")
	seed := fs.Uint64("seed", 1, "Seed; the same seed gives the same data back.")
	empty := fs.Bool("no-seed", false, "Empty it and leave it empty.")
	reason, actor, confirm := commonFlags(fs, "Why this sandbox is being reset")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tenant == "" {
		return fmt.Errorf("-tenant is required")
	}
	if !*confirm {
		fmt.Printf("DRY RUN - would empty sandbox %q and fill it again (shape %s, seed %d). A client that is not a sandbox is refused.\nRe-run with -yes and -reason.\n", *tenant, *shape, *seed)
		return nil
	}
	sandboxQuiet()
	in := engines.SandboxSeed{Shape: *shape, Seed: *seed, Log: os.Stderr}
	if *empty {
		if _, err := engines.ResetSandboxData(*tenant, *actor, *reason); err != nil {
			return err
		}
		fmt.Printf("%s is empty. Logins kept.\n", *tenant)
		return nil
	}
	res, err := engines.ResetAndReseedSandbox(*tenant, *actor, *reason, in)
	if err != nil {
		return err
	}
	fmt.Printf("%s reset and filled again (shape %s, seed %d, checksum %s). Logins kept.\n", *tenant, res.Shape.Name, res.Seed, res.Checksum)
	return nil
}

func cmdSandboxEffects(args []string) error {
	fs := flag.NewFlagSet("sandbox-effects", flag.ExitOnError)
	tenant := fs.String("tenant", "", "Sandbox tenant id (required).")
	limit := fs.Int("limit", 50, "How many to show.")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tenant == "" {
		return fmt.Errorf("-tenant is required")
	}
	counts, err := engines.SandboxEffectCounts(*tenant)
	if err != nil {
		return err
	}
	rows, err := engines.ListSandboxEffects(*tenant, *limit)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "WHEN\tKIND\tWHERE\tDETAIL")
	for _, e := range rows {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", e.CreatedAt.Format("2006-01-02 15:04:05"), e.Kind, e.Effect, e.Detail)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	kinds := make([]string, 0, len(counts))
	for k := range counts {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	fmt.Printf("\nStopped, by kind:")
	for _, k := range kinds {
		fmt.Printf(" %s=%d", k, counts[k])
	}
	fmt.Println()
	return nil
}

func cmdSandboxCopy(args []string) error {
	fs := flag.NewFlagSet("sandbox-copy", flag.ExitOnError)
	from := fs.String("from", "", "Client to copy from.")
	tenant := fs.String("tenant", "", "Sandbox to copy into.")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return engines.CopyTenantDataIntoSandbox(*from, *tenant)
}

// cmdSandboxMaskedCopy (170.40) makes a new sandbox client and fills it with a
// copy of -from whose personal and protected fields are masked. The source is
// only read; no password is copied.
func cmdSandboxMaskedCopy(args []string) error {
	fs := flag.NewFlagSet("sandbox-masked-copy", flag.ExitOnError)
	from := fs.String("from", "", "Client to copy from (read only).")
	ttl := fs.Int("ttl-days", 0, "Days until the sandbox expires (default 30).")
	appVersion := fs.String("app-version", "", "Application version to stamp on the registry row.")
	confirm := fs.Bool("yes", false, "Actually create it.")
	actor := fs.String("actor", defaultActor(), "Who is performing this.")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *from == "" {
		return fmt.Errorf("-from is required")
	}
	if !*confirm {
		fmt.Printf("DRY RUN - would create a sandbox client holding a masked copy of %q (personal and protected fields masked; %q is only read).\nRe-run with -yes.\n", *from, *from)
		return nil
	}
	sandboxQuiet()
	id, password, res, err := engines.CreateMaskedCopySandbox(*from, *appVersion, *ttl, *actor)
	if err != nil {
		if id != "" {
			fmt.Fprintf(os.Stderr, "created %s (one-time admin password %s) but: ", id, password)
		}
		return err
	}
	_ = engines.RecordTenantLifecycleEvent(id, "sandbox_created", *actor, fmt.Sprintf("masked copy of %s", *from))
	fmt.Printf("Sandbox %s created: %d documents copied, %d values masked, %d skipped.\n\n  username                : admin\n  one-time admin password : %s\n", id, res.Copied, res.FieldsMasked, res.Skipped, password)
	return nil
}

// ---------------------------------------------------------------------------
// Portable export, import, reconcile (50.12 / BLD-030)
// ---------------------------------------------------------------------------

func cmdExport(args []string) error {
	fs := flag.NewFlagSet("export", flag.ExitOnError)
	tenant := fs.String("tenant", "", "Tenant id to export (required).")
	dir := fs.String("dir", "", "New or empty folder to write the export into (required).")
	allow := fs.Bool("allow-pending-queue", false, "Export even though queued work is outstanding (it is never carried).")
	reason, actor, _ := commonFlags(fs, "Why this tenant is being exported")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tenant == "" || *dir == "" {
		return fmt.Errorf("-tenant and -dir are required")
	}
	if *reason == "" {
		return fmt.Errorf("-reason is required and is recorded in the tenant's evidence trail")
	}
	m, err := engines.ExportTenantPortable(*tenant, *dir, *actor, *allow)
	if err != nil {
		return err
	}
	var rows int64
	for _, t := range m.Tables {
		rows += t.Rows
	}
	if err := engines.RecordTenantLifecycleEvent(*tenant, "exported", *actor, fmt.Sprintf("portable export to %s: %d table(s), %d row(s), digest %s; reason: %s", *dir, len(m.Tables), rows, m.Digest, *reason)); err != nil {
		fmt.Fprintf(os.Stderr, "warning: export written but the evidence row could not be recorded: %v\n", err)
	}
	fmt.Printf("Exported %s: %d table(s), %d row(s), %d excluded.\n  digest %s\n  folder %s\n", *tenant, len(m.Tables), rows, len(m.Excluded), m.Digest, *dir)
	fmt.Println("Media bytes are not copied: copy the media store beside the folder.")
	return nil
}

func cmdImport(args []string) error {
	fs := flag.NewFlagSet("import", flag.ExitOnError)
	dir := fs.String("dir", "", "Export folder (required).")
	tenant := fs.String("tenant", "", "NEW tenant id to create (required).")
	schema := fs.String("schema", "", "Schema name. Defaults to tenant_<id>.")
	reason, actor, confirm := commonFlags(fs, "Why this tenant is being imported")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dir == "" || *tenant == "" {
		return fmt.Errorf("-dir and -tenant are required")
	}
	if *reason == "" {
		return fmt.Errorf("-reason is required and is recorded in the tenant's evidence trail")
	}
	schemaName := *schema
	if schemaName == "" {
		schemaName = defaultSchemaName(*tenant)
	}
	m, err := engines.ReadPortableManifest(*dir)
	if err != nil {
		return fmt.Errorf("import refused, nothing was written: %w", err)
	}
	if !*confirm {
		fmt.Printf("DRY RUN - the export is whole (client %s, format %d, %d table(s), digest %s).\n", m.TenantID, m.FormatVersion, len(m.Tables), m.Digest)
		fmt.Printf("Would create tenant %q in schema %q and load it. Re-run with -yes.\n", *tenant, schemaName)
		return nil
	}
	res, err := engines.ImportTenantPortable(*dir, *tenant, schemaName, *actor, *reason)
	if err != nil {
		return err
	}
	fmt.Printf("Imported into %s (schema %s): %d table(s), %d row(s); reconciled clean.\n", res.TenantID, res.Schema, res.Tables, res.Rows)
	if len(res.NewerBy) > 0 {
		fmt.Printf("  upgrade: this database has %d migration(s) newer than the export.\n", len(res.NewerBy))
	}
	fmt.Println("Exported users sign in as before. API keys and channel credentials are not carried: issue them again.")
	return nil
}

func cmdReconcile(args []string) error {
	fs := flag.NewFlagSet("reconcile", flag.ExitOnError)
	dir := fs.String("dir", "", "Export folder (required).")
	tenant := fs.String("tenant", "", "Tenant id to check (required).")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dir == "" || *tenant == "" {
		return fmt.Errorf("-dir and -tenant are required")
	}
	rep, err := engines.ReconcileTenantPortable(*dir, *tenant)
	if err != nil {
		return err
	}
	fmt.Printf("Checked %d table(s), %d row(s).\n", rep.Tables, rep.Rows)
	if !rep.OK {
		for _, d := range rep.Differences {
			fmt.Println("  DIFFERENT:", d)
		}
		return fmt.Errorf("%d difference(s): does NOT reconcile", len(rep.Differences))
	}
	fmt.Println("Reconciled: every table matches the export.")
	return nil
}
