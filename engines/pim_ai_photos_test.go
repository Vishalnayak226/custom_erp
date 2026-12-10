package engines

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"wholeops_erp/db"
)

// Ask 413: AI product photos on the client's own OpenRouter account. A fake
// portal stands in for OpenRouter and fake buckets for the client's drive.

// fakeOpenRouter answers /key, /credits and /images like the portal. mode
// "busy-once" refuses one photo with 429, "broke" refuses every photo with
// 402 (balance used up).
type fakeOpenRouter struct {
	mu    sync.Mutex
	mode  string
	calls int
	last  map[string]interface{}
	img   []byte
}

func (f *fakeOpenRouter) setMode(m string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mode = m
}

func (f *fakeOpenRouter) photoCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeOpenRouter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	fail := func(status int, msg string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"error": map[string]interface{}{"code": status, "message": msg}})
	}
	auth := r.Header.Get("Authorization")
	switch r.URL.Path {
	case "/key":
		if auth != "Bearer sk-or-good" {
			fail(http.StatusUnauthorized, "User not found.")
			return
		}
		_, _ = w.Write([]byte(`{"data":{"label":"sk-or-v1-goo...","limit":null,"usage":1.25}}`))
	case "/credits":
		switch auth {
		case "Bearer mk-good":
			_, _ = w.Write([]byte(`{"data":{"total_credits":10,"total_usage":2.5}}`))
		case "Bearer sk-or-good": // the real portal answers a plain key with its account's credits too (417.1)
			_, _ = w.Write([]byte(`{"data":{"total_credits":10,"total_usage":4}}`))
		default:
			fail(http.StatusForbidden, "Only management keys can perform this operation")
		}
	case "/images":
		if r.Method != http.MethodPost || auth != "Bearer sk-or-good" {
			fail(http.StatusUnauthorized, "User not found.")
			return
		}
		f.calls++
		f.last = nil
		_ = json.NewDecoder(r.Body).Decode(&f.last)
		switch f.mode {
		case "busy-once":
			f.mode = "ok"
			fail(http.StatusTooManyRequests, "Rate limit exceeded")
			return
		case "broke":
			fail(http.StatusPaymentRequired, "Insufficient credits. Add more using https://openrouter.ai/credits")
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"data":  []map[string]interface{}{{"b64_json": base64.StdEncoding.EncodeToString(f.img)}},
			"usage": map[string]interface{}{"prompt_tokens": 1290, "completion_tokens": 1290, "total_tokens": 2580, "cost": 0.039},
		})
	default:
		fail(http.StatusNotFound, "Not found")
	}
}

// fakeBuckets serves several fake buckets on one endpoint, by the path's
// first part (path-style addressing, as the drive client signs it).
type fakeBuckets map[string]*fakeS3

func (m fakeBuckets) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 2)[0]
	if f, ok := m[name]; ok {
		f.ServeHTTP(w, r)
		return
	}
	s3XMLError(w, http.StatusNotFound, "NoSuchBucket")
}

func wantAIPhotoCode(t *testing.T, what string, err error, code string) {
	t.Helper()
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Code != code {
		t.Fatalf("%s: want %s, got %v", what, code, err)
	}
}

func clearAIPhotos(schema string) {
	_, _ = db.DB.Exec("DELETE FROM "+schema+".channel_credentials WHERE channel_code = $1", aiPhotoCredentialCode)
	_, _ = db.DB.Exec("DELETE FROM " + schema + ".ai_photo_attempts WHERE item LIKE 'AIP4%'") // 481.1c
	aiPhotoCache.Delete("default")
	aiPhotoBalanceCache.Delete("default")
}

const aiTestModel = "google/gemini-2.5-flash-image"

func TestAIPhotosMakeApproveReject(t *testing.T) {
	db.InitDB(testConnStr())
	schema, err := db.GetTenantSchema("default")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	item, item2 := "AIP413-ITEM", "AIP413-ITEM2"
	cleanup := func() {
		_, _ = db.DB.Exec("DELETE FROM "+schema+".documents WHERE id IN ($1, $2)", item, item2)
		_, _ = db.DB.Exec("DELETE FROM " + schema + ".documents WHERE doctype = 'ProductMedia' AND data->>'item' LIKE 'AIP413-%'")
		_, _ = db.DB.Exec("DELETE FROM "+schema+".async_jobs WHERE job_type = $1 AND payload::text LIKE '%AIP413-%'", aiPhotoJobType)
		clearAIPhotos(schema)
		clearImageDrive(t, schema)
	}
	cleanup()
	defer cleanup()

	wasBase, wasHTTP, wasWait := openRouterBase, aiPhotoHTTP, aiPhotoRetryWait
	defer func() { openRouterBase, aiPhotoHTTP, aiPhotoRetryWait = wasBase, wasHTTP, wasWait }()
	made := tinyTestJPEG(t, 64, 64)
	portal := &fakeOpenRouter{mode: "ok", img: made}
	portalSrv := httptest.NewServer(portal)
	defer portalSrv.Close()
	openRouterBase, aiPhotoHTTP, aiPhotoRetryWait = portalSrv.URL, portalSrv.Client(), 0

	defer allowPrivateImageDrive()()
	drive := newFakeS3("erp-images", "AKTEST413", "secret-413")
	own := newFakeS3("ai-photos", "AKTEST413", "secret-413")
	driveSrv := httptest.NewServer(fakeBuckets{"erp-images": drive, "ai-photos": own})
	defer driveSrv.Close()

	for _, id := range []string{item, item2} {
		raw, _ := json.Marshal(map[string]interface{}{"code": id, "name": "AI photo test " + id})
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, 'Item', $2, 'Active', 'system')", id, raw); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}

	// Off: nothing can be made, and PIM shows nothing.
	if _, err := StartAIPhotoRun("default", "system", []AIPhotoRunOwner{{Doctype: "Item", Code: item}}, []string{"white"}, ""); err == nil {
		t.Fatal("a run with AI photos never set up must be refused")
	} else {
		wantAIPhotoCode(t, "not set up", err, "PIM-9402")
	}
	if st, err := GetAIPhotoStatus(ctx, "default", true); err != nil || st.Enabled {
		t.Fatalf("status when off: %+v %v", st, err)
	}

	on := AIPhotoSettings{Enabled: true, APIKey: "sk-or-good", ManagementKey: "mk-good", Model: aiTestModel}
	// Switching on needs the image drive.
	_, err = SaveAIPhotos(ctx, "default", on)
	wantAIPhotoCode(t, "drive off", err, "PIM-9403")

	if _, err := SaveImageDrive("default", ImageDriveSettings{Enabled: true, Endpoint: driveSrv.URL, Bucket: "erp-images", DesignFolder: "Image/Design Image", CombinationFolder: "Image/Combination Image",
		AccessKeyID: "AKTEST413", SecretAccessKey: "secret-413"}); err != nil {
		t.Fatalf("save drive: %v", err)
	}
	src := tinyTestJPEG(t, 120, 90)
	if _, err := SaveOwnerImage("default", "Item", item, "system", src, "source.jpg", false); err != nil {
		t.Fatalf("source photo: %v", err)
	}

	// The checks on switching on: a refused key, a refused management key, an
	// instruction with no folder.
	bad := on
	bad.APIKey = "sk-or-bad"
	_, err = SaveAIPhotos(ctx, "default", bad)
	wantAIPhotoCode(t, "refused key", err, "PIM-9405")
	bad = on
	bad.ManagementKey = "mk-bad"
	_, err = SaveAIPhotos(ctx, "default", bad)
	wantAIPhotoCode(t, "refused management key", err, "PIM-9405")
	bad = on
	bad.Instructions = aiPhotoStandardInstructions()
	bad.Instructions[1].Folder = ""
	_, err = SaveAIPhotos(ctx, "default", bad)
	wantAIPhotoCode(t, "no folder", err, "PIM-9401")
	bad = on
	bad.Model = "not a model"
	_, err = SaveAIPhotos(ctx, "default", bad)
	wantAIPhotoCode(t, "bad model", err, "PIM-9401")

	view, err := SaveAIPhotos(ctx, "default", on)
	if err != nil {
		t.Fatalf("switch on: %v", err)
	}
	if raw, _ := json.Marshal(view); bytes.Contains(raw, []byte("sk-or-good")) || bytes.Contains(raw, []byte("mk-good")) {
		t.Fatal("the setup page's read must never carry a key")
	}
	if !view.APIKeySet || !view.ManagementKeySet || view.Resolution != "1K" || len(view.Instructions) != 5 || view.DriveBucket != "erp-images" {
		t.Fatalf("saved view: %+v", view)
	}
	for _, d := range drive.keys() {
		if strings.Contains(d, ".erp-connection-test-") {
			t.Fatalf("the folder check left its test file: %s", d)
		}
	}

	bal, err := AIPhotoBalanceFor(ctx, "default", true)
	if err != nil || !bal.Known || bal.Source != "account" || bal.BalanceUSD != 7.5 || bal.UsedUSD != 2.5 || bal.RechargeURL != aiPhotoRechargeURL {
		t.Fatalf("balance from the management key: %+v %v", bal, err)
	}
	// Without a management key the API key alone still reads the balance.
	noMK := on
	noMK.ManagementKey, noMK.ClearManagementKey = "", true
	if _, err := SaveAIPhotos(ctx, "default", noMK); err != nil {
		t.Fatalf("save without the management key: %v", err)
	}
	if bal, err := AIPhotoBalanceFor(ctx, "default", true); err != nil || !bal.Known || bal.Source != "account" || bal.BalanceUSD != 6 || bal.UsedUSD != 4 {
		t.Fatalf("balance from the API key alone: %+v %v", bal, err)
	}
	if _, err := SaveAIPhotos(ctx, "default", on); err != nil {
		t.Fatalf("save the management key again: %v", err)
	}
	before, err := AIPhotoUsageFor("default", "")
	if err != nil {
		t.Fatal(err)
	}

	// One run, two kinds: each lands in its own folder as a Draft.
	p := aiPhotoRunPayload{TenantID: "default", Owners: []AIPhotoRunOwner{{Doctype: "Item", Code: item}}, Instructions: []string{"white", "creative"}}
	res, err := runAIPhotos(ctx, p, "AIP413-JOB1", "system", nil)
	if err != nil || res.Made != 2 || res.Failed != 0 || res.Stopped != "" {
		t.Fatalf("run: %+v %v", res, err)
	}
	for _, key := range []string{"white background/AIP413-ITEM/AIP413-ITEM.jpg", "Creative/AIP413-ITEM/AIP413-ITEM.jpg"} {
		if b, ok := drive.object(key); !ok || !bytes.Equal(b, made) {
			t.Fatalf("want the made photo at %s, got keys %v", key, drive.keys())
		}
	}
	if portal.last["model"] != aiTestModel || portal.last["resolution"] != "1K" || portal.last["aspect_ratio"] != "1:1" ||
		!strings.Contains(fmt.Sprint(portal.last["prompt"]), "Keep the product exactly") ||
		!strings.Contains(fmt.Sprint(portal.last["input_references"]), "data:image/jpeg;base64,") {
		t.Fatalf("the portal was not sent the model, size, rule and reference photo: %v", portal.last)
	}
	// A retried job never pays twice.
	calls := portal.photoCalls()
	if res, err := runAIPhotos(ctx, p, "AIP413-JOB1", "system", nil); err != nil || res.Skipped != 2 || res.Made != 0 || portal.photoCalls() != calls {
		t.Fatalf("rerun of the same job: %+v %v", res, err)
	}

	drafts, err := ListAIPhotoDrafts("default", item, 0)
	if err != nil || len(drafts) != 2 {
		t.Fatalf("drafts: %+v %v", drafts, err)
	}
	var white, creative AIPhotoDraft
	for _, d := range drafts {
		switch d.Instruction {
		case "white":
			white = d
		case "creative":
			creative = d
		}
	}
	if white.MediaRole != mainImageRole || creative.MediaRole != "Lifestyle" || white.CostUSD != 0.039 || white.Model != aiTestModel || !white.HasThumbnail {
		t.Fatalf("draft details: %+v / %+v", white, creative)
	}
	if list, _ := ListMediaForItem("default", item); len(list) != 1 || list[0].MediaRole != mainImageRole {
		t.Fatalf("a draft must not show among the item's photos: %+v", list)
	}
	if b, _, err := ReadAIPhotoDraft("default", white.ID, false); err != nil || !bytes.Equal(b, made) {
		t.Fatalf("read the draft: %v", err)
	}
	if b, ft, err := ReadAIPhotoDraft("default", white.ID, true); err != nil || len(b) == 0 || ft != "image/jpeg" {
		t.Fatalf("read the draft's thumbnail: %v", err)
	}

	// Another client sees nothing of these drafts: not listed, not read, not
	// approved, not rejected - and its own AI photos stay off.
	otherTenant, otherSchema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(otherTenant, otherSchema)
	if _, err := ProvisionTenantSchema(otherTenant, otherSchema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	if list, err := ListAIPhotoDrafts(otherTenant, "", 0); err != nil || len(list) != 0 {
		t.Fatalf("another client listed these drafts: %+v %v", list, err)
	}
	_, _, err = ReadAIPhotoDraft(otherTenant, white.ID, false)
	wantAIPhotoCode(t, "another client reads a draft", err, "GLOBAL-0004")
	_, err = ApproveAIPhoto(otherTenant, "system", white.ID)
	wantAIPhotoCode(t, "another client approves a draft", err, "GLOBAL-0004")
	wantAIPhotoCode(t, "another client rejects a draft", RejectAIPhoto(otherTenant, "system", creative.ID), "GLOBAL-0004")
	if st, err := GetAIPhotoStatus(ctx, otherTenant, false); err != nil || st.Enabled {
		t.Fatalf("another client's AI photos must stay off: %+v %v", st, err)
	}
	if again, _ := ListAIPhotoDrafts("default", item, 0); len(again) != 2 {
		t.Fatalf("the drafts must be untouched after another client's tries: %+v", again)
	}

	// Approve a white-background photo: it becomes the main photo and the old
	// main stays as an extra.
	got, err := ApproveAIPhoto("default", "system", white.ID)
	if err != nil || got.MediaRole != mainImageRole || got.Status != "Active" {
		t.Fatalf("approve: %+v %v", got, err)
	}
	list, _ := ListMediaForItem("default", item)
	mains, extras := 0, 0
	for _, m := range list {
		switch {
		case m.MediaRole == mainImageRole && m.ID == white.ID:
			mains++
		case m.MediaRole == mainImageRole:
			t.Fatalf("two main photos after approve: %+v", list)
		case m.MediaRole == extraImageRole:
			extras++
		}
	}
	if mains != 1 || extras != 1 {
		t.Fatalf("want the AI photo main and the old main an extra: %+v", list)
	}
	_, err = ApproveAIPhoto("default", "system", white.ID)
	wantAIPhotoCode(t, "approve twice", err, "PIM-9408")

	// Reject: the file leaves the drive, the record stays (its cost is counted).
	if err := RejectAIPhoto("default", "system", creative.ID); err != nil {
		t.Fatalf("reject: %v", err)
	}
	for _, k := range drive.keys() {
		if strings.HasPrefix(k, "Creative/") {
			t.Fatalf("a rejected photo must leave the drive, %s is still there", k)
		}
	}
	var status string
	_ = db.DB.QueryRow("SELECT status FROM "+schema+".documents WHERE id = $1", creative.ID).Scan(&status)
	if status != "Rejected" {
		t.Fatalf("want the rejected record kept as Rejected, got %q", status)
	}
	wantAIPhotoCode(t, "reject twice", RejectAIPhoto("default", "system", creative.ID), "PIM-9408")
	_, _, err = ReadAIPhotoDraft("default", creative.ID, false)
	wantAIPhotoCode(t, "read a rejected photo", err, "PIM-9408")

	after, _ := AIPhotoUsageFor("default", "")
	if after.Images-before.Images != 2 || after.Approved-before.Approved != 1 || after.Rejected-before.Rejected != 1 ||
		after.Tokens-before.Tokens != 5160 || math.Abs(after.CostUSD-before.CostUSD-0.078) > 1e-9 {
		t.Fatalf("usage: before %+v after %+v", before, after)
	}

	// A busy portal is asked once more.
	portal.setMode("busy-once")
	calls = portal.photoCalls()
	res, err = runAIPhotos(ctx, aiPhotoRunPayload{TenantID: "default", Owners: p.Owners, Instructions: []string{"festive"}}, "AIP413-JOB2", "system", nil)
	if err != nil || res.Made != 1 || portal.photoCalls() != calls+2 {
		t.Fatalf("busy portal: %+v %v (calls %d)", res, err, portal.photoCalls()-calls)
	}

	// The balance used up stops the run at once and saves nothing.
	portal.setMode("broke")
	calls = portal.photoCalls()
	res, err = runAIPhotos(ctx, aiPhotoRunPayload{TenantID: "default", Owners: p.Owners, Instructions: []string{"model", "flatlay"}}, "AIP413-JOB3", "system", nil)
	if err != nil || res.Made != 0 || res.Failed != 1 || res.Stopped == "" || portal.photoCalls() != calls+1 {
		t.Fatalf("empty balance: %+v %v", res, err)
	}
	if d, _ := ListAIPhotoDrafts("default", item, 0); len(d) != 1 {
		t.Fatalf("a refused photo must save nothing, drafts %+v", d)
	}

	// Their own bucket: same drive keys, every read goes back to that bucket.
	portal.setMode("ok")
	withBucket := on
	withBucket.APIKey, withBucket.ManagementKey, withBucket.Bucket = "", "", "ai-photos" // blank keys keep the stored ones
	if view, err = SaveAIPhotos(ctx, "default", withBucket); err != nil || view.Bucket != "ai-photos" || !view.APIKeySet {
		t.Fatalf("own bucket: %+v %v", view, err)
	}
	if res, err = runAIPhotos(ctx, aiPhotoRunPayload{TenantID: "default", Owners: p.Owners, Instructions: []string{"flatlay"}}, "AIP413-JOB4", "system", nil); err != nil || res.Made != 1 {
		t.Fatalf("run into their own bucket: %+v %v", res, err)
	}
	if _, ok := own.object("Flat lay/AIP413-ITEM/AIP413-ITEM.jpg"); !ok {
		t.Fatalf("want the photo in their own bucket, got %v", own.keys())
	}
	for _, k := range drive.keys() {
		if strings.HasPrefix(k, "Flat lay/") {
			t.Fatal("a photo for their own bucket must not land in the drive's bucket")
		}
	}
	d, _ := ListAIPhotoDrafts("default", item, 0)
	var flat string
	for _, x := range d {
		if x.Instruction == "flatlay" {
			flat = x.ID
		}
	}
	var raw string
	_ = db.DB.QueryRow("SELECT data FROM "+schema+".documents WHERE id = $1", flat).Scan(&raw)
	if !strings.Contains(raw, `"object_bucket": "ai-photos"`) && !strings.Contains(raw, `"object_bucket":"ai-photos"`) {
		t.Fatalf("want object_bucket on the record, got %s", raw)
	}
	if _, err := ApproveAIPhoto("default", "system", flat); err != nil {
		t.Fatalf("approve from their own bucket: %v", err)
	}
	if b, _, _, err := ReadMediaFile("default", flat); err != nil || !bytes.Equal(b, made) {
		t.Fatalf("an approved photo is read from their own bucket: %v", err)
	}
	if b, err := ReadMediaThumbnail("default", flat); err != nil || len(b) == 0 {
		t.Fatalf("its thumbnail too: %v", err)
	}

	// Switched off: a queued run stops without calling the portal.
	off := on
	off.Enabled, off.APIKey, off.ManagementKey = false, "", ""
	if _, err := SaveAIPhotos(ctx, "default", off); err != nil {
		t.Fatalf("switch off: %v", err)
	}
	calls = portal.photoCalls()
	if res, err := runAIPhotos(ctx, p, "AIP413-JOB5", "system", nil); err != nil || res.Stopped == "" || portal.photoCalls() != calls {
		t.Fatalf("a run after switching off: %+v %v", res, err)
	}
	if st, err := GetAIPhotoStatus(ctx, "default", false); err != nil || st.Enabled || st.Instructions != nil {
		t.Fatalf("status when off: %+v %v", st, err)
	}

	// Leaving the portal: Remove keys drops both, and switching on again needs a new key.
	if v, err := GetAIPhotos("default"); err != nil || !v.APIKeySet || !v.ManagementKeySet {
		t.Fatalf("switched off keeps the keys: %+v %v", v, err)
	}
	gone := off
	gone.ClearKeys = true
	if v, err := SaveAIPhotos(ctx, "default", gone); err != nil || v.APIKeySet || v.ManagementKeySet || v.Enabled {
		t.Fatalf("remove keys: %+v %v", v, err)
	}
	back := gone
	back.Enabled, back.ClearKeys = true, false
	_, err = SaveAIPhotos(ctx, "default", back)
	wantAIPhotoCode(t, "on without a key", err, "PIM-9401")
}

func TestAIPhotosQueueAndAutoOnUpload(t *testing.T) {
	db.InitDB(testConnStr())
	schema, err := db.GetTenantSchema("default")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	item, item2 := "AIP413-AUTO1", "AIP413-AUTO2"
	cleanup := func() {
		_, _ = db.DB.Exec("DELETE FROM "+schema+".documents WHERE id IN ($1, $2)", item, item2)
		_, _ = db.DB.Exec("DELETE FROM " + schema + ".documents WHERE doctype = 'ProductMedia' AND data->>'item' LIKE 'AIP413-%'")
		_, _ = db.DB.Exec("DELETE FROM "+schema+".async_jobs WHERE job_type = $1 AND payload::text LIKE '%AIP413-%'", aiPhotoJobType)
		clearAIPhotos(schema)
		clearImageDrive(t, schema)
	}
	cleanup()
	defer cleanup()

	wasBase, wasHTTP := openRouterBase, aiPhotoHTTP
	defer func() { openRouterBase, aiPhotoHTTP = wasBase, wasHTTP }()
	portalSrv := httptest.NewServer(&fakeOpenRouter{mode: "ok", img: tinyTestJPEG(t, 64, 64)})
	defer portalSrv.Close()
	openRouterBase, aiPhotoHTTP = portalSrv.URL, portalSrv.Client()

	defer allowPrivateImageDrive()()
	driveSrv := httptest.NewServer(newFakeS3("erp-images", "AKTEST413", "secret-413"))
	defer driveSrv.Close()
	if _, err := SaveImageDrive("default", ImageDriveSettings{Enabled: true, Endpoint: driveSrv.URL, Bucket: "erp-images", DesignFolder: "Image/Design Image", CombinationFolder: "Image/Combination Image",
		AccessKeyID: "AKTEST413", SecretAccessKey: "secret-413"}); err != nil {
		t.Fatalf("save drive: %v", err)
	}
	for _, id := range []string{item, item2} {
		raw, _ := json.Marshal(map[string]interface{}{"code": id, "name": "AI photo test " + id})
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, 'Item', $2, 'Active', 'system')", id, raw); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	jobsFor := func(code string) []string {
		rows, err := db.DB.Query("SELECT payload::text FROM "+schema+".async_jobs WHERE job_type = $1 AND payload::text LIKE $2", aiPhotoJobType, "%\""+code+"\"%")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var p string
			_ = rows.Scan(&p)
			out = append(out, p)
		}
		return out
	}

	// Auto off (the default): a first photo queues nothing.
	if _, err := SaveAIPhotos(ctx, "default", AIPhotoSettings{Enabled: true, APIKey: "sk-or-good", Model: aiTestModel}); err != nil {
		t.Fatalf("switch on: %v", err)
	}
	if _, err := SaveOwnerImage("default", "Item", item, "system", tinyTestJPEG(t, 80, 80), "first.jpg", false); err != nil {
		t.Fatal(err)
	}
	if j := jobsFor(item); len(j) != 0 {
		t.Fatalf("auto is off by default, yet a run was queued: %v", j)
	}

	// Auto on: a first photo queues the instructions marked auto (white only
	// in the standard set); a second photo queues nothing more.
	if _, err := SaveAIPhotos(ctx, "default", AIPhotoSettings{Enabled: true, Model: aiTestModel, AutoOnUpload: true}); err != nil {
		t.Fatalf("auto on: %v", err)
	}
	if _, err := SaveOwnerImage("default", "Item", item2, "system", tinyTestJPEG(t, 81, 80), "first.jpg", false); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveOwnerImage("default", "Item", item2, "system", tinyTestJPEG(t, 82, 80), "second.jpg", false); err != nil {
		t.Fatal(err)
	}
	j := jobsFor(item2)
	if len(j) != 1 || !strings.Contains(j[0], `"white"`) || strings.Contains(j[0], `"creative"`) || strings.Contains(j[0], `"bulk": true`) {
		t.Fatalf("want one run of the auto instructions on the first photo, got %v", j)
	}

	// Checks on a run: an unknown instruction, a chosen photo for many owners,
	// an owner that does not exist, and one bulk run at a time.
	_, err = StartAIPhotoRun("default", "system", []AIPhotoRunOwner{{Doctype: "Item", Code: item}}, []string{"nope"}, "")
	wantAIPhotoCode(t, "unknown instruction", err, "PIM-9401")
	both := []AIPhotoRunOwner{{Doctype: "Item", Code: item}, {Doctype: "Item", Code: item2}}
	_, err = StartAIPhotoRun("default", "system", both, []string{"creative"}, "some-photo")
	wantAIPhotoCode(t, "a chosen photo for two owners", err, "PIM-9401")
	if _, err := StartAIPhotoRun("default", "system", []AIPhotoRunOwner{{Doctype: "Item", Code: "AIP413-NONE"}}, []string{"white"}, ""); err == nil {
		t.Fatal("a run for an item that does not exist must be refused")
	}
	if _, err := StartAIPhotoRun("default", "system", both, []string{"creative"}, ""); err != nil {
		t.Fatalf("bulk run: %v", err)
	}
	_, err = StartAIPhotoRun("default", "system", both, []string{"festive"}, "")
	wantAIPhotoCode(t, "a second bulk run", err, "PIM-9409")
	// One design or item at a time is never held up by a bulk run.
	if _, err := StartAIPhotoRun("default", "system", both[:1], []string{"festive"}, ""); err != nil {
		t.Fatalf("a single run during a bulk run: %v", err)
	}
	if st, err := GetAIPhotoStatus(ctx, "default", false); err != nil || !st.Enabled || !st.DriveOn || len(st.Instructions) != 5 || st.Instructions[0].Prompt != "" || st.LastRun == nil {
		t.Fatalf("status: %+v %v", st, err)
	}
}

// 431.3: the Model drop-down lists only models that take a photo in; a model
// whose inputs the portal does not give is kept, a bad id is dropped.
func TestAIPhotoModelsImageInputOnly(t *testing.T) {
	raw := []byte(`{"data":[
		{"id":"google/gemini-2.5-flash-image","name":"Gemini Flash Image","architecture":{"input_modalities":["text","image"]}},
		{"id":"recraft/recraft-v4.1-flash","name":"Recraft","architecture":{"input_modalities":["text"]}},
		{"id":"acme/no-arch","name":""},
		{"id":"Bad Id","architecture":{"input_modalities":["image"]}}]}`)
	list, err := parseAIPhotoModels(raw)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, m := range list {
		got = append(got, m.ID+"="+m.Name)
	}
	if want := "acme/no-arch=acme/no-arch,google/gemini-2.5-flash-image=Gemini Flash Image"; strings.Join(got, ",") != want {
		t.Fatalf("models %v, want %s", got, want)
	}
	if _, err := parseAIPhotoModels([]byte("not json")); err == nil {
		t.Fatal("a broken list must fail")
	}
}
