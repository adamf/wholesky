package ui_test

import (
	"crypto/sha256"
	"encoding/base64"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/adamf/jetway/pkg/pageguard"
	"github.com/adamf/wholesky/internal/ui"
	"github.com/adamf/wholesky/internal/ui/uitest"
)

// player is the 1 script of another site that the pages of the public
// replay load: the player of the terminal's recording. Each other script
// of another site is a finding.
const player = "https://cdn.jsdelivr.net/npm/asciinema-player@3.17.0/dist/bundle/asciinema-player.min.js"

// The 3 pages of docs/replay are static files of the public site. They
// are not served by the world, and they get the same guard: no HTML from
// a value that is not escaped, the shared helper as their escape
// function, and no script of another site but the player.
//
// The replay takes a recording from ?src=. It takes a path of its own
// site and no other address, and its policy lets its 1 script run by the
// hash of the script: a change of the script without a new hash fails
// here, and scripts/replayhash.py writes the hash.
func TestThePublicReplayPagesWriteNoHTMLFromData(t *testing.T) {
	o := uitest.Options()
	o.Scripts = []string{player}
	pages := map[string]string{}
	for _, name := range []string{"index.html", "day.html", "terminal.html"} {
		b, err := os.ReadFile("../../docs/replay/" + name)
		if err != nil {
			t.Fatal(err)
		}
		pages[name] = string(b)
		if f := pageguard.CheckPage(string(b), o); len(f) > 0 {
			t.Errorf("docs/replay/%s can make markup from data in %d places:%s", name, len(f), pageguard.Describe(f))
		}
	}
	for _, name := range []string{"index.html", "day.html"} {
		if !strings.Contains(pages[name], strings.TrimSpace(ui.SafeJS)) {
			t.Errorf("docs/replay/%s has not the shared helper as the world's pages have it", name)
		}
	}
	index := pages["index.html"]
	for _, want := range []string{
		`const asked=params.get("src");`,
		`const src=asked?sameSite(asked):`,
		`x.origin===location.origin?x.pathname+x.search:""`,
		`if(!src){ $("#summary").textContent="a recording is a file of this site`,
	} {
		if !strings.Contains(index, want) {
			t.Errorf("docs/replay/index.html lacks %q: ?src= must take a path of the page's own site only", want)
		}
	}
	if strings.Contains(index, `params.get("src")||`) {
		t.Error("docs/replay/index.html gives ?src= to fetch as it is")
	}
	script := regexp.MustCompile(`(?s)<script>(.*?)</script>`).FindAllStringSubmatch(index, -1)
	if len(script) != 1 {
		t.Fatalf("docs/replay/index.html has %d scripts, want 1", len(script))
	}
	sum := sha256.Sum256([]byte(script[0][1]))
	hash := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	meta := regexp.MustCompile(`<meta http-equiv="Content-Security-Policy" content="([^"]*)">`).FindStringSubmatch(index)
	if meta == nil {
		t.Fatal("docs/replay/index.html has no policy")
	}
	if !strings.Contains(meta[1], "script-src "+hash+";") {
		t.Errorf("the policy of docs/replay/index.html has not the hash of its script, %s: run scripts/replayhash.py\n%s", hash, meta[1])
	}
	for _, want := range []string{"default-src 'self'", "connect-src 'self'", "object-src 'none'", "base-uri 'none'"} {
		if !strings.Contains(meta[1], want) {
			t.Errorf("the policy of docs/replay/index.html lacks %s", want)
		}
	}
}
