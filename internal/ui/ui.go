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
	{"audit", "/audit", "Audit", "Each change that a holder or the autopilot made to an airline: who, when, from what to what"},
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
  #wsnav a.dec { color:#0b0f14; background:#ffb454; font-weight:600; }
  #wsnav a.dec:hover { color:#0b0f14; background:#ffc77a; }
  #wsnav a.snd { color:#5b6b7d; }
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
	b.WriteString(`<span class="sp"></span><a id="wsdec" class="dec" href="/ops/" hidden></a><a id="wssnd" class="snd" href="#" hidden title="A tone when a decision opens for a seat that you hold"></a>` +
		`<a href="https://github.com/adamf/wholesky#readme" title="The documentation and the source">Docs</a></nav>` + decisionsJS)
	return b.String()
}

// decisionsJS marks every page when a decision is open for a seat that
// this browser took. A seat's token is in the browser's storage under
// seat:XX. The script asks the world, for each one, how many decisions
// wait and whether the token still holds the seat. It puts the count in
// the bar and in the page's title, and it sounds a tone when the count
// rises, if the person turned the tone on.
const decisionsJS = `<script>(function(){
  var el=document.getElementById("wsdec"), snd=document.getElementById("wssnd"), last=0, ctx=null;
  function get(k){ try{ return localStorage.getItem(k)||""; }catch(e){ return ""; } }
  function seats(){ var out=[]; try{ for(var i=0;i<localStorage.length;i++){ var k=localStorage.key(i); if(k&&k.indexOf("seat:")===0&&localStorage.getItem(k)) out.push(k.slice(5)); } }catch(e){} return out; }
  function label(){ snd.textContent=get("wssound")==="on"?"tone on":"tone off"; }
  function tone(){ if(get("wssound")!=="on") return; try{ var C=window.AudioContext||window.webkitAudioContext; ctx=ctx||new C(); var o=ctx.createOscillator(), g=ctx.createGain(); o.frequency.value=880; g.gain.value=0.06; o.connect(g); g.connect(ctx.destination); o.start(); o.stop(ctx.currentTime+0.18); }catch(e){} }
  snd.onclick=function(e){ e.preventDefault(); try{ localStorage.setItem("wssound", get("wssound")==="on"?"off":"on"); }catch(x){} label(); tone(); };
  function title(n){ var t=document.title.replace(/^\(\d+\) /,""); document.title=n?"("+n+") "+t:t; }
  async function poll(){
    var codes=seats(), n=0, first="", mine=0;
    for(var i=0;i<codes.length;i++){ try{ var r=await fetch("/carrier/"+codes[i]+"/open",{headers:{"X-Seat-Token":get("seat:"+codes[i])}}); if(!r.ok) continue; var d=await r.json(); if(!d.mine) continue; mine++; if(d.open>0){ n+=d.open; first=first||codes[i]; } }catch(e){} }
    snd.hidden=!mine; if(mine) label();
    el.hidden=!n; title(n);
    if(n){ el.href="/ops/"+first; el.textContent=n+(n===1?" decision":" decisions")+" open at "+first; el.title="The day asks the seat that you hold. Each decision takes its default when its time is up."; }
    if(n>last) tone();
    last=n;
  }
  poll(); setInterval(poll, 5000);
})();</script>`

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
	{"audit", "/audit/%s", "Audit", "Each change that a holder or the autopilot made: who, when, the value before and after, and the result"},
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
