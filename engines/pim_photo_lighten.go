package engines

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
)

// Ask 479 (item 479.2): a stored photo is made as light as it can be while it
// still looks the same zoomed in. The owner uploads 19-50 MB camera photos and
// wants thousands of them in the image drive (R2) for years.
//
// Most photos are made light in the browser before they are sent
// (public/photo-lighten.js, 479.1): the server has one vCPU and 454 MB, and
// a 50 MP photo takes hundreds of MB to decode. This is the backstop for a
// photo that arrives as it was taken - from a Media Library ZIP, a browser
// that could not read it, or the API - and it follows the same rules:
//
//   - The pixel size never changes; nothing is resized.
//   - A JPEG straight from a camera (its tables read above quality 92) is
//     made again at quality 90, with its colour profile and EXIF (which
//     holds the turn of a phone photo) carried over. A JPEG already at 92 or
//     below is kept as it came: a second encode would lose a little for
//     nothing.
//   - An opaque PNG that is really a photo becomes a JPEG at quality 90 when
//     that is 40% of its size or less. A drawing, a logo or anything with a
//     see-through part stays a PNG, made again losslessly: a palette when it
//     has 256 colours or fewer, otherwise the strongest compression. Its
//     colour chunks are carried over.
//   - A copy is kept only when it is smaller than what came in.
//   - GIF and WebP pass through, as before (no thumbnail either).
//
// One photo is read at a time across the server (photoLightenTurn), and its
// thumbnail is made from the same decoded pixels, so a photo is decoded once.

const (
	// photoJPEGQuality is the quality every photo is saved at: the browser's
	// PHOTO_QUALITY (0.9) and an AI photo's aiPhotoJPEGQuality (478.2) too.
	photoJPEGQuality = 90
	// photoCameraQuality: a JPEG whose tables read above this is camera-fresh.
	photoCameraQuality = 92
	// photoPNGToJPEGShare: an opaque PNG becomes a JPEG only at this share of
	// its size or less. A photo saved as PNG lands at 15-30%; a drawing or a
	// screenshot stays near or above 100%, where JPEG would blur its edges.
	photoPNGToJPEGShare = 0.4
)

var photoLightenTurn = make(chan struct{}, 1)

// lightPhoto is what lightenPhoto made: the bytes to store and their type,
// and a thumbnail when the photo could be read.
type lightPhoto struct {
	Bytes   []byte
	Type    string
	Thumb   []byte
	ThumbOK bool
}

// lightenPhoto returns the lightest copy of a photo that looks the same, and
// its thumbnail no larger than thumbMaxDim. fileType is the validated type.
func lightenPhoto(fileBytes []byte, fileType string, thumbMaxDim int) lightPhoto {
	out := lightPhoto{Bytes: fileBytes, Type: fileType}
	if fileType != "image/jpeg" && fileType != "image/png" {
		return out
	}
	photoLightenTurn <- struct{}{}
	defer func() { <-photoLightenTurn }()

	src, _, err := image.Decode(bytes.NewReader(fileBytes))
	if err != nil {
		return out
	}
	out.Thumb, out.ThumbOK = encodeJPEG(resizeToMaxDim(src, thumbMaxDim))

	if fileType == "image/jpeg" {
		if jpegQualityEstimate(fileBytes) <= photoCameraQuality {
			return out
		}
		switch src.(type) {
		case *image.YCbCr, *image.Gray: // a CMYK JPEG would change colour
		default:
			return out
		}
		if b, ok := encodePhotoJPEG(src, jpegKeptSegments(fileBytes)); ok && len(b) < len(fileBytes) {
			out.Bytes = b
		}
		return out
	}

	if photoOpaque(src) && !pngHasChunk(fileBytes, "iCCP") {
		if b, ok := encodePhotoJPEG(src, nil); ok && float64(len(b)) <= photoPNGToJPEGShare*float64(len(fileBytes)) {
			out.Bytes, out.Type = b, "image/jpeg"
			return out
		}
	}
	if b, ok := encodePhotoPNG(src, pngColourChunks(fileBytes)); ok && len(b) < len(fileBytes) {
		out.Bytes = b
	}
	return out
}

// encodePhotoJPEG encodes img at photoJPEGQuality and puts segments (whole
// APPn segments, markers included) straight after its start marker.
func encodePhotoJPEG(img image.Image, segments []byte) ([]byte, bool) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: photoJPEGQuality}); err != nil {
		return nil, false
	}
	b := buf.Bytes()
	if len(segments) == 0 {
		return b, true
	}
	out := make([]byte, 0, len(b)+len(segments))
	out = append(out, b[:2]...) // SOI
	out = append(out, segments...)
	return append(out, b[2:]...), true
}

// encodePhotoPNG makes img again losslessly, as a palette when it has 256
// colours or fewer, with chunks (whole chunks) put straight after IHDR.
func encodePhotoPNG(img image.Image, chunks []byte) ([]byte, bool) {
	if p := paletteOf(img); p != nil {
		img = p
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, false
	}
	b := buf.Bytes()
	const ihdrEnd = 8 + 8 + 13 + 4 // signature, IHDR length+type, data, CRC
	if len(chunks) == 0 || len(b) < ihdrEnd {
		return b, true
	}
	out := make([]byte, 0, len(b)+len(chunks))
	out = append(out, b[:ihdrEnd]...)
	out = append(out, chunks...)
	return append(out, b[ihdrEnd:]...), true
}

// photoOpaque reports whether no pixel of img is see-through at all.
func photoOpaque(img image.Image) bool {
	if o, ok := img.(interface{ Opaque() bool }); ok {
		return o.Opaque()
	}
	return false
}

// paletteOf returns img as a palette image when it is 8-bit colour with 256
// colours or fewer - the same pixels, a quarter of the data. nil otherwise.
func paletteOf(img image.Image) *image.Paletted {
	var pix []uint8
	var stride int
	switch m := img.(type) {
	case *image.NRGBA:
		pix, stride = m.Pix, m.Stride
	case *image.RGBA:
		if !m.Opaque() {
			return nil // premultiplied see-through pixels: leave them as they are
		}
		pix, stride = m.Pix, m.Stride
	default:
		return nil
	}
	b := img.Bounds()
	index := make(map[uint32]uint8, 256)
	var pal color.Palette
	dst := image.NewPaletted(b, nil)
	last, lastIdx := uint32(0), uint8(0)
	haveLast := false
	for y := 0; y < b.Dy(); y++ {
		row := pix[y*stride : y*stride+b.Dx()*4]
		for x := 0; x < b.Dx(); x++ {
			p := row[x*4 : x*4+4]
			key := binary.BigEndian.Uint32(p)
			if !haveLast || key != last {
				i, ok := index[key]
				if !ok {
					if len(pal) == 256 {
						return nil
					}
					i = uint8(len(pal))
					index[key] = i
					pal = append(pal, color.NRGBA{R: p[0], G: p[1], B: p[2], A: p[3]})
				}
				last, lastIdx, haveLast = key, i, true
			}
			dst.Pix[y*dst.Stride+x] = lastIdx
		}
	}
	dst.Palette = pal
	return dst
}

// jpegLuminanceTable is the standard JPEG luminance table (ITU T.81, K.1)
// that encoders scale by quality; only its sum is used.
var jpegLuminanceTable = [64]int{
	16, 11, 10, 16, 24, 40, 51, 61,
	12, 12, 14, 19, 26, 58, 60, 55,
	14, 13, 16, 24, 40, 57, 69, 56,
	14, 17, 22, 29, 51, 87, 80, 62,
	18, 22, 37, 56, 68, 109, 103, 77,
	24, 35, 55, 64, 81, 104, 113, 92,
	49, 64, 78, 87, 103, 121, 120, 101,
	72, 92, 95, 98, 112, 100, 103, 99,
}

// jpegQualityEstimate reads the quality a JPEG was saved at (1-100) from its
// luminance table, the way IJG-style encoders scale it. A camera's own table
// reads as the quality it is closest to. 0 when there is no table.
func jpegQualityEstimate(b []byte) int {
	var std int
	for _, v := range jpegLuminanceTable {
		std += v
	}
	for _, seg := range jpegSegments(b) {
		if seg.marker != 0xDB {
			continue
		}
		for p := seg.payload; len(p) > 0; {
			precision, id := p[0]>>4, p[0]&0x0F
			size := 64
			if precision != 0 {
				size = 128
			}
			if len(p) < 1+size {
				break
			}
			if id == 0 {
				sum := 0
				for i := 0; i < 64; i++ {
					if precision != 0 {
						sum += int(binary.BigEndian.Uint16(p[1+2*i:]))
					} else {
						sum += int(p[1+i])
					}
				}
				scale := float64(sum) * 100 / float64(std)
				q := 5000 / scale
				if scale <= 100 {
					q = (200 - scale) / 2
				}
				return max(1, min(100, int(q+0.5)))
			}
			p = p[1+size:]
		}
	}
	return 0
}

type jpegSegment struct {
	marker  byte
	whole   []byte // the segment with its marker and length
	payload []byte
}

// jpegSegments lists the segments before the image data of a JPEG.
func jpegSegments(b []byte) []jpegSegment {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return nil
	}
	var segs []jpegSegment
	for i := 2; i+4 <= len(b); {
		if b[i] != 0xFF {
			return segs
		}
		marker := b[i+1]
		if marker == 0xFF { // fill byte
			i++
			continue
		}
		if marker == 0xDA || marker == 0xD9 { // image data, or the end
			return segs
		}
		n := int(binary.BigEndian.Uint16(b[i+2:]))
		if n < 2 || i+2+n > len(b) {
			return segs
		}
		segs = append(segs, jpegSegment{marker: marker, whole: b[i : i+2+n], payload: b[i+4 : i+2+n]})
		i += 2 + n
	}
	return segs
}

// jpegKeptSegments are the segments a re-made JPEG keeps: EXIF and XMP
// (APP1; EXIF holds which way up the photo is) and the colour profile
// (APP2 ICC_PROFILE). Others - JFIF, Adobe's colour flag, the index of a
// phone's second pictures after the image - would be wrong in the new file.
func jpegKeptSegments(b []byte) []byte {
	var out []byte
	for _, s := range jpegSegments(b) {
		keep := false
		switch s.marker {
		case 0xE1:
			keep = bytes.HasPrefix(s.payload, []byte("Exif\x00")) || bytes.HasPrefix(s.payload, []byte("http://ns.adobe.com/xap/1.0/\x00"))
		case 0xE2:
			keep = bytes.HasPrefix(s.payload, []byte("ICC_PROFILE\x00"))
		}
		if keep {
			out = append(out, s.whole...)
		}
	}
	return out
}

// pngChunks calls fn with each chunk of a PNG (type, whole chunk) until fn
// returns false or the chunks end.
func pngChunks(b []byte, fn func(typ string, whole []byte) bool) {
	if len(b) < 8 || string(b[:8]) != "\x89PNG\r\n\x1a\n" {
		return
	}
	for i := 8; i+12 <= len(b); {
		n := int(binary.BigEndian.Uint32(b[i:]))
		if n < 0 || i+12+n > len(b) {
			return
		}
		typ := string(b[i+4 : i+8])
		if !fn(typ, b[i:i+12+n]) || typ == "IEND" {
			return
		}
		i += 12 + n
	}
}

func pngHasChunk(b []byte, want string) bool {
	found := false
	pngChunks(b, func(typ string, _ []byte) bool {
		if typ == want {
			found = true
		}
		return !found && typ != "IDAT"
	})
	return found
}

// pngColourChunks are the chunks a PNG made again losslessly keeps: how its
// colours are meant (iCCP, sRGB, gAMA, cHRM) and its print size (pHYs). The
// image encoder writes none of them.
func pngColourChunks(b []byte) []byte {
	var out []byte
	pngChunks(b, func(typ string, whole []byte) bool {
		switch typ {
		case "iCCP", "sRGB", "gAMA", "cHRM", "pHYs":
			out = append(out, whole...)
		}
		return typ != "IDAT"
	})
	return out
}
