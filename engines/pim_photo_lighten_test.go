package engines

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand"
	"os"
	"regexp"
	"testing"
)

// 479.2: a stored photo is the lightest copy that looks the same.

func lightTestByte(v int) uint8 { return uint8(max(0, min(255, v))) }

// lightTestPhoto is a deterministic picture with a photo's grain: gradients
// with noise, which a PNG keeps poorly and a JPEG well.
func lightTestPhoto(w, h int) *image.NRGBA {
	r := rand.New(rand.NewSource(479))
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			n := r.Intn(12) - 6
			img.SetNRGBA(x, y, color.NRGBA{lightTestByte(x*255/w + n), lightTestByte(y*255/h + n), lightTestByte((x+y)*128/(w+h) + 60 + n), 255})
		}
	}
	return img
}

func lightTestJPEG(t *testing.T, img image.Image, q int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func lightTestPNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// lightTestSegment is one APPn segment with its marker and length.
func lightTestSegment(marker byte, payload string) []byte {
	seg := []byte{0xFF, marker, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	return append(seg, payload...)
}

// lightTestSamePixels fails unless a and b hold exactly the same colours.
func lightTestSamePixels(t *testing.T, a, b image.Image) {
	t.Helper()
	if a.Bounds() != b.Bounds() {
		t.Fatalf("size %v, want %v", b.Bounds(), a.Bounds())
	}
	for y := a.Bounds().Min.Y; y < a.Bounds().Max.Y; y++ {
		for x := a.Bounds().Min.X; x < a.Bounds().Max.X; x++ {
			if ca, cb := color.NRGBAModel.Convert(a.At(x, y)), color.NRGBAModel.Convert(b.At(x, y)); ca != cb {
				t.Fatalf("pixel %d,%d is %v, want %v", x, y, cb, ca)
			}
		}
	}
}

func TestPhotoLightenCameraJPEG(t *testing.T) {
	src := lightTestJPEG(t, lightTestPhoto(640, 480), 100)
	exif := lightTestSegment(0xE1, "Exif\x00\x00MM\x00\x2a-orientation-6")
	icc := lightTestSegment(0xE2, "ICC_PROFILE\x00\x01\x01display-p3")
	mpf := lightTestSegment(0xE2, "MPF\x00second-picture-index")
	camera := append(append(append(append([]byte{}, src[:2]...), exif...), append(icc, mpf...)...), src[2:]...)

	got := lightenPhoto(camera, "image/jpeg", 200)
	if got.Type != "image/jpeg" || len(got.Bytes) >= len(camera) {
		t.Fatalf("got %s of %d bytes from %d; want a smaller JPEG", got.Type, len(got.Bytes), len(camera))
	}
	if q := jpegQualityEstimate(got.Bytes); q < photoJPEGQuality-1 || q > photoJPEGQuality+1 {
		t.Fatalf("saved at quality %d, want %d", q, photoJPEGQuality)
	}
	if !bytes.Contains(got.Bytes, exif) || !bytes.Contains(got.Bytes, icc) {
		t.Fatal("the EXIF (which way up) or the colour profile was lost")
	}
	if bytes.Contains(got.Bytes, []byte("second-picture-index")) {
		t.Fatal("the index of a phone's second pictures was carried into a file that has none")
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(got.Bytes))
	if err != nil || cfg.Width != 640 || cfg.Height != 480 {
		t.Fatalf("decoded %+v, %v; want the same 640 x 480 pixels", cfg, err)
	}
	if !got.ThumbOK {
		t.Fatal("no thumbnail")
	}
}

func TestPhotoLightenKeepsALightJPEG(t *testing.T) {
	src := lightTestJPEG(t, lightTestPhoto(320, 240), 85)
	got := lightenPhoto(src, "image/jpeg", 200)
	if !bytes.Equal(got.Bytes, src) || got.Type != "image/jpeg" {
		t.Fatal("a JPEG already at quality 85 was made again: a second loss for nothing")
	}
	if !got.ThumbOK {
		t.Fatal("no thumbnail")
	}
}

func TestPhotoLightenPNGPhotoBecomesJPEG(t *testing.T) {
	src := lightTestPNG(t, lightTestPhoto(640, 480))
	got := lightenPhoto(src, "image/png", 200)
	if got.Type != "image/jpeg" {
		t.Fatalf("a photo saved as PNG stayed %s", got.Type)
	}
	if float64(len(got.Bytes)) > photoPNGToJPEGShare*float64(len(src)) {
		t.Fatalf("JPEG %d bytes from PNG %d: more than %.0f%%", len(got.Bytes), len(src), photoPNGToJPEGShare*100)
	}
}

func TestPhotoLightenCutoutStaysLossless(t *testing.T) {
	img := lightTestPhoto(320, 240)
	for y := 0; y < 240; y++ {
		for x := 0; x < 80; x++ {
			img.Pix[y*img.Stride+x*4+3] = uint8(x * 3) // a see-through edge
		}
	}
	src := lightTestPNG(t, img)
	got := lightenPhoto(src, "image/png", 200)
	if got.Type != "image/png" {
		t.Fatalf("a cut-out became %s and lost its see-through part", got.Type)
	}
	back, err := png.Decode(bytes.NewReader(got.Bytes))
	if err != nil {
		t.Fatal(err)
	}
	lightTestSamePixels(t, img, back)
}

// A logo: five colours on a see-through background, saved uncompressed.
func TestPhotoLightenFewColoursGetAPalette(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	colours := []color.RGBA{{255, 255, 255, 255}, {200, 30, 40, 255}, {20, 20, 20, 255}, {40, 120, 200, 255}, {250, 200, 0, 255}}
	for i, c := range colours {
		draw.Draw(img, image.Rect(i*60, i*40, i*60+160, i*40+120), &image.Uniform{c}, image.Point{}, draw.Src)
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.NoCompression}
	if err := enc.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	src := buf.Bytes()
	got := lightenPhoto(src, "image/png", 200)
	if got.Type != "image/png" || len(got.Bytes) >= len(src) {
		t.Fatalf("got %s of %d bytes from %d; want a smaller PNG", got.Type, len(got.Bytes), len(src))
	}
	back, err := png.Decode(bytes.NewReader(got.Bytes))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := back.(*image.Paletted); !ok {
		t.Fatalf("a 5-colour drawing was saved as %T, not a palette", back)
	}
	lightTestSamePixels(t, img, back)
}

func TestPhotoLightenDrawingStaysPNG(t *testing.T) {
	// More than 256 colours, but flat rows and sharp lines: a chart, not a photo.
	img := image.NewNRGBA(image.Rect(0, 0, 600, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 600; x++ {
			c := color.NRGBA{uint8(x % 256), uint8(x / 3), 120, 255}
			if x%50 == 0 || y%40 == 0 {
				c = color.NRGBA{0, 0, 0, 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	src := lightTestPNG(t, img)
	got := lightenPhoto(src, "image/png", 200)
	if got.Type != "image/png" {
		t.Fatalf("a drawing became %s; its edges would blur", got.Type)
	}
	back, err := png.Decode(bytes.NewReader(got.Bytes))
	if err != nil {
		t.Fatal(err)
	}
	lightTestSamePixels(t, img, back)
}

func TestPhotoLightenKeepsPNGColourChunks(t *testing.T) {
	src := lightTestPNG(t, lightTestPhoto(64, 64))
	// A gAMA chunk (gamma 1/2.2) after IHDR, through the lossless path.
	gama := []byte{0, 0, 0, 4, 'g', 'A', 'M', 'A', 0, 0, 0xB1, 0x8F}
	gama = binary.BigEndian.AppendUint32(gama, crc32.ChecksumIEEE(gama[4:]))
	withGama := append(append(append([]byte{}, src[:33]...), gama...), src[33:]...)
	out, ok := encodePhotoPNG(lightTestPhoto(64, 64), pngColourChunks(withGama))
	if !ok || !bytes.Contains(out, gama) {
		t.Fatal("the gAMA chunk was not carried over")
	}
	if _, err := png.Decode(bytes.NewReader(out)); err != nil {
		t.Fatalf("the PNG with its chunk does not read: %v", err)
	}
}

func TestPhotoLightenPassesOthersThrough(t *testing.T) {
	var buf bytes.Buffer
	if err := gif.Encode(&buf, image.NewPaletted(image.Rect(0, 0, 8, 8), color.Palette{color.Black, color.White}), nil); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		typ string
		b   []byte
	}{{"image/gif", buf.Bytes()}, {"image/webp", []byte("RIFF\x00\x00\x00\x00WEBPVP8 ")}, {"image/png", []byte("\x89PNG\r\n\x1a\nbroken")}, {"application/pdf", []byte("%PDF-1.4")}} {
		got := lightenPhoto(c.b, c.typ, 200)
		if !bytes.Equal(got.Bytes, c.b) || got.Type != c.typ || got.ThumbOK {
			t.Errorf("%s was changed", c.typ)
		}
	}
}

func TestJPEGQualityEstimate(t *testing.T) {
	img := lightTestPhoto(64, 64)
	for _, q := range []int{50, 75, 85, 90, 92, 95, 100} {
		got := jpegQualityEstimate(lightTestJPEG(t, img, q))
		if got < q-1 || got > q+1 {
			t.Errorf("quality %d read as %d", q, got)
		}
	}
	if got := jpegQualityEstimate([]byte("not a jpeg")); got != 0 {
		t.Errorf("no tables read as %d", got)
	}
}

// The browser (public/photo-lighten.js) and the server must keep the same
// rules: the quality, the PNG share and the pixel ceiling.
func TestPhotoLightenBrowserMatchesServer(t *testing.T) {
	js, err := os.ReadFile("../public/photo-lighten.js")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"PHOTO_QUALITY":     fmt.Sprintf("%g", float64(photoJPEGQuality)/100),
		"PNG_TO_JPEG_SHARE": fmt.Sprintf("%g", photoPNGToJPEGShare),
		"PHOTO_MAX_PIXELS":  fmt.Sprintf("%d", uploadImageMaxPixels),
	} {
		m := regexp.MustCompile(`export const ` + name + ` = ([0-9._]+);`).FindSubmatch(js)
		if m == nil {
			t.Errorf("photo-lighten.js has no %s", name)
			continue
		}
		if got := string(bytes.ReplaceAll(m[1], []byte("_"), nil)); got != want {
			t.Errorf("photo-lighten.js %s = %s; the server's is %s", name, got, want)
		}
	}
}
