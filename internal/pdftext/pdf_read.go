package pdftext

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"strings"
)

// Text reads back the text of a PDF this package wrote, one line per text
// object, by inflating each page stream and reading its strings. Tests use
// it to check what a document says; it is not a general PDF reader.
func Text(pdf []byte) (string, error) {
	var out strings.Builder
	marker := []byte(">>\nstream\n")
	rest := pdf
	for {
		i := bytes.Index(rest, marker)
		if i < 0 {
			break
		}
		start := bytes.LastIndex(rest[:i], []byte("<<"))
		if start < 0 {
			return "", fmt.Errorf("pdftext: stream without a dictionary")
		}
		var n int
		if _, err := fmt.Sscanf(string(rest[start:i]), "<< /Length %d", &n); err != nil {
			return "", fmt.Errorf("pdftext: stream length: %w", err)
		}
		from := i + len(marker)
		if from+n > len(rest) {
			return "", fmt.Errorf("pdftext: stream runs past the end of the file")
		}
		zr, err := zlib.NewReader(bytes.NewReader(rest[from : from+n]))
		if err != nil {
			return "", fmt.Errorf("pdftext: inflate: %w", err)
		}
		ops, err := io.ReadAll(zr)
		if err != nil {
			return "", fmt.Errorf("pdftext: inflate: %w", err)
		}
		readOps(ops, &out)
		rest = rest[from+n:]
	}
	return out.String(), nil
}

func readOps(ops []byte, out *strings.Builder) {
	for i := 0; i < len(ops); {
		c := ops[i]
		if c == '(' {
			i = readLiteral(ops, i+1, out)
			continue
		}
		if c == 'E' && i+1 < len(ops) && ops[i+1] == 'T' && (i == 0 || ops[i-1] == ' ' || ops[i-1] == '\n') {
			out.WriteByte('\n')
		}
		i++
	}
}

// readLiteral reads a string literal from just past its "(" and returns the
// index after its ")".
func readLiteral(ops []byte, i int, out *strings.Builder) int {
	depth := 1
	for i < len(ops) {
		c := ops[i]
		i++
		switch c {
		case '\\':
			if i >= len(ops) {
				return i
			}
			if d := ops[i]; d >= '0' && d <= '7' {
				v := 0
				for k := 0; k < 3 && i < len(ops) && ops[i] >= '0' && ops[i] <= '7'; k++ {
					v = v*8 + int(ops[i]-'0')
					i++
				}
				out.WriteRune(decodeByte(byte(v)))
				continue
			}
			out.WriteRune(decodeByte(ops[i]))
			i++
		case '(':
			depth++
			out.WriteByte('(')
		case ')':
			depth--
			if depth == 0 {
				return i
			}
			out.WriteByte(')')
		default:
			out.WriteRune(decodeByte(c))
		}
	}
	return i
}

func decodeByte(c byte) rune {
	if c < 0x80 || c >= 0xA0 {
		return rune(c)
	}
	for r, b := range winAnsiHigh {
		if b == c {
			return r
		}
	}
	return '?'
}
