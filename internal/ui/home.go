package ui

// PageCSS is the look every page of the world shares: the colours, the
// type, cards, tables and buttons.
const PageCSS = `
  :root { --bg:#06090d; --ink:#9fb4c8; --dim:#5b6b7d; --hot:#5fd38d; --warn:#e05a5a; --amber:#e0b93c; --plane:#e8eef4; --line:#1d2836; --card:#0b1118; }
  html,body { margin:0; background:var(--bg); color:var(--ink); font:13px/1.5 "SF Mono", ui-monospace, Menlo, monospace; }
  a { color:#8fa6bc; text-decoration:none; } a:hover { color:var(--plane); }
  code, kbd { color:#c9d8e6; background:#0f1721; border:1px solid #1a2532; border-radius:3px; padding:0 4px; font:inherit; }
  button, input, select { font:inherit; background:#0f1721; color:var(--ink); border:1px solid #223042; border-radius:4px; padding:4px 9px; }
  button { cursor:pointer; } button:hover { color:var(--plane); border-color:#3b4f66; }
  button.primary { border-color:var(--hot); color:var(--hot); }
  #wsheld { display:none; padding:7px 16px; background:#1b1708; border-bottom:1px solid #4a3f12; color:var(--amber); }
  #wsheld b { color:#f3d77a; font-weight:600; }
`

// HeldJS shows a line under the bar while the clock is held, or while the
// day's loop is behind the clock, on any page that has an element with
// the id wsheld. It asks the world every 5 seconds.
const HeldJS = `
(function(){ var el=document.getElementById("wsheld"); if(!el) return;
  function hm(m){ m=Math.floor(m); return String(Math.floor(m/60)%24).padStart(2,"0")+":"+String(m%60).padStart(2,"0"); }
  function tick(){ fetch("/world.json").then(function(r){ return r.json(); }).then(function(w){
    if(w.behind_seconds){ el.replaceChildren(); var s=document.createElement("b");
      s.textContent="The day's loop has stood for "+Math.round(w.behind_seconds)+" seconds";
      el.append(s, document.createTextNode(" at: "+(w.behind_at||"")+". No flight leaves until it goes on."+(w.hold?" The clock is held meanwhile.":" The clock runs meanwhile.")));
      el.style.display="block"; return; }
    if(!w.hold && w.pace_asked){ el.replaceChildren(); var a=document.createElement("b"); a.textContent="The pace is "+w.warp+" times real time, of the "+w.pace_asked+" asked";
      el.append(a, document.createTextNode(". At a faster pace the airlines' own messages were late, and a flight whose messages are late leaves its bags behind. The world takes the pace back as the messages come on time.")); el.style.display="block"; return; }
    if(!w.hold){ el.style.display="none"; return; }
    var h=w.hold, n=Number(h.passengers||0).toLocaleString();
    el.replaceChildren(); var b=document.createElement("b"); b.textContent="The clock is held at "+hm(w.pos)+"z";
    if(h.links){ el.append(b, document.createTextNode(" while the world is "+h.why+". It goes on at "+h.resume+" times real time when they are home.")); el.style.display="block"; return; }
    el.append(b, document.createTextNode(" while the world is "+h.why+": "+h.done+" of "+h.carriers+" airlines, "+n+" passengers. "+(h.resume>0?"It goes on at "+h.resume+" times real time when they are written.":"It stays stopped when they are written, until a pace is set.")));
    el.style.display="block"; }).catch(function(){}); }
  tick(); setInterval(tick, 5000); })();
`

// HomeHTML is the front door: what this world is, the ways into it, what
// a carrier's seat runs, how to bring people and models, and where each
// page and each file of data is. {{NAV}} is the bar.
const HomeHTML = `<!doctype html><meta charset="utf-8"><title>wholesky</title>
<meta name="viewport" content="width=device-width,initial-scale=1"><style>` + PageCSS + CSS + `
  main { max-width:1180px; margin:0 auto; padding:22px 18px 80px; }
  h1 { color:var(--plane); font-size:21px; font-weight:600; letter-spacing:.01em; margin:6px 0 8px; line-height:1.3; }
  h2 { color:var(--plane); font-size:14px; font-weight:600; margin:34px 0 4px; }
  h2 + p { margin:0 0 12px; color:#7d90a3; max-width:86ch; }
  .lede { max-width:86ch; margin:0 0 14px; color:#b5c6d6; }
  .live { display:flex; gap:22px; flex-wrap:wrap; padding:10px 14px; background:var(--card); border:1px solid var(--line); border-radius:6px; }
  .live div b { display:block; color:var(--plane); font-size:18px; font-weight:600; } .live div span { color:var(--dim); font-size:11px; }
  .doors { display:grid; grid-template-columns:repeat(auto-fit,minmax(280px,1fr)); gap:14px; margin-top:16px; }
  .door { background:var(--card); border:1px solid var(--line); border-radius:6px; padding:14px 16px; display:flex; flex-direction:column; gap:8px; }
  .door h3 { margin:0; color:var(--plane); font-size:14px; font-weight:600; } .door p { margin:0; color:#8ea2b6; flex:1; }
  .door .go { color:var(--hot); } .door .row { display:flex; gap:8px; align-items:center; flex-wrap:wrap; }
  .door select { max-width:100%; }
  table { width:100%; border-collapse:collapse; } th { text-align:left; color:var(--dim); font-weight:600; font-size:10px; letter-spacing:.1em; text-transform:uppercase; padding:5px 10px 5px 0; border-bottom:1px solid var(--line); }
  td { padding:8px 12px 8px 0; border-bottom:1px solid #111923; vertical-align:top; } td b { color:var(--plane); font-weight:600; } td .k { color:var(--amber); }
  .cols { display:grid; grid-template-columns:repeat(auto-fit,minmax(300px,1fr)); gap:14px; }
  .box { background:var(--card); border:1px solid var(--line); border-radius:6px; padding:12px 16px; }
  .box h3 { margin:0 0 4px; color:var(--plane); font-size:13px; font-weight:600; } .box p { margin:0 0 8px; color:#8ea2b6; }
  pre { margin:6px 0 0; padding:8px 10px; background:#080d13; border:1px solid var(--line); border-radius:4px; overflow:auto; color:#c9d8e6; font:12px/1.45 "SF Mono", ui-monospace, Menlo, monospace; white-space:pre-wrap; word-break:break-all; }
  ul.map { list-style:none; margin:0; padding:0; } ul.map li { padding:3px 0; border-bottom:1px solid #0e151d; display:flex; gap:10px; }
  ul.map li a { min-width:190px; color:#c9d8e6; } ul.map li span { color:#7d90a3; }
  .muted { color:var(--dim); }
  p a, td a, li span a { color:#c9d8e6; text-decoration:underline; text-underline-offset:2px; text-decoration-color:#3d4c5c; }
</style>
{{NAV}}
<div id="wsheld"></div>
<main>
<h1>An airline industry that runs on the messages airlines use</h1>
<p class="lede" id="lede">Each airline in this world has a reservations system, a seat inventory under revenue management, departure control at each airport, crews with duty limits, and an operations centre. They sell through distribution systems and talk to each other in the industry's own formats. An autopilot runs each airline until a person or a model takes it.</p>
<div class="live" id="live"><div><b>…</b><span>reading the world</span></div></div>

<div class="doors">
  <div class="door"><h3>Watch the day</h3><p>The globe shows each aircraft, each airport and each message as it happens. Click an aircraft to see the bookings on it. Click an airport to close it.</p><a class="go" href="/eye">Open the sky →</a></div>
  <div class="door"><h3>Run an airline</h3><p>Take an airline and run the parts you choose: revenue management, operations, crews, pricing. The autopilot keeps the rest.</p>
    <div class="row"><select id="pick"><option value="">choose an airline</option></select><a class="go" id="open" href="/ops/">or see them all →</a></div></div>
  <div class="door"><h3>Play against people and models</h3><p>Each airline has 1 seat. People take seats in a browser. Models take seats with 1 command. All of them decide against the same clock, and a run ranks them.</p><a class="go" href="#players">How to add players ↓</a></div>
</div>

<h2 id="seat">What you run when you take an airline</h2>
<p>A seat changes nothing until you act. Each department stays on autopilot until you set it to manual. A manual department sends you a decision for each event, with the options, their costs, a default and a deadline. The levers work at any time. The revenue management desk and the operations centre show what the autopilot knows, and let you try a change before you make it.</p>
<table><thead><tr><th style="width:17%">department</th><th style="width:33%">what the autopilot does</th><th style="width:25%">what the day asks you</th><th>the levers</th></tr></thead><tbody id="depts"><tr><td colspan="4" class="muted">reading the departments…</td></tr></tbody></table>

<h2 id="players">Add players</h2>
<p>A player is whoever holds a seat's token: a person, a model, or a program. A seat can pass between them during the day. The holder of a seat can give departments to another player, as a role with a token of its own: each then acts in its own departments. The standings count each airline against all the others and against its own days on autopilot.</p>
<div class="cols">
  <div class="box"><h3>A person</h3><p>Send this link. They type a name and take an airline.</p><pre id="c-person"></pre></div>
    <div class="box"><h3>A model, with 1 command</h3><p>From a copy of the repository. The model takes the seat, sets the departments of its focus to manual, answers each decision before its deadline, and writes down why. <code>-focus</code> is <code>all</code>, <code>rm</code> or <code>ops</code>. It runs on the Claude Code command and spends tokens on its account.</p><pre id="c-model"></pre></div>
  <div class="box"><h3>A model in Claude Code or Claude Desktop</h3><p>The same controls as tools over the Model Context Protocol. Ask the model to take an airline and run it.</p><pre id="c-mcp"></pre></div>
  <div class="box"><h3>Your own airline systems</h3><p>Claim an airline that you hold. The world gives you its configuration and schedule, and your own jetway node dials in as that airline.</p><pre id="c-byo"></pre></div>
  <div class="box"><h3>Another world</h3><p>A second world joins this one. Each sells the other's flights over a trunk between their switches.</p><pre id="c-world"></pre></div>
  <div class="box"><h3>A program</h3><p>Everything a page does is an HTTP call with JSON. The list is in the guide.</p><pre id="c-api"></pre></div>
</div>

<h2 id="runs">Run the simulation</h2>
<p>A run is a stretch of the world's days with a name, a length, a pace and a way to score it. Start one, hold the clock, stop it, and read the runs before it on the <a href="/runs">Runs</a> page. Weather, a closure, a sick-out and a broken aircraft can be planned for a day and an hour of a run, or added as the day goes. A run can rank each seat against its own airline's days on autopilot, so that a small airline and a large one compare.</p>

<h2 id="map">Everything in this world</h2>
<div class="cols">
  <div class="box"><h3>Pages</h3><ul class="map" id="pages"></ul></div>
  <div class="box"><h3>Each airline</h3><ul class="map" id="desks"></ul></div>
  <div class="box"><h3>The world's books, as data</h3><ul class="map">
    <li><a href="/world.json">/world.json</a><span>the clock, the pace, the day and what runs here</span></li>
    <li><a href="/carriers.json">/carriers.json</a><span>each airline's scorecard and seat</span></li>
    <li><a href="/dayplan.json">/dayplan.json</a><span>the weather and the flow regulations</span></li>
    <li><a href="/fares.json">/fares.json</a><span>fare levels in force and the pricing desks' open moves</span></li>
    <li><a href="/economy.json">/economy.json</a><span>the date and the price of fuel</span></li>
    <li><a href="/settlement.json">/settlement.json</a><span>what the agents' sales settled to each airline</span></li>
    <li><a href="/billing.json">/billing.json</a><span>what the airlines bill each other</span></li>
    <li><a href="/agencies.json">/agencies.json</a><span>each agency's sales and earnings</span></li>
    <li><a href="/ventures.json">/ventures.json</a><span>the joint ventures and their pools</span></li>
    <li><a href="/invariants.json">/invariants.json</a><span>checks that the books agree with each other</span></li>
    <li><a href="/recordings.json">/recordings.json</a><span>each seat's run, kept for replay</span></li>
    <li><a href="/audit.json">/audit.json</a><span>each change that a holder or the autopilot made, in a chain of hashes</span></li>
    <li><a href="/worlds.json">/worlds.json</a><span>the worlds joined to this one</span></li>
  </ul></div>
</div>

<h2 id="real">What is real here, and what is not</h2>
<div class="cols">
  <div class="box"><h3>Real</h3><p>The message formats and the systems that speak them: Type B and EDIFACT reservations, name lists, baggage, load and movement messages, flight plans and slots. The schedule of a recorded world is the day the US Bureau of Transportation Statistics recorded. Revenue management uses EMSRb with fare adjustment, bid prices from a network programme, and cost-based overbooking. Crews fly under 14 CFR 117. Passengers are owed what 14 CFR 250 and Regulation 261 give.</p></div>
  <div class="box"><h3>Modelled</h3><p>The travellers. Each has a willingness to pay, a time they book and rules they will not accept, with the published parameters of the Passenger Origin Destination Simulator. The fares are a synthetic tariff shaped on public fare ladders. Costs come from public figures for fuel, aircraft, airports and labour.</p></div>
  <div class="box"><h3>Not here yet</h3><p>The list of faults that are known is in <a href="https://github.com/adamf/wholesky/blob/main/docs/known-defects.md">known defects</a>, and the systems that are missing are in <a href="https://github.com/adamf/wholesky/blob/main/docs/missing-systems.md">missing systems</a>. The sources for each figure are in <a href="https://github.com/adamf/wholesky/blob/main/docs/business.md">the business</a>.</p></div>
</div>
</main>
<script>` + HeldJS + `
var $=function(s){ return document.querySelector(s); };
function esc(s){ return String(s==null?"":s).replace(/[&<>"']/g,function(c){ return {"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[c]; }); }
function hm(m){ m=Math.floor(m); return String(Math.floor(m/60)%24).padStart(2,"0")+":"+String(m%60).padStart(2,"0")+"z"; }
var O=location.origin;
$("#c-person").textContent=O+"/ops/";
$("#c-model").textContent="scripts/seat-model.sh -world "+O+" -focus rm -model opus UA";
$("#c-mcp").textContent="claude mcp add wholesky -- go run github.com/adamf/wholesky/cmd/skyagent@latest -world "+O;
$("#c-byo").textContent="curl -s -X POST -H \"X-Seat-Token: $TOKEN\" "+O+"/carrier/UA/claim | jq -r .config_yaml > ua.yaml\ngo run github.com/adamf/jetway/cmd/jetwayd@latest -config ua.yaml";
$("#c-world").textContent="skyd -world other.json -world-code 1Z -world-city MIA -peer-world "+O;
$("#c-api").textContent="curl -s "+O+"/carrier/UA/state | jq .score\ncurl -s -X POST "+O+"/carrier/UA/take -d '{\"holder\":\"me\"}'";
var PAGES={{PAGES}}, DESKS={{DESKS}};
$("#pages").innerHTML=PAGES.map(function(p){ return "<li><a href='"+p.Href+"'>"+esc(p.Label)+"</a><span>"+esc(p.About)+"</span></li>"; }).join("");
function tile(v,l){ return "<div><b>"+esc(v)+"</b><span>"+esc(l)+"</span></div>"; }
function world(){ fetch("/world.json").then(function(r){ return r.json(); }).then(function(w){
  var seats=w.seats||[], models=seats.filter(function(s){ return s.kind==="model"; }).length;
  $("#live").innerHTML=tile(hm(w.pos),"day "+(w.day+1)+" of this world"+(w.date?", "+w.date:""))+tile(w.warp?"×"+w.warp:"held","pace against real time")+tile(Number(w.airborne||0).toLocaleString(),"aircraft in the air")+
    tile(Number(w.carriers).toLocaleString(),"airlines here")+tile(Number(w.flights).toLocaleString(),"flights a day")+tile(Number(w.airports).toLocaleString(),"airports")+
    tile(seats.length?seats.length+" held":"none held",seats.length?(seats.length-models)+" by people, "+models+" by models":"every airline is on autopilot")+(w.run?tile(w.run.name,"run in progress, day "+w.run.day+(w.run.days?" of "+w.run.days:"")):"");
  var first=(w.codes||[])[0]||"UA";
  $("#desks").innerHTML=DESKS.map(function(d){ return "<li><a href='"+d.Path.replace("%s",first)+"'>"+esc(d.Label)+"</a><span>"+esc(d.About)+"</span></li>"; }).join("")+"<li><span class='muted'>The links open "+esc(first)+". Each airline has the same pages.</span></li>";
  ["c-model","c-byo","c-api"].forEach(function(id){ var el=$("#"+id); el.textContent=el.textContent.replace(/\bUA\b/g, first).replace(/ua\.yaml/g, first.toLowerCase()+".yaml").replace("at United","at "+first); });
}).catch(function(){}); }
function lobby(){ fetch("/carriers.json").then(function(r){ return r.json(); }).then(function(d){
  var pick=$("#pick"); if(pick.options.length<=1){ d.carriers.slice().sort(function(a,b){ return b.flights-a.flights; }).slice(0,400).forEach(function(c){ var o=document.createElement("option"); o.value=c.code; o.textContent=c.code+"  "+(c.name||"")+"  ·  "+c.flights+" flights"+(c.seat?"  ·  held by "+c.seat.holder:""); pick.appendChild(o); }); }
  var acts={}; (d.actions||[]).forEach(function(a){ (acts[a.department]=acts[a.department]||[]).push(a); });
  $("#depts").innerHTML=(d.departments||[]).map(function(x){ var l=(acts[x.key]||[]).map(function(a){ return "<span class='k' title='"+esc(a.About)+"'>"+esc(a.label)+"</span>"; }).join(", ");
    return "<tr><td><b>"+esc(x.name)+"</b></td><td>"+esc(x.autopilot)+"</td><td>"+(x.decision?esc(x.decision):"<span class='muted'>Nothing. It has levers only.</span>")+"</td><td>"+(l||"<span class='muted'>none</span>")+"</td></tr>"; }).join("");
}).catch(function(){}); }
$("#pick").onchange=function(){ if(this.value) location.href="/ops/"+this.value; };
world(); lobby(); setInterval(world, 10000);
</script>`
