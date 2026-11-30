package pdftext

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"testing"
)

func TestEncodeMapsToWinAnsi(t *testing.T) {
	bom := string(rune(0xFEFF))
	cases := map[string]string{
		"plain":         "plain",
		"₹5 → ok":       "Rs 5 -> ok",
		"café":          "caf\xe9",
		"“q” – x":       "\x93q\x94 \x96 x",
		"漢":             "?",
		"a" + bom + "b": "ab",
		"a\tb":          "a    b",
		"bell\x07":      "bell?",
		"≤ ≥":           "<= >=",
	}
	for in, want := range cases {
		if got := encode(in); got != want {
			t.Errorf("encode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLiteralEscapes(t *testing.T) {
	if got := literal("a(b)\\"); got != `(a\(b\)\\)` {
		t.Errorf("literal = %s", got)
	}
	if got := literal("\xe9\n"); got != `(\351\012)` {
		t.Errorf("literal = %s", got)
	}
}

func TestInlineMarksCode(t *testing.T) {
	got := Inline("Send `X-Tenant-ID: <code>` on every call.", Regular)
	want := []Span{{Regular, "Send "}, {Mono, "X-Tenant-ID: <code>"}, {Regular, " on every call."}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("Inline = %v, want %v", got, want)
	}
}

func TestWrapKeepsWordsAndWidth(t *testing.T) {
	long := strings.Repeat("x", 300)
	text := "The quick brown fox jumps over the lazy dog " + long + " and then  stops."
	spans := []Span{{Regular, text}, {Mono, " /api/public/v1/me"}, {Bold, "!"}}
	const width = 200.0
	lines := wrap(tokenize(spans), bodySize, width)
	if len(lines) < 3 {
		t.Fatalf("want several lines, got %d", len(lines))
	}
	var all strings.Builder
	for i, ln := range lines {
		w := 0.0
		for _, r := range ln {
			w += textWidth(r.style, bodySize, r.text)
			all.WriteString(r.text)
		}
		if w > width+0.01 {
			t.Errorf("line %d is %.1fpt, wider than %.0f", i, w, width)
		}
		all.WriteString(" ")
	}
	flat := strings.ReplaceAll(all.String(), " ", "")
	wantFlat := strings.ReplaceAll(text+" /api/public/v1/me!", " ", "")
	if flat != wantFlat {
		t.Errorf("wrapped text lost characters:\n got %q\nwant %q", flat, wantFlat)
	}
}

func TestFitCutsToTheLongestPrefix(t *testing.T) {
	if got := fit("short", Regular, 10, 200); got != "short" {
		t.Errorf("text that fits changed: %q", got)
	}
	s := strings.Repeat("Wide words ", 40)
	const width = 120.0
	got := fit(s, Regular, 10, width)
	if !strings.HasSuffix(got, "...") || textWidth(Regular, 10, got) > width {
		t.Fatalf("fit gave %q (%.1fpt)", got, textWidth(Regular, 10, got))
	}
	n := len(got) - 3
	if s[:n] != got[:n] || textWidth(Regular, 10, s[:n+1]+"...") <= width {
		t.Errorf("fit did not keep the longest prefix: %q", got)
	}
	if got := fit("WWWW", Bold, 10, 1); got != "..." {
		t.Errorf("nothing fits: got %q, want ...", got)
	}
}

func TestTokenizeSpacesBetweenSpans(t *testing.T) {
	toks := tokenize([]Span{{Regular, "Send it as "}, {Mono, "Bearer <key>"}, {Regular, ". Then\ncall"}})
	var got []string
	for _, k := range toks {
		switch {
		case k.brk:
			got = append(got, "|")
		case k.space:
			got = append(got, "_"+k.text)
		default:
			got = append(got, k.text)
		}
	}
	want := "Send _it _as _Bearer _<key> . _Then | call"
	if s := strings.Join(got, " "); s != want {
		t.Fatalf("tokens = %q, want %q", s, want)
	}
}

func sampleDoc() *Doc {
	d := New("Sample API docs")
	d.Title("Sample API docs")
	d.Para(Span{Regular, "Client: "}, Span{Bold, "DEMO"})
	d.Contents()
	d.Heading(1, "Alpha")
	for i := 0; i < 90; i++ {
		d.Para(Span{Regular, fmt.Sprintf("Paragraph %d says something long enough to take a line or two on the page.", i)})
	}
	d.Heading(2, "Alpha one")
	var code strings.Builder
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&code, "line %d {\"key\": \"value\"}\n", i)
	}
	d.Code(code.String())
	d.PageBreak()
	d.Heading(1, "Beta (second)")
	rows := make([][]string, 80)
	for i := range rows {
		rows[i] = []string{fmt.Sprintf("row %d", i), "string", "A description that wraps over more than one line in its narrow column."}
	}
	d.Table(Table{Head: []string{"Field", "Type", "About"}, Rows: rows, Widths: []float64{2, 1, 4}, Mono: []bool{true}})
	d.Bullet(Inline("Add an `Idempotency-Key` header to every write.", Regular)...)
	d.Small(Span{Regular, "The end."})
	return d
}

func TestLayoutPagesAndContents(t *testing.T) {
	l := sampleDoc().layout()
	if len(l.pages) < 6 {
		t.Fatalf("want at least 6 pages, got %d", len(l.pages))
	}
	if len(l.tocMarks) != 2 {
		t.Fatalf("contents entries = %d, want 2", len(l.tocMarks))
	}
	alpha, beta := l.marks[l.tocMarks[0]], l.marks[l.tocMarks[1]]
	if alpha.title != "Alpha" || beta.title != "Beta (second)" {
		t.Fatalf("contents = %q, %q", alpha.title, beta.title)
	}
	if alpha.page != 1 {
		t.Errorf("Alpha starts on page %d, want 2 (after the contents)", alpha.page+1)
	}
	if beta.page <= alpha.page+2 {
		t.Errorf("Beta on page %d, want well after Alpha on %d", beta.page+1, alpha.page+1)
	}
	if len(l.marks) != 3 || l.marks[1].title != "Alpha one" || l.marks[1].level != 2 {
		t.Errorf("bookmarks = %+v", l.marks)
	}
	if len(l.pages[0].links) != 2 || len(l.pages[0].nums) != 2 {
		t.Errorf("contents page has %d links and %d numbers, want 2 and 2", len(l.pages[0].links), len(l.pages[0].nums))
	}
}

func TestBytesIsAWellFormedPDF(t *testing.T) {
	pdf := sampleDoc().Bytes()
	if !bytes.HasPrefix(pdf, []byte("%PDF-1.7\n")) || !bytes.HasSuffix(pdf, []byte("%%EOF\n")) {
		t.Fatal("missing PDF header or end marker")
	}
	// Every xref offset points at its object.
	i := bytes.LastIndex(pdf, []byte("startxref\n"))
	xref, err := strconv.Atoi(strings.TrimSpace(strings.SplitN(string(pdf[i+len("startxref\n"):]), "\n", 2)[0]))
	if err != nil || !bytes.HasPrefix(pdf[xref:], []byte("xref\n0 ")) {
		t.Fatalf("startxref does not point at the xref table (%v)", err)
	}
	lines := strings.Split(string(pdf[xref:]), "\n")
	var size int
	fmt.Sscanf(lines[1], "0 %d", &size)
	for n := 1; n < size; n++ {
		entry := lines[2+n]
		if len(entry)+1 != 20 {
			t.Fatalf("xref entry %d is %d bytes, want 20", n, len(entry)+1)
		}
		off, _ := strconv.Atoi(entry[:10])
		if want := fmt.Sprintf("%d 0 obj\n", n); !bytes.HasPrefix(pdf[off:], []byte(want)) {
			t.Fatalf("xref entry %d points at %q", n, pdf[off:off+12])
		}
	}
	pages := bytes.Count(pdf, []byte("/Type /Page /Parent"))
	for _, want := range []string{"/Type /Outlines", "/Subtype /Link", "/BaseFont /Courier", "/PageMode /UseOutlines"} {
		if !bytes.Contains(pdf, []byte(want)) {
			t.Errorf("PDF lacks %q", want)
		}
	}

	text, err := Text(pdf)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Sample API docs", "Contents", "Alpha", "Beta (second)", "Alpha one",
		"line 0 {\"key\": \"value\"}", "line 199 {\"key\": \"value\"}", "row 79",
		"Idempotency-Key", "The end.", fmt.Sprintf("Page 1 of %d", pages), fmt.Sprintf("Page %d of %d", pages, pages),
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q", want)
		}
	}
	if strings.Count(text, "line 57 {") != 1 {
		t.Errorf("a code line is missing or repeated across the page split")
	}
	if strings.Count(text, "Field") < 2 {
		t.Errorf("table header not repeated on its next page")
	}
}

func TestEmptyDocIsOnePage(t *testing.T) {
	pdf := New("Empty").Bytes()
	if n := bytes.Count(pdf, []byte("/Type /Page /Parent")); n != 1 {
		t.Fatalf("pages = %d, want 1", n)
	}
	if bytes.Contains(pdf, []byte("/Outlines")) {
		t.Error("an empty document should have no bookmarks")
	}
}
