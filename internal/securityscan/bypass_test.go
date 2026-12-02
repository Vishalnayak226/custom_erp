package securityscan

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
)

// Stage 49.1.4's reviewed no-bypass inventory.
//
// Every block-severity hit the scanner can find in this tree is listed here
// with the reason it is not a bypass and the control that keeps it from
// becoming one. The count is part of the entry: a file that gains a second
// hit in the same category fails this test, so "there is a reviewed reason for
// this one line" cannot silently become cover for a new one on the line below.
//
// The prose here is the deliverable, not the map. If an entry cannot be
// written as a sentence that survives being read out loud in a review, the
// right answer is to remove the code, not to word the entry more carefully.
var reviewedBypassFindings = map[string]map[string]struct {
	Count  int
	Reason string
}{
	"seeded-credential": {
		"db/migrations/migration.sql": {4, `The four bootstrap accounts (admin, cashier1, manager1, system) a fresh
			database is created with. They are a known credential in every deployment that ran this
			file, which is why engines/security_baseline.go's SB-021 refuses an ENV=production boot
			while any of them is still active. Removing them entirely needs pgcrypto (not otherwise
			used here) to generate a random password in plain SQL, so 49.1.5 owns replacing the seed
			with a one-time bootstrap credential; until then the startup gate is the control.`},
		"engines/auth.go": {1, `seedAdminPasswordHash - the same admin hash again, as the constant
			24.27's startup check compares against. A copy of a hash that is already public in
			db/migrations/migration.sql, held so the check can be made at all.`},
		"engines/security_baseline.go": {3, `The other three seeded hashes, for the same reason:
			SB-021 cannot detect a credential it does not hold. Guarded by
			TestSeededCredentialHashesCoverMigrationSQL, which fails if this set and
			db/migrations/migration.sql's ever disagree.`},
		"db/migrations/migrations_stage178_1_bootstrap_accounts.sql": {1, `cashier1's shipped hash,
			read only to retire it (177.7, approved by the owner 2026-11-15): the migration flags
			cashier1 must_change_password while it still carries the hash migration.sql shipped, so
			the cashier sets their own at the next sign-in. It writes no password hash and leaves a
			password anyone has set alone.`},
	},
	"security-disabling-flag": {
		"engines/environment.go": {1, `ERP_DISABLE_EXTERNAL_SIDE_EFFECTS - the 47.0.5 emergency kill
			switch for outbound webhook/email/ops-alert delivery. It disables side effects, never a
			security control: nothing about authentication, authorization or audit changes when it is
			set. It is announced in the startup banner and on GET /api/v1/system/environment, and
			SB-017 reports it as a finding at every production boot so it cannot be left on unnoticed.`},
		"engines/security_baseline.go": {1, `The SB-017 check itself reading that same variable.`},
	},
	"bypass-vocabulary": {
		"engines/pim_bulk.go": {1, `A comment describing a control that prevents a back door
			("keeps the PIM bulk-edit endpoint from becoming a back door to every generic doctype"),
			on the function that enforces it. The phrase is in the inventory because a scanner cannot
			tell a description of a hole from a description of the plug - a human read it and this is
			the plug.`},
	},
	"privileged-shortcut": {
		"engines/pim_import_schedule.go": {1, `PIMImportScheduleRunAs refuses a schedule whose owner
			would be the "system" actor (Stage 55.11) - the comparison takes a privilege away rather
			than granting one. The imports then run as the named owner, through that owner's own role.`},
		"engines/dashboard_digest_html.go": {1, `deliverCustomDashboardDigest never sends a digest as the
			"system" actor (Stage 100.3.4): a digest created by system runs as the dashboard's own owner
			instead, through that owner's role and stores - the comparison takes a privilege away.
			Approved by the user 2026-10-22 (release 0.12.0).`},
		"engines/identity_access_change.go": {1, `recordLeaverForReview skips the user lookup when the
			disable was made by the "system" actor (Stage 49.2.1): a system disable has no maker to put
			in the review queue, so no review is filed. The comparison grants nothing - the disable has
			already happened through its own checked path, and the review is only an after-the-fact record.`},
		"engines/audit_trail_report.go": {2, `auditTrailWho and auditTrailSource label a row of the Audit
			trail report (items 406.1, 406.3): a row written by the "system" actor reads as System. The
			comparisons only choose the words a reader sees; the report is gated by audit.logs like the
			Activity Log, and nothing is allowed or refused by them. Approved by the owner 2026-12-02.`},
	},
	// Stage 72.8's gift cards. A gift card number is a closed-loop stored-value
	// instrument the ERP itself registers and funds - not a payment card: no
	// PAN, CVV, track data or PIN is captured anywhere (the till takes card and
	// UPI payments as a mode only). The pattern matches the field name
	// card_number, which these files use for that gift card number.
	"payment-card-data": {
		"db/migrations/migrations_stage72_8_stored_value.sql": {1, `stored_value_instruments.card_number, the gift
			card number the store registers (printed on the card) - the key the till looks a card up by.
			Never shown in full after registration: engines/stored_value.go masks it on every response,
			and the data console masks the column (engines/platform_console.go's secretColumnRe).`},
		"engines/customer_advance.go": {1, `Stage 85.D3: a customer advance is a stored-value instrument
			whose card_number is the advance's own receipt voucher number (CA..., the same value as its
			instrument_id) - a reference the ERP issues and prints, never a payment card.`},
		"engines/report_catalog_sales.go": {1, `Stage 75.3: the Gift Card / Voucher Register and Customer
			Advance Utilization read stored_value_instruments.card_number with each ledger event - a gift
			card number is shown through MaskCardNumber (last four) only; an advance's number is its own
			receipt voucher number (CA...), printed in full like customer_advance.go does.`},
		"engines/platform_console.go": {1, `secretColumnRe listing card_number, so the data console
			shows the gift card column masked - the control, not a use.`},
		"engines/stored_value.go": {12, `Register, issue, balance, redeem, block and cancel look a gift
			card up by its number and answer with MaskCardNumber (last four) only; the full number is
			returned once, to the manager who generated it, for printing on the cards.`},
		"db/migrations/migrations_stage130_8_gift_card_numbers_sealed.sql": {1, `Stage 130.8: a comment naming
			stored_value_instruments.card_number. The migration only adds card_last4 and card_enc; it
			writes no number - the server seals existing cards itself at boot, since only it holds the key.`},
		"engines/store_credit.go": {1, `Stage 130.8: a new store credit instrument is inserted with
			card_number = svSealCard's keyed hash, never the plain number. Approved by the user
			2026-10-23 (release after 0.12.0).`},
		"engines/stored_value_crypto.go": {7, `Stage 130.8, the control itself: card_number holds a keyed
			hash (h1:...) for lookups, card_enc the number encrypted under STORED_VALUE_KEY, card_last4 what
			screens print; the boot backfill seals pre-130.8 rows. RevealStoredValueCard returns the full
			number to HasFullAccess roles only and writes REVEAL_GIFT_CARD_NUMBER to the audit log.
			Approved by the user 2026-10-23 (release after 0.12.0).`},
		"cmd/journeylab/journey_command_replay.go": {1, `74.U.2 (E2E-08): the journey test registers one
			gift card through POST /api/v1/stored-value/cards on its own scratch tenant, then sends that
			freshly generated gift card number to POST /api/v1/pos/gift-card/issue. A test client of the
			gift card API above, never a payment card, and it never runs against production.`},
		"internal/server/handlers_item_master.go": {9, `The gift card balance / action / issue request
			bodies carry the gift card number the cashier scanned; the handlers pass it to
			engines/stored_value.go and return its masked view. The ninth (403.7) is the reinstate
			action, which passes it to engines/stored_value_breakage.go's ReinstateStoredValue.`},
		"engines/stored_value_breakage.go": {1, `403.7: the Gift Card Breakage report reads
			stored_value_instruments.card_number only as the fallback beside card_last4, the same
			CASE as report_catalog_sales.go, and every row goes out through svShown (last four).`},
		"public/view-pos-extras.js": {7, `The POS Gift Card dialog sends the scanned gift card number to
			those endpoints and holds it on the open bill's tenders, in memory only. The seventh (Stage
			130.8) is the administrator's "show full number" alert for a lost card's reprint - the server
			refuses non-admins and audits each look-up (engines/stored_value_crypto.go).`},
		"public/view-pos.js": {2, `Checkout sends the open bill's gift card tenders. A gift card sale is
			online only - refused before it could reach the offline queue - so a number never lands in
			the device's offline store.`},
	},
}

func TestNoUnreviewedBypassPattern(t *testing.T) {
	findings := cachedBypass(t)

	var blocking []BypassFinding
	for _, f := range findings {
		if f.Severity == BypassBlock {
			blocking = append(blocking, f)
		}
	}
	counts := CountByCategoryAndFile(blocking)

	var problems []string
	for category, files := range counts {
		reviewed := reviewedBypassFindings[category]
		for file, n := range files {
			entry, ok := reviewed[file]
			if !ok {
				problems = append(problems, fmt.Sprintf(
					"  NEW      %s in %s (%d hit(s)) - remove it, convert it to governed break-glass (49.14.5), or add it to reviewedBypassFindings with the reason it is safe",
					category, file, n))
				continue
			}
			if n > entry.Count {
				problems = append(problems, fmt.Sprintf(
					"  INCREASE %s in %s: %d hit(s), %d reviewed - a new one appeared next to a reviewed one; review it on its own merits before raising the count",
					category, file, n, entry.Count))
			}
			if n < entry.Count {
				problems = append(problems, fmt.Sprintf(
					"  STALE    %s in %s: %d hit(s), %d reviewed - one was cleaned up; lower the count so the inventory keeps meaning something",
					category, file, n, entry.Count))
			}
		}
	}
	// A whole reviewed file that no longer produces any hit at all.
	for category, files := range reviewedBypassFindings {
		for file := range files {
			if counts[category] == nil || counts[category][file] == 0 {
				problems = append(problems, fmt.Sprintf(
					"  GONE     %s in %s is reviewed but no longer found - remove the entry",
					category, file))
			}
		}
	}

	if len(problems) > 0 {
		sort.Strings(problems)
		t.Fatalf("the no-bypass inventory (49.1.4) does not match the tree:\n%s", strings.Join(problems, "\n"))
	}
}

// Review-severity hits are reported, never enforced: they are a human reading
// list for the release gate (49.17.2), and a build that fails because someone
// wrote "for now" in a comment teaches people to stop writing comments. This
// test always passes; it exists so the list is printed by `go test -v` and
// lands in the release evidence.
func TestReviewSeverityBypassHitsAreListed(t *testing.T) {
	findings := cachedBypass(t)
	for _, f := range findings {
		if f.Severity == BypassReview {
			t.Logf("review at release: %s %s:%d  %s", f.Category, f.File, f.Line, f.Excerpt)
		}
	}
}

// The scanner's output is printed in CI logs and pasted into review notes, so
// it must never carry the credential it found.
func TestBypassFindingsAreRedacted(t *testing.T) {
	findings := cachedBypass(t)
	seen := false
	for _, f := range findings {
		if f.Category != "seeded-credential" {
			continue
		}
		seen = true
		if redactHash.MatchString(f.Excerpt) || redactPEM.MatchString(f.Excerpt) {
			t.Errorf("%s:%d reports the credential it found instead of a redaction: %s", f.File, f.Line, f.Excerpt)
		}
		if !strings.Contains(f.Excerpt, "redacted") {
			t.Errorf("%s:%d does not look redacted: %s", f.File, f.Line, f.Excerpt)
		}
	}
	if !seen {
		t.Fatal("no seeded-credential findings at all - the scanner is not reading db/migrations/migration.sql, so this test proves nothing")
	}
}

// The payment-card-data pattern (47.16.5) is expected to find no payment
// card data in this real tree - that is the point, confirmed by 49.6.2's
// manual review. Its only hits are Stage 72.8's gift card numbers, reviewed
// above. So TestBypassScannerStillDetects below cannot prove this pattern
// still catches the real shape (card_number next to cvv). This proves it on
// a synthetic fixture instead, independent of what this repository currently
// contains.
func TestPaymentCardDataPatternDetectsRealShape(t *testing.T) {
	dir := t.TempDir()
	planted := "type CardCapture struct {\n\tCardNumber string `json:\"card_number\"`\n\tCVV        string `json:\"cvv\"`\n}\n"
	if err := writeFile(t, dir+"/planted.go", planted); err != nil {
		t.Fatal(err)
	}
	findings, err := ScanBypass(dir)
	if err != nil {
		t.Fatal(err)
	}
	var hits int
	for _, f := range findings {
		if f.Category == "payment-card-data" {
			hits++
		}
	}
	if hits == 0 {
		t.Fatal("payment-card-data pattern found nothing in a fixture that plants card_number and cvv - the pattern has stopped working")
	}

	clean := "type PaymentReference struct {\n\tTransactionID string `json:\"transaction_id\"`\n\tPANNumber     string `json:\"pan_number\"`\n}\n"
	if err := writeFile(t, dir+"/clean.go", clean); err != nil {
		t.Fatal(err)
	}
	findings, err = ScanBypass(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		if f.Category == "payment-card-data" && strings.Contains(f.File, "clean.go") {
			t.Fatalf("payment-card-data pattern matched India Income Tax PAN (pan_number) in clean.go - it must only catch card data, not the unrelated tax field engines/field_formats.go already handles: %s", f.Excerpt)
		}
	}
}

func writeFile(t *testing.T, path, content string) error {
	t.Helper()
	return os.WriteFile(path, []byte(content), 0o644)
}

// A scanner that matches nothing passes every allowlist test. This asserts it
// can still see the thing it was written to see.
func TestBypassScannerStillDetects(t *testing.T) {
	findings := cachedBypass(t)
	categories := map[string]int{}
	for _, f := range findings {
		categories[f.Category]++
	}
	for _, want := range []string{"seeded-credential", "security-disabling-flag"} {
		if categories[want] == 0 {
			t.Errorf("the %s pattern matched nothing in a tree that is known to contain hits - the pattern has stopped working", want)
		}
	}
}
