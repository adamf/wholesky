package airline

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Free text that a person or a model gives the world: the name of a
// holder, a model's name, a note, the reason of a lever, the name of a
// run. The world keeps it, puts it on tapes and in the audit, and shows
// it on the pages of other people.
//
// The pages are safe with any bytes: each page puts a value into its
// markup as text. The limits here are a second wall, and they keep a
// tape and a table easy to read: a text has a length, and it has no
// character that draws nothing or that changes the direction of the
// text beside it.

// Limits of the free texts, in characters.
const (
	MaxHolderChars = 80
	MaxLeverChars  = 200
)

// FreeText gives s as the world keeps it: valid UTF-8, with each tab and
// line end as 1 space, with no other control character and no character
// that changes the direction of text, without space at its 2 ends, and
// cut to most characters.
func FreeText(s string, most int) string {
	s = strings.ToValidUTF8(s, "")
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\t' || r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029:
			// A tab, a line end, and the 2 separators of lines and of
			// paragraphs.
			b.WriteByte(' ')
		case unicode.IsControl(r), r == utf8.RuneError:
		case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x200e, r == 0x200f, r == 0xfeff:
			// Marks and overrides of direction, and the byte order mark.
		default:
			b.WriteRune(r)
		}
	}
	s = strings.TrimSpace(b.String())
	if most > 0 && utf8.RuneCountInString(s) > most {
		n := 0
		for i := range s {
			if n == most {
				s = strings.TrimSpace(s[:i])
				break
			}
			n++
		}
	}
	return s
}

// clean applies FreeText to each text of a lever that the world keeps or
// shows. A code of a flight or of an airport is cut to 80 characters: the
// world refuses a code that it does not know.
func (a *Action) clean() {
	for _, p := range []*string{&a.Kind, &a.Flight, &a.Board, &a.Class, &a.Status, &a.From, &a.To, &a.Unit, &a.Choice, &a.Policy, &a.Tail, &a.With, &a.WithBoard, &a.Days} {
		*p = FreeText(*p, MaxHolderChars)
	}
	a.Reason = FreeText(a.Reason, MaxLeverChars)
}
