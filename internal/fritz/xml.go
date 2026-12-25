package fritz

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// win1252Table maps bytes 0x80..0x9F in Windows-1252 to their Unicode code points.
// Unassigned slots map to U+FFFD (replacement character).
var win1252Table = [32]rune{
	0x20AC, 0xFFFD, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021, // 0x80-0x87
	0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0xFFFD, 0x017D, 0xFFFD, // 0x88-0x8F
	0xFFFD, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014, // 0x90-0x97
	0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0xFFFD, 0x017E, 0x0178, // 0x98-0x9F
}

// NewXMLDecoder creates an xml.Decoder configured with a CharsetReader supporting
// UTF-8, US-ASCII, ISO-8859-1 (latin1/latin-1/iso8859-1), and Windows-1252 (cp1252).
func NewXMLDecoder(r io.Reader) *xml.Decoder {
	dec := xml.NewDecoder(r)
	dec.CharsetReader = charsetReader
	return dec
}

func charsetReader(charset string, input io.Reader) (io.Reader, error) {
	switch strings.ToLower(strings.TrimSpace(charset)) {
	case "utf-8", "utf8", "us-ascii", "ascii":
		return input, nil
	case "iso-8859-1", "iso8859-1", "iso88591", "latin1", "latin-1", "l1":
		return &singleByteUTF8Reader{r: input, win1252: false}, nil
	case "windows-1252", "cp1252", "win1252":
		return &singleByteUTF8Reader{r: input, win1252: true}, nil
	default:
		return nil, fmt.Errorf("unsupported XML charset: %q", charset)
	}
}

type singleByteUTF8Reader struct {
	r       io.Reader
	win1252 bool
	pending []byte
}

func (s *singleByteUTF8Reader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if len(s.pending) > 0 {
		n := copy(p, s.pending)
		s.pending = s.pending[n:]
		if len(s.pending) == 0 {
			s.pending = s.pending[:0]
		}
		return n, nil
	}

	raw := make([]byte, max(1, len(p)/2))
	n, err := s.r.Read(raw)
	if n == 0 {
		return 0, err
	}

	var buf [utf8.UTFMax]byte
	written := 0
	for i := 0; i < n; i++ {
		b := raw[i]
		var r rune
		if s.win1252 && b >= 0x80 && b <= 0x9F {
			r = win1252Table[b-0x80]
		} else {
			r = rune(b)
		}
		if r < utf8.RuneSelf {
			if written < len(p) {
				p[written] = byte(r)
				written++
			} else {
				s.pending = append(s.pending, byte(r))
			}
			continue
		}
		k := utf8.EncodeRune(buf[:], r)
		if written+k <= len(p) {
			copy(p[written:], buf[:k])
			written += k
		} else {
			s.pending = append(s.pending, buf[:k]...)
		}
	}
	if written == 0 && len(s.pending) > 0 {
		copied := copy(p, s.pending)
		s.pending = s.pending[copied:]
		if len(s.pending) == 0 {
			s.pending = s.pending[:0]
		}
		if len(s.pending) > 0 {
			return copied, nil
		}
		return copied, err
	}
	if len(s.pending) > 0 && errors.Is(err, io.EOF) {
		return written, nil
	}
	return written, err
}
