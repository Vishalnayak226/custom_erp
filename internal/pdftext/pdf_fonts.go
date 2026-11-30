package pdftext

import "strings"

// 341.1: the three standard PDF fonts every reader has (Helvetica,
// Helvetica-Bold, Courier), so nothing is embedded. Widths are the Adobe AFM
// widths for WinAnsiEncoding, in 1/1000 of the font size; they are only used
// to wrap lines, so a rare character's width may be a close guess.

// Style picks the font of a piece of text.
type Style int

const (
	Regular Style = iota // Helvetica
	Bold                 // Helvetica-Bold
	Mono                 // Courier
)

// Widths of codes 32-126.
var helveticaASCII = [95]int{
	278, 278, 355, 556, 556, 889, 667, 191, 333, 333, 389, 584, 278, 333, 278, 278, // space ! " # $ % & ' ( ) * + , - . /
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, // 0-9
	278, 278, 584, 584, 584, 556, 1015, // : ; < = > ? @
	667, 667, 722, 722, 667, 611, 778, 722, 278, 500, 667, 556, 833, // A-M
	722, 778, 667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, // N-Z
	278, 278, 278, 469, 556, 333, // [ \ ] ^ _ `
	556, 556, 500, 556, 556, 278, 556, 556, 222, 222, 500, 222, 833, // a-m
	556, 556, 556, 556, 333, 500, 278, 556, 500, 722, 500, 500, 500, // n-z
	334, 260, 334, 584, // { | } ~
}

var helveticaBoldASCII = [95]int{
	278, 333, 474, 556, 556, 889, 722, 238, 333, 333, 389, 584, 278, 333, 278, 278,
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556,
	333, 333, 584, 584, 584, 611, 975,
	722, 722, 722, 722, 667, 611, 778, 722, 278, 556, 722, 611, 833,
	722, 778, 667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611,
	333, 278, 333, 584, 556, 333,
	556, 611, 556, 611, 556, 333, 611, 611, 278, 278, 556, 278, 889,
	611, 611, 611, 611, 389, 556, 333, 611, 556, 778, 556, 556, 500,
	389, 280, 389, 584,
}

// Widths of the WinAnsi codes above 127 that the writer produces; any other
// high code uses the font's wide default.
var helveticaHigh = map[byte]int{
	0x80: 556, 0x85: 1000, 0x91: 222, 0x92: 222, 0x93: 333, 0x94: 333,
	0x95: 350, 0x96: 556, 0x97: 1000, 0x99: 1000, 0xA0: 278, 0xB7: 278,
}

var helveticaBoldHigh = map[byte]int{
	0x80: 556, 0x85: 1000, 0x91: 278, 0x92: 278, 0x93: 500, 0x94: 500,
	0x95: 350, 0x96: 556, 0x97: 1000, 0x99: 1000, 0xA0: 278, 0xB7: 278,
}

func charWidth(style Style, c byte) int {
	switch style {
	case Mono:
		return 600
	case Bold:
		if c >= 32 && c <= 126 {
			return helveticaBoldASCII[c-32]
		}
		if w, ok := helveticaBoldHigh[c]; ok {
			return w
		}
		return 722
	default:
		if c >= 32 && c <= 126 {
			return helveticaASCII[c-32]
		}
		if w, ok := helveticaHigh[c]; ok {
			return w
		}
		return 667
	}
}

// textWidth is the width in points of WinAnsi bytes s at size.
func textWidth(style Style, size float64, s string) float64 {
	total := 0
	for i := 0; i < len(s); i++ {
		total += charWidth(style, s[i])
	}
	return float64(total) * size / 1000
}

// winAnsiHigh maps the characters WinAnsiEncoding places at 0x80-0x9F.
var winAnsiHigh = map[rune]byte{
	'€': 0x80, '‚': 0x82, 'ƒ': 0x83, '„': 0x84, '…': 0x85, '†': 0x86, '‡': 0x87,
	'ˆ': 0x88, '‰': 0x89, 'Š': 0x8A, '‹': 0x8B, 'Œ': 0x8C, 'Ž': 0x8E,
	'‘': 0x91, '’': 0x92, '“': 0x93, '”': 0x94, '•': 0x95, '–': 0x96, '—': 0x97,
	'˜': 0x98, '™': 0x99, 'š': 0x9A, '›': 0x9B, 'œ': 0x9C, 'ž': 0x9E, 'Ÿ': 0x9F,
}

// spelled are characters the fonts lack, written out instead.
var spelled = map[rune]string{
	'₹': "Rs ", '→': "->", '←': "<-", '⇒': "=>", '≤': "<=", '≥': ">=", '≠': "!=",
	'✓': "Yes", '✔': "Yes", '✗': "No", 0x2212: "-", 0x2011: "-", 0x2010: "-",
	0x2009: " ", 0x200A: " ", 0x202F: " ", 0x2007: " ", 0x2002: " ", 0x2003: " ",
}

// encode turns text into WinAnsi bytes. Tabs become spaces, other control
// characters and anything the fonts cannot show become "?" (zero-width marks
// are dropped).
func encode(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteString("    ")
		case r == 0x200B || r == 0x200C || r == 0x200D || r == 0xFEFF:
		case r < 32 || r == 127:
			b.WriteByte('?')
		case r < 127:
			b.WriteByte(byte(r))
		case r >= 0xA0 && r <= 0xFF:
			b.WriteByte(byte(r))
		default:
			if c, ok := winAnsiHigh[r]; ok {
				b.WriteByte(c)
			} else if t, ok := spelled[r]; ok {
				b.WriteString(t)
			} else {
				b.WriteByte('?')
			}
		}
	}
	return b.String()
}

// literal writes WinAnsi bytes as a PDF string literal.
func literal(s string) string {
	var b strings.Builder
	b.WriteByte('(')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '(' || c == ')' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 32 || c > 126:
			b.WriteByte('\\')
			b.WriteByte('0' + (c >> 6))
			b.WriteByte('0' + ((c >> 3) & 7))
			b.WriteByte('0' + (c & 7))
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte(')')
	return b.String()
}
