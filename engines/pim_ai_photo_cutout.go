package engines

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Ask 427 (item 427.1): a white catalogue photo made by cutting the product
// out of its real photo, not by drawing a new one, so the product stays
// exactly as photographed. An AI photo instruction whose Maker is "cutout"
// sends the source photo to Cloudflare Workers AI's background remover
// (Bria RMBG 3.0) on the client's own Cloudflare account, and lays the
// cut-out on white here: trimmed to the product, centred, filling 80% of a
// square. The result is the same AI Draft an OpenRouter photo is, so
// approve and reject work the same.
//
// The client's Cloudflare account has no domain, so Cloudflare Images'
// free segment transform cannot run there (owner, 2026-12-02); Workers AI
// needs only the account ID and an API token with Account › Workers AI ›
// Read, and bills the account's Cloudflare credits. Off until an admin sets
// an instruction to "Cloudflare cut-out" (owner: "keep it ready, we may not
// use it"). Every call goes through the AI photos' one guarded request,
// aiPortalDo, and the outside-calls gate.

const (
	aiPhotoMakerCutout = "cutout"
	cutoutModel        = "bria/rmbg-3.0"
	cutoutListPriceUSD = 0.018 // Workers AI price list, 2026-12-02; a cost in the answer wins
	cutoutFill         = 0.8   // the product fills 80% of the square, like the white instruction asks
	aiPhotoJPEGQuality = 90    // every saved AI photo: high quality, a fraction of a PNG's size (478.2)
)

// cloudflareAPIBase is Cloudflare's API; a variable so a test can stand in a
// fake one.
var cloudflareAPIBase = "https://api.cloudflare.com/client/v4"

// A Cloudflare account ID is 32 hex characters (the dashboard's Account ID).
var cutoutAccountRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// aiPhotoMakers are the makers an instruction may name: "" is the AI portal
// (OpenRouter), "cutout" Cloudflare's background removal.
var aiPhotoMakers = []string{"", aiPhotoMakerCutout}

// aiPhotoNeeds says which services the switched-on instructions use. With no
// instruction on, the portal is what a client sets up first.
func aiPhotoNeeds(s *AIPhotoSettings) (portal, cutout bool) {
	anyOn := false
	for _, i := range s.Instructions {
		if !i.On {
			continue
		}
		anyOn = true
		if i.Maker == aiPhotoMakerCutout {
			cutout = true
		} else {
			portal = true
		}
	}
	return portal || !anyOn, cutout
}

func cutoutDo(ctx context.Context, tenantID, method, apiPath, token string, body []byte) ([]byte, error) {
	return aiPortalDo(ctx, tenantID, method, cloudflareAPIBase+apiPath, token, body)
}

// cutoutError turns a Cloudflare failure into words the client can act on,
// with the same codes the portal's failures use, so a run stops the same way.
func cutoutError(err error) error {
	var oe *openRouterError
	if !errors.As(err, &oe) {
		return err
	}
	low := strings.ToLower(oe.Message)
	switch {
	case oe.Status == http.StatusPaymentRequired || strings.Contains(low, "credit") || strings.Contains(low, "insufficient"):
		return &ValidationError{Code: "PIM-9406", Message: "Cloudflare's credit is used up - add credit to the Cloudflare account, then try again"}
	case oe.Status == http.StatusUnauthorized || oe.Status == http.StatusForbidden:
		return &ValidationError{Code: "PIM-9405", SubFor: "Cloudflare token", Message: "Cloudflare refused the token - it needs Account › Workers AI › Read on this account: " + oe.Message}
	case oe.Status == http.StatusNotFound:
		return &ValidationError{Code: "PIM-9405", SubFor: "Cloudflare account ID", Message: "Cloudflare does not know that account ID or model: " + oe.Message}
	case oe.Status == 0:
		return &ValidationError{Code: "PIM-9407", Message: "Cloudflare " + oe.Message + " - try again in a minute"}
	}
	return &ValidationError{Code: "PIM-9407", Message: "Cloudflare could not cut out the photo (" + http.StatusText(oe.Status) + "): " + oe.Message}
}

// checkCutout proves the account ID and token reach Workers AI: one model
// list read, which costs nothing.
func checkCutout(ctx context.Context, tenantID string, s *AIPhotoSettings) error {
	switch {
	case s.CutoutAccountID == "":
		return aiPhotoInvalid("Cloudflare account ID", "the Cloudflare account ID is required for a cut-out instruction")
	case s.CutoutToken == "":
		return aiPhotoInvalid("Cloudflare token", "a Cloudflare API token with Workers AI Read is required for a cut-out instruction")
	}
	if _, err := cutoutDo(ctx, tenantID, http.MethodGet, "/accounts/"+s.CutoutAccountID+"/ai/models/search?per_page=1", s.CutoutToken, nil); err != nil {
		return cutoutError(err)
	}
	return nil
}

// cutoutPhoto cuts the product out of ref and lays it on white, with one
// retry of a busy Cloudflare. The answer is a link to the cut-out PNG
// (kept 3 days by the model's host), downloaded straight away.
func cutoutPhoto(ctx context.Context, tenantID string, s *AIPhotoSettings, ref []byte, refType string) (openRouterImage, error) {
	var out openRouterImage
	body, err := json.Marshal(map[string]interface{}{
		"model": cutoutModel,
		"input": map[string]interface{}{"image": "data:" + refType + ";base64," + base64.StdEncoding.EncodeToString(ref)},
	})
	if err != nil {
		return out, err
	}
	apiPath := "/accounts/" + s.CutoutAccountID + "/ai/run"
	raw, err := cutoutDo(ctx, tenantID, http.MethodPost, apiPath, s.CutoutToken, body)
	if err != nil && aiPhotoRetryable(err) {
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case <-time.After(aiPhotoRetryWait):
		}
		raw, err = cutoutDo(ctx, tenantID, http.MethodPost, apiPath, s.CutoutToken, body)
	}
	if err != nil {
		return out, cutoutError(err)
	}
	var res struct {
		State  string `json:"state"`
		Result struct {
			Image string `json:"image"`
		} `json:"result"`
		Error json.RawMessage `json:"error"`
		Usage json.RawMessage `json:"usage"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return out, &ValidationError{Code: "PIM-9407", Message: "Cloudflare's answer could not be read"}
	}
	if res.Result.Image == "" {
		msg := "Cloudflare answered without a cut-out"
		if res.State != "" {
			msg += " (" + res.State + ")"
		}
		if why := portalMessage(res.Error, nil); why != "" {
			msg += ": " + why
		}
		return out, &ValidationError{Code: "PIM-9407", Message: msg}
	}
	var png []byte
	switch img := res.Result.Image; {
	case strings.HasPrefix(img, "data:"):
		if _, b64, ok := strings.Cut(img, ","); ok {
			png, err = base64.StdEncoding.DecodeString(b64)
		}
		if png == nil || err != nil {
			return out, &ValidationError{Code: "PIM-9407", Message: "Cloudflare's cut-out could not be read"}
		}
	case strings.Contains(img, "://"):
		if png, err = aiPhotoFetch(ctx, tenantID, img); err != nil {
			return out, err
		}
	default:
		if png, err = base64.StdEncoding.DecodeString(img); err != nil {
			return out, &ValidationError{Code: "PIM-9407", Message: "Cloudflare's cut-out could not be read"}
		}
	}
	if out.Bytes, err = cutoutOnWhite(png); err != nil {
		return out, err
	}
	out.CostUSD, out.HasCost = cutoutListPriceUSD, true
	var usage struct {
		Cost *float64 `json:"cost"`
	}
	if json.Unmarshal(res.Usage, &usage) == nil && usage.Cost != nil {
		out.CostUSD = *usage.Cost
	}
	return out, nil
}

// cutoutOnWhite lays a cut-out (a PNG with see-through background) on white:
// trimmed to the product, centred, the product filling cutoutFill of a
// square. The product's pixels are never scaled or redrawn.
func cutoutOnWhite(png []byte) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(png))
	if err != nil {
		return nil, &ValidationError{Code: "PIM-9407", Message: "Cloudflare's cut-out is not a picture that can be read"}
	}
	box := opaqueBox(src)
	if box.Empty() {
		return nil, &ValidationError{Code: "PIM-9407", Message: "Cloudflare found no product in the photo - try a clearer photo"}
	}
	side := int(math.Ceil(float64(max(box.Dx(), box.Dy())) / cutoutFill))
	dst := image.NewRGBA(image.Rect(0, 0, side, side))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	at := image.Pt((side-box.Dx())/2, (side-box.Dy())/2)
	draw.Draw(dst, image.Rectangle{Min: at, Max: at.Add(box.Size())}, src, box.Min, draw.Over)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: aiPhotoJPEGQuality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// aiPhotoCompact keeps an AI photo high quality but small (ask 478, item
// 478.2, owner: "Generated image will be hq but less size"). The portal
// answers with a PNG of 1.5-2 MB at 1K, so a photo that is not already a
// JPEG is re-encoded as one at aiPhotoJPEGQuality, at the same pixel size,
// with any see-through part laid on white. The photo is kept as it came when
// it is a JPEG already (no second loss), cannot be read, or would not shrink.
func aiPhotoCompact(b []byte) []byte {
	if http.DetectContentType(b[:min(len(b), 512)]) == "image/jpeg" {
		return b
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return b
	}
	dst := image.NewRGBA(src.Bounds())
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Over)
	var buf bytes.Buffer
	if jpeg.Encode(&buf, dst, &jpeg.Options{Quality: aiPhotoJPEGQuality}) != nil || buf.Len() >= len(b) {
		return b
	}
	return buf.Bytes()
}

// opaqueBox is the smallest rectangle holding every pixel that is more than
// faintly visible (alpha above about 3%): the product without its empty edge.
func opaqueBox(src image.Image) image.Rectangle {
	b := src.Bounds()
	minX, minY, maxX, maxY := b.Max.X, b.Max.Y, b.Min.X-1, b.Min.Y-1
	seen := func(x, y int) {
		minX, minY, maxX, maxY = min(minX, x), min(minY, y), max(maxX, x), max(maxY, y)
	}
	// The decoder gives NRGBA for a PNG with alpha; read its alpha bytes
	// directly, other kinds through At.
	if n, ok := src.(*image.NRGBA); ok {
		for y := b.Min.Y; y < b.Max.Y; y++ {
			row := n.Pix[(y-b.Min.Y)*n.Stride:]
			for x := b.Min.X; x < b.Max.X; x++ {
				if row[(x-b.Min.X)*4+3] > 8 {
					seen(x, y)
				}
			}
		}
	} else {
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				if _, _, _, a := src.At(x, y).RGBA(); a > 8<<8 {
					seen(x, y)
				}
			}
		}
	}
	if maxX < minX {
		return image.Rectangle{}
	}
	return image.Rect(minX, minY, maxX+1, maxY+1)
}
