package airline

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/adamf/wholesky/internal/ui/uitest"
)

// Each page of the airlines writes no HTML from a value that is not
// escaped, has no script in an attribute, and is served with a policy
// that runs only the page's own scripts. The guard reads the page as the
// server sends it. A new sink with a bare value fails here: see
// TestTheGuardFailsOnANewPageWithABareValue in internal/ui for what the
// guard sees.
func TestThePagesWriteNoHTMLFromData(t *testing.T) {
	mux := http.NewServeMux()
	(&Server{}).Routes(mux)
	for _, p := range []string{"/ops/", "/ops/UA", "/noc/UA", "/rm/UA", "/replay/UA", "/replay/0123456789ab", "/audit", "/audit/UA"} {
		uitest.Guard(t, "GET "+p, uitest.Served(t, mux, p))
	}
}

// The world's data has markup in each free text that a holder gives: the
// name of the holder of a seat and of a role, the name of a model, a
// note, and the reason of a lever. The answers that carry them are JSON,
// and the bytes have no angle bracket: the page gets the text as a
// string, and its script puts it into the page as text.
func TestTheAnswersCarryMarkupAsText(t *testing.T) {
	const mark = "<img src=x onerror=a()>'\""
	reg := New(0)
	reg.Audit = NewAudit()
	_, token, err := reg.TakeAs("UA", "holder"+mark, "model", "model"+mark)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := reg.Give("UA", token, "role"+mark, "model", "rmodel"+mark, []string{"ops"}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Note("UA", token, "note"+mark); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	// The carrier is one that the world of the test has: a read of a
	// carrier that the world does not have is refused.
	(&Server{Reg: reg, World: &actWorld{}}).Routes(mux)
	// A lever with markup in its reason and in the code of its flight:
	// the audit has the lever as it was asked.
	post := httptest.NewRequest(http.MethodPost, "/carrier/UA/act", strings.NewReader("{\"kind\":\"cancel\",\"flight\":\"BA1<b>\",\"board\":\"LHR\",\"reason\":\"reason<i>'\"}"))
	post.Header.Set("X-Seat-Token", token)
	mux.ServeHTTP(httptest.NewRecorder(), post)
	seen := map[string]bool{}
	for _, p := range []string{"/carrier/UA/tape", "/carrier/UA/audit", "/audit.json", "/carrier/UA/recording.json", "/carrier/UA/open", "/recordings.json"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, p, nil)
		req.Header.Set("X-Seat-Token", token)
		mux.ServeHTTP(rec, req)
		body := rec.Body.String()
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s: %d %s", p, rec.Code, body)
			continue
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
			t.Errorf("GET %s has the type %q", p, ct)
		}
		if strings.ContainsAny(body, "<>") {
			t.Errorf("GET %s has an angle bracket in its bytes: %.200s", p, body)
		}
		for _, w := range []string{"holder", "model", "role", "rmodel", "note", "reason"} {
			// The text is in the answer, with its bracket as the JSON
			// escape of 6 characters.
			if strings.Contains(body, w+"\\u003c") {
				seen[w] = true
			}
		}
	}
	for _, w := range []string{"holder", "model", "role", "rmodel", "note", "reason"} {
		if !seen[w] {
			t.Errorf("no answer carries the %s's text: the test does not read the data", w)
		}
	}
}

// A free text of the world has a length and no control character. A tab
// and a line end are 1 space each. A character that changes the
// direction of the text beside it is taken out. The cut is at a whole
// character.
func TestAFreeTextHasALengthAndNoControlCharacter(t *testing.T) {
	for _, tc := range []struct {
		in   string
		most int
		want string
	}{
		{"  Ada Lovelace \n", 80, "Ada Lovelace"},
		{"a\tb\nc\r\nd", 80, "a b c  d"},
		{"a\x00b\x07c\x1bd\x7fe", 80, "abcde"},
		// U+202E turns the text after it from right to left, U+2066
		// isolates it, and U+FEFF draws nothing.
		{"ab\u202ecd\u2066ef\ufeffg", 80, "abcdefg"},
		{"a\xffb", 80, "ab"},
		{"<b>'\"&", 80, "<b>'\"&"},
		// 5 characters of 2 bytes each, cut to 3: 6 bytes, and not 3.
		{"ééééé", 3, "ééé"},
		{"abc def", 4, "abc"},
		{"", 80, ""},
	} {
		got := FreeText(tc.in, tc.most)
		if got != tc.want {
			t.Errorf("FreeText(%q, %d) = %q, want %q", tc.in, tc.most, got, tc.want)
		}
		if !utf8.ValidString(got) {
			t.Errorf("FreeText(%q, %d) is not valid UTF-8", tc.in, tc.most)
		}
	}
	// The doors: a holder of 200 characters is kept as 80, a model's name
	// too, and a line end in a name is a space.
	long := strings.Repeat("é", 200)
	reg := New(0)
	seat, token, err := reg.TakeAs("BA", "Ada\nLovelace\x00"+long, "model", long)
	if err != nil {
		t.Fatal(err)
	}
	if n := utf8.RuneCountInString(seat.Holder); n != 80 || !strings.HasPrefix(seat.Holder, "Ada Lovelaceé") {
		t.Errorf("the holder has %d characters, want 80: %q", n, seat.Holder)
	}
	if n := utf8.RuneCountInString(seat.Model); n != 80 {
		t.Errorf("the model's name has %d characters, want 80", n)
	}
	role, _, err := reg.Give("BA", token, long, "person", "", []string{"ops"})
	if err != nil {
		t.Fatal(err)
	}
	if n := utf8.RuneCountInString(role.Holder); n != 80 {
		t.Errorf("the holder of the role has %d characters, want 80", n)
	}
	if _, _, err := reg.TakeAs("LH", "\x00\x01 \n", "", ""); err == nil {
		t.Error("a seat was taken with a name of control characters only")
	}
	a := Action{Kind: "cancel", Flight: "BA1\x00", Reason: strings.Repeat("r", 300) + "\n"}
	a.clean()
	if a.Flight != "BA1" || len(a.Reason) != 200 {
		t.Errorf("the lever keeps the flight %q and a reason of %d characters, want BA1 and 200", a.Flight, len(a.Reason))
	}
}
