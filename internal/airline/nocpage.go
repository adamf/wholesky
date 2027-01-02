package airline

import "github.com/adamf/wholesky/internal/ui"

// nocHTML is a carrier's operations centre: the day's signals, the crews,
// and projections of a disruption's cost under each policy. The charts
// are one series each, in one hue; every number a chart draws is also in
// a table beside it.
var nocHTML = `<!doctype html><meta charset="utf-8"><title>wholesky — operations centre {{CODE}}</title>
<meta name="viewport" content="width=device-width,initial-scale=1"><style>` + styleCSS + `
  .viz { width:100%; height:auto; display:block; }
  .viz .grid { stroke:#1d2836; stroke-width:1; }
  .viz .axis { fill:#5b6b7d; font-size:10px; }
  .viz .bar { fill:#3987e5; } .viz .bar:hover, .viz .bar:focus { fill:#5598e7; outline:none; }
  .viz .mid { stroke:#c9d8e6; stroke-width:2; }
  .viz .lbl { fill:#9fb4c8; font-size:11px; }
  #tip { position:fixed; pointer-events:none; background:#0f1721; border:1px solid #223042; border-radius:4px; padding:5px 8px; font-size:11px; display:none; z-index:9; }
  #tip b { color:var(--plane); display:block; font-size:13px; }
  tr.pick td { background:#0f1721; } tr.sel td { background:#122030; } tr.best td:first-child { color:var(--hot); }
  td.bad { color:var(--warn); }
  details { margin-top:6px; } summary { cursor:pointer; color:#5b6b7d; font-size:11px; }
  .form { display:grid; grid-template-columns: repeat(auto-fit, minmax(130px,1fr)); gap:8px; align-items:end; }
  .form label { display:flex; flex-direction:column; gap:3px; color:#5b6b7d; font-size:11px; } .form input, .form select { width:auto; }
</style>
{{NAV}}{{TABS}}<div id="wsheld"></div>
<header><span>The operations centre of <i>{{CODE}}</i>: weather, slots and crews, and what a disruption will cost under each recovery policy.</span> <span class="muted">day <i id="clock">--:--</i></span> <span class="muted" id="manual"></span>
<span style="margin-left:auto"><a href="https://github.com/adamf/wholesky/blob/main/docs/noc.md">how this works →</a></span></header>
<main>
<section class="wide"><h2>The day so far</h2><div class="kpis" id="day"></div><div id="laws"></div></section>
<section class="wide"><h2>The laws of your day <span class="n" id="lawn"></span></h2>
<p class="muted" style="margin:0 0 8px">Each law that the world holds the things of this carrier against: the passengers of a cancelled flight (C1), the times that were told (N1), and the aircraft, the legs and the crews of the day (L1 to L7). A breach is a fault of the world's systems and no choice of yours. A law that a recorded day is not held to says why.</p>
<div style="overflow-x:auto"><table><thead><tr><th>law</th><th>what it says</th><th>held against it</th><th>breaches</th><th>not held</th><th>the first breaches, or why it is not held</th></tr></thead><tbody id="lawrows"></tbody></table></div>
<h2 style="margin-top:12px">The times that each party holds for 1 flight</h2>
<p class="muted" style="margin:0 0 8px">Law N1 is that each party which was told a time of a flight holds the time of the day's plan. This is the list for 1 flight: departure control at the airport, distribution, and each booking that a notice reached.</p>
<div class="form" style="margin-bottom:8px"><label>flight<input id="tflight" placeholder="BA0102"></label><label>from<input id="tboard" placeholder="LHR"></label><button id="tread">read the times</button></div>
<p id="tnote" class="muted"></p>
<div style="overflow-x:auto"><table><thead><tr><th>party</th><th>it holds</th><th>departure</th><th>arrival</th><th>as the plan</th></tr></thead><tbody id="trows"></tbody></table></div></section>

<section class="wide"><h2>What the passengers of cancelled flights were told</h2>
<p class="muted" style="margin:0" id="told"></p></section>

<section class="wide"><h2>A desk that solves the day <span class="n muted" id="recn"></span></h2>
<p class="muted" style="margin:0 0 8px" id="recsum"></p>
<div class="form" style="margin-bottom:8px"><label>a plan for the day<select id="recevent"><option value="">as it is</option><option value="closure">with an airport closed</option><option value="rate">with a rate of arrivals</option></select></label><label>airport<input id="recairport" placeholder="ORD" size="4"></label><label>in minutes<input id="recin" type="number" min="0" placeholder="60"></label><label>for minutes<input id="recdur" type="number" min="0" placeholder="180"></label><label>arrivals an hour<input id="recrate" type="number" min="1" placeholder="20"></label><button id="recgo">ask the solver</button></div>
<p class="muted" style="margin:0 0 8px" id="recplan"></p>
<div style="max-height:320px;overflow:auto"><table><thead><tr><th>move</th><th>flight</th><th>aircraft</th><th>passengers, of them who connect</th><th>cost</th><th>saves</th><th>why</th></tr></thead><tbody id="recmoves"></tbody></table></div></section>

<section class="wide"><h2>Dispatch: the releases of the day <span class="n muted" id="relsn"></span></h2>
<p class="muted" style="margin:0 0 8px" id="dispatchsum"></p>
<div class="form" style="margin-bottom:8px"><label>try: extra minutes<input id="tryextra" type="number" min="0" max="120" placeholder="20"></label><label>try: fuel for the next leg<select id="trytanker"><option value="">as it is</option><option>on</option><option>off</option></select></label><label>&nbsp;<button id="trygo">Work out the money</button></label></div>
<p class="muted" style="margin:0 0 8px" id="trial"></p>
<div style="max-height:320px;overflow:auto"><table><thead><tr><th>flight</th><th>route</th><th>alternate</th><th>required</th><th>fuel at the gate</th><th>trip</th><th>reserves</th><th>extra</th><th>for the next leg</th><th>take-off weight</th><th>can hold</th><th>left behind, over</th></tr></thead><tbody id="rels"></tbody></table></div></section>

<section><h2>Weather over your stations</h2><table><thead><tr><th>system</th><th>airports</th><th>window</th><th>rate</th><th>kind</th><th>state</th><th>your arrivals</th></tr></thead><tbody id="wx"></tbody></table>
<h2 style="margin-top:12px">Runways that your departures wait for</h2><table><thead><tr><th>airport</th><th>departure rate</th><th>mean taxi</th><th>flights</th><th>beyond schedule</th><th>held at the gate</th></tr></thead><tbody id="airports"></tbody></table>
<h2 style="margin-top:12px">Gates that your arrivals wait for</h2><table><thead><tr><th>airport</th><th>your gates</th><th>arrivals that wait</th><th>of them wide-body</th><th>minutes</th><th>longest</th><th>sent to a remote stand</th></tr></thead><tbody id="gates"></tbody></table>
<h2 style="margin-top:12px">De-icing of your departures <span class="muted" id="deicepol"></span></h2><table><thead><tr><th>airport</th><th>pads</th><th>departures</th><th>minutes at the gate</th><th>de-iced again</th><th>held by your policy</th><th>cost</th></tr></thead><tbody id="deicing"></tbody></table>
<h2 style="margin-top:12px">Regulations on your flights</h2><table><thead><tr><th>regulation</th><th>kind</th><th>window</th><th>rate</th><th>cause</th><th>flights</th><th>delay</th></tr></thead><tbody id="regs"></tbody></table>
<h2 style="margin-top:12px">Your flights in the programs of the command centre</h2>
<p class="muted" style="margin:0 0 8px" id="flown"></p>
<table><thead><tr><th>program</th><th>flight</th><th>route</th><th>STD</th><th>EDCT</th><th>controlled time</th><th>wait</th><th>route adds</th><th>seats</th><th>booked</th><th>the desk's rule</th></tr></thead><tbody id="flow"></tbody></table>
<p class="muted" id="live"></p></section>

<section class="wide"><h2>Aircraft out of place</h2>
<p class="muted" style="margin:0 0 8px">A cancelled flight leaves its aircraft where it is. These legs have no aircraft, and each is cancelled 2 hours before it leaves unless the aircraft is ferried or swapped: the levers are on the Airline tab.</p>
<table><thead><tr><th>aircraft</th><th>type</th><th>where it is</th><th>legs with no aircraft</th><th>its next legs</th></tr></thead><tbody id="tails"></tbody></table>
<table style="margin-top:8px"><thead><tr><th>ferry</th><th>aircraft</th><th>from</th><th>to</th><th>off</th><th>in</th><th>crew</th></tr></thead><tbody id="ferries"></tbody></table>
<table style="margin-top:8px"><thead><tr><th>for the morning</th><th>the day leaves it at</th><th>the line of</th><th>begins at</th></tr></thead><tbody id="morning"></tbody></table>
<table style="margin-top:8px"><thead><tr><th>landed at another airport</th><th>its passengers</th><th>the way on</th><th>at their own airport</th><th>cost</th></tr></thead><tbody id="diverted"></tbody></table></section>

<section class="wide"><h2>Checks due <span class="n muted" id="checksn"></span></h2>
<p class="muted" style="margin:0 0 8px" id="checkrule"></p>
<table><thead><tr><th>aircraft</th><th>type</th><th>where it is</th><th>days since its check</th><th>it must have its check</th><th>the swap that the desk found</th></tr></thead><tbody id="checks"></tbody></table></section>

<section class="wide"><h2>Defects <span class="n muted" id="defectsn"></span></h2>
<p class="muted" style="margin:0 0 8px" id="defectrule"></p>
<div style="max-height:360px;overflow:auto"><table><thead><tr><th>aircraft</th><th>item</th><th>category</th><th>found</th><th>its last day</th><th>limit</th><th>work</th><th>the night to come</th><th>legs that it stops today</th></tr></thead><tbody id="defects"></tbody></table></div></section>

<section class="wide"><h2>The aircraft <span class="n muted" id="fleetn"></span></h2>
<div class="form" style="margin-bottom:8px"><label>the line of 1 aircraft by the day of the week: tail<input id="ltail" placeholder="N14228"></label><button id="lread">read the line</button></div>
<p id="lnote" class="muted"></p>
<div style="overflow-x:auto"><table><tbody id="lrows"></tbody></table></div>
<p class="muted" style="margin:0 0 8px">Every aircraft: its type, where it is, what it is still to fly, and its check. A swap needs 2 aircraft of 1 type, and a free aircraft at the right airport is the cheapest one. The levers swap and ferry on the Airline tab take a tail from this list.</p>
<div class="form" style="margin-bottom:8px"><label>find: tail, type, airport<input id="fleetq" placeholder="738 ORD"></label><label style="flex:0 0 auto"><input type="checkbox" id="fleetfree" style="width:auto;vertical-align:middle"> free: no more legs today</label></div>
<div style="max-height:360px;overflow:auto"><table><thead><tr><th>aircraft</th><th>type</th><th>where it is</th><th>free</th><th>days since its check</th><th>its next check</th><th>its next legs</th><th>legs with no aircraft</th></tr></thead><tbody id="fleet"></tbody></table></div></section>

<section class="wide"><h2>The aircraft out of the lines <span class="n muted" id="sparesn"></span></h2>
<p class="muted" style="margin:0 0 8px" id="sparerule"></p>
<table><thead><tr><th>aircraft</th><th>type</th><th>where it stands</th><th>state</th><th>days left of its check</th><th>a spare again on day</th></tr></thead><tbody id="spares"></tbody></table>
<p class="muted" style="margin:8px 0 0" id="weekline"></p></section>

<section><h2>Add an event to the day</h2>
<p class="muted" style="margin:0 0 8px">Every operations centre it touches sees it as it would a forecast. One event per visitor per half-minute.</p>
<div class="form">
<label>kind<select id="ekind"><option>weather</option><option>groundstop</option><option>closure</option><option>gdp</option><option>afp</option><option>reroute</option><option>mit</option><option>sickout</option><option>aog</option><option>fuel</option></select></label>
<label>airport<input id="eap" placeholder="LHR"></label>
<label>starts in (min)<input id="ein" value="200"></label>
<label>lasts (min; fuel: days to fade by half)<input id="edur" value="240"></label>
<label>rate kept (weather); step (fuel, 0.4 is half as much again)<input id="efac" value="0.5"></label>
<label>kind of weather<select id="ewx"><option value="">not said</option><option>snow</option><option>freezing rain</option><option>rain</option><option>thunderstorm</option><option>fog</option></select></label>
<label>sick share (sick-out)<input id="erate" value="0.12"></label>
<label>flight (aog)<input id="efl" placeholder="{{CODE}}123"></label>
<label><button id="ego" class="primary">add it</button></label>
</div><p class="muted" id="eres"></p>
<table><thead><tr><th>events added today</th></tr></thead><tbody id="events"></tbody></table></section>

<section class="wide"><h2>Projection: what the forecast will cost</h2>
<div class="row" style="margin-bottom:8px">
<label class="muted">plays <input id="trials" value="200" style="width:60px"></label>
<label class="muted">sampling <select id="method"><option value="lhs">Latin hypercube</option><option value="mc">Monte Carlo</option></select></label>
<label class="muted"><input type="checkbox" id="sens" checked style="width:auto;vertical-align:middle"> sensitivity and stress cases</label>
<button id="go" class="primary">project the forecast</button>
<label class="muted">or real forecasts for <input id="taf" placeholder="KORD,KEWR" style="width:140px"></label><button id="gotaf">project them</button>
<span class="muted" id="pmsg"></span></div>
<div class="kpis" id="tiles"></div>
<p class="muted" id="pdesc"></p>
<div class="scroll"><table><thead><tr><th>policy</th><th>cancelled ahead</th><th>expected cost</th><th>median</th><th>1 day in 20 worse than</th><th>against absorb (95%)</th><th>delay min</th><th>missed connections</th><th>crews</th><th>revenue lost</th></tr></thead><tbody id="pols"></tbody></table></div>
</section>

<section><h2 id="htitle">Cost of the disruption, play by play</h2><svg class="viz" id="hist" viewBox="0 0 560 220" role="img" aria-label="histogram of the disruption's cost across plays"></svg>
<details><summary>table view</summary><table><thead><tr><th>cost from</th><th>to</th><th>plays</th></tr></thead><tbody id="histt"></tbody></table></details></section>

<section><h2>What the answer turns on</h2><svg class="viz" id="torn" viewBox="0 0 560 220" role="img" aria-label="sensitivity of the cost to each uncertainty"></svg>
<details><summary>table view</summary><table><thead><tr><th>uncertainty</th><th>at its 10th percentile</th><th>at its 90th</th></tr></thead><tbody id="tornt"></tbody></table></details>
<table style="margin-top:8px"><thead><tr><th>stress case</th><th>cost</th><th>cancelled</th><th>delay min</th><th>crew timeouts</th></tr></thead><tbody id="stress"></tbody></table></section>

<section class="wide"><h2>Crews and agreements</h2><div class="kpis" id="crewk"></div>
<div class="row" style="align-items:flex-start;gap:18px;margin-top:10px">
<div style="flex:1;min-width:320px"><h2>Pilots nearest a limit after today's duty</h2><table><thead><tr><th>pilot</th><th>base</th><th>fleet</th><th>status</th><th>tightest limit</th><th>left</th></tr></thead><tbody id="watch"></tbody></table></div>
<div style="flex:1;min-width:320px"><h2>Agreements</h2><div style="overflow-x:auto"><table><thead><tr><th>unit</th><th>standing</th><th>amendable</th><th>open ask</th><th>sick calls</th></tr></thead><tbody id="contracts"></tbody></table></div>
<h2 style="margin-top:10px">By base</h2><div class="scroll" style="max-height:30vh"><table><thead><tr><th>base</th><th>fleet</th><th>position</th><th>line</th><th>on today</th><th>flying</th><th>reserves on call</th><th>called</th><th>sick</th></tr></thead><tbody id="heads"></tbody></table></div></div>
</div></section>
</main>
<div id="tip"></div>
<script>` + ui.SafeJS + `
const CODE = "{{CODE}}";
const $ = id => document.getElementById(id);
const money = c => { const d = c/100, s = d < 0 ? "-" : "", a = Math.abs(d); return a >= 1e6 ? s+"$"+(a/1e6).toFixed(2)+"M" : a >= 1e4 ? s+"$"+Math.round(a/1e3)+"k" : s+"$"+Math.round(a); };
const hm = m => { m = Math.round(m); return String(Math.floor(m/60)%24).padStart(2,"0") + String(m%60).padStart(2,"0"); };
function cell(tr, v, cls) { const td = document.createElement("td"); td.textContent = v; if (cls) td.className = cls; tr.appendChild(td); return td; }
function rows(tbody, list, fn) { tbody.replaceChildren(); for (const x of list) { const tr = document.createElement("tr"); fn(tr, x); tbody.appendChild(tr); } }
/* A law that is broken, in its words: the law, the count of its breaches,
   the count of the flights that were held against it, what the law says,
   and the first breach as the world says it. 1 flight can have 2 breaches:
   a breach is 1 party that holds another time. The noc tool of a seat has the
   same words under laws: about, and subject and text of first. A law that
   holds has its tile and no line. The figure of a tile is the breaches,
   and its label has the flights that were held against the law: until 1
   January 2027 the label was "breaches in 2 flights" for 2 breaches of 1
   flight. */
function lawText(l) { const n=(k,w,ws)=>k+" "+(k===1?w:ws); return "law "+l.law+" is broken: "+n(l.breaches,"breach","breaches")+". The world held "+n(l.checked,"thing","things")+" against it. The law: "+l.about+"."+(l.first ? " The first breach: "+l.first.subject+": "+l.first.text+"." : ""); }
function lawTile(l) { return "law "+l.law+": breaches ("+l.checked+(l.checked===1?" thing":" things")+" held against it)"; }
/* A law as a row of the table of the laws: its name, what it says, the
   things that were held against it, the breaches, the things that it was
   not held against, and the first 3 breaches in words or the cause for
   which it is not held. The tool laws has the same fields. */
function lawRow(l) { const words=(l.firsts||(l.first?[l.first]:[])).map(v=>v.subject+": "+v.text).join(" · "); return [l.law, l.about, l.checked, l.breaches, l.not_held||0, words || (l.not_held ? "not held: "+l.why_not_held : "")]; }
/* The time of 1 flight as each party holds it, and the line of 1 aircraft
   for each day of the week. The tools times_held and aircraft (with tail)
   have the same views. */
function timesHead(v) { const off=v.parties.filter(p=>!p.agrees).length; return v.flight+" "+v.from+"–"+v.to+": the plan has it "+(v.cancelled?"cancelled":"leave at "+v.leaves+" and land at "+v.lands)+" (schedule "+v.std+" and "+v.sta+"). "+(v.parties.length ? (off ? off+" of "+v.parties.length+" parties do not hold that." : "Each of the "+v.parties.length+" parties holds that.") : v.note+"."); }
function timesRows(v) { return v.parties.map(p=>[p.party, p.holds, p.dep||"", p.arr||"", p.agrees?"yes":"no"]); }
function lineHead(v) { return v.tail+(v.type?" "+v.type:"")+(v.cabins?" "+v.cabins:"")+": "+(v.by_week?"the schedule has a line for each day of the week":"the schedule has 1 line, the same on each day")+". Today is "+v.today+"."; }
function lineRows(v) { return v.week.map(d=>[d.day+(d.today?" (today)":""), d.legs.map(l=>l.flight+" "+l.from+"–"+l.to+" "+l.std+"–"+l.sta).join(" · ")||"no leg"]); }
function lawTexts(laws) { return (laws||[]).filter(l=>l.breaches>0).map(lawText); }
function lawLines(box, laws) { if(!box) return; box.textContent=""; lawTexts(laws).forEach(x=>{ const p=document.createElement("p"); p.textContent=x; p.style.color="var(--warn)"; box.appendChild(p); }); }
function tile(box, label, value, cls) { const d = document.createElement("div"); d.className = "kpi " + (cls||""); const b = document.createElement("b"); b.textContent = value; const s = document.createElement("span"); s.textContent = label; d.append(b, s); box.appendChild(d); }
const tip = $("tip");
function showTip(e, head, line) { tip.replaceChildren(); const b = document.createElement("b"); b.textContent = head; const s = document.createElement("span"); s.textContent = line; tip.append(b, s); tip.style.display = "block"; const r = e.target.getBoundingClientRect ? e.target.getBoundingClientRect() : {left:e.clientX, top:e.clientY}; tip.style.left = (e.clientX || r.left) + 12 + "px"; tip.style.top = (e.clientY || r.top) + 12 + "px"; }
function hideTip() { tip.style.display = "none"; }
const NS = "http://www.w3.org/2000/svg";
function el(name, attrs, parent) { const e = setattrs(document.createElementNS(NS, name), attrs); if (parent) parent.appendChild(e); return e; }
function niceStep(range, n) { const raw = range / n, p = Math.pow(10, Math.floor(Math.log10(raw || 1))), m = raw / p; return (m < 1.5 ? 1 : m < 3.5 ? 2 : m < 7.5 ? 5 : 10) * p; }
// A column with a 4px rounded top, square at the baseline.
function column(g, x, y, w, h) { const r = Math.min(4, w/2, h); return el("path", {d: "M"+x+","+(y+h)+"V"+(y+r)+"Q"+x+","+y+" "+(x+r)+","+y+"H"+(x+w-r)+"Q"+(x+w)+","+y+" "+(x+w)+","+(y+r)+"V"+(y+h)+"Z", class:"bar", tabindex:"0"}, g); }

function histogram(res) {
  const svg = $("hist"); svg.replaceChildren(); $("histt").replaceChildren();
  if (!res || !res.histogram) return;
  $("htitle").textContent = "Cost of the disruption, play by play: " + res.policy;
  const bins = res.histogram, W = 560, H = 220, L = 46, B = 30, T = 10;
  const maxN = Math.max(...bins.map(b => b.n), 1), step = niceStep(maxN, 4), top = Math.ceil(maxN/step)*step;
  for (let v = 0; v <= top; v += step) { const y = T + (H-T-B)*(1 - v/top); el("line", {x1:L, x2:W-6, y1:y, y2:y, class:"grid"}, svg); el("text", {x:L-6, y:y+3, "text-anchor":"end", class:"axis"}, svg).textContent = v; }
  const slot = (W - L - 6) / bins.length, w = Math.min(24, slot - 2);
  bins.forEach((b, i) => {
    const h = (H-T-B) * b.n / top, x = L + i*slot + (slot-w)/2, y = H - B - h;
    if (b.n > 0) { const c = column(svg, x, y, w, h); const head = b.n + " of " + res.trials + " plays", line = money(b.lo) + " to " + money(b.hi);
      c.addEventListener("pointermove", e => showTip(e, head, line)); c.addEventListener("pointerleave", hideTip); c.addEventListener("focus", e => showTip({clientX: x+40, clientY: y+80, target: c}, head, line)); c.addEventListener("blur", hideTip); }
    const tr = document.createElement("tr"); cell(tr, money(b.lo)); cell(tr, money(b.hi)); cell(tr, b.n); $("histt").appendChild(tr);
  });
  for (const i of [0, Math.floor(bins.length/2), bins.length-1]) el("text", {x: L + (i+0.5)*slot, y: H-B+16, "text-anchor":"middle", class:"axis"}, svg).textContent = money(i === bins.length-1 ? bins[i].hi : bins[i].lo);
}

function tornado(p) {
  const svg = $("torn"); svg.replaceChildren(); $("tornt").replaceChildren();
  const sw = (p && p.swings) || [];
  if (!sw.length) { el("text", {x:10, y:20, class:"axis"}, svg).textContent = "run a projection with sensitivity to see what the cost turns on"; return; }
  const list = sw.slice(0, 8), W = 560, L = 170, R = 14, rowH = 24, H = 30 + list.length*rowH;
  svg.setAttribute("viewBox", "0 0 " + W + " " + H);
  const base = p.results[0].baseline.total, mid = p.stress && p.stress.expected ? p.stress.expected.total - base : null;
  let lo = Math.min(...list.map(s => Math.min(s.low, s.high)), mid ?? Infinity), hi = Math.max(...list.map(s => Math.max(s.low, s.high)), mid ?? -Infinity);
  if (hi === lo) hi = lo + 1;
  const X = v => L + (W-L-R) * (v - lo) / (hi - lo);
  const step = niceStep(hi - lo, 4);
  for (let v = Math.ceil(lo/step)*step; v <= hi; v += step) { el("line", {x1:X(v), x2:X(v), y1:10, y2:H-18, class:"grid"}, svg); el("text", {x:X(v), y:H-4, "text-anchor":"middle", class:"axis"}, svg).textContent = money(v); }
  list.forEach((s, i) => {
    const y = 14 + i*rowH, a = X(Math.min(s.low, s.high)), b = X(Math.max(s.low, s.high));
    el("text", {x:L-8, y:y+12, "text-anchor":"end", class:"lbl"}, svg).textContent = s.event + " · " + s.factor;
    const r = el("rect", {x:a, y:y+2, width:Math.max(2, b-a), height:14, rx:3, class:"bar", tabindex:"0"}, svg);
    const head = money(Math.abs(s.high - s.low)) + " swing", line = s.factor + " at its 10th percentile: " + money(s.low) + "; at its 90th: " + money(s.high);
    r.addEventListener("pointermove", e => showTip(e, head, line)); r.addEventListener("pointerleave", hideTip);
    const tr = document.createElement("tr"); cell(tr, s.event + " · " + s.factor); cell(tr, money(s.low)); cell(tr, money(s.high)); $("tornt").appendChild(tr);
  });
  if (mid !== null) { el("line", {x1:X(mid), x2:X(mid), y1:8, y2:H-18, class:"mid"}, svg); el("text", {x:X(mid)+4, y:10, class:"axis"}, svg).textContent = "expected"; }
}

let proj = null, selected = 0;
function showProjection(p) {
  proj = p; if (!p || !p.results) return;
  const bi = Math.max(0, p.results.findIndex(r => r.policy === p.best));
  if (selected >= p.results.length) selected = bi;
  const best = p.results[bi], absorb = p.results[0];
  const tiles = $("tiles"); tiles.replaceChildren();
  tile(tiles, "expected cost, " + best.policy, money(best.cost.mean));
  tile(tiles, "1 day in 20 worse than", money(best.cost.p95), "bad");
  tile(tiles, "the desk recommends", best.policy, "good");
  if (bi > 0) tile(tiles, "against absorbing it (95%)", money(best.delta.mean) + " ± " + money(1.96*best.delta.se));
  tile(tiles, "plays, " + (best.method === "lhs" ? "Latin hypercube" : "Monte Carlo"), best.trials);
  $("pdesc").textContent = "As of " + p.clock + ". " + (p.describe || p.note || "") + (p.note && p.describe ? " " + p.note : "");
  rows($("pols"), p.results, (tr, r) => {
    const i = p.results.indexOf(r); tr.className = (i === selected ? "sel " : "") + (r.policy === p.best ? "best" : ""); tr.style.cursor = "pointer";
    tr.onclick = () => { selected = i; showProjection(proj); };
    cell(tr, r.policy); cell(tr, r.cancels); cell(tr, money(r.cost.mean)); cell(tr, money(r.cost.p50)); cell(tr, money(r.cost.p95));
    cell(tr, i === 0 ? "—" : money(r.delta.mean) + " ± " + money(1.96*r.delta.se));
    cell(tr, Math.round(r.metrics.delay_min.mean)); cell(tr, Math.round(r.metrics.pax_misconnected.mean));
    cell(tr, money(r.metrics.crew.mean + r.metrics.crew_premium.mean)); cell(tr, money(r.metrics.revenue_lost.mean));
  });
  histogram(p.results[selected]);
  tornado(p);
  const st = p.stress || {};
  rows($("stress"), ["expected", "bad", "severe"].filter(k => st[k]), (tr, k) => { const im = st[k]; cell(tr, k + (k === "bad" ? " (P90)" : k === "severe" ? " (P99)" : " (P50)")); cell(tr, money(im.total - absorb.baseline.total)); cell(tr, im.cancelled); cell(tr, im.delay_min); cell(tr, im.timeouts); });
}

// The fleet is every aircraft of the carrier, from its own route: the
// operations centre's picture has only those that are out of place.
let aircraft = [];
function shown() {
  const q = $("fleetq").value.trim().toUpperCase().split(/\s+/).filter(Boolean), free = $("fleetfree").checked;
  return aircraft.filter(a => (!free || a.free) && q.every(w => (a.tail + " " + a.type + " " + (a.cabins || "") + " " + a.at).toUpperCase().includes(w)));
}
// The next check of an aircraft in words: where the day gives it one in
// the night to come, or by when it must have one.
function checkWords(a) {
  if (a.overdue) return "over its limit: it does not fly";
  if (a.check_tonight) return "tonight at " + a.check_tonight;
  if (a.days_left < 0) return "past its limit, and the recorded day flies it";
  if (a.days_left === 0) return "due tonight, and the day gives none";
  return "due in " + (a.days_left + 1) + " nights";
}
function drawFleet() {
  const list = shown();
  $("fleetn").textContent = "· " + (list.length === aircraft.length ? aircraft.length : list.length + " of " + aircraft.length);
  rows($("fleet"), list.slice(0, 400), (tr, a) => { cell(tr, a.tail); cell(tr, a.type + (a.cabins ? " " + a.cabins : "")); cell(tr, a.airborne ? "lands at " + a.at + (a.since ? " at " + a.since : "") : a.at + (a.since ? " since " + a.since : "")); cell(tr, a.free ? "free" : ""); cell(tr, a.days_since_check + (a.checked ? ", checked at " + a.checked : "")); cell(tr, checkWords(a), a.overdue || (!a.check_tonight && a.days_left < 2) ? "bad" : ""); cell(tr, (a.next || []).slice(0, 4).join(", ") + ((a.next || []).length > 4 ? " and " + ((a.next || []).length - 4) + " more" : ""), "wrap"); cell(tr, (a.stranded || []).join(", "), "wrap"); });
  if (list.length > 400) { const tr = document.createElement("tr"); cell(tr, (list.length - 400) + " more: narrow the list with the box above").colSpan = 8; $("fleet").appendChild(tr); }
}
// The checks that are due are the aircraft that must have a check in the
// next 2 nights and that the day as planned gives none.
function drawChecks(v) {
  const due = v.checks || [];
  $("checksn").textContent = "· " + due.length;
  $("checkrule").textContent = "An aircraft flies " + v.check_days + " days between 2 checks, and then it does not fly. A check needs " + v.check_hours + " hours on the ground at a maintenance station: " + (v.stations || []).join(" ") + ". The desk swaps an aircraft that is due with one of its type whose day ends at a station. With the lever swap on the Airline tab you do it by hand.";
  rows($("checks"), due, (tr, a) => { cell(tr, a.tail); cell(tr, a.type); cell(tr, a.at); cell(tr, a.days_since_check); cell(tr, a.due, a.overdue || a.days_left === 0 ? "bad" : ""); cell(tr, a.swap || "", "wrap"); });
  if (!due.length) { const tr = document.createElement("tr"); cell(tr, "the day gives a check to each aircraft that is due").colSpan = 6; $("checks").appendChild(tr); }
}
// The aircraft out of the lines are the spares at the hub and the
// aircraft in a heavy check.
function drawSpares(v) {
  const list = v.spares || [];
  $("sparesn").textContent = "· " + (v.spares_free || 0) + " spares free, " + (v.heavy_checks || 0) + " in a heavy check";
  $("sparerule").textContent = "The schedule keeps these aircraft out of its lines. A spare stands at the hub, and the desk gives it to a flight of its type whose aircraft goes technical there: the flight keeps its cabin. A heavy check takes " + (v.heavy_days || 0) + " days, and the aircraft does not fly. A spare has no line, and the levers swap and ferry do not take it.";
  rows($("spares"), list, (tr, a) => { cell(tr, a.tail); cell(tr, a.type); cell(tr, a.at); cell(tr, a.state + (a.flight ? ": " + a.flight : "")); cell(tr, a.days_left || ""); cell(tr, a.back_on_day || ""); });
  if (!list.length) { const tr = document.createElement("tr"); cell(tr, "the schedule keeps no aircraft of this carrier out of its lines").colSpan = 6; $("spares").appendChild(tr); }
}
// The open defects of the carrier's aircraft, the one that is due first
// first: each with its item, its last day, its limit and the legs of
// today that the limit stops.
function drawDefects(v) {
  const d = v.defects || {}, open = d.open || [];
  $("defectsn").textContent = "· " + open.length + " open, " + (d.found_today || 0) + " found today, " + (d.closed || []).length + " closed for " + money(d.cost || 0);
  $("defectrule").textContent = "Today is day " + (d.world_day || 0) + " of the world. An aircraft flies with a deferred defect and the limit of its item until a maintenance station closes it, and it does not fly after the last day of the defect. The policy: " + (d.policy_words || "") + ". The levers defects and fix on the Airline tab set the policy and fix 1 defect at the gate.";
  rows($("defects"), open.slice(0, 400), (tr, a) => { cell(tr, a.tail); cell(tr, a.item + " " + a.title); cell(tr, a.category); cell(tr, "day " + a.found_day + (a.found_at ? " at " + a.found_at : "")); cell(tr, "day " + a.due_day + (a.over_interval ? ": over" : ""), a.over_interval || a.days_left === 0 ? "bad" : ""); cell(tr, a.limit || "", "wrap"); cell(tr, a.work_min + " min" + (a.part ? ", part " + a.part : "") + (a.fix_at_gate ? ", fix at the gate" : ""), "wrap"); cell(tr, a.closes_tonight_at ? "closes it at " + a.closes_tonight_at : (a.night_at ? "at " + a.night_at + ", not closed" : "at no station")); cell(tr, (a.stops || []).join(", "), "wrap"); });
  if (!open.length) { const tr = document.createElement("tr"); cell(tr, "no aircraft has an open defect").colSpan = 9; $("defects").appendChild(tr); }
}
// The day of the week, and the flights of each day of the week.
async function week() {
  const r = await fetch("/carrier/" + CODE + "/schedule"); if (!r.ok) return;
  const v = await r.json();
  const days = (v.week || []).map(d => d.day + " " + d.flights).join(", ");
  $("weekline").textContent = v.calendar
    ? "The day is a " + v.weekday + ", " + v.date + ": " + v.flying_today + " flights fly and " + v.off_today + " are off. Travellers against an ordinary day: " + (v.demand ? v.demand.business + " on business and " + v.demand.leisure + " on leisure, a " + v.demand.kind_of_day + " day. " : "") + "Flights by the day of the week: " + days + "."
    : "This world flies each flight on each day. Flights by the day of the week: " + days + ".";
}
async function fleet() {
  const r = await fetch("/carrier/" + CODE + "/aircraft"); if (!r.ok) return;
  const v = await r.json();
  aircraft = v.fleet || [];
  drawFleet();
  drawChecks(v);
  drawDefects(v);
  drawSpares(v);
  week();
}

async function state() {
  const r = await fetch("/carrier/" + CODE + "/noc"); if (!r.ok) { $("day").textContent = "this world runs no operations centre for " + CODE; return; }
  const v = await r.json();
  $("clock").textContent = v.clock; $("manual").textContent = v.manual ? "· you run this desk" : "· on autopilot";
  const d = $("day"); d.replaceChildren();
  tile(d, "flights", v.day.flights); tile(d, "flown", v.day.flown); tile(d, "late (>15 min)", v.day.late, v.day.late ? "bad" : "");
  tile(d, "cancelled", v.day.cancelled, v.day.cancelled ? "bad" : ""); tile(d, "of them for crew", v.day.crew_cancelled); tile(d, "slotted", v.day.slotted);
  tile(d, "reserves called", v.day.reserves); tile(d, "on the extension", v.day.extended); tile(d, "legs with no aircraft", v.day.no_aircraft, v.day.no_aircraft ? "bad" : "");
  tile(d, "crews that change aircraft", v.day.crew_changes); tile(d, "crews that kept their aircraft", v.day.crew_kept); tile(d, "legs that wait for such a crew", v.day.late_crew, v.day.late_crew ? "bad" : ""); tile(d, "minutes for a crew", v.day.late_crew_min);
  (v.laws||[]).filter(l=>l.law==="C1"||l.law==="N1"||l.breaches>0).forEach(l=>tile(d, lawTile(l), l.breaches, l.breaches ? "bad" : "")); lawLines($("laws"), v.laws);
  $("lawn").textContent="· "+(v.laws||[]).length+" laws, "+(v.laws||[]).filter(l=>l.breaches>0).length+" broken";
  rows($("lawrows"), v.laws||[], (tr, l) => { const r=lawRow(l); cell(tr, r[0]); cell(tr, r[1], "wrap"); cell(tr, r[2]); cell(tr, r[3], l.breaches ? "bad" : ""); cell(tr, r[4]); cell(tr, r[5], "wrap"); }); tile(d, "waited for connections", v.day.waited); tile(d, "minutes waited", v.day.wait_min); tile(d, "connections saved", v.day.connections_saved);
  tile(d, "wait longer for a runway", v.day.queued); tile(d, "minutes for a runway", v.day.queue_min); tile(d, "stopped by a night rule", v.day.night, v.day.night ? "bad" : "");
  tile(d, "wait for a gate", v.day.gate_waits); tile(d, "minutes for a gate", v.day.gate_wait_min); tile(d, "sent to a remote stand", v.day.remote_stands, v.day.remote_stands ? "bad" : ""); tile(d, "wide-body arrivals that wait", v.day.gate_waits_wide); tile(d, "de-iced", v.day.deiced); tile(d, "minutes of de-icing", v.day.deice_min); tile(d, "cost of de-icing", money(v.day.deice_cost || 0));
  rows($("tails"), v.out_of_place || [], (tr, a) => { cell(tr, a.tail); cell(tr, a.type); cell(tr, (a.airborne ? "lands at " : "") + a.at + (a.since ? " since " + a.since : "")); cell(tr, (a.stranded || []).join(", "), "wrap"); cell(tr, (a.next || []).slice(0, 3).join(", "), "wrap"); });
  if (!(v.out_of_place || []).length) { const tr = document.createElement("tr"); cell(tr, "every aircraft is where its next leg begins").colSpan = 5; $("tails").appendChild(tr); }
  rows($("morning"), v.morning || [], (tr, a) => { cell(tr, a.tail); cell(tr, a.at); cell(tr, a.line); cell(tr, a.begins); });
  if (!(v.morning || []).length) { const tr = document.createElement("tr"); cell(tr, "the day leaves every aircraft where a line has it").colSpan = 4; $("morning").appendChild(tr); }
  rows($("diverted"), v.diversions || [], (tr, d) => { cell(tr, d.flight + " at " + d.at + ", " + d.landed); cell(tr, d.passengers + ", " + d.where, "wrap"); cell(tr, d.how + ", " + d.km + " km"); cell(tr, d.there + " at " + d.to + " (+" + d.late + ")"); cell(tr, "$" + ((d.cost + d.owed) / 100).toFixed(0) + ": the way on $" + (d.cost / 100).toFixed(0) + ", owed $" + (d.owed / 100).toFixed(0), "wrap"); });
  if (!(v.diversions || []).length) { const tr = document.createElement("tr"); cell(tr, "no flight landed at another airport").colSpan = 5; $("diverted").appendChild(tr); }
  rows($("ferries"), v.ferries || [], (tr, f) => { cell(tr, f.carrier + f.number); cell(tr, f.aircraft); cell(tr, f.from); cell(tr, f.to); cell(tr, f.failed ? "—" : hm(f.out)); cell(tr, f.failed ? "—" : hm(f.in)); cell(tr, f.failed ? "does not fly: " + f.failed : f.reserve ? (f.base ? "reserve pilots from " + f.base + (f.ride ? ", who ride " + f.ride.carrier + f.ride.number.replace(/^0+/, "") : "") : "reserve pilots") : "the crew that is with it", "wrap"); });
  fleet();
  rows($("wx"), v.weather || [], (tr, w) => { cell(tr, w.name); cell(tr, w.airports.join(" "), "wrap"); cell(tr, w.start + "-" + w.end); cell(tr, "×" + w.factor.toFixed(2)); cell(tr, (w.kind || (w.drawn ? "drawn, " + ((w.air || 0) > 0 ? "+" : "") + (w.air || 0).toFixed(1) + " degrees from the mean of the month" : "not said")) + ((w.deicing || []).length ? ": snow and de-icing at " + w.deicing.join(" ") : ""), "wrap"); cell(tr, w.state); cell(tr, w.arrivals); });
  rows($("airports"), v.airports || [], (tr, a) => { cell(tr, a.airport); cell(tr, Math.round(a.rate_now) + " of " + Math.round(a.rate) + " an hour", a.rate_now < a.rate ? "bad" : ""); cell(tr, a.taxi_out + "m out, " + a.taxi_in + "m in"); cell(tr, a.flights); cell(tr, a.minutes + "m"); cell(tr, a.held); });
  if (!(v.airports || []).length) { const tr = document.createElement("tr"); cell(tr, "no departure waits longer for a runway than its schedule has").colSpan = 6; $("airports").appendChild(tr); }
  rows($("gates"), v.gates || [], (tr, a) => { cell(tr, a.airport); cell(tr, a.narrow_gates + " narrow-body, " + a.wide_gates + " wide-body"); cell(tr, a.flights); cell(tr, a.wide_flights); cell(tr, a.minutes + "m"); cell(tr, a.longest + "m"); cell(tr, a.remote, a.remote ? "bad" : ""); });
  if (!(v.gates || []).length) { const tr = document.createElement("tr"); cell(tr, "no arrival waits for a gate").colSpan = 7; $("gates").appendChild(tr); }
  rows($("deicing"), v.deicing || [], (tr, a) => { cell(tr, a.airport); cell(tr, Math.round(a.rate) + " an hour" + (a.in_force ? ", in force now" : ""), a.in_force ? "bad" : ""); cell(tr, a.flights); cell(tr, a.minutes + "m"); cell(tr, a.again); cell(tr, a.held); cell(tr, money(a.cost || 0)); });
  $("deicepol").textContent = "policy: " + (v.deice_policy === "hold" ? "hold at the gate" : "de-ice again");
  if (!(v.deicing || []).length) { const tr = document.createElement("tr"); cell(tr, "no departure is de-iced").colSpan = 7; $("deicing").appendChild(tr); }
  rows($("regs"), v.regulations || [], (tr, g) => { cell(tr, g.name); cell(tr, g.kind || "regulation"); cell(tr, g.window); cell(tr, g.rate + (g.scope ? ", " + g.scope : ""), "wrap"); cell(tr, g.cause); cell(tr, g.flights); cell(tr, g.delay_min + "m"); });
  rows($("events"), (v.events || []).slice().reverse(), (tr, e) => cell(tr, (e.source ? e.source + ": " : "") + (e.result || e.kind), "wrap"));
  $("live").textContent = v.live_weather ? "Live weather: " + v.live_weather + "." : "";
  if (v.projection && (!proj || v.projection.at !== proj.at)) showProjection(v.projection);
  const c = v.crew;
  if (c) {
    const k = $("crewk"); k.replaceChildren();
    tile(k, "crew members", c.members.toLocaleString()); tile(k, "duties today", c.duties); tile(k, "reserves called", c.called); tile(k, "relieved part way", c.relieved);
    tile(k, "flying on a day off", c.junior, c.junior ? "bad" : ""); tile(k, "grievances", c.grievances, c.grievances ? "bad" : ""); tile(k, "standby brought in", c.standby);
    tile(k, "crew cost so far", money(c.costs.total));
    rows($("watch"), c.watch || [], (tr, m) => { const t = (m.limits || []).reduce((a, l) => !a || l.remaining_min < a.remaining_min ? l : a, null);
      cell(tr, m.group === "captain" ? "CA " + m.id : "FO " + m.id); cell(tr, m.base); cell(tr, m.fleet); cell(tr, m.status); cell(tr, t ? t.name : ""); cell(tr, t ? Math.floor(t.remaining_min/60) + "h" + String(t.remaining_min%60).padStart(2,"0") : ""); });
    rows($("contracts"), c.contracts || [], (tr, a) => { cell(tr, a.unit); cell(tr, a.status); cell(tr, a.amendable.slice(0,10)); cell(tr, a.proposal ? (a.proposal*100).toFixed(1) + "%" : "—"); cell(tr, (a.sick_rate*100).toFixed(1) + "% base"); });
    rows($("heads"), c.headcount || [], (tr, h) => { cell(tr, h.base); cell(tr, h.fleet); cell(tr, h.group); cell(tr, h.line); cell(tr, h.on_today); cell(tr, h.flying); cell(tr, h.on_call); cell(tr, h.called); cell(tr, h.sick); });
  }
}

let busy = false;
async function project(body, btn) {
  if (busy) return; busy = true; btn.classList.add("busy"); btn.disabled = true; $("pmsg").textContent = "playing the day " + (body.trials||200) + " times under each policy…";
  try {
    const r = await fetch("/carrier/" + CODE + "/noc/project", {method:"POST", headers:{"Content-Type":"application/json"}, body: JSON.stringify(body)});
    const v = await r.json();
    if (!r.ok) { $("pmsg").textContent = v.error || "the projection failed"; return; }
    $("pmsg").textContent = ""; selected = 0; showProjection(v);
  } catch (e) { $("pmsg").textContent = String(e); } finally { busy = false; btn.classList.remove("busy"); btn.disabled = false; }
}
const opts = () => ({trials: parseInt($("trials").value) || 200, method: $("method").value, sensitivity: $("sens").checked});
$("go").onclick = () => project(opts(), $("go"));
$("gotaf").onclick = () => { const t = $("taf").value.split(/[ ,]+/).filter(Boolean).map(s => s.toUpperCase()); if (t.length) project(Object.assign(opts(), {taf: t}), $("gotaf")); };
$("ego").onclick = async () => {
  const b = $("ego"); if (b.disabled) return; b.disabled = true;
  const kind = $("ekind").value, ev = {kind, in: parseInt($("ein").value)||0, duration: parseInt($("edur").value)||180};
  if (kind === "sickout") { ev.carrier = CODE; ev.rate = parseFloat($("erate").value)||0.12; }
  else if (kind === "aog") { ev.flight = $("efl").value; }
  else if (kind === "fuel") { ev.factor = parseFloat($("efac").value)||0.4; }
  else { ev.airport = $("eap").value; ev.factor = parseFloat($("efac").value)||0.5; if (kind === "weather" && $("ewx").value) ev.wx = $("ewx").value; }
  try { const r = await fetch("/noc/inject", {method:"POST", headers:{"Content-Type":"application/json"}, body: JSON.stringify(ev)}); const t = await r.text(); let v; try { v = JSON.parse(t); } catch { v = {error: t}; } $("eres").textContent = v.ok || v.error; state(); }
  finally { setTimeout(() => b.disabled = false, 800); }
};
$("fleetq").addEventListener("input", drawFleet); $("fleetfree").addEventListener("change", drawFleet);
// flowDesk is the carrier's flights in the programs of the command centre
// of the United States: each flight that waits or flies a route, with its
// times and what the desk's rule would do.
async function flowDesk() {
  const r = await fetch("/carrier/" + CODE + "/flow"); if (!r.ok) { $("flown").textContent = "this world keeps no plan of the day for " + CODE; return; }
  const v = await r.json(), list = [];
  for (const p of v.programs || []) for (const f of p.rows || []) if (!f.exempt && !f.left && !f.cancelled && (f.wait_min || f.route_min)) list.push([p, f]);
  $("flown").textContent = (v.programs || []).map(p => (p.advisory ? "ADVZY " + String(p.advisory).padStart(3, "0") + " " : "") + p.name + " (" + p.kind + ") " + p.from + "-" + p.to + ": " + p.mine + " of your flights, " + p.mine_min + " minutes").join(". ")
    + ((v.programs || []).length ? ". " : "No program of the command centre has a flight of yours. ") + "Substitutions today: " + (v.subs || 0) + ", which saved " + (v.saved_seat_min || 0) + " seat-minutes. Flights routed around an airspace: " + (v.routed_out || 0) + ". The levers subs, moveup and reroute are on the Airline tab.";
  rows($("flow"), list.slice(0, 200), (tr, pf) => { const p = pf[0], f = pf[1];
    cell(tr, p.name); cell(tr, f.flight); cell(tr, f.from + "-" + f.to); cell(tr, f.std); cell(tr, f.edct || ""); cell(tr, f.cta || ""); cell(tr, f.wait_min ? f.wait_min + "m" : ""); cell(tr, f.route_min ? f.route_min + "m" : ""); cell(tr, f.seats); cell(tr, f.booked);
    cell(tr, (f.subs ? "exchange with " + f.subs.with + ": saves " + f.subs.saves_seat_min + " seat-minutes" : "") + (f.route ? (f.subs ? ". " : "") + "around +" + f.route.around_min + "m in the air, ground +" + f.route.ground_min + "m at the gate, now " + f.route.now : ""), "wrap"); });
}
// told is the notices to the passengers of the day's cancelled flights,
// from the list that the airline's page has in full.
async function told() {
  const r = await fetch("/carrier/" + CODE + "/reaccom"); if (!r.ok) { $("told").textContent = "this world moves no passengers for " + CODE; return; }
  const v = await r.json(), n = v.notices || {};
  const kv = o => Object.entries(o || {}).sort((a, b) => b[1] - a[1]).map(([k, x]) => x + " " + k).join(", ") || "none";
  $("told").textContent = "The carrier tells them: " + (n.policy || "nobody") + ". Notices sent, 1 for each contact: " + kv(n.sent) + ". Of: " + kv(n.by_kind) + ". For " + (n.passengers || 0) + " passengers. Not reached: " + kv(n.not_reached) + ". " + (v.told || 0) + " passengers of cancelled flights were told, " + (v.home || 0) + " before they left home. Answers: " + kv(n.answers) + ". " + (v.to_answer || 0) + " were not told and answer at the airport. " + (v.refunded || 0) + " asked for the money back: " + money(v.refund_asked || 0) + ". Long delays: " + ((v.delays || {}).flights || 0) + " flights with " + ((v.delays || {}).passengers || 0) + " passengers, answers: " + kv((v.delays || {}).answers) + ", " + ((v.delays || {}).to_answer || 0) + " answer at the airport, " + ((v.delays || {}).refunded || 0) + " asked for the money back: " + money((v.delays || {}).refund_asked || 0) + ". Bookings that a distribution system holds: " + ((v.distribution || {}).passengers || 0) + " passengers, " + ((v.distribution || {}).told || 0) + " told (" + kv((v.distribution || {}).by) + "), a mean of " + Math.round((v.distribution || {}).after_min || 0) + " minutes after the change, answers: " + kv((v.distribution || {}).answers) + ". The tell lever of operations control sets the policy.";
}
// dispatched is the dispatch desk: the policy, the day in numbers, and the
// releases that have something to say.
const kgs = n => Math.round(n || 0).toLocaleString("en-US") + " kg";
async function dispatched() {
  const r = await fetch("/carrier/" + CODE + "/dispatch"); if (!r.ok) { $("dispatchsum").textContent = "this world has no dispatch desk for " + CODE; return; }
  const v = await r.json(), d = v.day || {};
  $("dispatchsum").textContent = "The policy: " + v.policy_text + " " + (d.flights || 0) + " flights released: " + (d.alternate_required || 0) + " with an alternate that the rules require, " + (d.alternate_carried || 0) + " with fuel to it. Fuel at the gates " + kgs(d.block_kg) + ", burned " + kgs(d.burn_kg) + " (" + kgs(d.carry_kg) + " of it to carry fuel), for " + money(d.fuel_cost || 0) + ". " + (d.tankered || 0) + " flights carry " + kgs(d.tanker_kg) + " for their next legs and save " + money(d.tanker_saving || 0) + ". " + (d.left_behind || 0) + " flights leave " + kgs(d.cargo_left_kg) + " of cargo and " + kgs(d.bags_left_kg) + " of bags behind, and " + (d.over || 0) + " are over a limit. " + (d.held || 0) + " held in the air and " + (d.diverted || 0) + " went to their alternates. The extrafuel and tanker levers of operations control set the policy.";
  const list = v.releases || []; $("relsn").textContent = "· " + list.length + " with something to say";
  rows($("rels"), list.slice(0, 200), (tr, x) => { cell(tr, x.flight + " " + x.board + "-" + x.to + (x.released ? "" : " (not yet released)")); cell(tr, x.route_min + "m"); cell(tr, x.alternate ? x.alternate + ", " + x.alternate_km + " km" : "none"); cell(tr, x.alternate_required ? "yes: " + x.alternate_why : "no", "wrap"); cell(tr, kgs(x.block_kg)); cell(tr, kgs(x.trip_kg)); cell(tr, kgs(x.contingency_kg + x.alternate_kg + x.final_reserve_kg)); cell(tr, x.extra_kg ? kgs(x.extra_kg) + " (" + x.extra_min + "m)" : ""); cell(tr, x.tanker_kg ? kgs(x.tanker_kg) + ", saves " + money(x.tanker_saving || 0) : ""); cell(tr, (x.takeoff_kg / 1000).toFixed(1) + " of " + (x.max_takeoff_kg / 1000).toFixed(1) + " t"); cell(tr, x.hold_min + "m" + (x.air_hold_min ? ", held " + x.air_hold_min + "m" + (x.landed ? " and landed at " + x.landed : "") : "")); cell(tr, [x.cargo_left_kg ? kgs(x.cargo_left_kg) + " of cargo" : "", x.bags_left_kg ? kgs(x.bags_left_kg) + " of bags" : "", (x.over || []).join(", ")].filter(Boolean).join("; "), "wrap"); });
  if (!list.length) { const tr = document.createElement("tr"); cell(tr, "no release has an alternate that the rules require, payload left behind, fuel for the next leg or a hold in the air").colSpan = 12; $("rels").appendChild(tr); }
}
$("trygo").onclick = async () => {
  const q = []; if ($("tryextra").value !== "") q.push("extra=" + encodeURIComponent($("tryextra").value)); if ($("trytanker").value) q.push("tanker=" + $("trytanker").value);
  if (!q.length) { $("trial").textContent = "Give the minutes, or on or off."; return; }
  $("trial").textContent = "working…";
  const r = await fetch("/carrier/" + CODE + "/dispatch?" + q.join("&")), v = await r.json();
  $("trial").textContent = r.ok && v.trial ? v.trial.text : (v.error || "the world did not answer");
};
const recText = p => "The day costs " + money(p.before) + " with no move and " + money(p.cost) + " under the plan (no plan is under " + money(p.bound) + "): " + p.count.cancelled + " flights cancelled where " + p.before_count.cancelled + " are, " + p.count.no_seat + " passengers with no seat today where " + p.before_count.no_seat + " are, " + p.count.missed + " who miss a connection where " + p.before_count.missed + " do, " + p.count.pax_delay_min + " minutes of delay of the passengers where " + p.before_count.pax_delay_min + " are. The problem has " + p.flights + " flights, " + p.aircraft + " aircraft and " + p.passengers + " passengers, and the solver took " + p.solve_ms + " ms" + (p.stopped ? " and stopped at its limit of time" : "") + "." +
  (p.not_in_day ? " " + p.not_in_day + " passengers have no flight that has not landed and are in no count." : "") +
  (p.book && !p.book.whole ? " The desk does not have the whole book, and it carries no such plan out: of " + p.book.flights + " flights, the bookings of " + p.book.unread + " were not read and the read of " + p.book.limited + " was full, and " + p.book.missing + " of the " + p.book.sold + " seats sold are in no party." + (p.book.error ? " " + p.book.error + "." : "") : "");
const recMoves = p => {
  rows($("recmoves"), (p.moves || []).slice(0, 200), (tr, m) => { cell(tr, m.kind + (m.forced ? " (forced)" : "") + (m.minutes ? " " + m.minutes + "m" : "")); cell(tr, m.flight || (m.from + "-" + m.to)); cell(tr, (m.aircraft || "") + (m.was && m.was !== m.aircraft ? " for " + m.was : "")); cell(tr, m.passengers + ", " + m.connecting); cell(tr, money(m.cost)); cell(tr, money(m.saves)); cell(tr, m.why || "", "wrap"); });
  if (!(p.moves || []).length) { const tr = document.createElement("tr"); cell(tr, "the plan has no move").colSpan = 7; $("recmoves").appendChild(tr); }
};
let recAsked = false;
async function recoveryDesk() {
  const r = await fetch("/carrier/" + CODE + "/recovery"); if (!r.ok) { $("recsum").textContent = "this world has no desk that solves the day for " + CODE; return; }
  const v = await r.json(), pol = v.policy;
  $("recn").textContent = "· " + v.trouble + " lines in trouble";
  $("recsum").textContent = "The desk solves the day from " + v.solve_at + " lines in trouble: an aircraft with a leg that has no aircraft or no crew, or that leaves more than " + v.late_min + " minutes late. Under that it mends each line alone. The policy: passengers ×" + pol.passengers + ", cost ×" + pol.cost + ", the next morning ×" + pol.morning + "; a plan that cancels more than " + pol.cancels + " flights is a decision of the operations seat. " + (v.last ? "The last plan, at " + v.last.at + " (" + v.last.why + "): " + v.last.choice + (v.last.done ? ", " + v.last.done.swapped + " legs with another aircraft, " + v.last.done.cancelled + " cancelled, " + v.last.done.held + " held, " + v.last.done.ferried + " ferries, " + v.last.done.refused + " moves that the day did not take; the day then at " + money(v.last.done.then_cost) + " by the solver's count" : "") + ". " + recText(v.last) : "The desk has made no plan today.");
  if (!recAsked && v.last) recMoves(v.last);
}
$("recgo").onclick = async () => {
  const q = ["plan=1"]; if ($("recevent").value) { q.push("event=" + $("recevent").value, "airport=" + encodeURIComponent($("recairport").value)); for (const [id, name] of [["recin", "in"], ["recdur", "duration"], ["recrate", "rate"]]) if ($(id).value !== "") q.push(name + "=" + encodeURIComponent($(id).value)); }
  $("recplan").textContent = "the solver is at work…";
  const r = await fetch("/carrier/" + CODE + "/recovery?" + q.join("&")), v = await r.json();
  if (!r.ok || !v.plan) { $("recplan").textContent = v.error || "the world did not answer"; return; }
  recAsked = true;
  $("recplan").textContent = "A plan that was asked for" + (v.plan.event ? ", with " + v.plan.event : "") + ", and nothing is carried out. " + recText(v.plan);
  recMoves(v.plan);
};
$("tread").onclick = async () => {
  const r = await fetch("/carrier/" + CODE + "/times?flight=" + encodeURIComponent($("tflight").value.trim()) + "&board=" + encodeURIComponent($("tboard").value.trim())); const v = await r.json().catch(() => ({}));
  if (!r.ok) { $("tnote").textContent = v.error || "the world did not answer"; rows($("trows"), [], () => {}); return; }
  $("tnote").textContent = timesHead(v); rows($("trows"), timesRows(v), (tr, c) => c.forEach((x, i) => cell(tr, x, i === 4 && x === "no" ? "bad" : "")));
};
$("lread").onclick = async () => {
  const r = await fetch("/carrier/" + CODE + "/line?tail=" + encodeURIComponent($("ltail").value.trim())); const v = await r.json().catch(() => ({}));
  if (!r.ok) { $("lnote").textContent = v.error || "the world did not answer"; rows($("lrows"), [], () => {}); return; }
  $("lnote").textContent = lineHead(v); rows($("lrows"), lineRows(v), (tr, c) => { cell(tr, c[0]); cell(tr, c[1], "wrap"); });
};
state(); setInterval(state, 10000);
recoveryDesk(); setInterval(recoveryDesk, 10000);
told(); setInterval(told, 10000);
dispatched(); setInterval(dispatched, 10000);
flowDesk(); setInterval(flowDesk, 10000);
fetch("/carriers.json").then(r => r.json()).then(d => { const c = (d.carriers || []).find(c => c.code === CODE); const n = document.getElementById("wsname"); if (c && n) n.textContent = c.name || ""; }).catch(() => {});
` + ui.HeldJS + `</script>`
