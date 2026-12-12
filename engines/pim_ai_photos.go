package engines

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"wholeops_erp/db"
)

// Ask 413: AI product photos. From a design's or an item's own photo, the
// client's AI portal (OpenRouter, on the client's own account and money)
// makes a white-background photo and creative ones (studio, worn by a model,
// festive, flat lay). One key reaches many AI makers, and the model is a
// setting, so the client can move from one AI to another without a release.
//
// Each kind of AI photo has its own slot on the design or item (499.1): a
// made photo goes straight into its slot as an Active ProductMedia on the
// client's image drive, in the kind's own folder, with no Draft and no
// Approve (499.2). Making that kind again replaces it; Remove deletes it. The
// old file is deleted from the drive and its record kept (Inactive), so the
// month's spend stays counted. The real photo stays the Main Image: an AI
// photo is Gallery or Lifestyle, never Main Image. Drafts made before 499.2
// stay on PIM › AI Drafts, where Approve files one into its slot the same way
// and Reject deletes it.
//
// The keys and settings are one encrypted channel_credentials entry
// ("ai_photos"), like the image drive's; no key is ever sent back to the
// browser. Generating always runs as a background job, because one photo
// can take longer than a web request may.

const (
	aiPhotoCredentialCode    = "ai_photos"
	aiPhotoJobType           = "ai_photos"
	aiPhotoRechargeURL       = "https://openrouter.ai/settings/credits"
	aiPhotoDefaultResolution = "1K"
	aiPhotoMaxInstructions   = 12
	aiPhotoMaxRun            = 500      // photos one run may ask for
	aiPhotoMaxResponse       = 64 << 20 // a base64 image answer
)

// openRouterBase is the portal's API; a variable so a test can stand in a
// fake portal.
var openRouterBase = "https://openrouter.ai/api/v1"

// aiPhotoRetryWait is the pause before the one retry of a busy portal.
var aiPhotoRetryWait = 5 * time.Second

// aiPhotoHTTP is the guarded outbound client (public addresses only, no
// redirects followed); a variable so a test can reach its fake portal.
var aiPhotoHTTP = newOutboundClient(3*time.Minute, false)

// aiPhotoCallRefused is the shared outside-calls gate for one portal call:
// the emergency switch, a sandbox or frozen client, the client's own Outside
// calls setting and development (loopback only) all stop it.
func aiPhotoCallRefused(tenantID, method, rawURL string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	if reason := outsideCallRefusal(schema, method, rawURL); reason != "" {
		return &ValidationError{Code: "PIM-9402", Message: "the AI portal is not called: " + reason}
	}
	return nil
}

// AIPhotoInstruction is one kind of photo: what the AI is asked for, which
// role an approved photo takes, and optionally its own model.
type AIPhotoInstruction struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Prompt string `json:"prompt"`
	Role   string `json:"role"`
	Folder string `json:"folder"` // the bucket folder this kind of photo goes to
	Model  string `json:"model,omitempty"`
	Maker  string `json:"maker,omitempty"` // "": the AI portal draws it; "cutout": Cloudflare cuts the real photo out onto white (427.1)
	On     bool   `json:"on"`
	Auto   bool   `json:"auto"` // made on a design's or item's first photo when the auto switch is on
}

// AIPhotoSettings is what the admin saves. A blank key keeps the stored one;
// ClearManagementKey removes the management key, ClearKeys both keys (a
// client leaving the portal; switching on then needs a new API key).
type AIPhotoSettings struct {
	Enabled            bool                 `json:"enabled"`
	APIKey             string               `json:"api_key,omitempty"`
	ManagementKey      string               `json:"management_key,omitempty"`
	ClearManagementKey bool                 `json:"clear_management_key,omitempty"`
	ClearKeys          bool                 `json:"clear_keys,omitempty"`
	Bucket             string               `json:"bucket"` // blank: the image drive's bucket; else a bucket of their own, same drive keys
	Model              string               `json:"model"`
	Resolution         string               `json:"resolution"`
	AutoOnUpload       bool                 `json:"auto_on_upload"`
	Rule               string               `json:"rule"`
	Instructions       []AIPhotoInstruction `json:"instructions"`
	// The Cloudflare cut-out (427.1): needed only when a cut-out instruction
	// is on. A blank token keeps the stored one; ClearKeys removes it too.
	CutoutAccountID  string `json:"cutout_account_id"`
	CutoutToken      string `json:"cutout_token,omitempty"`
	ClearCutoutToken bool   `json:"clear_cutout_token,omitempty"`
}

// AIPhotoView is the setup page's read: never a key.
type AIPhotoView struct {
	Configured       bool                 `json:"configured"`
	Enabled          bool                 `json:"enabled"`
	APIKeySet        bool                 `json:"api_key_set"`
	ManagementKeySet bool                 `json:"management_key_set"`
	Bucket           string               `json:"bucket"`
	DriveBucket      string               `json:"drive_bucket"`
	Model            string               `json:"model"`
	Resolution       string               `json:"resolution"`
	AutoOnUpload     bool                 `json:"auto_on_upload"`
	Rule             string               `json:"rule"`
	Instructions     []AIPhotoInstruction `json:"instructions"`
	DriveOn          bool                 `json:"drive_on"`
	Resolutions      []string             `json:"resolutions"`
	Roles            []string             `json:"roles"`
	RechargeURL      string               `json:"recharge_url"`
	CutoutAccountID  string               `json:"cutout_account_id"`
	CutoutTokenSet   bool                 `json:"cutout_token_set"`
}

// The standard instruction set, shipped and editable per client. Each kind has
// its own bucket folder (the owner's layout, 2026-12-01). 499.3: the jewellery
// wording tried on app's D00011 (2026-12-10) - copy the piece exactly, leave
// out hands, cards, tags and stands, a pair stays a pair, Model places it by
// type. White background and Model are on; the other kinds wait to be ticked,
// so a received design makes two photos, not five (500.1 D4).
const aiPhotoStandardRule = "Reproduce the jewellery in the reference photo exactly as it is: the same design, shape and proportions, the same metal colour and finish, " +
	"the same number, cut, size and arrangement of stones, and every engraving, filigree and pattern. Add nothing, remove nothing, redesign nothing. " +
	"Show only this one product - leave out hands, fingers, cards, tags, price labels, boxes, stands and any other product. No text, logo or watermark."

func aiPhotoStandardInstructions() []AIPhotoInstruction {
	return []AIPhotoInstruction{
		{Key: "white", Name: "White background", Role: extraImageRole, Folder: "white background", On: true, Auto: true,
			Prompt: "E-commerce catalogue photo of the jewellery on a pure white (#FFFFFF) seamless background, front view as a customer sees it in the shop; a pair of earrings stands side by side. " +
				"Soft, even studio light, crisp sparkle on every stone, true metal colour, a faint natural shadow below. Centred, filling about 75% of a square frame, everything in sharp focus."},
		{Key: "creative", Name: "Creative", Role: "Lifestyle", Folder: "Creative",
			Prompt: "Premium studio photo of the jewellery on a soft neutral backdrop with a gentle gradient, like a luxury jewellery advertisement. Warm key light, subtle reflections, sparkle on every stone; " +
				"at most one or two simple props, kept to the side and out of focus. The jewellery centred and in sharp focus, square frame."},
		{Key: "model", Name: "Model", Role: "Lifestyle", Folder: "Model", On: true,
			Prompt: "Close-up photo of the jewellery worn by an Indian woman model, placed by its type: earrings on the earlobe, a ring on a finger, a necklace or pendant at the neckline, " +
				"a bangle or bracelet on the wrist, a nose pin on the nose. At its real size. The jewellery is the sharp focus; the face cropped or softly out of focus, natural skin, " +
				"plain neutral clothing, soft daylight, clean light background. Square frame."},
		{Key: "festive", Name: "Festive", Role: "Lifestyle", Folder: "Festive",
			Prompt: "Festive Indian celebration scene with the jewellery as the hero: warm diyas, marigold petals and soft bokeh lights behind it, rich warm colours. " +
				"The jewellery in front, centred and in sharp focus, nothing covering it. Square frame."},
		{Key: "flatlay", Name: "Flat lay", Role: extraImageRole, Folder: "Flat lay",
			Prompt: "Top-down flat lay of the jewellery on a textured fabric or stone surface, with a few small matching accessories around it, none touching it. " +
				"Soft diffused daylight, the jewellery centred and in sharp focus, square frame."},
	}
}

var (
	aiPhotoKeyRe       = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,19}$`)
	aiPhotoModelRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*/[A-Za-z0-9][A-Za-z0-9._:-]*$`)
	aiPhotoResolutions = []string{"512", "768", "1K", "1.5K", "2K"}
	aiPhotoRoles       = []string{extraImageRole, "Lifestyle"} // 499.1: never Main Image
)

// aiSlotRole is the role an AI photo is filed under: never Main Image (the
// real photo keeps that), so settings saved before 499.1 with a Main Image
// kind file it as Gallery.
func aiSlotRole(role string) string {
	if role = strings.TrimSpace(role); role == "" || role == mainImageRole {
		return extraImageRole
	}
	return role
}

// --- settings -----------------------------------------------------------------

var aiPhotoCache sync.Map // tenantID -> aiPhotoCacheEntry

type aiPhotoCacheEntry struct {
	settings *AIPhotoSettings
	at       time.Time
}

// loadAIPhotos returns the tenant's saved settings, or nil when none are set.
func loadAIPhotos(tenantID string) (*AIPhotoSettings, error) {
	if v, ok := aiPhotoCache.Load(tenantID); ok {
		if e := v.(aiPhotoCacheEntry); time.Since(e.at) < time.Minute {
			return e.settings, nil
		}
	}
	exists, err := HasChannelCredential(tenantID, aiPhotoCredentialCode)
	if err != nil {
		return nil, err
	}
	var s *AIPhotoSettings
	if exists {
		f, err := getChannelCredential(tenantID, aiPhotoCredentialCode)
		if err != nil {
			return nil, err
		}
		s = &AIPhotoSettings{Enabled: f["enabled"] == "yes", APIKey: f["api_key"], ManagementKey: f["management_key"],
			Bucket: f["bucket"], Model: f["model"], Resolution: f["resolution"], AutoOnUpload: f["auto_on_upload"] == "yes", Rule: f["rule"],
			CutoutAccountID: f["cutout_account_id"], CutoutToken: f["cutout_token"]}
		_ = json.Unmarshal([]byte(f["instructions"]), &s.Instructions)
		for i := range s.Instructions {
			s.Instructions[i].Role = aiSlotRole(s.Instructions[i].Role)
		}
	}
	aiPhotoCache.Store(tenantID, aiPhotoCacheEntry{settings: s, at: time.Now()})
	return s, nil
}

func aiPhotoView(tenantID string, s *AIPhotoSettings) AIPhotoView {
	v := AIPhotoView{Resolution: aiPhotoDefaultResolution, Rule: aiPhotoStandardRule, Instructions: aiPhotoStandardInstructions(),
		Resolutions: aiPhotoResolutions, Roles: aiPhotoRoles, RechargeURL: aiPhotoRechargeURL}
	if drive, err := activeImageDrive(tenantID); err == nil && drive != nil {
		v.DriveOn, v.DriveBucket = true, drive.bucket()
	}
	if s == nil {
		return v
	}
	v.Configured, v.Enabled, v.APIKeySet, v.ManagementKeySet = true, s.Enabled, s.APIKey != "", s.ManagementKey != ""
	v.Bucket, v.Model, v.AutoOnUpload, v.Rule = s.Bucket, s.Model, s.AutoOnUpload, s.Rule
	v.CutoutAccountID, v.CutoutTokenSet = s.CutoutAccountID, s.CutoutToken != ""
	if s.Resolution != "" {
		v.Resolution = s.Resolution
	}
	if len(s.Instructions) > 0 {
		v.Instructions = s.Instructions
	}
	return v
}

// GetAIPhotos is the setup page's read.
func GetAIPhotos(tenantID string) (AIPhotoView, error) {
	s, err := loadAIPhotos(tenantID)
	if err != nil {
		return AIPhotoView{}, err
	}
	return aiPhotoView(tenantID, s), nil
}

func aiPhotoInvalid(field, msg string) error {
	return &ValidationError{Code: "PIM-9401", SubFor: field, Message: msg}
}

// mergeAIPhotos fills blank keys from the stored settings and checks and
// tidies every field.
func mergeAIPhotos(tenantID string, in AIPhotoSettings) (AIPhotoSettings, error) {
	out := AIPhotoSettings{Enabled: in.Enabled, APIKey: strings.TrimSpace(in.APIKey), ManagementKey: strings.TrimSpace(in.ManagementKey),
		Bucket: strings.ToLower(strings.TrimSpace(in.Bucket)), Model: strings.TrimSpace(in.Model), Resolution: strings.TrimSpace(in.Resolution), AutoOnUpload: in.AutoOnUpload, Rule: strings.TrimSpace(in.Rule),
		CutoutAccountID: strings.ToLower(strings.TrimSpace(in.CutoutAccountID)), CutoutToken: strings.TrimSpace(in.CutoutToken)}
	stored, err := loadAIPhotos(tenantID)
	if err != nil {
		return out, err
	}
	if stored != nil {
		if out.APIKey == "" {
			out.APIKey = stored.APIKey
		}
		if out.ManagementKey == "" {
			out.ManagementKey = stored.ManagementKey
		}
		if out.CutoutToken == "" {
			out.CutoutToken = stored.CutoutToken
		}
	}
	if in.ClearManagementKey || in.ClearKeys {
		out.ManagementKey = ""
	}
	if in.ClearCutoutToken || in.ClearKeys {
		out.CutoutToken = ""
	}
	if in.ClearKeys {
		out.APIKey = ""
	}
	if out.CutoutAccountID != "" && !cutoutAccountRe.MatchString(out.CutoutAccountID) {
		return out, aiPhotoInvalid("Cloudflare account ID", "the account ID is the 32 letters and digits shown as Account ID in the Cloudflare dashboard")
	}
	if out.Resolution == "" {
		out.Resolution = aiPhotoDefaultResolution
	}
	if !slices.Contains(aiPhotoResolutions, out.Resolution) {
		return out, aiPhotoInvalid("Size", "the size is one of "+strings.Join(aiPhotoResolutions, ", "))
	}
	if out.Bucket != "" && !imageDriveBucketRe.MatchString(out.Bucket) {
		return out, aiPhotoInvalid("Bucket", "the bucket name is 3-63 lower-case letters, digits, dots or hyphens - or blank for the image drive's bucket")
	}
	if out.Model != "" && !aiPhotoModelRe.MatchString(out.Model) {
		return out, aiPhotoInvalid("Model", "pick the model from the list - an id such as google/gemini-2.5-flash-image")
	}
	if out.Rule == "" { // blank is the standard rule: no photo is made without "keep the product exactly"
		out.Rule = aiPhotoStandardRule
	}
	if len(out.Rule) > 1000 {
		return out, aiPhotoInvalid("Rule for every photo", "the rule is at most 1000 characters")
	}
	if out.Instructions, err = tidyAIPhotoInstructions(in.Instructions); err != nil {
		return out, err
	}
	if out.Enabled {
		portal, cutout := aiPhotoNeeds(&out)
		switch {
		case portal && out.APIKey == "":
			return out, aiPhotoInvalid("API key", "the portal's API key is required")
		case portal && out.Model == "":
			return out, aiPhotoInvalid("Model", "choose the model - the one every instruction uses unless it names its own")
		case cutout && out.CutoutAccountID == "":
			return out, aiPhotoInvalid("Cloudflare account ID", "the Cloudflare account ID is required for a cut-out instruction")
		case cutout && out.CutoutToken == "":
			return out, aiPhotoInvalid("Cloudflare token", "a Cloudflare API token with Workers AI Read is required for a cut-out instruction")
		}
		on := false
		for _, i := range out.Instructions {
			if i.On && i.Folder == "" {
				return out, aiPhotoInvalid("Instructions", fmt.Sprintf("instruction %q needs its bucket folder, such as Creative", i.Name))
			}
			on = on || i.On
		}
		if !on {
			return out, aiPhotoInvalid("Instructions", "switch on at least one instruction")
		}
	}
	return out, nil
}

// aiPhotoFolders is every bucket folder a switched-on instruction writes to.
func aiPhotoFolders(s *AIPhotoSettings) []string {
	var out []string
	for _, i := range s.Instructions {
		if i.On && i.Folder != "" && !slices.Contains(out, i.Folder) {
			out = append(out, i.Folder)
		}
	}
	return out
}

func tidyAIPhotoInstructions(in []AIPhotoInstruction) ([]AIPhotoInstruction, error) {
	if len(in) == 0 {
		return aiPhotoStandardInstructions(), nil
	}
	if len(in) > aiPhotoMaxInstructions {
		return nil, aiPhotoInvalid("Instructions", fmt.Sprintf("at most %d instructions", aiPhotoMaxInstructions))
	}
	seen := map[string]bool{}
	out := make([]AIPhotoInstruction, 0, len(in))
	for _, i := range in {
		i.Key, i.Name, i.Prompt, i.Role, i.Model = strings.ToLower(strings.TrimSpace(i.Key)), strings.TrimSpace(i.Name), strings.TrimSpace(i.Prompt), aiSlotRole(i.Role), strings.TrimSpace(i.Model)
		i.Maker = strings.ToLower(strings.TrimSpace(i.Maker))
		cutout := i.Maker == aiPhotoMakerCutout
		if cutout {
			i.Model = "" // a cut-out has one model and no words to follow
		}
		folderOK := true
		if strings.TrimSpace(i.Folder) == "" {
			i.Folder = ""
		} else {
			i.Folder, folderOK = tidyImageFolder(i.Folder)
		}
		switch {
		case !folderOK:
			return nil, aiPhotoInvalid("Instructions", fmt.Sprintf("instruction %q: the folder is a bucket folder such as Creative or AI/Festive (letters, digits, spaces, . _ - ( ) and /)", i.Name))
		case !aiPhotoKeyRe.MatchString(i.Key):
			return nil, aiPhotoInvalid("Instructions", fmt.Sprintf("the short name %q is 1-20 lower-case letters, digits or hyphens - it ends the file name", i.Key))
		case seen[i.Key]:
			return nil, aiPhotoInvalid("Instructions", fmt.Sprintf("two instructions have the short name %q", i.Key))
		case i.Name == "" || len(i.Name) > 40:
			return nil, aiPhotoInvalid("Instructions", fmt.Sprintf("instruction %q needs a name of at most 40 characters", i.Key))
		case !slices.Contains(aiPhotoMakers, i.Maker):
			return nil, aiPhotoInvalid("Instructions", fmt.Sprintf("instruction %q is made by the AI portal or the Cloudflare cut-out", i.Name))
		case (!cutout && len(i.Prompt) < 10) || len(i.Prompt) > 2000:
			return nil, aiPhotoInvalid("Instructions", fmt.Sprintf("instruction %q needs what to make, 10-2000 characters", i.Name))
		case !slices.Contains(aiPhotoRoles, i.Role):
			return nil, aiPhotoInvalid("Instructions", fmt.Sprintf("instruction %q is filed as %s", i.Name, strings.Join(aiPhotoRoles, " or ")))
		case i.Model != "" && !aiPhotoModelRe.MatchString(i.Model):
			return nil, aiPhotoInvalid("Instructions", fmt.Sprintf("instruction %q names a model that is not a model id - pick it from the list", i.Name))
		}
		seen[i.Key] = true
		out = append(out, i)
	}
	return out, nil
}

// checkAIPhotos is what switching on (and Test) proves: the image drive is
// on and takes a file in every instruction's folder, the key works, and a
// management key, when given, reads the balance.
func checkAIPhotos(ctx context.Context, tenantID string, s *AIPhotoSettings) error {
	drive, err := activeImageDrive(tenantID)
	if err != nil {
		return err
	}
	if drive == nil {
		return &ValidationError{Code: "PIM-9403", Message: "switch the image drive on first (Settings › Image drive) - AI photos are saved there"}
	}
	drive = drive.inBucket(s.Bucket)
	for _, folder := range aiPhotoFolders(s) {
		if err := drive.checkFolder(folder); err != nil {
			return err
		}
	}
	portal, cutout := aiPhotoNeeds(s)
	if cutout {
		if err := checkCutout(ctx, tenantID, s); err != nil {
			return err
		}
	}
	if !portal {
		return nil
	}
	if s.APIKey == "" {
		return aiPhotoInvalid("API key", "the portal's API key is required")
	}
	if _, err := openRouterKey(ctx, tenantID, s.APIKey); err != nil {
		return aiPhotoPortalError(err)
	}
	if s.ManagementKey != "" {
		if _, _, err := openRouterCredits(ctx, tenantID, s.ManagementKey); err != nil {
			if pe := aiPhotoPortalError(err); errors.As(pe, new(*ValidationError)) {
				return &ValidationError{Code: "PIM-9405", SubFor: "Management key", Message: "the management key: " + pe.(*ValidationError).Message}
			}
			return err
		}
	}
	return nil
}

// SaveAIPhotos stores the settings. Switching on checks the drive and the
// keys first, so a client never switches on something that cannot work.
func SaveAIPhotos(ctx context.Context, tenantID string, in AIPhotoSettings) (AIPhotoView, error) {
	s, err := mergeAIPhotos(tenantID, in)
	if err != nil {
		return AIPhotoView{}, err
	}
	if s.Enabled {
		if err := checkAIPhotos(ctx, tenantID, &s); err != nil {
			return AIPhotoView{}, err
		}
	}
	instructions, err := json.Marshal(s.Instructions)
	if err != nil {
		return AIPhotoView{}, err
	}
	yes := func(b bool) string {
		if b {
			return "yes"
		}
		return "no"
	}
	if err := SaveChannelCredential(tenantID, aiPhotoCredentialCode, map[string]string{
		"enabled": yes(s.Enabled), "api_key": s.APIKey, "management_key": s.ManagementKey,
		"bucket": s.Bucket, "model": s.Model, "resolution": s.Resolution, "auto_on_upload": yes(s.AutoOnUpload), "rule": s.Rule,
		"instructions":      string(instructions),
		"cutout_account_id": s.CutoutAccountID, "cutout_token": s.CutoutToken,
	}); err != nil {
		return AIPhotoView{}, err
	}
	aiPhotoCache.Delete(tenantID)
	aiPhotoBalanceCache.Delete(tenantID)
	aiPhotoModelsCache.Delete(tenantID)
	return aiPhotoView(tenantID, &s), nil
}

// TestAIPhotos runs the switch-on checks with what the admin has typed and
// returns the balance those keys see. Nothing is saved.
func TestAIPhotos(ctx context.Context, tenantID string, in AIPhotoSettings) (AIPhotoBalance, error) {
	s, err := mergeAIPhotos(tenantID, in)
	if err != nil {
		return AIPhotoBalance{}, err
	}
	if err := checkAIPhotos(ctx, tenantID, &s); err != nil {
		return AIPhotoBalance{}, err
	}
	return aiPhotoBalanceOf(ctx, tenantID, &s), nil
}

// --- the portal -----------------------------------------------------------------

// openRouterError is a refused or failed portal call. Status 0 means the
// portal could not be reached.
type openRouterError struct {
	Status  int
	Message string
}

func (e *openRouterError) Error() string {
	return fmt.Sprintf("the AI portal answered %d: %s", e.Status, e.Message)
}

func openRouterDo(ctx context.Context, tenantID, method, apiPath, key string, body []byte) ([]byte, error) {
	return aiPortalDo(ctx, tenantID, method, openRouterBase+apiPath, key, body)
}

// aiPortalDo is the AI photos' one request to a service's API: OpenRouter,
// or Cloudflare for the cut-out (427.1). The outside-calls gate first, then
// the guarded client; a refusal comes back as an openRouterError.
func aiPortalDo(ctx context.Context, tenantID, method, rawURL, key string, body []byte) ([]byte, error) {
	if err := aiPhotoCallRefused(tenantID, method, rawURL); err != nil {
		return nil, err
	}
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, rdr)
	if err != nil {
		return nil, err
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := aiPhotoHTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &openRouterError{Status: 0, Message: "could not be reached"}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, aiPhotoMaxResponse))
	if err != nil {
		return nil, &openRouterError{Status: 0, Message: "the answer broke off"}
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error  json.RawMessage `json:"error"`
			Errors []portalRefusal `json:"errors"` // Cloudflare's API
		}
		_ = json.Unmarshal(raw, &e)
		msg := portalMessage(e.Error, e.Errors)
		if msg == "" {
			msg = resp.Status
		}
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return nil, &openRouterError{Status: resp.StatusCode, Message: msg}
	}
	return raw, nil
}

// portalMessage is a refusal's words: OpenRouter's {"error":{"message"}}, an
// {"error":"..."} string, or Cloudflare's {"errors":[{"message"}]}.
func portalMessage(errField json.RawMessage, errs []portalRefusal) string {
	var obj portalRefusal
	var text string
	if json.Unmarshal(errField, &obj) == nil {
		text = obj.Message
	} else {
		_ = json.Unmarshal(errField, &text)
	}
	if text == "" && len(errs) > 0 {
		text = errs[0].Message
	}
	return strings.TrimSpace(text)
}

type portalRefusal struct {
	Message string `json:"message"`
}

// aiPhotoPortalError turns a portal failure into words the client can act on.
func aiPhotoPortalError(err error) error {
	var oe *openRouterError
	if !errors.As(err, &oe) {
		return err
	}
	switch oe.Status {
	case http.StatusPaymentRequired:
		return &ValidationError{Code: "PIM-9406", Message: "the AI portal's balance is used up - recharge it, then try again"}
	case http.StatusUnauthorized, http.StatusForbidden:
		return &ValidationError{Code: "PIM-9405", Message: "the AI portal refused the key: " + oe.Message}
	case 0:
		return &ValidationError{Code: "PIM-9407", Message: "the AI portal " + oe.Message + " - try again in a minute"}
	}
	return &ValidationError{Code: "PIM-9407", Message: fmt.Sprintf("the AI portal could not make the photo (%d): %s", oe.Status, oe.Message)}
}

// aiPhotoRetryable: busy or briefly down, worth one more try. A refused key
// or an empty balance is not.
func aiPhotoRetryable(err error) bool {
	var oe *openRouterError
	if !errors.As(err, &oe) {
		return false
	}
	switch oe.Status {
	case 0, http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

type openRouterKeyInfo struct {
	Limit          *float64 `json:"limit"`
	LimitRemaining *float64 `json:"limit_remaining"`
	Usage          float64  `json:"usage"`
}

func openRouterKey(ctx context.Context, tenantID, key string) (openRouterKeyInfo, error) {
	var out struct {
		Data openRouterKeyInfo `json:"data"`
	}
	raw, err := openRouterDo(ctx, tenantID, http.MethodGet, "/key", key, nil)
	if err != nil {
		return out.Data, err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out.Data, &openRouterError{Status: 200, Message: "an answer the ERP does not understand"}
	}
	return out.Data, nil
}

// openRouterCredits is the account's money: bought and spent (a management
// key, or a plain key with no spend limit of its own).
func openRouterCredits(ctx context.Context, tenantID, managementKey string) (total, used float64, err error) {
	var out struct {
		Data struct {
			TotalCredits float64 `json:"total_credits"`
			TotalUsage   float64 `json:"total_usage"`
		} `json:"data"`
	}
	raw, err := openRouterDo(ctx, tenantID, http.MethodGet, "/credits", managementKey, nil)
	if err != nil {
		return 0, 0, err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return 0, 0, &openRouterError{Status: 200, Message: "an answer the ERP does not understand"}
	}
	return out.Data.TotalCredits, out.Data.TotalUsage, nil
}

// AIPhotoModel is one image model the portal offers.
type AIPhotoModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var aiPhotoModelsCache sync.Map // tenantID -> aiPhotoModelsEntry

type aiPhotoModelsEntry struct {
	list []AIPhotoModel
	at   time.Time
}

// AIPhotoModels is the portal's list of image models as this client's key
// sees it, kept ten minutes per client.
func AIPhotoModels(ctx context.Context, tenantID string) ([]AIPhotoModel, error) {
	if v, ok := aiPhotoModelsCache.Load(tenantID); ok {
		if e := v.(aiPhotoModelsEntry); time.Since(e.at) < 10*time.Minute {
			return e.list, nil
		}
	}
	key := ""
	if s, err := loadAIPhotos(tenantID); err == nil && s != nil {
		key = s.APIKey
	}
	raw, err := openRouterDo(ctx, tenantID, http.MethodGet, "/images/models", key, nil)
	if err != nil {
		return nil, aiPhotoPortalError(err)
	}
	list, err := parseAIPhotoModels(raw)
	if err != nil {
		return nil, err
	}
	aiPhotoModelsCache.Store(tenantID, aiPhotoModelsEntry{list: list, at: time.Now()})
	return list, nil
}

// parseAIPhotoModels reads the portal's model list. A photo is always made
// from the item's own photo, so a model that cannot take an image in is left
// out (431.3); one whose inputs the portal does not say is kept.
func parseAIPhotoModels(raw []byte) ([]AIPhotoModel, error) {
	var out struct {
		Data []struct {
			AIPhotoModel
			Architecture struct {
				InputModalities []string `json:"input_modalities"`
			} `json:"architecture"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, &ValidationError{Code: "PIM-9407", Message: "the AI portal's model list could not be read"}
	}
	list := []AIPhotoModel{}
	for _, d := range out.Data {
		m, in := d.AIPhotoModel, d.Architecture.InputModalities
		if !aiPhotoModelRe.MatchString(m.ID) || (len(in) > 0 && !containsFold(in, "image")) {
			continue
		}
		if m.Name == "" {
			m.Name = m.ID
		}
		list = append(list, m)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	return list, nil
}

// --- balance and usage -----------------------------------------------------------

// AIPhotoBalance is the portal's money as the ERP sees it. Known is false
// when it cannot be read; Error then says why, and the page still works.
type AIPhotoBalance struct {
	Known       bool    `json:"known"`
	Source      string  `json:"source,omitempty"` // "account" (management key) or "key" (the key's own limit)
	BalanceUSD  float64 `json:"balance_usd"`
	UsedUSD     float64 `json:"used_usd"`
	AvgCostUSD  float64 `json:"avg_cost_usd,omitempty"`
	ImagesLeft  int     `json:"images_left"`
	Error       string  `json:"error,omitempty"`
	RechargeURL string  `json:"recharge_url"`
	At          string  `json:"at"`
}

var aiPhotoBalanceCache sync.Map // tenantID -> aiPhotoBalanceEntry

type aiPhotoBalanceEntry struct {
	b  AIPhotoBalance
	at time.Time
}

func aiPhotoBalanceOf(ctx context.Context, tenantID string, s *AIPhotoSettings) AIPhotoBalance {
	b := AIPhotoBalance{RechargeURL: aiPhotoRechargeURL, At: time.Now().UTC().Format(time.RFC3339)}
	if s.ManagementKey != "" {
		total, used, err := openRouterCredits(ctx, tenantID, s.ManagementKey)
		if err == nil {
			b.Known, b.Source, b.BalanceUSD, b.UsedUSD = true, "account", math.Max(total-used, 0), used
		} else {
			b.Error = aiPhotoPortalError(err).Error()
		}
	} else if s.APIKey != "" {
		info, err := openRouterKey(ctx, tenantID, s.APIKey)
		switch {
		case err != nil:
			b.Error = aiPhotoPortalError(err).Error()
		case info.LimitRemaining != nil:
			b.Known, b.Source, b.BalanceUSD, b.UsedUSD = true, "key", math.Max(*info.LimitRemaining, 0), info.Usage
		default:
			// No spend limit on the key: the portal gives a plain key its
			// account's credits too (checked on the real portal, 417.1).
			if total, used, err := openRouterCredits(ctx, tenantID, s.APIKey); err == nil {
				b.Known, b.Source, b.BalanceUSD, b.UsedUSD = true, "account", math.Max(total-used, 0), used
			} else {
				b.UsedUSD = info.Usage
				b.Error = "add the management key to see the balance"
			}
		}
	}
	if avg := aiPhotoAverageCost(tenantID); avg > 0 {
		b.AvgCostUSD = avg
		if b.Known {
			b.ImagesLeft = int(b.BalanceUSD / avg)
		}
	}
	return b
}

// AIPhotoBalanceFor is the balance, read from the portal at most once a minute.
func AIPhotoBalanceFor(ctx context.Context, tenantID string, refresh bool) (AIPhotoBalance, error) {
	if v, ok := aiPhotoBalanceCache.Load(tenantID); ok && !refresh {
		if e := v.(aiPhotoBalanceEntry); time.Since(e.at) < time.Minute {
			return e.b, nil
		}
	}
	s, err := loadAIPhotos(tenantID)
	if err != nil {
		return AIPhotoBalance{}, err
	}
	if s == nil {
		return AIPhotoBalance{RechargeURL: aiPhotoRechargeURL, Error: "AI photos are not set up"}, nil
	}
	b := aiPhotoBalanceOf(ctx, tenantID, s)
	aiPhotoBalanceCache.Store(tenantID, aiPhotoBalanceEntry{b: b, at: time.Now()})
	return b, nil
}

// aiPhotoAverageCost is what one AI photo has cost lately (the last 50 with
// a cost), for "about N photos left".
func aiPhotoAverageCost(tenantID string) float64 {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return 0
	}
	var avg sql.NullFloat64
	// 481.1c: photos paid for and never saved count too.
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT AVG(cost) FROM (SELECT cost FROM (
		SELECT (data->>'ai_cost_usd')::float8 AS cost, created_at FROM %[1]s.documents
		WHERE doctype = 'ProductMedia' AND data->>'ai_generated' = 'Yes' AND COALESCE(data->>'ai_cost_usd', '') <> ''
			AND (data->>'ai_cost_usd')::float8 > 0 AND COALESCE(data->>'ai_maker', '') = ''
		UNION ALL
		SELECT cost_usd, created_at FROM %[1]s.ai_photo_attempts WHERE %[2]s AND cost_usd > 0 AND maker = ''
		) c ORDER BY created_at DESC LIMIT 50) recent`, schema, aiAttemptUnsavedSQL)).Scan(&avg)
	return avg.Float64
}

// AIPhotoUsage is one month of AI photos: how many, what became of them,
// tokens and money.
type AIPhotoUsage struct {
	Month     string  `json:"month"`
	Images    int     `json:"images"`
	Drafts    int     `json:"drafts"`
	Approved  int     `json:"approved"`
	Rejected  int     `json:"rejected"`
	TokensIn  int64   `json:"tokens_in"`
	TokensOut int64   `json:"tokens_out"`
	Tokens    int64   `json:"tokens"`
	CostUSD   float64 `json:"cost_usd"`
	Unsaved   int     `json:"unsaved"` // paid, no draft (481.1c): in the tokens and cost
	Unknown   int     `json:"unknown"` // cut off; may have been paid (481.1c)
}

// AIPhotoUsageFor is a month's usage (the IST month, "2006-01"; blank is this month).
func AIPhotoUsageFor(tenantID, month string) (AIPhotoUsage, error) {
	if month == "" {
		month = SaaSUsagePeriod(time.Now())
	}
	u := AIPhotoUsage{Month: month}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return u, err
	}
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*), COUNT(*) FILTER (WHERE status = 'Draft'), COUNT(*) FILTER (WHERE status = 'Rejected'),
			COALESCE(SUM(COALESCE(NULLIF(data->>'ai_tokens_in', '')::float8, 0)), 0)::bigint,
			COALESCE(SUM(COALESCE(NULLIF(data->>'ai_tokens_out', '')::float8, 0)), 0)::bigint,
			COALESCE(SUM(COALESCE(NULLIF(data->>'ai_tokens', '')::float8, 0)), 0)::bigint,
			COALESCE(SUM(COALESCE(NULLIF(data->>'ai_cost_usd', '')::float8, 0)), 0)
		FROM %s.documents WHERE doctype = 'ProductMedia' AND data->>'ai_generated' = 'Yes' AND data->>'ai_month' = $1`, schema), month).
		Scan(&u.Images, &u.Drafts, &u.Rejected, &u.TokensIn, &u.TokensOut, &u.Tokens, &u.CostUSD)
	u.Approved = u.Images - u.Drafts - u.Rejected
	if err != nil {
		return u, err
	}
	// 481.1c: a photo paid for and never saved still cost money.
	var in, out, all int64
	var cost float64
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FILTER (WHERE %[2]s), COUNT(*) FILTER (WHERE %[3]s OR status = 'Retried'),
			COALESCE(SUM(tokens_in) FILTER (WHERE %[2]s), 0), COALESCE(SUM(tokens_out) FILTER (WHERE %[2]s), 0),
			COALESCE(SUM(tokens) FILTER (WHERE %[2]s), 0), COALESCE(SUM(cost_usd) FILTER (WHERE %[2]s), 0)
		FROM %[1]s.ai_photo_attempts WHERE month = $1`, schema, aiAttemptUnsavedSQL, aiAttemptUnknownSQL), month).
		Scan(&u.Unsaved, &u.Unknown, &in, &out, &all, &cost)
	u.TokensIn, u.TokensOut, u.Tokens, u.CostUSD = u.TokensIn+in, u.TokensOut+out, u.Tokens+all, u.CostUSD+cost
	return u, err
}

// AIPhotoStatus is what PIM shows: whether AI photos are on, the instructions
// to pick from, the balance, this month's usage and the last run. Off, it is
// only Enabled false, and every AI button and tile stays hidden.
type AIPhotoStatus struct {
	Enabled      bool                 `json:"enabled"`
	DriveOn      bool                 `json:"drive_on"`
	Instructions []AIPhotoInstruction `json:"instructions,omitempty"`
	Balance      *AIPhotoBalance      `json:"balance,omitempty"`
	Usage        *AIPhotoUsage        `json:"usage,omitempty"`
	Unknown      []AIPhotoUnknown     `json:"unknown,omitempty"` // 481.1c: Make warns before these
	Waiting      int                  `json:"waiting"`
	LastRun      *AIPhotoRunView      `json:"last_run,omitempty"`
	RechargeURL  string               `json:"recharge_url,omitempty"`
}

// GetAIPhotoStatus is PIM's read; withBalance asks the portal (cached a minute).
func GetAIPhotoStatus(ctx context.Context, tenantID string, withBalance bool) (AIPhotoStatus, error) {
	var st AIPhotoStatus
	s, err := loadAIPhotos(tenantID)
	if err != nil || s == nil || !s.Enabled {
		return st, err
	}
	st.Enabled, st.RechargeURL = true, aiPhotoRechargeURL
	if drive, err := activeImageDrive(tenantID); err == nil && drive != nil {
		st.DriveOn = true
	}
	for _, i := range s.Instructions {
		if i.On {
			i.Prompt = "" // the page needs the name, not the words
			st.Instructions = append(st.Instructions, i)
		}
	}
	u, err := AIPhotoUsageFor(tenantID, "")
	if err != nil {
		return st, err
	}
	st.Usage = &u
	if withBalance {
		b, err := AIPhotoBalanceFor(ctx, tenantID, false)
		if err != nil {
			return st, err
		}
		st.Balance = &b
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return st, err
	}
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.documents WHERE doctype = 'ProductMedia' AND status = 'Draft' AND data->>'ai_generated' = 'Yes'`, schema)).Scan(&st.Waiting); err != nil {
		return st, err
	}
	if st.Unknown, err = aiPhotoUnknowns(schema); err != nil {
		return st, err
	}
	if st.LastRun, err = lastAIPhotoRun(schema); err != nil {
		return st, err
	}
	return st, nil
}

// --- making a photo -------------------------------------------------------------

// AIPhotoRunOwner is a design (ProductFamily) or an item to make photos for.
type AIPhotoRunOwner struct {
	Doctype string `json:"doctype"`
	Code    string `json:"code"`
}

// aiPhotoSource is the photo the AI works from: the one asked for, else the
// owner's own (not AI-made) main photo, else any photo of it.
func aiPhotoSource(tenantID, code, mediaID string) ([]byte, string, string, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, "", "", err
	}
	if mediaID == "" {
		err = db.DB.QueryRow(fmt.Sprintf(`SELECT id FROM %s.documents
			WHERE doctype = 'ProductMedia' AND data->>'item' = $1 AND status = 'Active' AND deleted_at IS NULL AND COALESCE(data->>'file_type', '') LIKE 'image/%%'
			ORDER BY COALESCE(data->>'ai_generated', '') = 'Yes', COALESCE(data->>'media_role', '') <> 'Main Image', id LIMIT 1`, schema), code).Scan(&mediaID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, "", "", &ValidationError{Code: "PIM-9404", Message: fmt.Sprintf("%s has no photo yet - add one, then make AI photos from it", code)}
		} else if err != nil {
			return nil, "", "", err
		}
	} else {
		data, err := activeMediaRecord(tenantID, mediaID)
		if err != nil || strField(data, "item") != code || !strings.HasPrefix(strField(data, "file_type"), "image/") {
			return nil, "", "", &ValidationError{Code: "PIM-9404", Message: fmt.Sprintf("that photo is not one of %s's photos", code)}
		}
	}
	b, fileType, _, err := ReadMediaFile(tenantID, mediaID)
	if err != nil {
		return nil, "", "", err
	}
	return b, fileType, mediaID, nil
}

// openRouterImage is one made photo and what it cost.
type openRouterImage struct {
	Bytes     []byte
	TokensIn  int64
	TokensOut int64
	Tokens    int64
	CostUSD   float64
	HasCost   bool
}

// openRouterGenerate asks the portal for one photo from the reference, with
// one retry of a busy portal (a failed generation is not billed).
func openRouterGenerate(ctx context.Context, tenantID string, s *AIPhotoSettings, model, prompt string, ref []byte, refType string) (openRouterImage, error) {
	var out openRouterImage
	body, err := json.Marshal(map[string]interface{}{
		"model":  model,
		"prompt": prompt,
		"input_references": []map[string]interface{}{{"type": "image_url",
			"image_url": map[string]string{"url": "data:" + refType + ";base64," + base64.StdEncoding.EncodeToString(ref)}}},
		"aspect_ratio": "1:1",
		"resolution":   firstNonEmpty(s.Resolution, aiPhotoDefaultResolution),
	})
	if err != nil {
		return out, err
	}
	raw, err := openRouterDo(ctx, tenantID, http.MethodPost, "/images", s.APIKey, body)
	if err != nil && aiPhotoRetryable(err) {
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case <-time.After(aiPhotoRetryWait):
		}
		raw, err = openRouterDo(ctx, tenantID, http.MethodPost, "/images", s.APIKey, body)
	}
	if err != nil {
		return out, aiPhotoPortalError(err)
	}
	var res struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
			URL     string `json:"url"`
		} `json:"data"`
		Usage struct {
			PromptTokens     int64    `json:"prompt_tokens"`
			CompletionTokens int64    `json:"completion_tokens"`
			TotalTokens      int64    `json:"total_tokens"`
			Cost             *float64 `json:"cost"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &res); err != nil || len(res.Data) == 0 {
		return out, &ValidationError{Code: "PIM-9407", Message: "the AI portal answered without a photo - try again or choose another model"}
	}
	out.TokensIn, out.TokensOut, out.Tokens = res.Usage.PromptTokens, res.Usage.CompletionTokens, res.Usage.TotalTokens
	if res.Usage.Cost != nil {
		out.CostUSD, out.HasCost = *res.Usage.Cost, true
	}
	switch d := res.Data[0]; {
	case d.B64JSON != "":
		if out.Bytes, err = base64.StdEncoding.DecodeString(d.B64JSON); err != nil {
			return out, &ValidationError{Code: "PIM-9407", Message: "the AI portal's photo could not be read"}
		}
	case d.URL != "":
		if out.Bytes, err = aiPhotoFetch(ctx, tenantID, d.URL); err != nil {
			return out, err
		}
	default:
		return out, &ValidationError{Code: "PIM-9407", Message: "the AI portal answered without a photo - try again or choose another model"}
	}
	return out, nil
}

// aiPhotoFetch downloads a photo the portal handed back as a link.
func aiPhotoFetch(ctx context.Context, tenantID, link string) ([]byte, error) {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "https" && !(u.Scheme == "http" && loopbackURL(link))) {
		return nil, &ValidationError{Code: "PIM-9407", Message: "the AI portal's photo link is not an https address"}
	}
	if err := aiPhotoCallRefused(tenantID, http.MethodGet, link); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	resp, err := aiPhotoHTTP.Do(req)
	if err != nil {
		return nil, &ValidationError{Code: "PIM-9407", Message: "the AI portal's photo could not be downloaded"}
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, &ValidationError{Code: "PIM-9407", Message: "the AI portal's photo could not be downloaded: " + resp.Status}
	}
	return io.ReadAll(io.LimitReader(resp.Body, imageDriveMaxObject))
}

// generateAIPhoto makes one photo for an owner with one instruction and
// saves it as a Draft on the drive. A refused call saves nothing. The call
// is written down first (481.1c): a photo that was paid and could not be
// saved waits for the next Make, which saves it without calling again.
func generateAIPhoto(ctx context.Context, tenantID, userID, jobID string, s *AIPhotoSettings, drive *s3Client, owner AIPhotoRunOwner, in AIPhotoInstruction, sourceMediaID string) (*ProductMediaAsset, error) {
	ref, refType, sourceID, err := aiPhotoSource(tenantID, owner.Code, sourceMediaID)
	if err != nil {
		return nil, err
	}
	if in.Folder == "" { // before the portal is paid, not after
		return nil, aiPhotoInvalid("Instructions", fmt.Sprintf("instruction %q has no bucket folder - set it under PIM › AI photos", in.Name))
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	model := firstNonEmpty(in.Model, s.Model)
	if in.Maker == aiPhotoMakerCutout {
		model = cutoutModel
	}
	att, err := beginAIPhotoAttempt(schema, jobID, userID, owner, in, sourceID, model)
	if err != nil {
		return nil, err
	}
	var img openRouterImage
	month := SaaSUsagePeriod(time.Now())
	if att.resume != nil {
		img, model, month = *att.resume, firstNonEmpty(att.model, model), firstNonEmpty(att.month, month)
	} else {
		if in.Maker == aiPhotoMakerCutout {
			img, err = cutoutPhoto(ctx, tenantID, s, ref, refType)
		} else {
			prompt := in.Prompt
			if s.Rule != "" {
				prompt += "\n\n" + s.Rule
			}
			img, err = openRouterGenerate(ctx, tenantID, s, model, prompt, ref, refType)
		}
		if err != nil {
			att.callFailed(ctx.Err() != nil, img, err)
			LogAuditEvent(tenantID, userID, "AI_PHOTO", "FAILED", fmt.Sprintf("%s %s with %s: %v", owner.Code, in.Key, model, err))
			return nil, err
		}
		img.Bytes = aiPhotoCompact(img.Bytes) // a high-quality JPEG, not the portal's large PNG (478.2)
		if err := att.paid(img); err != nil {
			return nil, err
		}
	}
	fileType := http.DetectContentType(img.Bytes[:min(len(img.Bytes), 512)])
	ext := mimeExtension(fileType)
	if _, err := validateMediaFile("ai"+ext, img.Bytes); err != nil {
		att.unsaved(true, err)
		LogAuditEvent(tenantID, userID, "AI_PHOTO", "FAILED", fmt.Sprintf("%s %s with %s: the photo was refused: %v", owner.Code, in.Key, model, err))
		return nil, &ValidationError{Code: "PIM-9407", Message: "the AI portal's photo is not a usable image: " + err.Error()}
	}
	fileType = allowedMediaExtensions[ext]
	asset, err := saveAIPhoto(tenantID, userID, jobID, schema, s, drive, owner, in, sourceID, model, month, fileType, ext, img, att)
	if err != nil {
		att.unsaved(false, err) // paid: the photo waits for the next Make
		LogAuditEvent(tenantID, userID, "AI_PHOTO", "FAILED", fmt.Sprintf("%s %s with %s: paid, not saved: %v", owner.Code, in.Key, model, err))
		return nil, err
	}
	return asset, nil
}

// saveAIPhoto puts a made photo on the drive and files it in its kind's slot
// (499.1, 499.2), marking its attempt saved in the same transaction. The
// kind's earlier photo is retired once the new one is in, so a failed save
// never leaves the slot empty.
func saveAIPhoto(tenantID, userID, jobID, schema string, s *AIPhotoSettings, drive *s3Client, owner AIPhotoRunOwner, in AIPhotoInstruction, sourceID, model, month, fileType, ext string, img openRouterImage, att *aiPhotoAttempt) (*ProductMediaAsset, error) {
	ownBucket := ""
	if b := drive.inBucket(s.Bucket); b != drive {
		ownBucket, drive = s.Bucket, b
	}
	unlock := lockOwnerPhotos(tenantID, owner.Code)
	defer unlock()
	// <folder>/<ID>/<ID>.jpg, then <ID>-2.jpg..., as an uploaded photo is named.
	base := safeMediaPathPart(owner.Code)
	key, err := nextPhotoKey(tenantID, owner.Code, in.Folder+"/"+base+"/", base, ext)
	if err != nil {
		return nil, err
	}
	if err := drive.put(key, img.Bytes, fileType); err != nil {
		return nil, err
	}
	thumb, thumbOK := generateThumbnail(img.Bytes, fileType, GetSettingInt(tenantID, "pim.thumbnail_max_dim"))
	hasThumb := "No"
	if thumbOK && drive.put(mediaDerivedKey(key, "thumb"), thumb, "image/jpeg") == nil {
		hasThumb = "Yes"
	}
	checksum := checksumOf(img.Bytes)
	mediaID := generateMediaID(owner.Code, "ai-"+in.Key, checksum)
	role := aiSlotRole(in.Role)
	version, err := nextMediaVersion(tenantID, owner.Code, role)
	if err != nil {
		return nil, err
	}
	data := map[string]interface{}{
		"id": mediaID, "code": mediaID, "item": owner.Code, "owner_doctype": owner.Doctype,
		"media_role": role, "file_path": "", "file_type": fileType, "checksum": checksum,
		"version_no": version, "sort_order": 0, "status": "Active", "alt_text": "", "expiry_date": "",
		"has_thumbnail": hasThumb, "tags": "AI",
		"storage": "drive", "object_key": key, "drive_bucket": drive.bucket(),
		"ai_generated": "Yes", "ai_instruction": in.Key, "ai_instruction_name": in.Name, "ai_model": model,
		"ai_source_media": sourceID, "ai_job": jobID, "ai_made_by": userID, "ai_made_at": time.Now().UTC().Format(time.RFC3339),
		"ai_month":     month,
		"ai_tokens_in": img.TokensIn, "ai_tokens_out": img.TokensOut, "ai_tokens": img.Tokens,
	}
	if img.HasCost {
		data["ai_cost_usd"] = img.CostUSD
	}
	if in.Maker != "" {
		data["ai_maker"] = in.Maker // paid on Cloudflare, so left out of the portal's "photos left"
	}
	if ownBucket != "" {
		data["object_bucket"] = ownBucket // every read of this photo goes to that bucket (driveForMedia)
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by)
		VALUES ($1, 'ProductMedia', $2, 'Active', $3) ON CONFLICT (id) DO NOTHING`, schema), mediaID, raw, userID); err != nil {
		return nil, err
	}
	if err := att.savedTx(tx, mediaID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	LogAuditEvent(tenantID, userID, "AI_PHOTO", "MADE", fmt.Sprintf("%s %s with %s, %d tokens, cost %.4f USD", owner.Code, in.Key, model, img.Tokens, img.CostUSD))
	retireOtherAIPhotos(tenantID, userID, owner.Code, in.Key, mediaID)
	return &ProductMediaAsset{ID: mediaID, Item: owner.Code, MediaRole: role, FileType: fileType, Checksum: checksum,
		VersionNo: version, Status: "Active", HasThumbnail: hasThumb == "Yes", Tags: "AI", AIKind: in.Key}, nil
}

// retireOtherAIPhotos empties a kind's slot of every photo but keep: each
// one's file is deleted from the drive and its record kept Inactive, so the
// spend stays counted. Logged, never returned: the new photo is already in.
func retireOtherAIPhotos(tenantID, userID, code, kind, keep string) {
	list, err := ListMediaForItem(tenantID, code)
	if err != nil {
		LogSystemError(tenantID, "", "WARN", "AIPhotoSlot", fmt.Sprintf("%s %s: the earlier photo could not be read: %v", code, kind, err), "")
		return
	}
	for _, m := range list {
		if m.AIKind != kind || m.ID == keep {
			continue
		}
		if err := retireAIPhoto(tenantID, m.ID); err != nil {
			LogSystemError(tenantID, "", "WARN", "AIPhotoSlot", fmt.Sprintf("%s %s: the earlier photo %s stays: %v", code, kind, m.ID, err), "")
			continue
		}
		LogAuditEvent(tenantID, userID, "AI_PHOTO", "REPLACED", fmt.Sprintf("%s %s: %s replaced by %s", code, kind, m.ID, keep))
	}
}

// retireAIPhoto takes an Active AI photo out of its slot: the file (and its
// thumbnail) leave the drive, the record stays Inactive.
func retireAIPhoto(tenantID, mediaID string) error {
	data, err := activeMediaRecord(tenantID, mediaID)
	if err != nil {
		return err
	}
	if mediaOnDrive(data) {
		drive, err := driveForMedia(tenantID, data)
		if err != nil {
			return err
		}
		key := strField(data, "object_key")
		if err := drive.delete(key); err != nil {
			return err
		}
		if strField(data, "has_thumbnail") == "Yes" {
			_ = drive.delete(mediaDerivedKey(key, "thumb"))
		}
	}
	return DeactivateMedia(tenantID, mediaID)
}

// --- runs -----------------------------------------------------------------------

func init() {
	RegisterJobHandler(aiPhotoJobType, runAIPhotoJob)
	SetJobMaxRuntime(aiPhotoJobType, 6*time.Hour)
}

// AIPhotoRunFailure is a photo a run could not make.
type AIPhotoRunFailure struct {
	Code        string `json:"code"`
	Instruction string `json:"instruction"`
	Reason      string `json:"reason"`
}

// AIPhotoRunView is a run's state and outcome.
type AIPhotoRunView struct {
	JobID    string              `json:"job_id"`
	Status   string              `json:"status"`
	Running  bool                `json:"running"`
	Percent  int                 `json:"percent"`
	Made     int                 `json:"made"`
	Skipped  int                 `json:"skipped"`
	Failed   int                 `json:"failed"`
	Stopped  string              `json:"stopped,omitempty"`
	Failures []AIPhotoRunFailure `json:"failures,omitempty"`
}

type aiPhotoRunPayload struct {
	TenantID      string            `json:"tenant_id"`
	Owners        []AIPhotoRunOwner `json:"owners"`
	Instructions  []string          `json:"instructions"`
	SourceMediaID string            `json:"source_media_id,omitempty"`
	Bulk          bool              `json:"bulk"`
}

// StartAIPhotoRun queues photos for one or more designs and items, with the
// chosen instructions. A run for many (bulk) waits for an earlier bulk run.
func StartAIPhotoRun(tenantID, userID string, owners []AIPhotoRunOwner, instructionKeys []string, sourceMediaID string) (string, error) {
	s, err := loadAIPhotos(tenantID)
	if err != nil {
		return "", err
	}
	if s == nil || !s.Enabled {
		return "", &ValidationError{Code: "PIM-9402", Message: "AI photos are switched off - an admin switches them on under PIM › AI photos"}
	}
	if drive, err := activeImageDrive(tenantID); err != nil {
		return "", err
	} else if drive == nil {
		return "", &ValidationError{Code: "PIM-9403", Message: "switch the image drive on first (Settings › Image drive) - AI photos are saved there"}
	}
	p := aiPhotoRunPayload{TenantID: tenantID, SourceMediaID: strings.TrimSpace(sourceMediaID)}
	seen := map[string]bool{}
	for _, o := range owners {
		doctype, err := ImageOwnerDoctype(o.Doctype)
		if err != nil {
			return "", err
		}
		code, err := ownerRecordCode(tenantID, doctype, strings.TrimSpace(o.Code))
		if err != nil {
			return "", err
		}
		if !seen[code] {
			seen[code] = true
			p.Owners = append(p.Owners, AIPhotoRunOwner{Doctype: doctype, Code: code})
		}
	}
	if len(p.Owners) == 0 {
		return "", aiPhotoInvalid("Designs and items", "choose at least one design or item")
	}
	for _, k := range instructionKeys {
		k = strings.TrimSpace(k)
		i := slices.IndexFunc(s.Instructions, func(x AIPhotoInstruction) bool { return x.Key == k && x.On })
		if i < 0 {
			return "", aiPhotoInvalid("Instructions", fmt.Sprintf("there is no instruction %q switched on", k))
		}
		if !slices.Contains(p.Instructions, k) {
			p.Instructions = append(p.Instructions, k)
		}
	}
	if len(p.Instructions) == 0 {
		return "", aiPhotoInvalid("Instructions", "choose at least one instruction")
	}
	if n := len(p.Owners) * len(p.Instructions); n > aiPhotoMaxRun {
		return "", aiPhotoInvalid("Designs and items", fmt.Sprintf("one run makes at most %d photos, this asks for %d - choose fewer", aiPhotoMaxRun, n))
	}
	if p.SourceMediaID != "" && len(p.Owners) != 1 {
		return "", aiPhotoInvalid("Photo", "a chosen photo works for one design or item at a time")
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", err
	}
	if p.Bulk = len(p.Owners) > 1; p.Bulk {
		var active string
		err := db.DB.QueryRow(fmt.Sprintf(`SELECT id FROM %s.async_jobs WHERE job_type = $1 AND status IN ('Pending', 'Leased') AND payload->>'bulk' = 'true' LIMIT 1`, schema), aiPhotoJobType).Scan(&active)
		if err == nil {
			return "", &ValidationError{Code: "PIM-9409", Message: "an AI photo run for many designs and items is still going"}
		} else if err != sql.ErrNoRows {
			return "", err
		}
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	var payload map[string]interface{}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", err
	}
	return EnqueueJobContext(WithJobActor(context.Background(), userID), tenantID, aiPhotoJobType, payload,
		fmt.Sprintf("%s:%d", aiPhotoJobType, time.Now().UnixNano()))
}

func runAIPhotoJob(ctx context.Context, schema string, job Job) (map[string]interface{}, error) {
	var p aiPhotoRunPayload
	raw, err := json.Marshal(job.Payload)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	res, err := runAIPhotos(ctx, p, job.ID, job.Actor, func(done, total int) { _ = ReportJobProgress(schema, job.ID, int64(done), int64(total)) })
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"made": res.Made, "skipped": res.Skipped, "failed": res.Failed, "stopped": res.Stopped, "failures": res.Failures}, nil
}

// runAIPhotos makes a run's photos. One photo's failure is recorded and the
// run goes on; an empty balance or a refused key stops it (every next photo
// would fail the same way). A photo this run already made is skipped, so a
// retried job never pays twice.
func runAIPhotos(ctx context.Context, p aiPhotoRunPayload, jobID, userID string, progress func(done, total int)) (AIPhotoRunView, error) {
	var res AIPhotoRunView
	s, err := loadAIPhotos(p.TenantID)
	if err != nil {
		return res, err
	}
	if s == nil || !s.Enabled {
		res.Stopped = "AI photos were switched off"
		return res, nil
	}
	drive, err := activeImageDrive(p.TenantID)
	if err != nil {
		return res, err
	}
	if drive == nil {
		res.Stopped = "the image drive was switched off"
		return res, nil
	}
	schema, err := db.GetTenantSchema(p.TenantID)
	if err != nil {
		return res, err
	}
	total, done := len(p.Owners)*len(p.Instructions), 0
	fail := func(code, instr string, err error) {
		res.Failed++
		if len(res.Failures) < 100 {
			res.Failures = append(res.Failures, AIPhotoRunFailure{Code: code, Instruction: instr, Reason: err.Error()})
		}
	}
	for _, owner := range p.Owners {
		for _, k := range p.Instructions {
			if err := ctx.Err(); err != nil {
				return res, err
			}
			done++
			i := slices.IndexFunc(s.Instructions, func(x AIPhotoInstruction) bool { return x.Key == k })
			if i < 0 || !s.Instructions[i].On {
				fail(owner.Code, k, fmt.Errorf("the instruction was switched off"))
				continue
			}
			var made int
			if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.documents WHERE doctype = 'ProductMedia' AND data->>'ai_job' = $1 AND data->>'item' = $2 AND data->>'ai_instruction' = $3`, schema),
				jobID, owner.Code, k).Scan(&made); err != nil {
				return res, err
			}
			if made > 0 {
				res.Skipped++
			} else if _, err := generateAIPhoto(ctx, p.TenantID, userID, jobID, s, drive, owner, s.Instructions[i], p.SourceMediaID); err != nil {
				if ctx.Err() != nil {
					return res, ctx.Err()
				}
				fail(owner.Code, k, err)
				var ve *ValidationError
				if errors.As(err, &ve) && (ve.Code == "PIM-9406" || ve.Code == "PIM-9405" || ve.Code == "PIM-9402") {
					res.Stopped = ve.Message
					return res, nil
				}
			} else {
				res.Made++
			}
			if progress != nil {
				progress(done, total)
			}
		}
	}
	aiPhotoBalanceCache.Delete(p.TenantID)
	return res, nil
}

func lastAIPhotoRun(schema string) (*AIPhotoRunView, error) {
	var v AIPhotoRunView
	var result sql.NullString
	err := db.DB.QueryRow(fmt.Sprintf(`SELECT id, status, progress_pct, result::text FROM %s.async_jobs WHERE job_type = $1 ORDER BY created_at DESC LIMIT 1`, schema),
		aiPhotoJobType).Scan(&v.JobID, &v.Status, &v.Percent, &result)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	v.Running = v.Status == "Pending" || v.Status == "Leased"
	if result.Valid {
		_ = json.Unmarshal([]byte(result.String), &v)
	}
	return &v, nil
}

// AIPhotoRun is one run's state, for the page that started it.
func AIPhotoRun(tenantID, jobID string) (*AIPhotoRunView, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	var v AIPhotoRunView
	var result sql.NullString
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT id, status, progress_pct, result::text FROM %s.async_jobs WHERE job_type = $1 AND id = $2`, schema),
		aiPhotoJobType, jobID).Scan(&v.JobID, &v.Status, &v.Percent, &result)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, &ValidationError{Code: "GLOBAL-0004", Message: "that AI photo run was not found"}
	} else if err != nil {
		return nil, err
	}
	v.Running = v.Status == "Pending" || v.Status == "Leased"
	if result.Valid {
		_ = json.Unmarshal([]byte(result.String), &v)
	}
	return &v, nil
}

// queueAIPhotosOnFirstUpload: with the auto switch on, a design's or item's
// first photo queues the instructions marked auto. It never fails the upload.
func queueAIPhotosOnFirstUpload(tenantID, userID, ownerDoctype, code string) {
	s, err := loadAIPhotos(tenantID)
	if err != nil || s == nil || !s.Enabled || !s.AutoOnUpload {
		return
	}
	var keys []string
	for _, i := range s.Instructions {
		if i.On && i.Auto {
			keys = append(keys, i.Key)
		}
	}
	if len(keys) == 0 {
		return
	}
	if _, err := StartAIPhotoRun(tenantID, userID, []AIPhotoRunOwner{{Doctype: ownerDoctype, Code: code}}, keys, ""); err != nil {
		LogAuditEvent(tenantID, userID, "AI_PHOTO", "AUTO_SKIPPED", fmt.Sprintf("%s: %v", code, err))
	}
}

// --- drafts: list, read, approve, reject ---------------------------------------

// AIPhotoDraft is an AI photo waiting for approval.
type AIPhotoDraft struct {
	ID              string  `json:"id"`
	Item            string  `json:"item"`
	OwnerDoctype    string  `json:"owner_doctype"`
	MediaRole       string  `json:"media_role"`
	Instruction     string  `json:"instruction"`
	InstructionName string  `json:"instruction_name"`
	Model           string  `json:"model"`
	CostUSD         float64 `json:"cost_usd"`
	MadeAt          string  `json:"made_at"`
	HasThumbnail    bool    `json:"has_thumbnail"`
}

// ListAIPhotoDrafts is the AI photos waiting for approval: one design's or
// item's (code), or every one, newest first.
func ListAIPhotoDrafts(tenantID, code string, limit int) ([]AIPhotoDraft, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	q := fmt.Sprintf(`SELECT id, data FROM %s.documents WHERE doctype = 'ProductMedia' AND status = 'Draft' AND data->>'ai_generated' = 'Yes' AND deleted_at IS NULL`, schema)
	args := []interface{}{}
	if code = strings.TrimSpace(code); code != "" {
		q += ` AND data->>'item' = $1`
		args = append(args, code)
	}
	q += fmt.Sprintf(` ORDER BY created_at DESC, id LIMIT %d`, limit)
	rows, err := db.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AIPhotoDraft{}
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		var d map[string]interface{}
		if json.Unmarshal([]byte(raw), &d) != nil {
			continue
		}
		cost, _ := d["ai_cost_usd"].(float64)
		out = append(out, AIPhotoDraft{ID: id, Item: strField(d, "item"), OwnerDoctype: firstNonEmpty(strField(d, "owner_doctype"), "Item"),
			MediaRole: strField(d, "media_role"), Instruction: strField(d, "ai_instruction"), InstructionName: strField(d, "ai_instruction_name"),
			Model: strField(d, "ai_model"), CostUSD: cost, MadeAt: strField(d, "ai_made_at"), HasThumbnail: strField(d, "has_thumbnail") == "Yes"})
	}
	return out, rows.Err()
}

// aiDraftRecord loads an AI photo still waiting for approval.
func aiDraftRecord(tenantID, mediaID string) (map[string]interface{}, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	var raw, status string
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT data, status FROM %s.documents WHERE doctype = 'ProductMedia' AND id = $1 AND deleted_at IS NULL`, schema), mediaID).Scan(&raw, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, &ValidationError{Code: "GLOBAL-0004", Message: "that AI photo was not found"}
	} else if err != nil {
		return nil, err
	}
	var data map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return nil, err
	}
	if strField(data, "ai_generated") != "Yes" || status != "Draft" {
		return nil, &ValidationError{Code: "PIM-9408", Message: "this AI photo is not waiting for approval - it was approved or rejected already"}
	}
	return data, nil
}

// AIPhotoDraftOwner is the design or item a waiting AI photo belongs to.
func AIPhotoDraftOwner(tenantID, mediaID string) (doctype, code string, err error) {
	data, err := aiDraftRecord(tenantID, mediaID)
	if err != nil {
		return "", "", err
	}
	return firstNonEmpty(strField(data, "owner_doctype"), "Item"), strField(data, "item"), nil
}

// ReadAIPhotoDraft is a waiting AI photo's file or thumbnail, for review.
func ReadAIPhotoDraft(tenantID, mediaID string, thumb bool) ([]byte, string, error) {
	data, err := aiDraftRecord(tenantID, mediaID)
	if err != nil {
		return nil, "", err
	}
	drive, err := driveForMedia(tenantID, data)
	if err != nil {
		return nil, "", err
	}
	key := strField(data, "object_key")
	if thumb && strField(data, "has_thumbnail") == "Yes" {
		b, err := drive.get(mediaDerivedKey(key, "thumb"))
		return b, "image/jpeg", err
	}
	b, err := drive.get(key)
	return b, strField(data, "file_type"), err
}

func updateAIPhoto(tenantID, mediaID, status string, data map[string]interface{}) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	data["status"] = status
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	res, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = $1, status = $2, updated_at = CURRENT_TIMESTAMP
		WHERE doctype = 'ProductMedia' AND id = $3 AND status = 'Draft'`, schema), raw, status, mediaID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return &ValidationError{Code: "PIM-9408", Message: "this AI photo is not waiting for approval - it was approved or rejected already"}
	}
	return nil
}

// ApproveAIPhoto files a draft made before 499.2 in its kind's slot, as a new
// photo is: never the Main Image, and the kind's earlier photo is retired.
func ApproveAIPhoto(tenantID, userID, mediaID string) (*ProductMediaAsset, error) {
	_, code, err := AIPhotoDraftOwner(tenantID, mediaID)
	if err != nil {
		return nil, err
	}
	unlock := lockOwnerPhotos(tenantID, code)
	defer unlock()
	data, err := aiDraftRecord(tenantID, mediaID)
	if err != nil {
		return nil, err
	}
	role := aiSlotRole(strField(data, "media_role"))
	version, err := nextMediaVersion(tenantID, code, role)
	if err != nil {
		return nil, err
	}
	data["media_role"] = role
	data["version_no"] = version
	data["ai_approved_by"] = userID
	data["ai_approved_at"] = time.Now().UTC().Format(time.RFC3339)
	if err := updateAIPhoto(tenantID, mediaID, "Active", data); err != nil {
		return nil, err
	}
	kind := strField(data, "ai_instruction")
	LogAuditEvent(tenantID, userID, "AI_PHOTO", "APPROVED", fmt.Sprintf("%s %s as %s", code, kind, role))
	retireOtherAIPhotos(tenantID, userID, code, kind, mediaID)
	return &ProductMediaAsset{ID: mediaID, Item: code, MediaRole: role, FileType: strField(data, "file_type"), Checksum: strField(data, "checksum"),
		VersionNo: version, Status: "Active", HasThumbnail: strField(data, "has_thumbnail") == "Yes", Tags: "AI", AIKind: kind}, nil
}

// RejectAIPhoto deletes a waiting AI photo's file from the drive. The record
// stays, marked Rejected, so the month's spend is still counted.
func RejectAIPhoto(tenantID, userID, mediaID string) error {
	data, err := aiDraftRecord(tenantID, mediaID)
	if err != nil {
		return err
	}
	drive, err := driveForMedia(tenantID, data)
	if err != nil {
		return err
	}
	key := strField(data, "object_key")
	if err := drive.delete(key); err != nil {
		return err
	}
	if strField(data, "has_thumbnail") == "Yes" {
		_ = drive.delete(mediaDerivedKey(key, "thumb"))
	}
	data["has_thumbnail"] = "No"
	data["ai_rejected_by"] = userID
	data["ai_rejected_at"] = time.Now().UTC().Format(time.RFC3339)
	if err := updateAIPhoto(tenantID, mediaID, "Rejected", data); err != nil {
		return err
	}
	LogAuditEvent(tenantID, userID, "AI_PHOTO", "REJECTED", fmt.Sprintf("%s %s", strField(data, "item"), strField(data, "ai_instruction")))
	return nil
}
