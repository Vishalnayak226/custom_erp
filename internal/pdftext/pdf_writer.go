// Package pdftext writes text documents as PDF: titles, headings, wrapped
// paragraphs, bullets, code blocks and tables on A4, with a contents list that
// links to its sections, bookmarks, and "Page n of N" footers. The text is
// real text, so a reader can search and copy it.
//
// 341.1: made for the API docs PDF. It uses only the standard library and the
// three standard PDF fonts (pdf_fonts.go), so nothing is embedded.
package pdftext

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
)

const (
	pageW        = 595.0
	pageH        = 842.0
	marginX      = 50.0
	marginTop    = 56.0
	marginBottom = 56.0
	contentW     = pageW - 2*marginX
	bodySize     = 9.5
	bodyLead     = bodySize * 1.4
	smallSize    = 8.0
	codeSize     = 8.0
	tableSize    = 8.5
	maxCellLines = 40
)

// Span is a piece of text in one style.
type Span struct {
	Style Style
	Text  string
}

// Inline reads `backticks` in s as code: the text between them is set in
// Courier, the rest in base.
func Inline(s string, base Style) []Span {
	parts := strings.Split(s, "`")
	out := make([]Span, 0, len(parts))
	for i, p := range parts {
		if p == "" {
			continue
		}
		st := base
		if i%2 == 1 {
			st = Mono
		}
		out = append(out, Span{st, p})
	}
	return out
}

// Table is a grid with a header row. Widths are fractions of the line
// (equal columns when empty); Mono columns are set in Courier.
type Table struct {
	Head   []string
	Rows   [][]string
	Widths []float64
	Mono   []bool
}

type blockKind int

const (
	bTitle blockKind = iota
	bHeading
	bPara
	bSmall
	bBullet
	bCode
	bTable
	bGap
	bPage
	bContents
)

type block struct {
	kind  blockKind
	level int
	spans []Span
	text  string
	table Table
	gap   float64
}

// Doc collects a document's content; Bytes lays it out.
type Doc struct {
	title  string
	blocks []block
}

// New starts a document. The title goes in the file's properties and the
// footer of every page.
func New(title string) *Doc { return &Doc{title: title} }

// Title adds large bold text that is not listed in the contents.
func (d *Doc) Title(text string) { d.blocks = append(d.blocks, block{kind: bTitle, text: text}) }

// Heading adds a heading. Level 1 is listed in the contents and the
// bookmarks, level 2 in the bookmarks under the level 1 before it, level 3
// nowhere.
func (d *Doc) Heading(level int, text string) {
	if level < 1 {
		level = 1
	}
	if level > 3 {
		level = 3
	}
	d.blocks = append(d.blocks, block{kind: bHeading, level: level, text: text})
}

// Para adds a wrapped paragraph.
func (d *Doc) Para(spans ...Span) { d.blocks = append(d.blocks, block{kind: bPara, spans: spans}) }

// Small adds a wrapped paragraph in small grey text.
func (d *Doc) Small(spans ...Span) { d.blocks = append(d.blocks, block{kind: bSmall, spans: spans}) }

// Bullet adds a bulleted paragraph.
func (d *Doc) Bullet(spans ...Span) { d.blocks = append(d.blocks, block{kind: bBullet, spans: spans}) }

// Code adds preformatted text in Courier on a grey band; long lines are cut
// to the width and a long block carries on over the next page.
func (d *Doc) Code(text string) { d.blocks = append(d.blocks, block{kind: bCode, text: text}) }

// Table adds a table; it carries on over pages and repeats its header row.
func (d *Doc) Table(t Table) { d.blocks = append(d.blocks, block{kind: bTable, table: t}) }

// Gap adds vertical space, in points.
func (d *Doc) Gap(points float64) { d.blocks = append(d.blocks, block{kind: bGap, gap: points}) }

// PageBreak starts a new page (nothing happens at the top of a page).
func (d *Doc) PageBreak() { d.blocks = append(d.blocks, block{kind: bPage}) }

// Contents places the contents list: every level 1 heading after this point,
// with its page number and a link to it. A new page follows it.
func (d *Doc) Contents() { d.blocks = append(d.blocks, block{kind: bContents}) }

// Bytes lays the document out and returns the PDF file.
func (d *Doc) Bytes() []byte { return d.write(d.layout()) }

func (d *Doc) layout() *layout {
	l := &layout{}
	l.newPage()
	var titles []string
	seen := false
	for _, b := range d.blocks {
		if b.kind == bContents {
			seen = true
		} else if seen && b.kind == bHeading && b.level == 1 {
			titles = append(titles, b.text)
		}
	}
	for _, b := range d.blocks {
		switch b.kind {
		case bTitle:
			l.space(6)
			l.lines(wrap(tokenize([]Span{{Bold, b.text}}), 20, contentW), 20, 26, 0, 0)
			l.y -= 8
		case bHeading:
			l.heading(b.level, b.text, true)
		case bPara:
			l.lines(wrap(tokenize(b.spans), bodySize, contentW), bodySize, bodyLead, 0, 0)
			l.y -= 4
		case bSmall:
			l.lines(wrap(tokenize(b.spans), smallSize, contentW), smallSize, smallSize*1.4, 0, 0.4)
			l.y -= 4
		case bBullet:
			l.bullet(b.spans)
		case bCode:
			l.code(b.text)
		case bTable:
			l.table(b.table)
		case bGap:
			l.space(b.gap)
		case bPage:
			if !l.top() {
				l.newPage()
			}
		case bContents:
			l.contents(titles)
		}
	}
	if len(l.pages) > 1 && l.top() && l.page().ops.Len() == 0 {
		l.pages = l.pages[:len(l.pages)-1]
	}
	return l
}

// ---- layout ----

type run struct {
	style Style
	text  string // WinAnsi bytes
}

type token struct {
	style Style
	text  string
	space bool // a space goes before it
	brk   bool // a forced line break
}

type mark struct {
	level int
	title string
	page  int
	y     float64
}

type tocRef struct {
	y      float64 // baseline of the contents line
	target int     // n-th entry of the contents
}

type link struct {
	x, y, w, h float64
	target     int // n-th entry of the contents
}

type pageOut struct {
	ops   bytes.Buffer
	nums  []tocRef
	links []link
}

type layout struct {
	pages    []*pageOut
	y        float64 // top of the free space on the current page
	marks    []mark  // level 1 and 2 headings, in order
	tocMarks []int   // the mark of each contents entry
	inToc    bool    // past the contents: level 1 headings are listed
}

func (l *layout) page() *pageOut { return l.pages[len(l.pages)-1] }

func (l *layout) top() bool { return l.y >= pageH-marginTop-0.01 }

func (l *layout) newPage() {
	l.pages = append(l.pages, &pageOut{})
	l.y = pageH - marginTop
}

// need starts a new page unless h points still fit on this one.
func (l *layout) need(h float64) {
	if !l.top() && l.y-h < marginBottom {
		l.newPage()
	}
}

func (l *layout) space(h float64) {
	if !l.top() {
		l.y -= h
	}
}

func (l *layout) lines(lines [][]run, size, lead, indent, gray float64) {
	for _, ln := range lines {
		l.need(lead)
		l.page().text(marginX+indent, l.y-size, size, gray, ln)
		l.y -= lead
	}
}

func (l *layout) bullet(spans []Span) {
	lines := wrap(tokenize(spans), bodySize, contentW-14)
	for i, ln := range lines {
		l.need(bodyLead)
		if i == 0 {
			l.page().text(marginX+3, l.y-bodySize, bodySize, 0, []run{{Regular, "\x95"}})
		}
		l.page().text(marginX+14, l.y-bodySize, bodySize, 0, ln)
		l.y -= bodyLead
	}
	l.y -= 2
}

func (l *layout) heading(level int, text string, listed bool) {
	size, before, after := 15.0, 18.0, 8.0
	switch level {
	case 2:
		size, before, after = 11.0, 14.0, 4.0
	case 3:
		size, before, after = 9.5, 8.0, 3.0
	}
	lead := size * 1.3
	lines := wrap(tokenize([]Span{{Bold, text}}), size, contentW)
	l.space(before)
	l.need(float64(len(lines))*lead + after + 3*bodyLead) // keep with what follows
	top := l.y
	l.lines(lines, size, lead, 0, 0)
	if level == 1 {
		l.page().rule(marginX, l.y-1, marginX+contentW, l.y-1, 0.75, 0.6)
		l.y -= 4
	}
	l.y -= after
	if !listed || level > 2 {
		return
	}
	l.marks = append(l.marks, mark{level: level, title: text, page: len(l.pages) - 1, y: top})
	if level == 1 && l.inToc {
		l.tocMarks = append(l.tocMarks, len(l.marks)-1)
	}
}

func (l *layout) contents(titles []string) {
	l.heading(1, "Contents", false)
	const size, lead = 10.0, 17.0
	for k, t := range titles {
		l.need(lead)
		base := l.y - size - 2
		p := l.page()
		p.text(marginX, base, size, 0, []run{{Regular, fit(encode(t), Regular, size, contentW-40)}})
		p.nums = append(p.nums, tocRef{y: base, target: k})
		p.links = append(p.links, link{x: marginX, y: base - 4, w: contentW, h: lead, target: k})
		l.y -= lead
	}
	l.inToc = true
	l.newPage()
}

func (l *layout) code(text string) {
	const pad = 6.0
	lead := codeSize * 1.3
	width := (contentW - 2*pad) / (codeSize * 0.6) // Courier is 0.6 em wide
	maxChars := int(width)
	var lines []string
	for _, raw := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		s := encode(strings.TrimRight(raw, "\r"))
		for len(s) > maxChars {
			lines = append(lines, s[:maxChars])
			s = s[maxChars:]
		}
		lines = append(lines, s)
	}
	l.space(2)
	for len(lines) > 0 {
		fit := int((l.y - marginBottom - 2*pad) / lead)
		if fit < min(len(lines), 3) && !l.top() {
			l.newPage()
			continue
		}
		n := max(1, min(fit, len(lines)))
		h := float64(n)*lead + 2*pad
		p := l.page()
		p.rect(marginX, l.y-h, contentW, h, 0.95)
		y := l.y - pad - codeSize
		for _, s := range lines[:n] {
			p.text(marginX+pad, y, codeSize, 0.1, []run{{Mono, s}})
			y -= lead
		}
		lines = lines[n:]
		l.y -= h
		if len(lines) > 0 {
			l.newPage()
		}
	}
	l.y -= 8
}

func (l *layout) table(t Table) {
	cols := len(t.Head)
	if cols == 0 {
		return
	}
	const pad = 4.0
	lead := tableSize * 1.35
	widths := make([]float64, cols)
	sum := 0.0
	for i := range widths {
		w := 1.0
		if i < len(t.Widths) && t.Widths[i] > 0 {
			w = t.Widths[i]
		}
		widths[i] = w
		sum += w
	}
	for i := range widths {
		widths[i] = widths[i] / sum * contentW
	}
	cells := func(row []string, head bool) ([][][]run, float64) {
		out := make([][][]run, cols)
		most := 1
		for i := 0; i < cols; i++ {
			s := ""
			if i < len(row) {
				s = row[i]
			}
			st := Regular
			if head {
				st = Bold
			} else if i < len(t.Mono) && t.Mono[i] {
				st = Mono
			}
			lines := wrap(tokenize([]Span{{st, s}}), tableSize, widths[i]-2*pad)
			if len(lines) > maxCellLines {
				lines = lines[:maxCellLines]
			}
			out[i] = lines
			most = max(most, len(lines))
		}
		return out, float64(most)*lead + 2*pad
	}
	draw := func(c [][][]run, h float64, fill bool) {
		p := l.page()
		if fill {
			p.rect(marginX, l.y-h, contentW, h, 0.93)
		}
		x := marginX
		for i, lines := range c {
			y := l.y - pad - tableSize
			for _, ln := range lines {
				p.text(x+pad, y, tableSize, 0, ln)
				y -= lead
			}
			x += widths[i]
		}
		l.y -= h
		p.rule(marginX, l.y, marginX+contentW, l.y, 0.8, 0.5)
	}
	head, headH := cells(t.Head, true)
	l.space(2)
	l.need(headH + lead + 2*pad)
	draw(head, headH, true)
	for _, r := range t.Rows {
		c, h := cells(r, false)
		if l.y-h < marginBottom {
			l.newPage()
			draw(head, headH, true)
		}
		draw(c, h, false)
	}
	l.y -= 8
}

// tokenize splits spans into words; "\n" forces a line break.
func tokenize(spans []Span) []token {
	var out []token
	spaced := false
	for _, sp := range spans {
		for li, part := range strings.Split(sp.Text, "\n") {
			if li > 0 {
				out = append(out, token{brk: true})
				spaced = false
			}
			if part == "" {
				continue
			}
			if unicode.IsSpace([]rune(part)[0]) {
				spaced = true
			}
			fields := strings.Fields(part)
			for i, f := range fields {
				out = append(out, token{style: sp.Style, text: encode(f), space: spaced || i > 0})
			}
			if len(fields) > 0 {
				last := []rune(part)
				spaced = unicode.IsSpace(last[len(last)-1])
			}
		}
	}
	return out
}

// wrap fills lines of width points; a word wider than a line is cut.
func wrap(toks []token, size, width float64) [][]run {
	var lines [][]run
	var cur []run
	w := 0.0
	flush := func() {
		lines = append(lines, cur)
		cur, w = nil, 0
	}
	add := func(st Style, s string) {
		if n := len(cur); n > 0 && cur[n-1].style == st {
			cur[n-1].text += s
		} else {
			cur = append(cur, run{st, s})
		}
		w += textWidth(st, size, s)
	}
	for _, t := range toks {
		if t.brk {
			flush()
			continue
		}
		tw := textWidth(t.style, size, t.text)
		sp := 0.0
		if t.space && len(cur) > 0 {
			sp = textWidth(t.style, size, " ")
		}
		if len(cur) > 0 && w+sp+tw > width {
			flush()
			sp = 0
		}
		if sp > 0 {
			add(t.style, " ")
		}
		s := t.text
		for len(cur) == 0 && len(s) > 1 && textWidth(t.style, size, s) > width {
			n := cutAt(s, t.style, size, width)
			add(t.style, s[:n])
			flush()
			s = s[n:]
		}
		add(t.style, s)
	}
	if len(cur) > 0 {
		flush()
	}
	return lines
}

// cutAt is how many bytes of s fit in width, in one pass: at least 1 and at
// most len(s)-1, as wrap needs to cut a word.
func cutAt(s string, st Style, size, width float64) int {
	total := charWidth(st, s[0])
	n := 1
	for n < len(s)-1 {
		next := total + charWidth(st, s[n])
		if float64(next)*size/1000 > width {
			break
		}
		total = next
		n++
	}
	return n
}

// fit cuts WinAnsi text to width, ending it with "...".
func fit(s string, st Style, size, width float64) string {
	if textWidth(st, size, s) <= width {
		return s
	}
	total := 3 * charWidth(st, '.')
	n := 0
	for n < len(s) {
		next := total + charWidth(st, s[n])
		if float64(next)*size/1000 > width {
			break
		}
		total = next
		n++
	}
	return s[:n] + "..."
}

// ---- drawing ----

func num(v float64) string {
	s := strconv.FormatFloat(v, 'f', 2, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "" || s == "-0" {
		return "0"
	}
	return s
}

func textOp(b *bytes.Buffer, x, y, size, gray float64, runs []run) {
	fmt.Fprintf(b, "BT %s g 1 0 0 1 %s %s Tm", num(gray), num(x), num(y))
	cur := Style(-1)
	for _, r := range runs {
		if r.style != cur {
			fmt.Fprintf(b, " /F%d %s Tf", int(r.style)+1, num(size))
			cur = r.style
		}
		b.WriteString(" " + literal(r.text) + " Tj")
	}
	b.WriteString(" ET\n")
}

func (p *pageOut) text(x, y, size, gray float64, runs []run) {
	if len(runs) > 0 {
		textOp(&p.ops, x, y, size, gray, runs)
	}
}

func (p *pageOut) rect(x, y, w, h, gray float64) {
	fmt.Fprintf(&p.ops, "q %s g %s %s %s %s re f Q\n", num(gray), num(x), num(y), num(w), num(h))
}

func (p *pageOut) rule(x1, y1, x2, y2, gray, width float64) {
	fmt.Fprintf(&p.ops, "q %s G %s w %s %s m %s %s l S Q\n", num(gray), num(width), num(x1), num(y1), num(x2), num(y2))
}

// ---- file ----

type objWriter struct{ bodies [][]byte }

func (w *objWriter) reserve() int {
	w.bodies = append(w.bodies, nil)
	return len(w.bodies)
}

func (w *objWriter) set(n int, body string) { w.bodies[n-1] = []byte(body) }

func (w *objWriter) add(body string) int {
	n := w.reserve()
	w.set(n, body)
	return n
}

// utf16Text is a text string for bookmarks and properties, which do not use
// the fonts' encoding.
func utf16Text(s string) string {
	var b strings.Builder
	b.WriteString("<FEFF")
	for _, u := range utf16.Encode([]rune(s)) {
		fmt.Fprintf(&b, "%04X", u)
	}
	b.WriteString(">")
	return b.String()
}

// deflater compresses page streams with one zlib writer, reset per page:
// making a new one for each of a thousand pages is most of the time it takes.
type deflater struct {
	buf bytes.Buffer
	zw  *zlib.Writer
}

func (z *deflater) deflate(data []byte) []byte {
	z.buf.Reset()
	if z.zw == nil {
		z.zw = zlib.NewWriter(&z.buf)
	} else {
		z.zw.Reset(&z.buf)
	}
	z.zw.Write(data)
	z.zw.Close()
	return z.buf.Bytes()
}

func (d *Doc) write(l *layout) []byte {
	w := &objWriter{}
	catalog, pagesRoot := w.reserve(), w.reserve()
	var fonts strings.Builder
	for i, f := range []string{"Helvetica", "Helvetica-Bold", "Courier"} {
		n := w.add("<< /Type /Font /Subtype /Type1 /BaseFont /" + f + " /Encoding /WinAnsiEncoding >>")
		fmt.Fprintf(&fonts, "/F%d %d 0 R ", i+1, n)
	}
	resources := w.add("<< /Font << " + fonts.String() + ">> >>")
	pageRefs := make([]int, len(l.pages))
	for i := range pageRefs {
		pageRefs[i] = w.reserve()
	}
	dest := func(m mark) string {
		return fmt.Sprintf("[%d 0 R /XYZ 0 %s 0]", pageRefs[m.page], num(m.y+6))
	}
	footer := fit(encode(d.title), Regular, 7.5, contentW-90)
	var z deflater
	for i, p := range l.pages {
		ops := bytes.Buffer{}
		ops.Write(p.ops.Bytes())
		for _, t := range p.nums {
			if t.target < len(l.tocMarks) {
				n := strconv.Itoa(l.marks[l.tocMarks[t.target]].page + 1)
				textOp(&ops, marginX+contentW-textWidth(Regular, 10, n), t.y, 10, 0, []run{{Regular, n}})
			}
		}
		textOp(&ops, marginX, 30, 7.5, 0.45, []run{{Regular, footer}})
		pn := fmt.Sprintf("Page %d of %d", i+1, len(l.pages))
		textOp(&ops, marginX+contentW-textWidth(Regular, 7.5, pn), 30, 7.5, 0.45, []run{{Regular, pn}})
		stream := z.deflate(ops.Bytes())
		content := w.add(fmt.Sprintf("<< /Length %d /Filter /FlateDecode >>\nstream\n", len(stream)) + string(stream) + "\nendstream")
		annots := ""
		for _, k := range p.links {
			if k.target >= len(l.tocMarks) {
				continue
			}
			n := w.add(fmt.Sprintf("<< /Type /Annot /Subtype /Link /Rect [%s %s %s %s] /Border [0 0 0] /Dest %s >>",
				num(k.x), num(k.y), num(k.x+k.w), num(k.y+k.h), dest(l.marks[l.tocMarks[k.target]])))
			annots += fmt.Sprintf(" %d 0 R", n)
		}
		if annots != "" {
			annots = " /Annots [" + annots + " ]"
		}
		w.set(pageRefs[i], fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %s %s] /Resources %d 0 R /Contents %d 0 R%s >>",
			pagesRoot, num(pageW), num(pageH), resources, content, annots))
	}
	var kids strings.Builder
	for _, r := range pageRefs {
		fmt.Fprintf(&kids, "%d 0 R ", r)
	}
	w.set(pagesRoot, fmt.Sprintf("<< /Type /Pages /Kids [ %s] /Count %d >>", kids.String(), len(pageRefs)))

	cat := fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R", pagesRoot)
	if len(l.marks) > 0 {
		type node struct {
			mark, ref int
			kids      []*node
		}
		var tops []*node
		for i, m := range l.marks {
			if m.level == 1 || len(tops) == 0 {
				tops = append(tops, &node{mark: i})
			} else {
				t := tops[len(tops)-1]
				t.kids = append(t.kids, &node{mark: i})
			}
		}
		root := w.reserve()
		for _, t := range tops {
			t.ref = w.reserve()
			for _, k := range t.kids {
				k.ref = w.reserve()
			}
		}
		item := func(n *node, parent int, sibs []*node, i int) {
			m := l.marks[n.mark]
			var b strings.Builder
			fmt.Fprintf(&b, "<< /Title %s /Parent %d 0 R /Dest %s", utf16Text(m.title), parent, dest(m))
			if i > 0 {
				fmt.Fprintf(&b, " /Prev %d 0 R", sibs[i-1].ref)
			}
			if i < len(sibs)-1 {
				fmt.Fprintf(&b, " /Next %d 0 R", sibs[i+1].ref)
			}
			if len(n.kids) > 0 {
				fmt.Fprintf(&b, " /First %d 0 R /Last %d 0 R /Count -%d", n.kids[0].ref, n.kids[len(n.kids)-1].ref, len(n.kids))
			}
			b.WriteString(" >>")
			w.set(n.ref, b.String())
		}
		for i, t := range tops {
			item(t, root, tops, i)
			for j, k := range t.kids {
				item(k, t.ref, t.kids, j)
			}
		}
		w.set(root, fmt.Sprintf("<< /Type /Outlines /First %d 0 R /Last %d 0 R /Count %d >>", tops[0].ref, tops[len(tops)-1].ref, len(tops)))
		cat += fmt.Sprintf(" /Outlines %d 0 R /PageMode /UseOutlines", root)
	}
	w.set(catalog, cat+" >>")
	info := w.add("<< /Title " + utf16Text(d.title) + " /Producer (ERP) >>")

	var out bytes.Buffer
	out.WriteString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	offs := make([]int, len(w.bodies))
	for i, b := range w.bodies {
		offs[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n", i+1)
		out.Write(b)
		out.WriteString("\nendobj\n")
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(w.bodies)+1)
	for _, o := range offs {
		fmt.Fprintf(&out, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root %d 0 R /Info %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(w.bodies)+1, catalog, info, xref)
	return out.Bytes()
}
