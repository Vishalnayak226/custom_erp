package securityscan

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// Stage 49.8.7's egress inventory: every place the code can open a connection
// or send a request off this machine, the class of destination it reaches,
// what keeps a client-typed address from reaching inside the network, and what
// stops it in an emergency.
//
// The prose is the deliverable, as in bypass_test.go. The test keeps it true:
//
//   - a file that gains an outbound construct not listed here fails, with the
//     file and the construct named - it needs an entry before it ships;
//   - a listed count that no longer matches fails, so one reviewed call cannot
//     quietly cover a second one added beside it;
//   - every entry names Evidence, text the file must contain for its Guard and
//     KillSwitch lines to be true (the guarded client, the switch check), so
//     an entry cannot outlive the control it describes.
//
// Destination classes (49.8.7's list): channel platforms and couriers go only
// through engines/connector_http.go; payment has no outbound call at all (Pine
// Labs is recorded and reconciled locally; the terminal talks to Pine Labs
// itself); printers are reached by the browser through PrintBridge on the
// shop's own computer, never by the server. Neither of the last two has an
// entry because neither opens a connection from this code.
var egressKinds = map[string]*regexp.Regexp{
	"http-client":    regexp.MustCompile(`\bhttp\.Client\{`),
	"http-transport": regexp.MustCompile(`\bhttp\.Transport\{`),
	"default-client": regexp.MustCompile(`\bhttp\.Default(Client|Transport)\b`),
	"http-request":   regexp.MustCompile(`\bhttp\.NewRequest(WithContext)?\(`),
	"http-shorthand": regexp.MustCompile(`\bhttp\.(Get|Post|PostForm|Head)\(`),
	"dial":           regexp.MustCompile(`\bnet\.Dial(Timeout)?\(|\bnet\.Dialer\{|\btls\.(Dial(WithDialer)?|Client)\(`),
	"smtp":           regexp.MustCompile(`\bsmtp\.(SendMail|Dial|NewClient)\(`),
	"dns":            regexp.MustCompile(`\bnet\.(Lookup[A-Za-z]+\(|DefaultResolver\b)`),
}

type egressEntry struct {
	Uses        map[string]int
	Destination string
	Guard       string
	KillSwitch  string
	Evidence    []string
}

const (
	viaGuard     = "newOutboundClient(" // engines/outbound_guard.go's client
	viaKillCheck = "ExternalSideEffectsEnabled()"
	// 49.8.7a: the emergency switch, the client's own Outside calls setting
	// and the environment, in one answer (engines/outside_calls.go).
	viaOutsideCalls = "OutsideCallsAllowed"
	viaCallGate     = "outsideCallRefusal("
)

var reviewedEgress = map[string]egressEntry{
	"engines/outbound_guard.go": {
		Uses:        map[string]int{"http-client": 1, "http-transport": 1, "dial": 1, "dns": 1},
		Destination: `None of its own: the guard every client-typed address goes through.`,
		Guard: `Is the guard (134.2): every resolved address must be public, the dial goes to the address
			that was checked (no DNS rebinding), no proxy from the environment, at most three redirects
			and never https to http, response headers and bodies capped.`,
		KillSwitch: `Not a call site; each caller below carries its own switch.`,
		Evidence:   []string{"publicAddress(", "LookupIPAddr("},
	},
	"engines/connector_http.go": {
		Uses: map[string]int{"http-request": 1},
		Destination: `Channel platforms (Shopify, BigCommerce, Magento, Amazon, Flipkart, partner channels) and
			couriers (Delhivery, Shiprocket). Every connector and courier adapter reaches the network only
			through doConnectorRequest, so this one line covers all of them.`,
		Guard: `The outbound guard: a shop's address is client-typed. Per-platform circuit breaker, a hard
			timeout over the client's own, a 32 MB answer cap.`,
		KillSwitch: `outsideCallRefusal (49.8.7a), before the call leaves, as CONN-0225 - the code a publish
			job already stays Queued on - so pending work goes out once the switch is back on.
			ERP_DISABLE_EXTERNAL_SIDE_EFFECTS and the client's Outside calls setting refuse every write
			(anything but GET/HEAD), a local one too; reads still run so orders and tracking can be
			reconciled. Outside production (unless ERP_ENABLE_EXTERNAL_SIDE_EFFECTS=1) every call to
			another machine is refused, reads too; loopback test doubles and local sandboxes still go.
			The client comes from the context: the API middleware, the job runner and the channel sync,
			PIM publish and return-pickup paths name it.`,
		Evidence: []string{viaGuard, viaCallGate},
	},
	"engines/pim_market_harvest.go": {
		Uses: map[string]int{"http-request": 1},
		Destination: `One fixed public host: https://www.myntra.com (its robots.txt and search pages), for an admin-started
			market-price run. Never a client-typed address; redirects are not followed.`,
		Guard: `The outbound guard (public addresses only). robots.txt is fetched once per run and a disallowed
			path is never requested; one request at a time, at least 5 seconds apart; a hard page cap per run;
			a stop on 429, 403, a redirect or a captcha-looking answer; a generic product User-Agent.`,
		KillSwitch: `Off by default: the client's platform.market_harvest_myntra setting (admin-only) must be on, and the
			call goes through outsideCallRefusal first, so the emergency switch, a sandbox client, a frozen
			client and development all stop it (development refuses every non-loopback address).`,
		Evidence: []string{viaGuard, viaCallGate, "SettingMyntraHarvest"},
	},
	"engines/pim_ai_photos.go": {
		Uses: map[string]int{"http-request": 2},
		Destination: `The client's AI photo portal, OpenRouter (https://openrouter.ai/api/v1: key, credits, models and
			images), on the client's own account and keys (ask 413); Cloudflare's API for the cut-out white
			photo (https://api.cloudflare.com/client/v4/accounts/<account>/ai: a model list read and the
			bria/rmbg-3.0 run; called from pim_ai_photo_cutout.go through this file's request, 427.1), on the
			client's own Cloudflare account and token; and, when either answers with a link instead of the
			photo itself, that https link once. Never a client-typed address (the account ID is 32 hex digits).`,
		Guard: `The outbound guard (public addresses only, redirects not followed); a 3-minute timeout, the answer
			capped at 64 MB and a linked photo at the drive's object cap; one retry of a busy portal.`,
		KillSwitch: `Off by default: an admin switches AI photos on under PIM › AI photos, with keys the portal
			accepts; Cloudflare is called only while an instruction is set to the cut-out. Every call goes through outsideCallRefusal first, so the emergency switch, a sandbox client,
			a frozen client, the client's Outside calls setting (for image runs) and development all stop it.`,
		Evidence: []string{viaGuard, viaCallGate},
	},
	"engines/webhook.go": {
		Uses:        map[string]int{"http-request": 1, "dns": 1},
		Destination: `Client-registered webhook subscriptions (signed event deliveries).`,
		Guard: `The outbound guard, no redirects followed; the address is also resolved and refused at
			registration (resolvesToPublicAddressOnly, the LookupIP here).`,
		KillSwitch: `Off in a sandbox client, for a client whose Outside calls are off, outside production
			and under the emergency switch: the delivery is simulated, and the job's result says why.`,
		Evidence: []string{viaGuard, viaOutsideCalls},
	},
	"engines/extensions.go": {
		Uses:        map[string]int{"http-request": 1},
		Destination: `Client-registered extension hooks: a signed POST to the hook's URL at a document event.`,
		Guard:       `The outbound guard, no redirects followed, the hook's own timeout.`,
		KillSwitch: `outsideCallRefusal (49.8.7a), the connectors' gate: not called under the emergency
			switch or when the client's Outside calls are off (a local hook too), nor outside production
			unless the hook is on loopback (the extension SDK on a developer's machine). A before_save hook
			that is not called stops the save (EXT-0289, the reason named) - a check that did not run must
			not let it through, the timeout rule; an after_save one logs the refusal on its call log.`,
		Evidence: []string{viaGuard, viaCallGate},
	},
	"engines/notifications.go": {
		Uses:        map[string]int{"http-request": 1},
		Destination: `A client's notification webhook (alerts a client routes to its own chat or system).`,
		Guard:       `The outbound guard.`,
		KillSwitch:  `Off in a sandbox client, when the client's Outside calls are off, outside production and under the emergency switch.`,
		Evidence:    []string{viaGuard, viaOutsideCalls},
	},
	"engines/web_push.go": {
		Uses:        map[string]int{"http-request": 1},
		Destination: `Browser push services (the endpoint a subscribing browser handed over).`,
		Guard:       `The outbound guard: the endpoint came from a browser.`,
		KillSwitch:  `Off in a sandbox client, when the client's Outside calls are off, outside production and under the emergency switch.`,
		Evidence:    []string{viaGuard, viaOutsideCalls},
	},
	"engines/crm_providers.go": {
		Uses: map[string]int{"http-request": 6, "dial": 1, "smtp": 1},
		Destination: `A client's CRM senders: SMS and WhatsApp gateways, a CRM webhook, and the client's own
			mail server for CRM email.`,
		Guard: `HTTP through the outbound guard. The mail server dial goes through the guard's dial when
			the sender names its own host (client-typed, 49.8.7 - it was a plain dial before); a sender
			using the server's SMTP_HOST dials the operator's relay directly.`,
		KillSwitch: `Every send passes crm_send_gate.go, which simulates it in a sandbox client, when the
			client's Outside calls are off, outside production and under the emergency switch; the
			WhatsApp template sync here asks the same switch itself.`,
		Evidence: []string{viaGuard, "outboundDial", viaOutsideCalls},
	},
	"engines/crm_readiness.go": {
		Uses: map[string]int{"http-request": 1, "dial": 1, "smtp": 1},
		Destination: `Settings > CRM "Test" on one sender (140.12.26): Meta's Graph API for a WhatsApp
			sender, or the sender's mail server; SMS and webhook tests reuse crm_providers.go's sends.`,
		Guard: `HTTP through crmDoJSON (crm_providers.go's guarded client); a sender's own mail server
			through outboundDial, the operator's SMTP_HOST dialled directly - as crmSendEmail. 15 s cap.`,
		KillSwitch: `Not called for the mock sender, in a sandbox client, or when OutsideCallsAllowed says
			no (the client's Outside calls off, outside production, the emergency switch).`,
		Evidence: []string{"crmDoJSON(", "outboundDial", viaOutsideCalls},
	},
	"engines/crm_meta_ads.go": {
		Uses: map[string]int{"http-request": 1},
		Destination: `Meta's Graph API (graph.facebook.com) for a client's own connected ad accounts (486.1,
			486.2): the account, token and Page checks of Test, the nightly read of ad results, and (486.4)
			the Page's lead forms and leads, read with the Page's own token - every 15 minutes and when
			Meta's signed webhook names a new lead. Reads only; nothing about customers is sent.`,
		Guard: `metaGet, through newOutboundClient (60 s); only Meta's own host is called - a next-page
			link to another host is refused - and the token goes in the Authorization header.`,
		KillSwitch: `outsideCallRefusal on every call: refused in a sandbox client and, outside production,
			for any non-loopback address; reads still go under the emergency switch and the client's
			Outside calls off, as connector reads do.`,
		Evidence: []string{viaGuard, viaCallGate},
	},
	"engines/image_drive.go": {
		Uses:        map[string]int{"http-client": 1, "http-transport": 1, "http-request": 1},
		Destination: `A client's image drive (S3-compatible storage) - product images read and written.`,
		Guard: `Its own client, every connection through guardedDial with the drive's own on-premise
			switch (IMAGE_DRIVE_ALLOW_PRIVATE); no proxy.`,
		KillSwitch: `Not switched: the drive is the client's own storage, not a message to a third party,
			and media reads and writes are part of saving a product.`,
		Evidence: []string{"guardedDial("},
	},
	"engines/cert_expiry.go": {
		Uses: map[string]int{"dial": 1},
		Destination: `This platform's own public addresses (the https origins in CORS_ALLOWED_ORIGINS and each
			client's <slug>.<TENANT_BASE_DOMAIN>): a TLS handshake that reads the certificate's expiry for
			the Control Panel and CERT_EXPIRING (Stage 49.11.7). Nothing is sent after the handshake.`,
		Guard: `The outbound guard's dial (outboundDial): an address resolving inside the network is
			refused; the handshake verifies as usual (no InsecureSkipVerify) and reads an untrusted or
			expired certificate's date from the verification error. 8 s per host, four at a time, at most
			200 hosts.`,
		KillSwitch: `Only where outside calls run - production or ERP_ENABLE_EXTERNAL_SIDE_EFFECTS=1 - and
			not under the emergency switch (ExternalSideEffectsEnabled).`,
		Evidence: []string{"outboundDial", viaKillCheck},
	},
	"engines/alerting.go": {
		Uses:        map[string]int{"http-client": 1, "http-request": 1},
		Destination: `The operator's ops-alert webhook (OPS_ALERT_WEBHOOK_URL, set on the server).`,
		Guard: `Not client-typed: the address is the operator's own setting, so a plain client with a
			5-second timeout.`,
		KillSwitch: `Off outside production and under the emergency switch; the alert is logged instead.`,
		Evidence:   []string{"OPS_ALERT_WEBHOOK_URL", viaKillCheck},
	},
	"engines/security_test_alert.go": {
		Uses:        map[string]int{"http-request": 1},
		Destination: `The operator's ops-alert webhook (OPS_ALERT_WEBHOOK_URL) - the scheduled test alert, 49.11.5.`,
		Guard: `Not client-typed: the address is the operator's own setting, sent through the 5-second
			client of alerting.go (opsAlertHTTPClient).`,
		KillSwitch: `Off by default (security.test_alert_hours). Off outside production and under the emergency switch.`,
		Evidence:   []string{"OpsAlertWebhookEnv", viaKillCheck},
	},
	"engines/report_ask_brain.go": {
		Uses:        map[string]int{"http-request": 1},
		Destination: `The operator's self-hosted model for Ask (ERP_ASK_MODEL_URL), item 348.3: a question Ask's rules cannot read, and Ask's own answer line.`,
		Guard: `Not client-typed: the address is the operator's own setting, sent through the 5-second
			client of alerting.go (opsAlertHTTPClient). The reply is capped at 64 KB.`,
		KillSwitch: `Off by default (both ERP_ASK_MODEL_URL and ERP_ASK_MODEL must be set). Off under the emergency switch.`,
		Evidence:   []string{"ERP_ASK_MODEL_URL", "opsAlertHTTPClient", "ExternalSideEffectsKilled()"},
	},
	"engines/password_reset.go": {
		Uses:        map[string]int{"smtp": 3},
		Destination: `The operator's mail relay (SMTP_HOST) - password reset and email-change mail.`,
		Guard:       `Not client-typed: the relay is the server's own setting.`,
		KillSwitch:  `Off outside production and under the emergency switch; the mail is logged as not sent. Not the client's Outside calls setting: account recovery is platform security mail (49.8.7a).`,
		Evidence:    []string{"SMTP_HOST", viaKillCheck},
	},
	"engines/document_mail.go": {
		Uses:        map[string]int{"smtp": 1},
		Destination: `The operator's mail relay (SMTP_HOST) - documents emailed to a customer or vendor.`,
		Guard:       `Not client-typed: the relay is the server's own setting.`,
		KillSwitch:  `Off in a sandbox client, when the client's Outside calls are off, outside production and under the emergency switch.`,
		Evidence:    []string{"SMTP_HOST", viaOutsideCalls},
	},
	"engines/outbox_email.go": {
		Uses:        map[string]int{"smtp": 1},
		Destination: `The operator's mail relay (SMTP_HOST) - feed files and email events from the outbox.`,
		Guard:       `Not client-typed: the relay is the server's own setting; a client types only the recipient.`,
		KillSwitch:  `Off in a sandbox client, when the client's Outside calls are off, outside production and under the emergency switch. The client's export freeze also stops feed files.`,
		Evidence:    []string{"SMTP_HOST", viaOutsideCalls, "SettingFreezeExports"},
	},
	"engines/dashboard_digest_html.go": {
		Uses:        map[string]int{"smtp": 1},
		Destination: `The operator's mail relay (SMTP_HOST) - scheduled dashboard digests.`,
		Guard:       `Not client-typed: the relay is the server's own setting.`,
		KillSwitch:  `Off in a sandbox client, when the client's Outside calls are off, outside production and under the emergency switch.`,
		Evidence:    []string{"SMTP_HOST", viaOutsideCalls},
	},
	"internal/server/setup_workbook.go": {
		Uses:        map[string]int{"http-request": 1},
		Destination: `None: the Setup Workbook builds a request and hands it to this server's own handler in process.`,
		Guard:       `Nothing is dialed - there is no client in this file.`,
		KillSwitch:  `Not an outbound call.`,
		Evidence:    []string{"swRecorder"},
	},
	"internal/server/handlers_pos_offline_sales.go": {
		Uses:        map[string]int{"http-request": 1},
		Destination: `None: Validate on POS > Offline Sales builds the held checkout request and hands it to this server's own handleCheckout in process (Stage 49.5.6a).`,
		Guard:       `Nothing is dialed - there is no client in this file.`,
		KillSwitch:  `Not an outbound call.`,
		Evidence:    []string{"swRecorder", "handleCheckout(rec, req)"},
	},
	"cmd/doclint/external.go": {
		Uses:        map[string]int{"http-client": 1, "http-transport": 1, "http-request": 1, "dial": 1, "dns": 1},
		Destination: `Public web pages the documentation links to (doclint's opt-in external check).`,
		Guard: `Its own: refuses a link that resolves to a non-public address, dials the address it checked,
			no proxy, at most four redirects, each re-checked.`,
		KillSwitch: `Not the server: a developer tool run by hand, reading pages only.`,
		Evidence:   []string{"publicIP(", "Proxy: nil"},
	},
	"cmd/edgecheck/main.go": {
		Uses:        map[string]int{"http-client": 2, "http-request": 4, "dial": 2},
		Destination: `The operator's own deployment, named with -base: its edge, TLS and firewalled ports.`,
		Guard:       `The operator names the target; it must be an https URL.`,
		KillSwitch:  `Not the server: an operator's check, run by hand.`,
		Evidence:    []string{`baseURL.Scheme != "https"`},
	},
	"cmd/installcheck/checks.go": {
		Uses:        map[string]int{"dial": 2},
		Destination: `The operator's own domain on port 443 (-domain), to read the TLS certificate it serves.`,
		Guard:       `The operator names the domain; a 5-second dial; only the handshake, nothing is sent.`,
		KillSwitch:  `Not the server: an install check run by hand; skipped without -domain.`,
		Evidence:    []string{`net.JoinHostPort(c.Domain, "443")`, `"no -domain given"`},
	},
	"cmd/installcheck/ntp.go": {
		Uses:        map[string]int{"dial": 1},
		Destination: `Two public time servers (pool.ntp.org, time.cloudflare.com): one 48-byte SNTP request each.`,
		Guard:       `Fixed hosts, a 3-second timeout; the request carries nothing about the host.`,
		KillSwitch:  `Not the server: an install check run by hand; an unreachable server is only a warning.`,
		Evidence:    []string{`"pool.ntp.org:123"`, `"time.cloudflare.com:123"`},
	},
	"cmd/journeylab/client.go": {
		Uses:        map[string]int{"http-client": 1, "http-request": 1},
		Destination: `The ERP server named with -base-url: a scratch instance the operator runs.`,
		Guard:       `journeylab refuses a non-local server and a non-scratch database unless told otherwise.`,
		KillSwitch:  `Not the server: a QA tool run by hand.`,
		Evidence:    []string{`c.Base+path`, `Timeout: 60 * time.Second`},
	},
	"cmd/journeylab/soak.go": {
		Uses:        map[string]int{"http-client": 1},
		Destination: `The soak's own private server on 127.0.0.1 (its health endpoint).`,
		Guard:       `The address is the one the soak started itself.`,
		KillSwitch:  `Not the server: a QA tool run by hand.`,
		Evidence:    []string{`"http://127.0.0.1:%d"`, `"/api/v1/health"`},
	},
	"cmd/journeylab/soak_disturb.go": {
		Uses:        map[string]int{"http-client": 1, "http-request": 1},
		Destination: `The soak's own private server on 127.0.0.1, for the token and limiter churn.`,
		Guard:       `The base address is the one the soak started itself.`,
		KillSwitch:  `Not the server: a QA tool run by hand.`,
		Evidence:    []string{`"/api/v1/doc/Item?limit=1"`},
	},
	"cmd/journeylab/load.go": {
		Uses:        map[string]int{"dial": 1, "http-client": 1, "http-request": 1, "http-transport": 1},
		Destination: `The ERP server named with -base-url: the scratch instance the load test sizes (297.5).`,
		Guard:       `load signs in through bootstrap, which refuses a non-local server and a non-scratch database unless told otherwise; no proxy is used.`,
		KillSwitch:  `Not the server: a QA tool run by hand; it stops after -duration.`,
		Evidence:    []string{`L.base+path`, `Proxy:               nil`},
	},
}

// scanEgress counts every egress construct in the non-test Go files under root.
func scanEgress(root string) (map[string]map[string]int, error) {
	found := map[string]map[string]int{}
	err := filepath.Walk(root, func(path string, fi os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if fi.IsDir() {
			if skippedDirs[fi.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		for kind, re := range egressKinds {
			if n := len(re.FindAllIndex(data, -1)); n > 0 {
				if found[rel] == nil {
					found[rel] = map[string]int{}
				}
				found[rel][kind] = n
			}
		}
		return nil
	})
	return found, err
}

func TestEveryEgressPointIsReviewed(t *testing.T) {
	found, err := scanEgress(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	var problems []string
	for file, uses := range found {
		entry, ok := reviewedEgress[file]
		if !ok {
			problems = append(problems, fmt.Sprintf("%s opens outbound connections (%v) with no reviewed entry: add one to reviewedEgress naming its destination, guard and kill switch", file, uses))
			continue
		}
		for kind, n := range uses {
			if entry.Uses[kind] != n {
				problems = append(problems, fmt.Sprintf("%s: %d %s, the review lists %d - review the new call and update the entry", file, n, kind, entry.Uses[kind]))
			}
		}
		for kind, n := range entry.Uses {
			if uses[kind] == 0 {
				problems = append(problems, fmt.Sprintf("%s: the review lists %d %s that are gone - update the entry", file, n, kind))
			}
		}
	}
	for file, entry := range reviewedEgress {
		if _, ok := found[file]; !ok {
			problems = append(problems, fmt.Sprintf("%s: reviewed but has no outbound construct any more - remove the entry", file))
			continue
		}
		if strings.TrimSpace(entry.Destination) == "" || strings.TrimSpace(entry.Guard) == "" || strings.TrimSpace(entry.KillSwitch) == "" || len(entry.Evidence) == 0 {
			problems = append(problems, file+": an entry needs a destination, a guard, a kill switch line and evidence")
			continue
		}
		data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(file)))
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range entry.Evidence {
			if !strings.Contains(string(data), ev) {
				problems = append(problems, fmt.Sprintf("%s: the entry rests on %q, which the file no longer contains", file, ev))
			}
		}
	}
	sort.Strings(problems)
	for _, p := range problems {
		t.Error(p)
	}
}

// A client-typed address must not get its own client: in the server's code,
// only the guard, the image drive (whose client dials through the guard) and
// the operator's ops-alert webhook build an http.Client or Transport, and
// nothing uses the default client, which has no timeout and honours a proxy
// from the environment.
func TestOnlyTheGuardBuildsAnHTTPClient(t *testing.T) {
	found, err := scanEgress(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"engines/outbound_guard.go": true, "engines/image_drive.go": true, "engines/alerting.go": true}
	for file, uses := range found {
		if strings.HasPrefix(file, "cmd/") {
			continue // developer and operator tools, not the server
		}
		if uses["default-client"] > 0 || uses["http-shorthand"] > 0 {
			t.Errorf("%s uses Go's default HTTP client (no timeout, environment proxy) - use the outbound guard's client", file)
		}
		if (uses["http-client"] > 0 || uses["http-transport"] > 0) && !allowed[file] {
			t.Errorf("%s builds its own HTTP client - use newOutboundClient so the address is checked", file)
		}
	}
}

// The scanner still sees each construct it is meant to, so a silent regexp
// break cannot turn the inventory into an empty pass.
func TestEgressScannerStillDetects(t *testing.T) {
	dir := t.TempDir()
	src := "package x\n" +
		"var a = &http.Client{}\nvar b = &http.Transport{}\nvar c = http.DefaultClient\n" +
		"func f() { http.NewRequest(\"GET\", \"u\", nil); http.Get(\"u\"); net.Dial(\"tcp\", \"a\"); smtp.SendMail(\"a\", nil, \"\", nil, nil); net.LookupHost(\"h\") }\n"
	if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	found, err := scanEgress(dir)
	if err != nil {
		t.Fatal(err)
	}
	for kind := range egressKinds {
		if found["x.go"][kind] != 1 {
			t.Errorf("the scanner no longer finds %s: %v", kind, found["x.go"])
		}
	}
}
