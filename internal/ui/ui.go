// Package ui is what every page of a world shares: the bar across the top
// that says where you are and what else there is, and the tabs of a
// carrier. A visitor who lands on any page can reach every other one.
package ui

import (
	"html"
	"strings"
)

// Section is one part of the world that has a page.
type Section struct {
	Key, Href, Label, About string
}

// Sections are the parts of the world, in the order the bar shows them.
var Sections = []Section{
	{"start", "/", "Start", "What this world is, and what you can do in it"},
	{"sky", "/eye", "Sky", "The globe: each aircraft, airport and message as it happens"},
	{"airlines", "/ops/", "Airlines", "Every carrier with its scorecard. Take one and run it"},
	{"runs", "/runs", "Runs", "Start a run and stop it, set its pace and its scoring, plan its events, and read the runs before it"},
	{"systems", "/fleet", "Systems", "Each system in the world, its links and its messages"},
	{"traffic", "/stats", "Traffic", "Message rates by format and by kind"},
	{"switch", "/switch/", "Switch", "The console of the message switch that every system dials"},
}

// CSS styles the bar and the tabs. It uses the colours every page has.
const CSS = `
  #wsnav { display:flex; gap:4px; align-items:center; padding:7px 14px; background:#06090d; border-bottom:1px solid #1d2836;
    font:13px/1.4 "SF Mono", ui-monospace, Menlo, monospace; white-space:nowrap; overflow-x:auto; position:relative; z-index:6; pointer-events:auto; }
  #wsnav a { color:#8fa6bc; text-decoration:none; padding:3px 9px; border-radius:4px; }
  #wsnav a:hover { color:#e8eef4; background:#0f1721; }
  #wsnav a.on { color:#e8eef4; background:#122030; }
  #wsnav a.brand { color:#e8eef4; font-weight:600; letter-spacing:.08em; padding-left:4px; margin-right:8px; }
  #wsnav .sp { flex:1; }
  #wstabs { display:flex; gap:2px; align-items:center; padding:6px 14px 0; background:#080d13; border-bottom:1px solid #1d2836;
    font:13px/1.4 "SF Mono", ui-monospace, Menlo, monospace; white-space:nowrap; overflow-x:auto; }
  #wstabs b { color:#e8eef4; font-weight:600; letter-spacing:.06em; margin-right:6px; }
  #wstabs .nm { color:#5b6b7d; margin-right:14px; }
  #wstabs a { color:#8fa6bc; text-decoration:none; padding:5px 11px 6px; border:1px solid transparent; border-bottom:0; border-radius:5px 5px 0 0; }
  #wstabs a:hover { color:#e8eef4; }
  #wstabs a.on { color:#e8eef4; background:#06090d; border-color:#1d2836; margin-bottom:-1px; padding-bottom:7px; }
`

// Nav is the bar across the top of a page. active is the key of the
// section the page belongs to.
func Nav(active string) string {
	var b strings.Builder
	b.WriteString(`<nav id="wsnav" aria-label="the world"><a class="brand" href="/" title="` + html.EscapeString(Sections[0].About) + `">WHOLESKY</a>`)
	for _, s := range Sections {
		class := ""
		if s.Key == active {
			class = ` class="on" aria-current="page"`
		}
		b.WriteString(`<a href="` + s.Href + `"` + class + ` title="` + html.EscapeString(s.About) + `">` + s.Label + `</a>`)
	}
	b.WriteString(`<span class="sp"></span><a href="https://github.com/adamf/wholesky#readme" title="The documentation and the source">Docs</a></nav>`)
	return b.String()
}

// Desk is one of a carrier's pages.
type Desk struct {
	Key, Path, Label, About string
}

// Desks are a carrier's pages, in the order its tabs show them. Path has
// the carrier's code where %s is.
var Desks = []Desk{
	{"airline", "/ops/%s", "Airline", "The scorecard, the decisions the day asks for, each department and its levers"},
	{"rm", "/rm/%s", "Revenue management", "Each departure's classes, limits, forecast and bid price, the strategy the booking window is sold under, and a trial of another"},
	{"noc", "/noc/%s", "Operations centre", "Weather, slots and crews, and what a disruption will cost under each recovery policy"},
	{"console", "/node/%s/", "Reservations and airport", "The carrier's own systems: its bookings, its departures, and each message it sends and receives"},
	{"run", "/replay/%s", "The run", "What the seat's holder decided and did, played back against the clock"},
}

// CarrierTabs is the row of a carrier's pages under the bar. code must be
// a designator that is safe to print: letters and digits.
func CarrierTabs(code, active string) string {
	var b strings.Builder
	b.WriteString(`<nav id="wstabs" aria-label="` + code + `"><b>` + code + `</b><span class="nm" id="wsname"></span>`)
	for _, d := range Desks {
		class := ""
		if d.Key == active {
			class = ` class="on" aria-current="page"`
		}
		b.WriteString(`<a href="` + strings.Replace(d.Path, "%s", code, 1) + `"` + class + ` title="` + html.EscapeString(d.About) + `">` + d.Label + `</a>`)
	}
	b.WriteString(`</nav>`)
	return b.String()
}
