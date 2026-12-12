package engines

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"wholeops_erp/db"
)

// Ask 427 (item 427.1): the white photo cut out of the real photo by
// Cloudflare Workers AI. A fake Cloudflare stands in for the API and for the
// link it answers with.

const cutoutTestAccount = "0123456789abcdef0123456789abcdef"

// fakeCloudflare answers the model list and the background-removal run.
// mode "broke" refuses a run for want of credit, "refused" refuses the token
// on a run.
type fakeCloudflare struct {
	mu    sync.Mutex
	mode  string
	calls int
	last  map[string]interface{}
	cut   []byte // the cut-out PNG the link serves
	self  string // the fake's own address, for the link
}

func (f *fakeCloudflare) setMode(m string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mode = m
}

func (f *fakeCloudflare) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/files/cut.png" {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(f.cut)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	fail := func(status int, msg string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"success": false, "errors": []map[string]interface{}{{"code": 10000, "message": msg}}})
	}
	prefix := "/accounts/" + cutoutTestAccount + "/ai/"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		fail(http.StatusNotFound, "Could not route to "+r.URL.Path)
		return
	}
	if r.Header.Get("Authorization") != "Bearer cf-good" || (f.mode == "refused" && r.Method == http.MethodPost) {
		fail(http.StatusUnauthorized, "Authentication error")
		return
	}
	switch strings.TrimPrefix(r.URL.Path, prefix) {
	case "models/search":
		_, _ = w.Write([]byte(`{"success":true,"result":[{"name":"bria/rmbg-3.0"}]}`))
	case "run":
		f.calls++
		f.last = nil
		_ = json.NewDecoder(r.Body).Decode(&f.last)
		if f.mode == "broke" {
			fail(http.StatusPaymentRequired, "Insufficient credits for this request")
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"id": "run-1", "state": "completed", "provider": "bria", "model": cutoutModel,
			"result": map[string]interface{}{"image": f.self + "/files/cut.png"},
		})
	default:
		fail(http.StatusNotFound, "No route")
	}
}

// testCutoutPNG is a 100 × 80 see-through picture with an opaque red
// 40 × 40 square at (30, 20): the product as the cut-out leaves it.
func testCutoutPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 100, 80))
	for y := 20; y < 60; y++ {
		for x := 30; x < 70; x++ {
			img.Set(x, y, color.NRGBA{R: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAIPhotosCloudflareCutout(t *testing.T) {
	db.InitDB(testConnStr())
	schema, err := db.GetTenantSchema("default")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	item := "AIP427-ITEM"
	cleanup := func() {
		_, _ = db.DB.Exec("DELETE FROM "+schema+".documents WHERE id = $1", item)
		_, _ = db.DB.Exec("DELETE FROM " + schema + ".documents WHERE doctype = 'ProductMedia' AND data->>'item' LIKE 'AIP427-%'")
		clearAIPhotos(schema)
		clearImageDrive(t, schema)
	}
	cleanup()
	defer cleanup()

	wasBase, wasHTTP, wasWait := cloudflareAPIBase, aiPhotoHTTP, aiPhotoRetryWait
	defer func() { cloudflareAPIBase, aiPhotoHTTP, aiPhotoRetryWait = wasBase, wasHTTP, wasWait }()
	cf := &fakeCloudflare{mode: "ok", cut: testCutoutPNG(t)}
	cfSrv := httptest.NewServer(cf)
	defer cfSrv.Close()
	cf.self = cfSrv.URL
	cloudflareAPIBase, aiPhotoHTTP, aiPhotoRetryWait = cfSrv.URL, cfSrv.Client(), 0

	defer allowPrivateImageDrive()()
	drive := newFakeS3("erp-images", "AKTEST427", "secret-427")
	driveSrv := httptest.NewServer(fakeBuckets{"erp-images": drive})
	defer driveSrv.Close()
	if _, err := SaveImageDrive("default", ImageDriveSettings{Enabled: true, Endpoint: driveSrv.URL, Bucket: "erp-images", DesignFolder: "Image/Design Image", CombinationFolder: "Image/Combination Image",
		AccessKeyID: "AKTEST427", SecretAccessKey: "secret-427"}); err != nil {
		t.Fatalf("save drive: %v", err)
	}
	raw, _ := json.Marshal(map[string]interface{}{"code": item, "name": "Cut-out test"})
	if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, 'Item', $2, 'Active', 'system')", item, raw); err != nil {
		t.Fatalf("insert item: %v", err)
	}
	if _, err := SaveOwnerImage("default", "Item", item, "system", tinyTestJPEG(t, 120, 90), "source.jpg", false); err != nil {
		t.Fatalf("source photo: %v", err)
	}

	// Only the white instruction, made by the cut-out: no OpenRouter key or
	// model is needed.
	instructions := aiPhotoStandardInstructions()
	for i := range instructions {
		instructions[i].On = instructions[i].Key == "white"
	}
	instructions[0].Maker, instructions[0].Model = aiPhotoMakerCutout, "google/ignored-model"
	on := AIPhotoSettings{Enabled: true, Instructions: instructions, CutoutAccountID: cutoutTestAccount, CutoutToken: "cf-good"}

	bad := on
	bad.CutoutToken = ""
	_, err = SaveAIPhotos(ctx, "default", bad)
	wantAIPhotoCode(t, "no token", err, "PIM-9401")
	bad = on
	bad.CutoutAccountID = "my-account"
	_, err = SaveAIPhotos(ctx, "default", bad)
	wantAIPhotoCode(t, "bad account ID", err, "PIM-9401")
	bad = on
	bad.CutoutToken = "cf-bad"
	_, err = SaveAIPhotos(ctx, "default", bad)
	wantAIPhotoCode(t, "refused token", err, "PIM-9405")
	bad = on
	bad.Instructions = append([]AIPhotoInstruction(nil), instructions...)
	bad.Instructions[0].Maker = "photoshop"
	_, err = SaveAIPhotos(ctx, "default", bad)
	wantAIPhotoCode(t, "unknown maker", err, "PIM-9401")
	bad = on
	bad.Instructions = append([]AIPhotoInstruction(nil), instructions...)
	bad.Instructions[1].On = true // an OpenRouter instruction needs the portal's key
	_, err = SaveAIPhotos(ctx, "default", bad)
	wantAIPhotoCode(t, "portal instruction without its key", err, "PIM-9401")

	// A cut-out needs no words: a blank prompt is fine.
	blank := on
	blank.Instructions = append([]AIPhotoInstruction(nil), instructions...)
	blank.Instructions[0].Prompt = ""
	view, err := SaveAIPhotos(ctx, "default", blank)
	if err != nil {
		t.Fatalf("switch on with the cut-out only: %v", err)
	}
	if raw, _ := json.Marshal(view); bytes.Contains(raw, []byte("cf-good")) {
		t.Fatal("the setup page's read must never carry the Cloudflare token")
	}
	if !view.CutoutTokenSet || view.CutoutAccountID != cutoutTestAccount || view.APIKeySet || view.Instructions[0].Maker != aiPhotoMakerCutout || view.Instructions[0].Model != "" {
		t.Fatalf("saved view: %+v", view)
	}
	// A blank token keeps the stored one.
	keep := on
	keep.CutoutToken = ""
	if view, err = SaveAIPhotos(ctx, "default", keep); err != nil || !view.CutoutTokenSet {
		t.Fatalf("save with a blank token must keep the stored one: %+v %v", view, err)
	}

	// The run: one photo, the cut-out laid on white in a square.
	p := aiPhotoRunPayload{TenantID: "default", Owners: []AIPhotoRunOwner{{Doctype: "Item", Code: item}}, Instructions: []string{"white"}}
	res, err := runAIPhotos(ctx, p, "AIP427-JOB1", "system", nil)
	if err != nil || res.Made != 1 || res.Failed != 0 || res.Stopped != "" {
		t.Fatalf("run: %+v %v", res, err)
	}
	if cf.last["model"] != cutoutModel || !strings.HasPrefix(stringAt(cf.last, "input", "image"), "data:image/jpeg;base64,") {
		t.Fatalf("Cloudflare was not sent the model and the source photo: %v", cf.last)
	}
	// 499.1/499.2: the cut-out goes straight into the white slot - Active, filed
	// as Gallery, never the Main Image - with the cut-out model and its price.
	list, err := ListMediaForItem("default", item)
	if err != nil {
		t.Fatal(err)
	}
	var d ProductMediaAsset
	for _, m := range list {
		if m.AIKind == "white" {
			d = m
		}
	}
	var cost float64
	var model string
	_ = db.DB.QueryRow("SELECT COALESCE((data->>'ai_cost_usd')::float8, 0), COALESCE(data->>'ai_model', '') FROM "+schema+".documents WHERE id = $1", d.ID).Scan(&cost, &model)
	if d.ID == "" || d.Status != "Active" || d.MediaRole != extraImageRole || model != cutoutModel || cost != cutoutListPriceUSD {
		t.Fatalf("the cut-out must fill the white slot with its model and price: %+v %q %v", d, model, cost)
	}
	b, fileType, _, err := ReadMediaFile("default", d.ID)
	if err != nil || fileType != "image/jpeg" {
		t.Fatalf("read the photo: %s %v", fileType, err)
	}
	pic, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("the photo is not a JPEG: %v", err)
	}
	if got := pic.Bounds(); got.Dx() != 50 || got.Dy() != 50 {
		t.Fatalf("a 40-pixel product filling 80%% of a square is 50 × 50, got %v", got)
	}
	if r, g, bl, _ := pic.At(1, 1).RGBA(); r>>8 < 245 || g>>8 < 245 || bl>>8 < 245 {
		t.Fatalf("the corner must be white, got %d %d %d", r>>8, g>>8, bl>>8)
	}
	if r, g, _, _ := pic.At(25, 25).RGBA(); r>>8 < 180 || g>>8 > 60 {
		t.Fatalf("the product must sit in the middle, got %d %d", r>>8, g>>8)
	}
	// The portal's "photos left" never counts a Cloudflare price.
	if avg := aiPhotoAverageCost("default"); avg == cutoutListPriceUSD {
		t.Fatal("the cut-out's cost must not set the portal's average photo cost")
	}

	// No credit on Cloudflare stops the run; so does a refused token.
	cf.setMode("broke")
	if res, err = runAIPhotos(ctx, p, "AIP427-JOB2", "system", nil); err != nil || res.Stopped == "" || res.Made != 0 ||
		!strings.Contains(res.Failures[0].Reason, "Cloudflare's credit") {
		t.Fatalf("no credit must stop the run: %+v %v", res, err)
	}
	cf.setMode("refused")
	if res, err = runAIPhotos(ctx, p, "AIP427-JOB3", "system", nil); err != nil || res.Stopped == "" || !strings.Contains(res.Stopped, "Workers AI") {
		t.Fatalf("a refused token must stop the run: %+v %v", res, err)
	}
	cf.setMode("ok")

	// Removing the token while the cut-out is on is refused; with every
	// instruction made by the portal it is not needed.
	drop := on
	drop.CutoutToken, drop.ClearCutoutToken = "", true
	_, err = SaveAIPhotos(ctx, "default", drop)
	wantAIPhotoCode(t, "cut-out on without a token", err, "PIM-9401")
}

func TestCutoutOnWhiteRefusesAnEmptyCutout(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 20, 20))); err != nil {
		t.Fatal(err)
	}
	_, err := cutoutOnWhite(buf.Bytes())
	wantAIPhotoCode(t, "an empty cut-out", err, "PIM-9407")
	_, err = cutoutOnWhite([]byte("not a picture"))
	wantAIPhotoCode(t, "not a picture", err, "PIM-9407")
}

// TestAIPhotoCompact (ask 478, item 478.2): the portal's PNG is saved as a
// smaller JPEG of the same pixel size, with see-through parts white; a JPEG,
// a PNG too small to shrink and an unreadable answer are kept as they came.
func TestAIPhotoCompact(t *testing.T) {
	rng := rand.New(rand.NewPCG(478, 2))
	img := image.NewNRGBA(image.Rect(0, 0, 320, 240))
	for y := 0; y < 240; y++ {
		for x := 60; x < 320; x++ { // the left 60 columns stay see-through
			n := uint8(rng.IntN(24))
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(150+x/4) + n, G: uint8(y/2) + n, B: 90 + n, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	in := buf.Bytes()
	out := aiPhotoCompact(in)
	if kind := http.DetectContentType(out); kind != "image/jpeg" || len(out) >= len(in) {
		t.Fatalf("want a smaller JPEG, got %s of %d bytes from a %d-byte PNG", kind, len(out), len(in))
	}
	t.Logf("PNG %d bytes, JPEG %d bytes", len(in), len(out))
	got, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if got.Bounds() != img.Bounds() {
		t.Fatalf("want the same size %v, got %v", img.Bounds(), got.Bounds())
	}
	if r, g, b, _ := got.At(20, 120).RGBA(); r>>8 < 245 || g>>8 < 245 || b>>8 < 245 {
		t.Fatalf("a see-through part should be white, got %d %d %d", r>>8, g>>8, b>>8)
	}

	var tiny bytes.Buffer
	if err := png.Encode(&tiny, image.NewNRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{
		"a JPEG": tinyTestJPEG(t, 64, 64), "a tiny PNG": tiny.Bytes(), "not a picture": []byte("not a picture"),
	} {
		if !bytes.Equal(aiPhotoCompact(b), b) {
			t.Fatalf("%s should be kept as it came", name)
		}
	}
}

// stringAt reads a string two levels into a decoded JSON object.
func stringAt(m map[string]interface{}, outer, inner string) string {
	o, _ := m[outer].(map[string]interface{})
	s, _ := o[inner].(string)
	return s
}
