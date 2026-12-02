package engines

// 370.17: the partner starter kit in extension-sdk/ describes the add-on
// manifest and the webhook delivery as JSON Schemas. This test reads both
// schemas and the example manifest and holds them to the server's own types,
// patterns, limits and payload builders, so a field added to the server and
// left out of the kit (or the reverse) fails here, not at a partner.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

func readSDKFile(t *testing.T, name string) map[string]interface{} {
	t.Helper()
	raw, err := os.ReadFile("../extension-sdk/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]interface{}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return out
}

func sdkObj(t *testing.T, m map[string]interface{}, key string) map[string]interface{} {
	t.Helper()
	out, ok := m[key].(map[string]interface{})
	if !ok {
		t.Fatalf("schema has no object %q", key)
	}
	return out
}

func sdkKeys(m map[string]interface{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sdkStrings(v interface{}) []string {
	var out []string
	for _, s := range v.([]interface{}) {
		out = append(out, s.(string))
	}
	sort.Strings(out)
	return out
}

func jsonFieldNames(typ reflect.Type) []string {
	var out []string
	for i := 0; i < typ.NumField(); i++ {
		if name := strings.Split(typ.Field(i).Tag.Get("json"), ",")[0]; name != "" && name != "-" {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func sameSDKKeys(t *testing.T, what string, schema, server []string) {
	t.Helper()
	if !reflect.DeepEqual(schema, server) {
		t.Errorf("%s: the kit's schema has %v, the server has %v", what, schema, server)
	}
}

func TestAddonSDKManifestSchemaMatchesServer(t *testing.T) {
	schema := readSDKFile(t, "addon-manifest.schema.json")
	props := sdkObj(t, schema, "properties")
	requires := sdkObj(t, sdkObj(t, props, "requires"), "properties")
	placements := sdkObj(t, props, "placements")
	sameSDKKeys(t, "manifest fields", sdkKeys(props), jsonFieldNames(reflect.TypeOf(AddonManifest{})))
	sameSDKKeys(t, "requires fields", sdkKeys(requires), jsonFieldNames(reflect.TypeOf(AddonRequires{})))
	sameSDKKeys(t, "placement fields", sdkKeys(sdkObj(t, sdkObj(t, placements, "items"), "properties")), jsonFieldNames(reflect.TypeOf(AddonPlacement{})))

	checks := []struct {
		what      string
		got, want interface{}
	}{
		{"id pattern", sdkObj(t, props, "id")["pattern"], addonIDPattern.String()},
		{"version pattern", sdkObj(t, props, "version")["pattern"], addonVersionPattern.String()},
		{"manifest_version", sdkObj(t, props, "manifest_version")["const"], float64(AddonManifestVersion)},
		{"placements maxItems", placements["maxItems"], float64(addonMaxPlacements)},
		{"requires.event_contract maximum", sdkObj(t, requires, "event_contract")["maximum"], float64(WebhookContractVersion)},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s: the kit says %v, the server %v", c.what, c.got, c.want)
		}
	}

	// The events pattern accepts exactly the names the server accepts.
	events := regexp.MustCompile(sdkObj(t, sdkObj(t, props, "events"), "items")["pattern"].(string))
	cred := &APICredential{Scopes: APIKeyScopesFor(map[string]string{"procurement": "read"})}
	names := []string{"procurement.GRN", "procurement.GRN.posted", "procurement.Goods.Receipt.created",
		"procurement.*", "procurement.GRN.*", "*", "procurement.GRN."}
	for _, verb := range APIDocumentEvents {
		names = append(names, "procurement.GRN."+verb)
	}
	for _, n := range names {
		_, err := ValidateKeyWebhookEvents(cred, []string{n})
		if events.MatchString(n) != (err == nil) {
			t.Errorf("event %q: the kit's pattern says %v, the server %v", n, events.MatchString(n), err == nil)
		}
	}

	// The kit's example parses, and a field the schema does not know is refused.
	raw, err := os.ReadFile("../extension-sdk/addon-manifest.example.json")
	if err != nil {
		t.Fatal(err)
	}
	m, problems := ParseAddonManifest(raw)
	if len(problems) > 0 {
		t.Fatalf("example manifest: %v", problems)
	}
	if !addonIDPattern.MatchString(m.ID) || !addonVersionPattern.MatchString(m.Version) || m.ManifestVersion != AddonManifestVersion {
		t.Fatalf("example manifest breaks the id, version or manifest_version rule: %+v", m)
	}
	for _, e := range m.Events {
		if !events.MatchString(e) {
			t.Fatalf("example event %q does not match the kit's pattern", e)
		}
	}
	if _, problems := ParseAddonManifest([]byte(`{"manifest_version":1,"colour":"red"}`)); len(problems) == 0 {
		t.Fatal("a field the manifest does not have must be refused (the schema says additionalProperties false)")
	}
}

func TestAddonSDKEventSchemaMatchesServer(t *testing.T) {
	schema := readSDKFile(t, "webhook-event.schema.json")
	props := sdkObj(t, schema, "properties")
	payloadSchema := sdkObj(t, props, "payload")
	if props["version"].(map[string]interface{})["const"] != float64(WebhookContractVersion) {
		t.Errorf("version: the kit says %v, the server sends %d", props["version"], WebhookContractVersion)
	}

	var body map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body = nil
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	payload := documentEventPayload("tenant_sdk", "procurement", "GRN", "GRN-1", "updated", "Posted")
	send := func(meta webhookMeta) []string {
		t.Helper()
		if _, err := sendWebhookEnvelope(context.Background(), srv.URL, "s", payload["event"].(string), payload, "JOB-1", meta); err != nil {
			t.Fatal(err)
		}
		return sdkKeys(body)
	}
	sameSDKKeys(t, "delivery fields", sdkKeys(props), send(webhookMeta{EventID: "EVT-1", SubscriptionID: "SUB-1", Attempt: 1}))
	sameSDKKeys(t, "delivery fields always sent", sdkStrings(schema["required"]), send(webhookMeta{}))
	sameSDKKeys(t, "payload fields", sdkKeys(sdkObj(t, payloadSchema, "properties")), sdkKeys(payload))
	sameSDKKeys(t, "payload fields always sent", sdkStrings(payloadSchema["required"]), sdkKeys(payload))

	manifest := readSDKFile(t, "addon-manifest.schema.json")
	events := regexp.MustCompile(sdkObj(t, sdkObj(t, sdkObj(t, manifest, "properties"), "events"), "items")["pattern"].(string))
	if name := payload["event"].(string); !events.MatchString(name) {
		t.Errorf("the server raises %q, which a manifest cannot name", name)
	}
}
