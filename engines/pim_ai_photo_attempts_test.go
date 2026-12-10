package engines

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"wholeops_erp/db"
)

// 481.1c: a paid AI photo is never lost and never paid for twice. The portal
// was paid and then the drive or the database failed, and the photo and its
// cost were gone; the next Make paid again. Now the call is written down
// first, the photo waits with it until saved, the next Make saves it without
// a call, a call cut off part-way is Outcome unknown and never made again by
// itself, and a month's usage counts what was paid.
func TestAIPhotoPaidNeverLostOrPaidTwice(t *testing.T) {
	db.InitDB(testConnStr())
	schema, err := db.GetTenantSchema("default")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	items := []string{"AIP481-A", "AIP481-B", "AIP481-C", "AIP481-D", "AIP481-E"}
	cleanup := func() {
		_, _ = db.DB.Exec("DELETE FROM " + schema + ".documents WHERE doctype = 'Item' AND id LIKE 'AIP481-%'")
		_, _ = db.DB.Exec("DELETE FROM " + schema + ".documents WHERE doctype = 'ProductMedia' AND data->>'item' LIKE 'AIP481-%'")
		_, _ = db.DB.Exec("DELETE FROM " + schema + ".ai_photo_attempts WHERE item LIKE 'AIP481-%'")
		clearAIPhotos(schema)
		clearImageDrive(t, schema)
	}
	cleanup()
	defer cleanup()

	wasBase, wasHTTP, wasWait := openRouterBase, aiPhotoHTTP, aiPhotoRetryWait
	defer func() { openRouterBase, aiPhotoHTTP, aiPhotoRetryWait = wasBase, wasHTTP, wasWait }()
	photoX, photoY := tinyTestJPEG(t, 64, 64), tinyTestJPEG(t, 66, 64)
	portal := &fakeOpenRouter{mode: "ok", img: photoX}
	setPhoto := func(b []byte) { portal.mu.Lock(); portal.img = b; portal.mu.Unlock() }
	var hold atomic.Bool
	arrived, released := make(chan struct{}, 1), make(chan struct{})
	defer func() {
		select {
		case <-released:
		default:
			close(released)
		}
	}()
	portalSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/images" && hold.Load() { // the server stops while the call is out
			_, _ = io.Copy(io.Discard, r.Body)
			arrived <- struct{}{}
			select { // the client gave up; the test lets the handler end
			case <-r.Context().Done():
			case <-released:
			}
			return
		}
		portal.ServeHTTP(w, r)
	}))
	defer portalSrv.Close()
	openRouterBase, aiPhotoHTTP, aiPhotoRetryWait = portalSrv.URL, portalSrv.Client(), 0

	defer allowPrivateImageDrive()()
	var refusePut atomic.Bool
	bucket := newFakeS3("erp-images", "AKTEST481", "secret-481")
	driveSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && refusePut.Load() { // the drive fails after the portal is paid
			s3XMLError(w, http.StatusForbidden, "AccessDenied")
			return
		}
		bucket.ServeHTTP(w, r)
	}))
	defer driveSrv.Close()
	if _, err := SaveImageDrive("default", ImageDriveSettings{Enabled: true, Endpoint: driveSrv.URL, Bucket: "erp-images", DesignFolder: "Image/Design Image", CombinationFolder: "Image/Combination Image",
		AccessKeyID: "AKTEST481", SecretAccessKey: "secret-481"}); err != nil {
		t.Fatalf("save drive: %v", err)
	}
	if _, err := SaveAIPhotos(ctx, "default", AIPhotoSettings{Enabled: true, APIKey: "sk-or-good", Model: aiTestModel}); err != nil {
		t.Fatalf("switch on: %v", err)
	}
	for i, id := range items {
		raw, _ := json.Marshal(map[string]interface{}{"code": id, "name": "AI photo test " + id})
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, 'Item', $2, 'Active', 'system')", id, raw); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
		if _, err := SaveOwnerImage("default", "Item", id, "system", tinyTestJPEG(t, 90+i, 80), "source.jpg", false); err != nil {
			t.Fatalf("source photo %s: %v", id, err)
		}
	}
	run := func(c context.Context, code, job string) (AIPhotoRunView, error) {
		t.Helper()
		return runAIPhotos(c, aiPhotoRunPayload{TenantID: "default", Owners: []AIPhotoRunOwner{{Doctype: "Item", Code: code}}, Instructions: []string{"white"}}, job, "system", nil)
	}
	type attempt struct {
		status   string
		hasPhoto bool
		cost     sql.NullFloat64
		media    string
	}
	attempts := func(code string) []attempt {
		t.Helper()
		rows, err := db.DB.Query("SELECT status, photo IS NOT NULL, cost_usd, media_id FROM "+schema+".ai_photo_attempts WHERE item = $1 ORDER BY id", code)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []attempt
		for rows.Next() {
			var a attempt
			if err := rows.Scan(&a.status, &a.hasPhoto, &a.cost, &a.media); err != nil {
				t.Fatal(err)
			}
			out = append(out, a)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	drafts := func(code string) (n int, cost float64) {
		t.Helper()
		if err := db.DB.QueryRow("SELECT COUNT(*), COALESCE(SUM((data->>'ai_cost_usd')::float8), 0) FROM "+schema+".documents WHERE doctype = 'ProductMedia' AND data->>'ai_generated' = 'Yes' AND data->>'item' = $1", code).Scan(&n, &cost); err != nil {
			t.Fatal(err)
		}
		return n, cost
	}
	usage := func() AIPhotoUsage {
		t.Helper()
		u, err := AIPhotoUsageFor("default", "")
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	before := usage()

	// A: paid, then the drive refuses the save. The photo and its cost stay
	// with the attempt, and the month's usage counts them.
	refusePut.Store(true)
	if res, err := run(ctx, "AIP481-A", "AIP481-JOB-A1"); err != nil || res.Failed != 1 || res.Made != 0 {
		t.Fatalf("a save the drive refuses: %+v %v", res, err)
	}
	refusePut.Store(false)
	if a := attempts("AIP481-A"); len(a) != 1 || a[0].status != aiAttemptPaid || !a[0].hasPhoto || !near(a[0].cost.Float64, 0.039) {
		t.Fatalf("paid and not saved: %+v", a)
	}
	if u := usage(); u.Unsaved != before.Unsaved+1 || u.Images != before.Images || !near(u.CostUSD, before.CostUSD+0.039) {
		t.Fatalf("usage counts the paid photo: before %+v, now %+v", before, u)
	}
	// The next Make saves that photo without calling the portal again; its
	// cost moves to the draft and is counted once.
	calls := portal.photoCalls()
	if res, err := run(ctx, "AIP481-A", "AIP481-JOB-A2"); err != nil || res.Made != 1 || res.Failed != 0 {
		t.Fatalf("the next Make: %+v %v", res, err)
	}
	if portal.photoCalls() != calls {
		t.Fatal("the next Make paid the portal again for a photo it already had")
	}
	if a := attempts("AIP481-A"); len(a) != 1 || a[0].status != aiAttemptSaved || a[0].hasPhoto || a[0].media == "" {
		t.Fatalf("saved: %+v", a)
	}
	if n, cost := drafts("AIP481-A"); n != 1 || !near(cost, 0.039) {
		t.Fatalf("one draft carrying the cost, got %d at %.4f", n, cost)
	}
	if u := usage(); u.Unsaved != before.Unsaved || u.Images != before.Images+1 || !near(u.CostUSD, before.CostUSD+0.039) {
		t.Fatalf("usage after the save: before %+v, now %+v", before, u)
	}

	// B: the server stopped while the call was out (its job left the attempt
	// Calling). The retried job does not call again: Outcome unknown.
	if _, err := db.DB.Exec("INSERT INTO "+schema+".ai_photo_attempts (job_id, item, owner_doctype, instruction, status, month) VALUES ('AIP481-JOB-B1', 'AIP481-B', 'Item', 'white', 'Calling', $1)", SaaSUsagePeriod(time.Now())); err != nil {
		t.Fatal(err)
	}
	calls = portal.photoCalls()
	for i := 0; i < 2; i++ {
		res, err := run(ctx, "AIP481-B", "AIP481-JOB-B1")
		if err != nil || res.Failed != 1 || len(res.Failures) != 1 || !strings.HasPrefix(res.Failures[0].Reason, "Outcome unknown - check the portal's usage") {
			t.Fatalf("the retried job, pass %d: %+v %v", i+1, res, err)
		}
	}
	if portal.photoCalls() != calls {
		t.Fatal("a call whose outcome is unknown was made again by itself")
	}
	if a := attempts("AIP481-B"); len(a) != 1 || a[0].status != aiAttemptUnknown {
		t.Fatalf("unknown: %+v", a)
	}
	st, err := GetAIPhotoStatus(ctx, "default", false)
	if err != nil || !hasUnknown(st.Unknown, "AIP481-B") {
		t.Fatalf("the page lists it, to warn before Make: %+v %v", st.Unknown, err)
	}
	if u := usage(); u.Unknown != before.Unknown+1 {
		t.Fatalf("usage counts the unknown one: before %+v, now %+v", before, u)
	}
	// A person makes it again (the page warned): one call, and it leaves the list.
	if res, err := run(ctx, "AIP481-B", "AIP481-JOB-B2"); err != nil || res.Made != 1 || portal.photoCalls() != calls+1 {
		t.Fatalf("made again by hand: %+v %v", res, err)
	}
	if a := attempts("AIP481-B"); len(a) != 2 || a[0].status != aiAttemptRetried || a[1].status != aiAttemptSaved {
		t.Fatalf("retried: %+v", a)
	}
	if st, _ = GetAIPhotoStatus(ctx, "default", false); hasUnknown(st.Unknown, "AIP481-B") {
		t.Fatalf("still warned after it was made again: %+v", st.Unknown)
	}

	// D: the run is stopped while the call is out. It may have been paid:
	// Unknown, and the job's retry does not call.
	hold.Store(true)
	cut, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { _, err := run(cut, "AIP481-D", "AIP481-JOB-D1"); done <- err }()
	<-arrived
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("a run stopped mid-call: %v", err)
	}
	hold.Store(false)
	close(released)
	calls = portal.photoCalls()
	if res, err := run(ctx, "AIP481-D", "AIP481-JOB-D1"); err != nil || res.Failed != 1 || portal.photoCalls() != calls {
		t.Fatalf("the stopped run's retry: %+v %v", res, err)
	}
	if a := attempts("AIP481-D"); len(a) != 1 || a[0].status != aiAttemptUnknown {
		t.Fatalf("cut off: %+v", a)
	}

	// E: paid, but what came back is not a photo. Lost, counted in the
	// month's cost, and the job's retry does not pay again.
	setPhoto([]byte("not a photo at all"))
	if res, err := run(ctx, "AIP481-E", "AIP481-JOB-E1"); err != nil || res.Failed != 1 {
		t.Fatalf("an unusable photo: %+v %v", res, err)
	}
	calls = portal.photoCalls()
	if res, err := run(ctx, "AIP481-E", "AIP481-JOB-E1"); err != nil || res.Failed != 1 || portal.photoCalls() != calls {
		t.Fatalf("the retry after a lost photo: %+v %v", res, err)
	}
	if a := attempts("AIP481-E"); len(a) != 1 || a[0].status != aiAttemptLost || a[0].hasPhoto || !near(a[0].cost.Float64, 0.039) {
		t.Fatalf("lost: %+v", a)
	}

	// C: a paid photo waits; two Makes start at once. One saves the waiting
	// photo, the other makes a new one: one new call, two drafts, nothing
	// saved twice and nothing left waiting.
	setPhoto(photoX)
	refusePut.Store(true)
	if res, err := run(ctx, "AIP481-C", "AIP481-JOB-C1"); err != nil || res.Failed != 1 {
		t.Fatalf("C paid, not saved: %+v %v", res, err)
	}
	refusePut.Store(false)
	setPhoto(photoY)
	calls = portal.photoCalls()
	var wg sync.WaitGroup
	for _, job := range []string{"AIP481-JOB-C2", "AIP481-JOB-C3"} {
		wg.Add(1)
		go func(job string) {
			defer wg.Done()
			if res, err := run(ctx, "AIP481-C", job); err != nil || res.Made != 1 {
				t.Errorf("Make %s: %+v %v", job, res, err)
			}
		}(job)
	}
	wg.Wait()
	if got := portal.photoCalls() - calls; got != 1 {
		t.Fatalf("two Makes with one paid photo waiting called the portal %d times, want 1", got)
	}
	a := attempts("AIP481-C")
	if len(a) != 2 || a[0].status != aiAttemptSaved || a[1].status != aiAttemptSaved || a[0].media == a[1].media {
		t.Fatalf("two Makes at once: %+v", a)
	}
	if n, cost := drafts("AIP481-C"); n != 2 || !near(cost, 2*0.039) {
		t.Fatalf("two drafts, each paid once: %d at %.4f", n, cost)
	}

	// Reconciled: the month's cost grew by exactly what the portal charged
	// (every call that answered, 0.039 each); nothing is left waiting.
	charged := float64(portal.photoCalls()) * 0.039
	u := usage()
	if !near(u.CostUSD-before.CostUSD, charged) || u.Unsaved != before.Unsaved+1 /* E, lost */ {
		t.Fatalf("the month's cost grew by %.4f, the portal charged %.4f (%+v)", u.CostUSD-before.CostUSD, charged, u)
	}
}

func hasUnknown(list []AIPhotoUnknown, code string) bool {
	for _, u := range list {
		if u.Code == code && u.Instruction == "white" {
			return true
		}
	}
	return false
}
