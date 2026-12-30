package ui_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adamf/jetway/pkg/pageguard"
	"github.com/adamf/wholesky/internal/ui"
	"github.com/adamf/wholesky/internal/ui/uitest"
)

// The front door, the page of the runs and the bar write no HTML from a
// value that is not escaped, and have no script in an attribute.
func TestThePagesWriteNoHTMLFromData(t *testing.T) {
	home := strings.NewReplacer("{{NAV}}", ui.Nav("start"), "{{PAGES}}", "[]", "{{DESKS}}", "[]").Replace(ui.HomeHTML)
	uitest.Guard(t, "the front door", home)
	uitest.Guard(t, "the page of the runs", strings.ReplaceAll(ui.RunsHTML, "{{NAV}}", ui.Nav("runs")))
	uitest.Guard(t, "the bar and a carrier's tabs", ui.Nav("start")+ui.CarrierTabs("UA", "rm"))
}

// The guard fails on a page that a person could write next: a value of
// the data in innerHTML, a value in an attribute for an event, an address
// that is a value, and a page with an escape function of its own. Each
// page here is the safe page with 1 thing wrong.
func TestTheGuardFailsOnANewPageWithABareValue(t *testing.T) {
	page := func(script string) string {
		return "<!doctype html><div id=out></div><script>" + ui.SafeJS + script + "</script>"
	}
	safe := `fetch("/x.json").then(r=>r.json()).then(d=>{ document.getElementById("out").innerHTML="<b>"+esc(d.name)+"</b> <a href='/ops/"+esc(d.code)+"'>"+d.flights.toFixed(0)+"</a>"; });`
	if f := pageguard.CheckPage(page(safe), uitest.Options()); len(f) != 0 {
		t.Fatalf("the guard fails the safe page:%s", pageguard.Describe(f))
	}
	for name, script := range map[string]string{
		"a bare value in innerHTML":        strings.Replace(safe, "esc(d.name)", "d.name", 1),
		"a bare value in an attribute":     strings.Replace(safe, "esc(d.code)", "d.code", 1),
		"a field that holds a number":      strings.Replace(safe, "d.flights.toFixed(0)", "d.flights", 1),
		"an address that is a value":       strings.Replace(safe, "href='/ops/\"+esc(d.code)", "href='\"+esc(d.code)", 1),
		"a value in an event's attribute":  strings.Replace(safe, "<b>\"+esc(d.name)", "<b onclick='go(\\\"\"+esc(d.name)+\"\\\")'>\"+esc(d.name)", 1),
		"insertAdjacentHTML":               `fetch("/x.json").then(r=>r.json()).then(d=>{ document.body.insertAdjacentHTML("beforeend", "<p>"+d.note+"</p>"); });`,
		"HTML through a variable":          `fetch("/x.json").then(r=>r.json()).then(d=>{ let rows=""; for(const x of d.list) rows+="<li>"+x.name+"</li>"; document.getElementById("out").innerHTML=rows; });`,
		"HTML through a function":          `function row(x){ return "<li>"+x.name+"</li>"; } fetch("/x.json").then(r=>r.json()).then(d=>{ document.getElementById("out").innerHTML=d.list.map(row).join(""); });`,
		"a template with a value":          "fetch(\"/x.json\").then(r=>r.json()).then(d=>{ document.getElementById(\"out\").innerHTML=`<b>${d.name}</b>`; });",
		"a javascript: address":            `document.getElementById("out").innerHTML="<a href='javascript:void(0)'>x</a>";`,
		"a timer with a string":            `setTimeout("load()", 100);`,
		"an address of the page from data": `fetch("/x.json").then(r=>r.json()).then(d=>{ location.href=d.next; });`,
	} {
		if f := pageguard.CheckPage(page(script), uitest.Options()); len(f) == 0 {
			t.Errorf("the guard passes a page with %s", name)
		}
	}
	// A page with an escape function of its own, which may escape less.
	own := "<!doctype html><script>function esc(s){ return s; } document.body.innerHTML=esc(location.hash);</script>"
	if f := pageguard.CheckPage(own, uitest.Options()); len(f) == 0 {
		t.Error("the guard passes a page with an escape function of its own")
	}
	if f := pageguard.CheckPage(`<!doctype html><button onclick="go()">go</button><script>`+ui.SafeJS+`</script>`, uitest.Options()); len(f) == 0 {
		t.Error("the guard passes a page with script in an attribute of its markup")
	}
}

// The shared helper does what the guard trusts it to do. node runs it:
// the test is skipped where node is not installed.
func TestTheSharedHelperEscapes(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	file := filepath.Join(t.TempDir(), "safe.js")
	script := ui.SafeJS + `
const set=[]; const e={setAttribute:(k,v)=>set.push(k)};
setattrs(e,{x:1,class:"a",onclick:"x()",ONLOAD:"x()",href:"/a","xlink:href":"/a",src:"/a",style:"x",fill:"red"});
console.log(JSON.stringify({
  text: esc("<img src=x onerror=a()>&\"'"), nothing: esc(null), number: esc(12.5),
  links: ["/ops/UA","/audit.json?limit=5","#top","?a=1","./x","https://example.org/a","http://example.org/a","//example.org/a","/\\example.org","javascript:a()","JaVaScRiPt:a()"," javascript:a()","data:text/html,x","vbscript:a()","/a b","/a'b\"<"].map(weblink),
  set: set}));`
	if err := os.WriteFile(file, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, file).CombinedOutput()
	if err != nil {
		t.Fatalf("the helper does not run: %s", out)
	}
	var got struct {
		Text, Nothing, Number string
		Links, Set            []string
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	// The 5 characters that begin markup or end an attribute are each an
	// entity. Nothing is the empty text, and a number is its digits.
	if want := "&lt;img src=x onerror=a()&gt;&amp;&quot;&#39;"; got.Text != want {
		t.Errorf("esc gives %q, want %q", got.Text, want)
	}
	if got.Nothing != "" || got.Number != "12.5" {
		t.Errorf("esc of nothing is %q and of 12.5 is %q", got.Nothing, got.Number)
	}
	// An address of this site and an http address pass. Each other is "#":
	// another site without a scheme, a scheme that holds script, an
	// address with a space. The last address passes with its quotes and
	// its bracket as entities.
	want := []string{"/ops/UA", "/audit.json?limit=5", "#top", "?a=1", "./x", "https://example.org/a", "http://example.org/a", "#", "#", "#", "#", "#", "#", "#", "#", "/a&#39;b&quot;&lt;"}
	if strings.Join(got.Links, " ") != strings.Join(want, " ") {
		t.Errorf("weblink gives\n%q, want\n%q", got.Links, want)
	}
	// Of the 9 attributes, the 4 that hold no script and no address are set.
	if strings.Join(got.Set, " ") != "x class fill" {
		t.Errorf("setattrs set %q, want x class fill", got.Set)
	}
}

// A page is served with a policy that names a new nonce, and each of its
// script and style elements has it. An answer that is not a page has the
// policy that runs nothing.
func TestAPageIsServedWithANonce(t *testing.T) {
	page := "<!doctype html><style>b{}</style><b>x</b><script>1</script><script>2</script>"
	h := ui.Secure(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/page" {
			ui.WritePage(w, page)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"holder":"<b>"}`)) //nolint:errcheck
	}))
	first := uitest.Served(t, h, "/page")
	second := uitest.Served(t, h, "/page")
	if first == second {
		t.Error("2 answers have the same nonce")
	}
	if n := strings.Count(first, `nonce="`); n != 3 {
		t.Errorf("%d elements have a nonce, want the 1 style and the 2 scripts", n)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/data.json", nil))
	for k, want := range map[string]string{"X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer", "Content-Security-Policy": ui.AnswerPolicy} {
		if got := rec.Header().Get(k); got != want {
			t.Errorf("an answer that is not a page has %s %q, want %q", k, got, want)
		}
	}
	if !strings.HasPrefix(ui.AnswerPolicy, "default-src 'none'") {
		t.Errorf("the policy of an answer that is not a page lets it load something: %q", ui.AnswerPolicy)
	}
	// The document that a browser makes of such an answer has no origin,
	// and so not the storage of the world's site.
	if !strings.HasSuffix(ui.AnswerPolicy, "; sandbox") {
		t.Errorf("the policy of an answer that is not a page has no sandbox: %q", ui.AnswerPolicy)
	}
}
