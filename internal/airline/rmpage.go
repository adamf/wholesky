package airline

import "github.com/adamf/wholesky/internal/ui"

// rmHTML is a carrier's revenue management desk: what its booking windows
// did, the strategies in force, a trial of another, the ladder of brands
// with what each brand sold and a form for a brand's step, a whole plan
// of the analyst's own as JSON, its markets, its departures, and one
// departure class by class and frame by frame, with the whole trips of
// its passengers.
//
// The chart is a flight's bookings as they built up, against its record.
// Its 2 series are the 2 first slots of the palette that the operations
// centre's charts use, checked on this surface for colour-blind
// separation and contrast. Each number it draws is in the table under it.
var rmHTML = `<!doctype html><meta charset="utf-8"><title>{{CODE}}: revenue management</title>
<meta name="viewport" content="width=device-width,initial-scale=1"><style>` + styleCSS + `
  main { grid-template-columns: 1fr 1fr; }
  [hidden] { display:none !important; }
  .how { color:#8ea2b6; max-width:120ch; margin:0 0 10px; }
  .form { display:flex; gap:10px; flex-wrap:wrap; align-items:end; }
  .form label { display:flex; flex-direction:column; gap:3px; color:#5b6b7d; font-size:11px; } .form input, .form select { width:auto; min-width:64px; max-width:150px; }
  .scopes div { display:flex; gap:10px; align-items:center; padding:3px 0; border-bottom:1px solid #111923; } .scopes b { color:var(--plane); font-weight:600; }
  td.num, th.num { text-align:right; font-variant-numeric:tabular-nums; }
  tr.click { cursor:pointer; } tr.click:hover td { background:#0f1721; } tr.sel td { background:#122030; }
  td.held { color:var(--amber); } .tag { font-size:10px; border:1px solid var(--line); border-radius:3px; padding:0 5px; color:var(--amber); border-color:#4a3f12; }
  .cmp td:first-child { color:#5b6b7d; } .cmp td b { color:var(--plane); font-weight:600; }
  .good { color:var(--hot); } .bad { color:var(--warn); }
  .cab { border:1px solid var(--line); border-radius:5px; padding:10px 12px; margin-top:10px; background:#080d13; }
  .cab h3 { margin:0 0 6px; font-size:13px; color:var(--plane); font-weight:600; } .cab h3 span { color:#5b6b7d; font-weight:400; margin-left:8px; }
  .cab input { width:54px; padding:2px 6px; } .cab button { padding:2px 8px; }
  td.shut { color:#3d4c5c; } td.zero { color:#3d4c5c; }
  .viz { width:100%; max-width:860px; height:auto; display:block; }
  .viz .grid { stroke:#1d2836; stroke-width:1; } .viz .axis { fill:#5b6b7d; font-size:10px; } .viz .lbl { fill:#9fb4c8; font-size:11px; }
  .viz .s1 { stroke:#3987e5; } .viz .s2 { stroke:#d95926; } .viz .line { fill:none; stroke-width:2; stroke-linejoin:round; stroke-linecap:round; }
  .viz .ref { stroke:#5b6b7d; stroke-width:1; stroke-dasharray:4 4; } .viz .cross { stroke:#3d4c5c; stroke-width:1; }
  .viz .d1 { fill:#3987e5; stroke:#080d13; stroke-width:2; } .viz .d2 { fill:#d95926; stroke:#080d13; stroke-width:2; }
  .legend { display:flex; gap:16px; margin:4px 0 2px; font-size:11px; color:#9fb4c8; } .legend i { display:inline-block; width:14px; height:2px; vertical-align:middle; margin-right:6px; }
  #tip { position:fixed; pointer-events:none; background:#0f1721; border:1px solid #223042; border-radius:4px; padding:5px 8px; font-size:11px; display:none; z-index:9; color:#9fb4c8; }
  #tip b { color:var(--plane); display:block; font-size:12px; }
  details { margin-top:8px; } summary { cursor:pointer; color:#5b6b7d; font-size:11px; }
  textarea.plan { width:100%; min-height:150px; box-sizing:border-box; background:#080d13; color:#cfe0f0; border:1px solid var(--line); border-radius:4px; padding:8px; font:12px/1.4 ui-monospace,Menlo,monospace; }
  .rules div { padding:2px 0; border-bottom:1px solid #111923; } .rules b { color:var(--plane); font-weight:600; }
</style>
{{NAV}}{{TABS}}<div id="wsheld"></div>
<main>
<section class="wide"><h2>Revenue management of {{CODE}} <span class="n muted" id="when"></span></h2>
<p class="how">Nearly every seat of a day is sold in its booking window, the 63 days before departure, which this world sells at midnight for the day's flights. Each flight's limits come from its own record: a forecast by time frame, a limit for each class, and a limit over the seats for the passengers who do not come. A <b>hold</b> fixes a limit on 1 departure today. A <b>strategy</b> leans on the optimiser for a flight, a market or every flight, on the day's own selling at once and on each booking window from the next midnight. A <b>trial</b> sells the next days' windows twice, under the strategy in force and under another, so that you see what the other would do before you set it.</p>
<div class="kpis" id="kpis"></div><p class="muted" id="seatline" style="margin:8px 0 0"></p></section>

<section><h2>Strategy</h2>
<div class="scopes" id="scopes"></div>
<div class="form" style="margin-top:10px">
<label>for<select id="s-scope"><option value="all">every flight</option><option value="market">a market</option><option value="flight">a flight</option></select></label>
<label class="s-m">from<input id="s-from" placeholder="ORD"></label><label class="s-m">to<input id="s-to" placeholder="DEN"></label>
<label class="s-f">flight<input id="s-flight" placeholder="{{CODE}}0117"></label><label class="s-f">from<input id="s-board" placeholder="ORD"></label>
<label title="multiplies the seats held back from each class for higher fares still to come: 1 as the record sets, 0 first come first served, 1.5 half as many again">protect ×<input id="s-protect" type="number" step="0.1" min="0" max="5" placeholder="1"></label>
<label title="multiplies the bookings taken over the seats: 0 none, 1 as the record of who came sets, 2 twice as far">overbook ×<input id="s-overbook" type="number" step="0.1" min="0" max="5" placeholder="1"></label>
<label title="the classes under this one are closed for the whole booking window">lowest class sold<select id="s-floor"><option value="">no change</option></select></label>
<label>trial of<select id="s-days"><option value="3">3 days</option><option value="7" selected>7 days</option><option value="14">14 days</option><option value="30">30 days</option></select></label>
<label title="each arm first sells this many days under its own plan and learns from them, in its own copy of the records. The days that are measured come after. With none, a plan that changes what the forecaster would learn shows its first effect only. A large carrier or a long trial may learn from fewer days: a refusal says how many">after<select id="s-learn"><option value="0" selected>no learning</option><option value="3">3 days learned</option><option value="7">7 days learned</option><option value="14">14 days learned</option><option value="30">30 days learned</option></select></label>
<label>&nbsp;<button id="try" class="primary">try it</button></label><label>&nbsp;<button id="set">set it</button></label>
</div><p class="muted" id="smsg" style="margin:6px 0 0"></p>
<div class="form" style="margin-top:12px"><label title="how the carrier reads its flights' booking records: by which class was the lowest on sale (fare adjusted), by each class's bookings over the time it was on sale (unconstrained), or by each class's bookings as they are (sales as demand)">forecaster<select id="fc"><option>fare adjusted</option><option>unconstrained</option><option>sales as demand</option></select></label><label>&nbsp;<button id="fcset">set the forecaster</button></label></div>
</section>

<section><h2>Trial <span class="n muted" id="twhat">the same days' booking windows, sold both ways</span></h2>
<div id="trial"><p class="muted">Fill in a strategy and press try it. A trial changes nothing, and needs no seat.</p></div></section>

<section class="wide"><h2>Cabins <span class="n muted" id="cline"></span></h2>
<p class="how">An aircraft has up to 4 cabins: first, business, premium economy and the main cabin. Each cabin has its own classes, record, limits and price of the next seat. The carrier sells a seat in the next cabin in front for a price before the day and at check-in, and gives the seats that are left to its members with standing. A passenger whose cabin has no seat moves to a cabin in front. The levers <b>upgrades</b> and <b>oversold</b> on the Airline tab set the 2 policies, and <b>strategy</b> with a cabin sets how 1 cabin is sold.</p>
<div class="scroll" style="max-height:22vh"><table><thead><tr><th>cabin</th><th class="num">seats</th><th class="num" title="the bookings the cabin may hold">limit</th><th class="num">booked</th><th class="num">fares</th><th class="num" title="passengers whom the airport seats in a cabin in front because this cabin has no seat">up</th><th class="num" title="passengers whom the airport seats in a cabin behind">down</th><th class="num">denied</th><th class="num" title="seats sold in this cabin before the day to passengers of the cabin behind">upgrades</th><th class="num">paid for them</th></tr></thead><tbody id="cabins"></tbody></table></div>
</section>

<section class="wide"><h2>Brands <span class="n muted" id="bline"></span></h2>
<p class="how">The carrier sells a cabin as a ladder of <b>brands</b>. A traveller is shown each class that is on sale as each brand that is filed on it, and chooses 1. A brand's fare is the fare of the class as filed plus the brand's <b>step</b>, which is a share of the market's lowest regular fare, the fare of class V. The brand of step 0 is the fare as filed. A brand with no refund or no change costs a traveller what that traveller puts on them, and a brand with no seat costs the price of a seat to a traveller who asks for one. What a brand includes is not sold to its passenger at the airport. To add a brand, or to change what one includes, write a whole ladder under <code>brands</code> in a plan.</p>
<div class="scroll" style="max-height:26vh"><table><thead><tr><th>cabin</th><th>brand</th><th class="num" title="the brand's price over the fare of the class as filed, as a share of the market's lowest regular fare">step</th><th>filed on</th><th>what it includes</th><th class="num" title="seats that today's booking windows sold in the brand">booked</th><th class="num" title="the brand's part of the seats sold in a brand">share</th><th class="num">fares</th><th class="num">fare a seat</th></tr></thead><tbody id="brands"></tbody></table></div>
<div class="form" style="margin-top:10px">
<label>brand<select id="b-code"></select></label>
<label title="the brand's price over the fare of the class as filed, as a share of the market's lowest regular fare: -0.2 is a fifth of that fare under, 0 is the fare as filed">step<input id="b-step" type="number" step="0.05" min="-0.5" max="4" placeholder="-0.2"></label>
<label>trial of<select id="b-days"><option value="3">3 days</option><option value="7" selected>7 days</option><option value="14">14 days</option></select></label>
<label>&nbsp;<button id="b-try" class="primary">try the step</button></label><label>&nbsp;<button id="b-set">set the step</button></label><label>&nbsp;<button id="b-clear">the default ladder</button></label>
</div><p class="muted" id="bmsg" style="margin:6px 0 0"></p></section>
<section class="wide" id="loyalty-sec" hidden><h2>Frequent flyers <span class="n muted" id="lline"></span></h2>
<p class="how" id="lwords"></p>
<div class="scroll"><table><thead><tr><th>members booked today, by tier</th><th class="num">miles earned</th><th class="num" title="what the miles earned are in the accounts: the cost line miles earned">deferred</th><th class="num">seats booked with awards</th><th class="num">miles spent</th><th class="num" title="what the miles spent are in the accounts: revenue when the flights leave">award revenue</th><th class="num" title="members who wanted an award and found no award seat, of the members who wanted an award">found no award seat</th><th class="num" title="members booked whom the programme brought to the carrier">brought by the programme</th><th class="num" title="what the partners paid for the miles that they bought">partners' cash</th><th class="num" title="the half of the partners' cash that is revenue of the day: the other half is a liability">partners' revenue</th><th class="num" title="members moved into a higher cabin when check-in closed">upgrades</th></tr></thead><tbody id="loyalty"></tbody></table></div>
<div class="form" style="margin-top:10px">
<label title="the per cent of each main cabin that is open to awards, from 1 to 30">award seats, per cent<input id="l-count" type="number" step="1" min="1" max="30" placeholder="8"></label>
<label>&nbsp;<button id="l-set" class="primary">open them</button></label><label>&nbsp;<button id="l-closed">no award seat</button></label><label>&nbsp;<button id="l-clear">the default</button></label>
</div><p class="muted" id="lmsg" style="margin:6px 0 0"></p></section>
<section class="wide" id="groups-sec" hidden><h2>Groups <span class="n muted" id="gline"></span></h2>
<p class="how" id="gwords"></p>
<div class="scroll" style="max-height:26vh"><table><thead><tr><th>flies</th><th>group</th><th>flight</th><th class="num">seats</th><th class="num" title="what the group offers for each seat">quote</th><th class="num" title="the main cabin's bookings at departure on the last day that was sold, and its seats">cabin</th><th class="num" title="the passengers that the group keeps off the flight">displaced</th><th class="num" title="the least that the group must pay for each seat to earn what the seats earn without it">must pay</th><th class="num" title="what a counter-offer asks for each seat">counter-offer</th><th>default</th><th>answer</th><th class="num" title="the price for each seat of a group that holds seats">holds at</th></tr></thead><tbody id="groups"></tbody></table></div></section>

<section class="wide"><h2>A plan of your own <span class="n muted" id="pline"></span></h2>
<p class="how">A strategy leans on what each flight's record sets. A <b>plan</b> can also hold <b>rules</b> with numbers of your own, as an optimiser of your own would give them. Each rule is for a flight (<code>flight</code>, <code>board</code>), a market (<code>from</code>, <code>to</code>) or every flight, and for a part of the booking window (<code>days_from</code> down to <code>days_to</code> days before departure). It sets any of: <code>limits</code>, the bookings that a class and the classes below it may hold; <code>cabin_limit</code>, the bookings the main cabin may take; <code>floor</code>, the lowest class sold; <code>bid_price</code>, the least a seat on the leg is sold for, in cents; <code>demand</code>, which multiplies the forecast by class, or every class under <code>*</code>. <code>network: false</code> has each leg sold by its own classes, with no network programme. A plan that is set stands in place of the plan before it. A trial sells the same travellers under the plan in force and under this one, or under 2 plans of yours.</p>
<div class="rules" id="rules"></div>
<textarea class="plan" id="p-json" spellcheck="false" placeholder='{"name":"mine","rules":[{"from":"ORD","to":"DEN","days_to":8,"floor":"Q"}]}'></textarea>
<details><summary>try it against another plan, and not against the plan in force</summary><textarea class="plan" id="p-against" spellcheck="false" style="min-height:90px" placeholder='{} is the plan that sets nothing. {"network":false} is each leg by its own classes.'></textarea></details>
<div class="form" style="margin-top:8px">
<label>trial of<select id="p-days"><option value="3">3 days</option><option value="7" selected>7 days</option><option value="14">14 days</option><option value="30">30 days</option></select></label>
<label title="each arm first sells this many days under its own plan and learns from them, in its own copy of the records. The days that are measured come after. With none, a plan that changes what the forecaster would learn shows its first effect only. A large carrier or a long trial may learn from fewer days: a refusal says how many">after<select id="p-learn"><option value="0" selected>no learning</option><option value="3">3 days learned</option><option value="7">7 days learned</option><option value="14">14 days learned</option><option value="30">30 days learned</option></select></label>
<label>&nbsp;<button id="p-try" class="primary">try the plan</button></label><label>&nbsp;<button id="p-set">set the plan</button></label><label>&nbsp;<button id="p-clear">clear the plan</button></label>
<label>&nbsp;<button id="p-now">show the plan in force</button></label><label>&nbsp;<button id="p-ex">an example</button></label>
</div><p class="muted" id="pmsg" style="margin:6px 0 0"></p></section>

<section class="wide"><h2>Markets <span class="n muted">the largest by seats, both directions together. Click one to set a strategy for it and to see its trips</span></h2>
<div class="scroll" style="max-height:30vh"><table><thead><tr><th>market</th><th class="num">flights</th><th class="num">seats</th><th class="num">booked</th><th class="num">booked/seats</th><th class="num">revenue</th><th class="num">revenue a seat</th><th>strategy</th></tr></thead><tbody id="markets"></tbody></table></div></section>

<section class="wide" id="mt" hidden><h2 id="mttitle">The trips of a market</h2><div id="mtbody"></div></section>

<section class="wide"><h2>Departures <span class="n muted" id="fln"></span></h2>
<div class="row" style="margin-bottom:8px"><input id="q" placeholder="find: flight, airport, market as DEN-ORD, status" style="width:330px"> <span class="muted">With nothing typed the list is the flights still to leave. Click a flight for its classes.</span></div>
<div class="scroll" style="max-height:44vh"><table><thead><tr><th>flight</th><th>sector</th><th>STD</th><th>status</th><th class="num">booked</th><th class="num" title="the bookings the cabins may hold">limit</th><th class="num">seats</th><th class="num">booked/seats</th><th title="the lowest class on sale in the main cabin">lowest on sale</th><th class="num" title="the price of the next seat in the main cabin">bid price</th><th class="num">revenue</th><th>strategy and holds</th></tr></thead><tbody id="flights"></tbody></table></div></section>

<section class="wide" id="one" hidden><h2 id="otitle">A departure</h2><div id="obody"></div></section>
</main>
<div id="tip"></div>
<script>` + ui.HeldJS + `
const CODE="{{CODE}}"; const $=s=>document.querySelector(s);
{{ANSWER}}
` + ui.SafeJS + `
const money=c=>(c<0?"-$":"$")+Math.abs(c/100).toLocaleString(undefined,{maximumFractionDigits:0});
const big=c=>{ const d=Math.abs(c/100), sg=c<0?"-":""; return d>=1e6?sg+"$"+(d/1e6).toFixed(2)+"M":d>=1e4?sg+"$"+Math.round(d/1e3)+"k":sg+"$"+Math.round(d); };
const pct=x=>(100*x).toFixed(1)+"%"; const n0=x=>Math.round(x).toLocaleString();
let token=""; try{ token=localStorage.getItem("seat:"+CODE)||""; }catch(e){}
let desk=null, mine=false, open=null, clicked=null;
document.addEventListener("click",e=>{ const b=e.target.closest("button"); if(!b) return; if(b.disabled||b.classList.contains("busy")){ e.stopImmediatePropagation(); e.preventDefault(); return; } clicked=b; }, true);
async function send(path, body){ const b=clicked; if(b){ b.classList.add("busy"); b.disabled=true; } try{ const r=await fetch(path,{method:"POST",headers:{"content-type":"application/json","X-Seat-Token":token},body:JSON.stringify(body)}); let d={}; try{ d=await r.json(); }catch(e){} return {ok:r.ok,d}; } catch(e){ return {ok:false,d:{error:String(e)}}; } finally{ if(b){ b.disabled=false; b.classList.remove("busy"); } } }
/* The answer of a lever stays on the page. The panel of a departure is
   drawn again after each lever, with a new place for the answer: the
   answer is shown again there. Until 1 January 2027 the answer of a lever
   of that panel, and so each refusal, was gone as soon as it came. */
async function act(body, msgEl){ const {ok,d}=await send("/carrier/"+CODE+"/act", body); showAnswer(msgEl,ok,d); await load(); if(open) await show(open.flight, open.from); const again=msgEl&&msgEl.id?document.getElementById(msgEl.id):null; if(again&&again!==msgEl) showAnswer(again,ok,d); return ok; }
const tile=(v,l,cls,t)=>"<div class='kpi "+esc(cls||"")+"' title='"+esc(t||"")+"'><b>"+esc(v)+"</b><span>"+esc(l)+"</span></div>";
function scopeBody(){ const k=$("#s-scope").value, b={}; if(k==="market"){ b.from=$("#s-from").value.trim().toUpperCase(); b.to=$("#s-to").value.trim().toUpperCase(); } if(k==="flight"){ b.flight=$("#s-flight").value.trim().toUpperCase(); b.board=$("#s-board").value.trim().toUpperCase(); } return b; }
function strategyBody(){ const b=scopeBody(); const p=$("#s-protect").value, o=$("#s-overbook").value, f=$("#s-floor").value; if(p!=="") b.protect=+p; if(o!=="") b.overbook=+o; if(f!=="") b.floor=f==="every class"?"":f; return b; }
function scopeShow(){ const k=$("#s-scope").value; document.querySelectorAll(".s-m").forEach(e=>e.hidden=k!=="market"); document.querySelectorAll(".s-f").forEach(e=>e.hidden=k!=="flight"); }
$("#s-scope").onchange=scopeShow; scopeShow();
async function load(){
  const q=$("#q").value.trim();
  let d; try{ const r=await fetch("/carrier/"+CODE+"/rm?limit=300&find="+encodeURIComponent(q)); d=await r.json(); if(!r.ok) throw new Error(d.error||r.status); }
  catch(e){ $("#kpis").innerHTML="<div class='muted'>"+esc(e.message)+"</div>"; return; }
  desk=d; $("#when").textContent="at "+d.clock.slice(0,2)+":"+d.clock.slice(2)+"z";
  const w=d.window;
  $("#kpis").innerHTML=(w?tile(n0(w.booked),"booked in today's windows")+tile(pct(w.load_factor),"of seats fly full","","passengers who come and have a seat, over the seats")+tile(money(w.yield),"fare a booking")+tile(big(w.fares),"fares sold")+tile(n0(w.limit-w.seats),"bookings over the seats","","the bookings the cabins were authorised over their seats")+tile(n0(w.no_shows),"expected not to come")+tile(n0(w.denied),"expected denied boarding",w.denied?"bad":"")+tile(n0(w.spoiled),"seats expected to spoil","","seats that leave empty from a cabin that had reached its limit")+tile(n0(w.cancelled||0),"seats cancelled before the day","","bookings that the passengers cancelled in the booking window: they are not in the bookings, and the seats were sold again where the limits let them be")+tile(big(w.kept||0),"kept of their fares","","the fares of the cancelled bookings that are not given back: they are in the fares sold")+tile(n0(w.spilled||0),"turned away","","travellers whom a flight's limits turned away: a fare that they would pay was not on sale")+tile(n0(w.recaptured||0),"of them took another flight of ours","","passengers booked on a flight whom another of the carrier's departures between the same 2 airports had turned away")
    :tile("none","booking windows sold","","this world was started with no fill, so every seat is sold on the day"))+tile(d.learned+"/"+d.cabins,"cabins sell by their own record","","a flight sells under the tariff's fixed limits until its record holds 7 departures");
  $("#fc").value=d.forecaster;
  const fl=$("#s-floor"); if(fl.options.length<=1){ const o=document.createElement("option"); o.textContent="every class"; fl.appendChild(o); for(const c of d.ladder){ const x=document.createElement("option"); x.textContent=c; fl.appendChild(x); } }
  $("#scopes").innerHTML=d.scopes.length?d.scopes.map(s=>"<div><b>"+esc(s.what)+"</b><span>"+esc(s.words)+"</span><button data-scope='"+esc(s.scope)+"' class='tryclr' title='sell the next days both ways: with this strategy, and with none for its scope. It changes nothing, and needs no seat'>try without it</button><button data-scope='"+esc(s.scope)+"' class='clr'"+(mine?"":" disabled")+">clear</button></div>").join(""):"<div class='muted'>No strategy is set. Every flight sells as its own record sets"+(d.overbooks?"":", and "+CODE+" does not overbook")+".</div>";
  const nw=d.network||{};
  $("#pline").textContent=(d.plan&&d.plan.name?"in force: "+d.plan.name+" · ":"")+(d.rules.length?d.rules.length+" rules · ":"no rules · ")+(nw.on?"the network programme prices the legs"+(nw.ran?": "+nw.legs+" legs, "+nw.trips+" trips with a forecast, a price on the "+nw.priced+" legs that it found short of seats, in "+nw.took:""):"each leg is sold by its own classes")+" · "+n0(nw.records||0)+" trips on record";
  $("#rules").innerHTML=d.rules.slice(0,12).map(r=>"<div><b>"+esc(r.what)+"</b> "+esc(r.words)+"</div>").join("")+(d.rules.length>12?"<div class='muted'>and "+(d.rules.length-12)+" more, in the plan in force</div>":"");
  const cw=(d.window&&d.window.cabins)||{}, cn={F:"first",C:"business",W:"premium economy",Y:"main cabin"}, uo=d.upgrades||{}, ut=uo.today||{};
  $("#cline").textContent=(uo.words||"")+" · a passenger with no seat: "+(d.oversold||"")+" · today "+n0(ut.upgrades_sold||0)+" sold, "+n0(ut.upgrades_given||0)+" given, "+n0(ut.moved_up||0)+" moved up, "+n0(ut.moved_down||0)+" moved down";
  $("#cabins").innerHTML=["F","C","W","Y"].filter(c=>cw[c]).map(c=>{ const x=cw[c]; return "<tr><td>"+cn[c]+"</td><td class='num'>"+n0(x.seats)+"</td><td class='num'>"+n0(x.limit)+"</td><td class='num'>"+n0(x.booked)+"</td><td class='num'>"+big(x.fares)+"</td><td class='num'>"+n0(x.up)+"</td><td class='num'>"+n0(x.down)+"</td><td class='num'>"+n0(x.denied)+"</td><td class='num'>"+n0(x.upgrades)+"</td><td class='num'>"+big(x.upgrade_cents)+"</td></tr>"; }).join("");
  const br=d.brands||[];
  $("#bline").textContent=br.length?(d.brands_default?"the default ladder of this kind of carrier":"a ladder that the seat set"):"no brands: each class sells at its fare as filed";
  $("#brands").innerHTML=br.map(b=>"<tr><td>"+esc(b.cabin)+"</td><td><b style='color:var(--plane)'>"+esc(b.code)+"</b> <span class='muted'>"+esc(b.name||"")+"</span></td><td class='num'>"+(b.step>0?"+":"")+b.step.toFixed(2)+"</td><td>"+esc(b.classes||"each class")+"</td><td>"+esc(b.gives)+"</td><td class='num'>"+n0(b.booked)+"</td><td class='num'>"+pct(b.share)+"</td><td class='num'>"+big(b.fares)+"</td><td class='num'>"+(b.booked?money(b.fares/b.booked):"")+"</td></tr>").join("")||"<tr><td colspan='9' class='muted'>This carrier has no ladder. Write one under brands in a plan.</td></tr>";
  const bc=$("#b-code"), had=bc.value; bc.replaceChildren(); for(const b of br){ const o=document.createElement("option"); o.value=b.cabin+"/"+b.code; o.textContent=b.code+(b.cabin==="Y"?"":" ("+b.cabin+")"); bc.appendChild(o); } if(had) bc.value=had;
  const lo=d.loyalty; $("#loyalty-sec").hidden=!lo;
  if(lo){ const t=lo.today||{}, m=t.members||{};
    $("#lline").textContent=n0(lo.award_seats)+" in 100 seats of each main cabin are open to awards"+(lo.award_seats_default?", the default":"")+"; the members remember "+Math.round((lo.found||0)*100)+" in 100 award wishes as met";
    $("#lwords").textContent=lo.words||"";
    $("#loyalty").innerHTML="<tr><td>"+(["member","silver","gold","platinum"].filter(k=>m[k]).map(k=>n0(m[k])+" "+esc(k)).join(", ")||"none")+"</td><td class='num'>"+n0(t.miles_earned||0)+"</td><td class='num'>"+big(t.deferred||0)+"</td><td class='num'>"+n0(t.awards||0)+"</td><td class='num'>"+n0(t.miles_spent||0)+"</td><td class='num'>"+big(t.award_revenue||0)+"</td><td class='num'>"+n0(t.awards_refused||0)+" of "+n0(t.awards_wanted||0)+"</td><td class='num'>"+n0(t.members_pulled||0)+"</td><td class='num'>"+big(t.partner_cash||0)+"</td><td class='num'>"+big(t.partner_revenue||0)+"</td><td class='num'>"+n0(t.upgrades||0)+"</td></tr>";
  }
  const gr=d.groups; $("#groups-sec").hidden=!gr;
  if(gr){ const t=gr.today||{};
    $("#gline").textContent=n0(t.asked||0)+" asked for today: "+n0(t.groups||0)+" hold "+n0(t.seats||0)+" seats, and "+n0(t.passengers||0)+" passengers fly for "+big(t.fares||0)+". "+n0((t.given_back_early||0)+(t.given_back_late||0))+" seats came back, "+n0(t.too_late||0)+" of them too late to sell";
    $("#gwords").textContent=gr.words||"";
    const line=(g,when)=>"<tr><td>"+esc(when)+"</td><td>"+esc(g.name)+"</td><td>"+esc(CODE+String(g.flight).replace(/^0+/,""))+" "+esc(g.from)+"-"+esc(g.to)+"</td><td class='num'>"+n0(g.size)+"</td><td class='num'>"+money(g.quote)+"</td><td class='num'>"+(g.cabin&&g.cabin.seats?n0(g.cabin.booked)+" of "+n0(g.cabin.seats):"")+"</td><td class='num'>"+n0(g.displaced)+"</td><td class='num'>"+money(g.min_fare)+"</td><td class='num'>"+money(g.counter_price)+"</td><td>"+esc(g.default)+"</td><td>"+(g.answer?esc(g.answer):"<b style='color:var(--plane)'>open: answer it in the inbox</b>")+"</td><td class='num'>"+(g.held?money(g.fare):"")+"</td></tr>";
    $("#groups").innerHTML=(gr.tomorrow||[]).map(g=>line(g,"tomorrow")).concat((gr.requests||[]).map(g=>line(g,"today"))).join("")||"<tr><td colspan='12' class='muted'>No group asked.</td></tr>";
  }
  if(!planShown){ planShown=true; showPlan(); }
  const scopeOf=(s,body)=>{ if(s.includes("/")){ const p=s.split("/"); body.flight=CODE+p[0]; body.board=p[1]; } else if(s){ const p=s.split("-"); body.from=p[0]; body.to=p[1]; } return body; };
  document.querySelectorAll("button.clr").forEach(b=>b.onclick=()=>act(scopeOf(b.dataset.scope,{kind:"strategy",status:"clear"}),$("#smsg")));
  document.querySelectorAll("button.tryclr").forEach(b=>b.onclick=async()=>{ const body=scopeOf(b.dataset.scope,{clear:true,days:+$("#s-days").value,learn:+$("#s-learn").value}); $("#trial").innerHTML="<p class='muted'>"+esc(selling(body))+"</p>"; $("#trial").scrollIntoView({behavior:"smooth",block:"center"}); const {ok,d}=await send("/carrier/"+CODE+"/rm/whatif", body); if(!ok){ $("#trial").innerHTML="<p class='bad'>"+esc(d.error||"the trial failed")+"</p>"; return; } trial(d); });
  $("#markets").innerHTML=d.markets.map(m=>"<tr class='click' data-m='"+esc(m.market)+"'><td>"+esc(m.market)+"</td><td class='num'>"+esc(m.flights)+"</td><td class='num'>"+n0(m.seats)+"</td><td class='num'>"+n0(m.booked)+"</td><td class='num'>"+pct(m.booked/Math.max(m.seats,1))+"</td><td class='num'>"+big(m.revenue)+"</td><td class='num'>"+money(m.revenue/Math.max(m.seats,1))+"</td><td class='held'>"+esc(m.strategy||"")+"</td></tr>").join("");
  document.querySelectorAll("#markets tr").forEach(tr=>tr.onclick=()=>{ const p=tr.dataset.m.split("-"); $("#s-scope").value="market"; scopeShow(); $("#s-from").value=p[0]; $("#s-to").value=p[1]; $("#q").value=tr.dataset.m; load(); marketTrips(p[0],p[1]); $("#s-protect").focus(); });
  $("#fln").textContent="· "+(d.matched>d.flights.length?d.flights.length+" shown of "+d.matched+" that match, of "+d.of:d.matched+" of "+d.of);
  $("#flights").innerHTML=d.flights.map(f=>{ const sel=open&&open.flight===f.flight&&open.from===f.from; return "<tr class='click"+(sel?" sel":"")+"' data-f='"+esc(f.flight)+"' data-b='"+esc(f.from)+"'><td>"+esc(f.flight)+"</td><td>"+esc(f.from)+"–"+esc(f.to)+"</td><td>"+esc(f.std)+"</td><td>"+esc(f.status)+"</td><td class='num'>"+esc(f.booked)+"</td><td class='num'>"+esc(f.limit)+"</td><td class='num'>"+esc(f.seats)+"</td><td class='num'>"+pct(f.booked/Math.max(f.seats,1))+"</td><td>"+(esc(f.lowest)||"<span class='muted'>none</span>")+"</td><td class='num'>"+money(f.bid_price)+"</td><td class='num'>"+money(f.revenue)+"</td><td class='held'>"+(f.held?"<span class='tag'>held</span> ":"")+esc(f.strategy||"")+"</td></tr>"; }).join("")||"<tr><td colspan='12' class='muted'>no departure matches</td></tr>";
  document.querySelectorAll("#flights tr.click").forEach(tr=>tr.onclick=()=>show(tr.dataset.f,tr.dataset.b,true));
}
async function seat(){ try{ const w=await fetch("/world.json").then(r=>r.json()); const s=(w.seats||[]).find(s=>s.carrier===CODE); mine=false;
  if(s&&token){ try{ const o=await fetch("/carrier/"+CODE+"/open",{headers:{"X-Seat-Token":token}}).then(r=>r.json()); mine=!!(o.mine&&(o.departments||[]).includes("pricing")); }catch(e){} }
  const pricing=s?((s.holds||{}).pricing||s.holder):"";
  $("#seatline").innerHTML=s?(mine?"You hold pricing and revenue management at "+CODE+": the holds and the strategy are yours to set.":esc(pricing)+" holds pricing and revenue management at "+CODE+". You can read the desk and run a trial."):"Nobody holds "+CODE+". <a href='/ops/"+CODE+"'>Take the seat</a> to set a hold or a strategy. You can read the desk and run a trial without it.";
  $("#set").disabled=!mine; $("#fcset").disabled=!mine; $("#p-set").disabled=!mine; $("#p-clear").disabled=!mine; $("#b-set").disabled=!mine; $("#b-clear").disabled=!mine; const n=document.getElementById("wsname"); if(n&&!n.textContent){ const c=await fetch("/carriers.json").then(r=>r.json()); const me=(c.carriers||[]).find(c=>c.code===CODE); if(me) n.textContent=me.name||""; } }catch(e){} }
$("#set").onclick=()=>{ const b=strategyBody(); b.kind="strategy"; act(b,$("#smsg")); };
$("#fcset").onclick=()=>act({kind:"forecaster",policy:$("#fc").value},$("#smsg"));
function brandBody(){ const v=$("#b-code").value.split("/"), s=$("#b-step").value; if(v.length<2||s==="") return null; return {cabin:v[0],code:v[1],step:+s}; }
$("#b-set").onclick=()=>{ const b=brandBody(); if(!b){ $("#bmsg").textContent="✕ choose a brand and give a step"; return; } act({kind:"brand",unit:b.code,class:b.cabin,step:b.step},$("#bmsg")); };
$("#b-clear").onclick=()=>act({kind:"brand",status:"clear"},$("#bmsg"));
$("#l-set").onclick=()=>{ const n=parseInt($("#l-count").value,10); if(!(n>=1&&n<=30)){ $("#lmsg").textContent="✕ give a per cent from 1 to 30"; return; } act({kind:"awards",count:n},$("#lmsg")); };
$("#l-closed").onclick=()=>act({kind:"awards",status:"closed"},$("#lmsg"));
$("#l-clear").onclick=()=>act({kind:"awards",status:"clear"},$("#lmsg"));
$("#b-try").onclick=async()=>{ const b=brandBody(); if(!b){ $("#bmsg").textContent="✕ choose a brand and give a step"; return; } const body={brand:b.code,cabin:b.cabin,step:b.step,days:+$("#b-days").value}; $("#trial").innerHTML="<p class='muted'>"+esc(selling(body))+"</p>"; $("#trial").scrollIntoView({behavior:"smooth",block:"center"}); const {ok,d}=await send("/carrier/"+CODE+"/rm/whatif", body); if(!ok){ $("#trial").innerHTML="<p class='bad'>"+esc(d.error||"the trial failed")+"</p>"; return; } trial(d); };
$("#try").onclick=async()=>{ const b=strategyBody(); b.days=+$("#s-days").value; b.learn=+$("#s-learn").value; $("#trial").innerHTML="<p class='muted'>"+esc(selling(b))+"</p>"; const {ok,d}=await send("/carrier/"+CODE+"/rm/whatif", b); if(!ok){ $("#trial").innerHTML="<p class='bad'>"+esc(d.error||"the trial failed")+"</p>"; return; } trial(d); };
let planShown=false;
function showPlan(){ const p=Object.assign({},desk&&desk.plan||{}); if(p.all&&!Object.keys(p.all).length) delete p.all; $("#p-json").value=Object.keys(p).length?JSON.stringify(p,null,1):""; }
function readPlan(id){ const v=$(id).value.trim(); if(!v) return null; return JSON.parse(v); }
$("#p-now").onclick=showPlan;
$("#p-ex").onclick=()=>{ const m=desk&&desk.markets[0]?desk.markets[0].market.split("-"):["ORD","DEN"]; $("#p-json").value=JSON.stringify({name:"an example",rules:[{from:m[0],to:m[1],days_to:8,floor:"Q"},{from:m[0],to:m[1],days_from:7,limits:{V:0},demand:{"*":1.2}},{days_from:3,bid_price:9000}]},null,1); };
$("#p-set").onclick=()=>{ let p; try{ p=readPlan("#p-json"); }catch(e){ $("#pmsg").textContent="✕ the plan is not JSON: "+e.message; $("#pmsg").style.color="var(--warn)"; return; } if(!p){ $("#pmsg").textContent="✕ write a plan, or press an example"; return; } act({kind:"plan",plan:p},$("#pmsg")); };
$("#p-clear").onclick=()=>act({kind:"plan",status:"clear"},$("#pmsg")).then(()=>{ planShown=false; });
$("#p-try").onclick=async()=>{ let p,a; try{ p=readPlan("#p-json"); a=readPlan("#p-against"); }catch(e){ $("#trial").innerHTML="<p class='bad'>the plan is not JSON: "+esc(e.message)+"</p>"; return; } const b={plan:p||{},days:+$("#p-days").value,learn:+$("#p-learn").value}; if(a) b.against=a; $("#trial").innerHTML="<p class='muted'>"+esc(selling(b))+"</p>"; $("#trial").scrollIntoView({behavior:"smooth",block:"center"}); const {ok,d}=await send("/carrier/"+CODE+"/rm/whatif", b); if(!ok){ $("#trial").innerHTML="<p class='bad'>"+esc(d.error||"the trial failed")+"</p>"; return; } trial(d); };
function tripRows(list, flight){ return list.map(t=>"<tr><td>"+esc(t.kind)+"</td><td>"+esc(t.from)+(t.via?"–"+esc(t.via):"")+"–"+esc(t.to)+"</td><td>"+esc(t.trip)+"</td><td class='num'>"+t.record.toFixed(1)+"</td><td class='num'>"+(t.booked<0?"":esc(t.booked))+"</td><td class='num'>"+t.forecast.toFixed(1)+"</td><td class='num'>"+t.to_come.toFixed(1)+"</td><td class='num'>"+(t.worth?money(t.worth):"")+"</td>"+(flight?"<td class='num'>"+(t.net?money(t.net):"")+"</td>":"")+"<td class='num'>"+esc(t.departures)+"</td></tr>").join(""); }
function tripTable(d, flight){ return "<p class='how' style='margin:0 0 6px'>By the record a departure has <b style='color:var(--plane)'>"+d.local.toFixed(1)+"</b> passengers whose trip is 1 leg and <b style='color:var(--plane)'>"+d.connecting.toFixed(1)+"</b> on trips over 2 legs."+(d.of>d.trips.length?" The "+esc(d.trips.length)+" largest of "+esc(d.of+" trips are shown."):"")+"</p>"+
  "<div class='scroll' style='max-height:36vh'><table><thead><tr><th>trip</th><th>from, through, to</th><th>flights</th><th class='num' title='passengers a departure booked on the trip, by the record'>record</th><th class='num' title='what this departure&#39;s booking window sold'>booked</th><th class='num' title='the demand of the whole booking window with every class on sale that is worth having on sale'>forecast</th><th class='num' title='the part of the forecast still to come now'>to come</th><th class='num' title='what a passenger of the forecast pays for the whole trip'>worth</th>"+(flight?"<th class='num' title='worth, less the price of a seat on the other flight now: what the trip is worth to this leg'>to this leg</th>":"")+"<th class='num'>departures on record</th></tr></thead><tbody>"+tripRows(d.trips,flight)+"</tbody></table></div><p class='muted' style='margin:6px 0 0'>"+esc(d.note)+"</p>"; }
async function marketTrips(a,b){ $("#mt").hidden=false; $("#mttitle").textContent="The trips of "+a+"-"+b; $("#mtbody").innerHTML="<p class='muted'>reading the trips' records…</p>"; try{ const r=await fetch("/carrier/"+CODE+"/rm/trips?from="+a+"&to="+b); const d=await r.json(); if(!r.ok) throw new Error(d.error||r.status); $("#mtbody").innerHTML=d.trips.length?tripTable(d,false):"<p class='muted'>No trip between "+esc(a)+" and "+esc(b)+" has a record yet.</p>"; }catch(e){ $("#mtbody").innerHTML="<p class='bad'>"+esc(e.message)+"</p>"; } }
function selling(b){ return "selling "+b.days+" days of booking windows twice"+(b.learn?", after "+b.learn+" days that each arm learns from":"")+"…"; }
function trial(t){
  $("#twhat").textContent=t.what+", "+t.days+" days"+(t.learn?" after "+t.learn+" days that each arm learned from":"")+", in "+t.took+(t.most_learn!==undefined?" · a trial of "+t.days+" days can learn from "+t.most_learn+" days at most":"");
  const row=(l,a,b,f,better)=>{ const d=b-a; const cls=d===0?"":((d>0)===(better>0)?"good":"bad"); return "<tr><td>"+esc(l)+"</td><td class='num'>"+esc(f(a))+"</td><td class='num'><b>"+esc(f(b))+"</b></td><td class='num "+esc(better?cls:"")+"'>"+(d>0?"+":"")+esc(f(d))+"</td></tr>"; };
  const first=t.against?"the other plan":"in force";
  const tbl=(a,b,title)=>"<table class='cmp'><thead><tr><th>"+esc(title)+"</th><th class='num'>"+esc(first)+"</th><th class='num'>tried</th><th class='num'>change</th></tr></thead><tbody>"+
    row("fares sold a day",a.fares,b.fares,big,1)+row("booked a day",a.booked,b.booked,n0,0)+row("fly a day",a.boarded,b.boarded,n0,1)+
    "<tr><td>of seats fly full</td><td class='num'>"+pct(a.load_factor)+"</td><td class='num'><b>"+pct(b.load_factor)+"</b></td><td class='num'>"+((b.load_factor-a.load_factor)*100).toFixed(1)+" points</td></tr>"+
    row("fare a booking",a.yield,b.yield,money,1)+row("bookings over the seats",a.limit-a.seats,b.limit-b.seats,n0,0)+row("denied boarding a day",a.denied,b.denied,n0,-1)+row("seats spoiled a day",a.spoiled,b.spoiled,n0,-1)+row("seats cancelled before the day",a.cancelled||0,b.cancelled||0,n0,0)+row("kept of the cancelled fares",a.kept||0,b.kept||0,big,0)+row("turned away a day",a.spilled||0,b.spilled||0,n0,-1)+row("of them on another flight of ours",a.recaptured||0,b.recaptured||0,n0,1)+
    [...new Set(Object.keys(a.brands||{}).concat(Object.keys(b.brands||{})))].sort().map(k=>{ const x=(a.brands||{})[k]||{seats:0,fares:0}, y=(b.brands||{})[k]||{seats:0,fares:0}; return row("booked in "+k+" a day",x.seats,y.seats,n0,0)+row("fares of "+k+" a day",x.fares,y.fares,big,0); }).join("")+"</tbody></table>";
  const d=t.fares, n=t.net, sure=Math.abs(d.mean)>2*d.se;
  $("#trial").innerHTML="<p style='margin:0 0 8px'><b style='color:var(--plane)'>"+esc(t.what)+"</b>: "+esc(t.now)+" → <b style='color:var(--plane)'>"+esc(t.tried)+"</b></p>"+
    "<div class='kpis' style='margin-bottom:8px'>"+tile((d.mean>0?"+":"")+big(d.mean),"fares a day, ± "+big(d.se),d.mean>0?"good":d.mean<0?"bad":"","the change in a day's fares with its standard error over "+t.days+" days")+tile((d.share*100).toFixed(2)+"%","of the fares in force")+tile((n.mean>0?"+":"")+big(n.mean),"after denied boardings","","each denied boarding counted at "+t.denied_cost+" average fares, as the carrier counts it when it sets a limit")+tile(sure?"clear":"within the noise","over "+t.days+" days",sure?"good":"","clear when the change is more than 2 standard errors from nothing")+"</div>"+
    tbl(t.in_force,t.trial,"every flight of "+CODE)+(t.scopes||[]).map(sc=>"<div style='height:8px'></div>"+tbl(sc.in_force,sc.trial,sc.what+" alone: "+(sc.fares.mean>0?"+":"")+big(sc.fares.mean)+" a day, ± "+big(sc.fares.se))).join("")+
    "<p class='muted' style='margin:8px 0 0'>The network programme priced the legs "+(t.network_in_force?"":"not ")+"under the first plan and "+(t.network_trial?"":"not ")+"under the second. "+esc(t.note)+"</p>";
}
const tip=$("#tip"); function tipAt(x,y,head,lines){ tip.innerHTML="<b>"+esc(head)+"</b>"+lines.map(esc).join("<br>"); tip.style.display="block"; tip.style.left=Math.min(x+14,innerWidth-230)+"px"; tip.style.top=(y+14)+"px"; }
const NS="http://www.w3.org/2000/svg"; function el(n,a,p){ const e=setattrs(document.createElementNS(NS,n),a); if(p) p.appendChild(e); return e; }
function nice(range,n){ const raw=range/n, p=Math.pow(10,Math.floor(Math.log10(raw||1))), m=raw/p; return (m<1.5?1:m<3.5?2:m<7.5?5:10)*p; }
/* A cabin's bookings as they built up over the booking window: this
   departure against the mean of its record. */
function curve(svg, c){
  svg.replaceChildren(); const fr=c.frames; if(!fr.length) return;
  const W=760,H=250,L=40,R=104,T=12,B=34, sum=a=>a.reduce((x,y)=>x+y,0);
  let r=0,l=0; const rec=[], last=[], has=!!fr[0].last;
  for(const f of fr){ r+=sum(f.record); rec.push(r); if(has){ l+=sum(f.last); last.push(l); } }
  const top0=Math.max(r,l,c.limit), step=nice(top0,4), top=Math.ceil(top0/step)*step;
  const X=i=>L+(W-L-R)*i/(fr.length-1), Y=v=>T+(H-T-B)*(1-v/top);
  for(let v=0;v<=top;v+=step){ el("line",{x1:L,x2:W-R,y1:Y(v),y2:Y(v),class:"grid"},svg); el("text",{x:L-6,y:Y(v)+3,"text-anchor":"end",class:"axis"},svg).textContent=v; }
  fr.forEach((f,i)=>{ if(i%3===0||i===fr.length-1) el("text",{x:X(i),y:H-B+14,"text-anchor":"middle",class:"axis"},svg).textContent=f.from; });
  el("text",{x:(L+W-R)/2,y:H-4,"text-anchor":"middle",class:"axis"},svg).textContent="days before departure";
  const path=a=>a.map((v,i)=>(i?"L":"M")+X(i).toFixed(1)+","+Y(v).toFixed(1)).join("");
  const names=[{y:Y(c.seats),t:"seats "+c.seats,k:"axis"}];
  el("line",{x1:L,x2:W-R,y1:Y(c.seats),y2:Y(c.seats),class:"ref"},svg);
  if(c.limit!==c.seats){ el("line",{x1:L,x2:W-R,y1:Y(c.limit),y2:Y(c.limit),class:"ref"},svg); names.push({y:Y(c.limit),t:"limit "+c.limit,k:"axis"}); }
  el("path",{d:path(rec),class:"line s1"},svg); names.push({y:Y(r),t:"record "+r.toFixed(0),k:"lbl"});
  if(has){ el("path",{d:path(last),class:"line s2"},svg); names.push({y:Y(l),t:"today "+l,k:"lbl"}); }
  /* Each line is named at its right end. Names that fall together are
     moved apart, in the order of the lines. */
  names.sort((a,b)=>a.y-b.y); for(let i=1;i<names.length;i++) if(names[i].y-names[i-1].y<12) names[i].y=names[i-1].y+12;
  const over=names[names.length-1].y-(H-B); if(over>0) for(const n of names) n.y-=over;
  for(const n of names) el("text",{x:W-R+8,y:n.y+3,class:n.k},svg).textContent=n.t;
  const cross=el("line",{y1:T,y2:H-B,class:"cross",visibility:"hidden"},svg), d1=el("circle",{r:4,class:"d1",visibility:"hidden"},svg), d2=el("circle",{r:4,class:"d2",visibility:"hidden"},svg);
  const hit=el("rect",{x:L,y:T,width:W-L-R,height:H-T-B,fill:"transparent"},svg);
  hit.addEventListener("pointermove",e=>{ const b=svg.getBoundingClientRect(), x=(e.clientX-b.left)*W/b.width; const i=Math.max(0,Math.min(fr.length-1,Math.round((x-L)/((W-L-R)/(fr.length-1)))));
    cross.setAttribute("x1",X(i)); cross.setAttribute("x2",X(i)); cross.setAttribute("visibility","visible"); d1.setAttribute("cx",X(i)); d1.setAttribute("cy",Y(rec[i])); d1.setAttribute("visibility","visible");
    if(has){ d2.setAttribute("cx",X(i)); d2.setAttribute("cy",Y(last[i])); d2.setAttribute("visibility","visible"); }
    tipAt(e.clientX,e.clientY,(fr[i].from?"through the frame from "+fr[i].from+" days out":"through the day of departure"),["the record's departures: "+rec[i].toFixed(1)+" booked"].concat(has?["today's departure: "+last[i]+" booked"]:[])); });
  hit.addEventListener("pointerleave",()=>{ tip.style.display="none"; cross.setAttribute("visibility","hidden"); d1.setAttribute("visibility","hidden"); d2.setAttribute("visibility","hidden"); });
}
/* What a child and an infant pay on a trip that is this flight alone, in
   words. The tool rm_flight has the same figures under kinds. */
/* The figures of the machine of a cabin, in words: its state, the most
   that it was authorised to hold when it sold, and the seats that the
   bookings of the carrier's book hold. The tool rm_flight has them as
   state, most and in_books. */
function cabinFigures(c){ return c.state+(c.most?" · authorised for "+c.most+" at the most when it sold":"")+" · "+(c.in_books<0?"the books were not read":c.in_books+" seats in the books"); }
function kindsText(k){ const p=x=>Math.round(x*100)+" %"; return "Fares of a party ("+k.market+"): a child of 2 to 11 pays "+p(k.child)+" of the adult's fare, an infant on a lap "+p(k.lap_infant)+", an infant in a seat "+p(k.seat_infant)+"."; }
/* The movable divider of the aircraft of a departure, in words: the row
   that it stands behind, the rows that the layout allows, and the seats
   and the bookings of the 2 cabins that it parts. The tool rm_flight has
   the same figures under divider. */
function dividerText(v){ return "The divider stands behind row "+v.row+" of 0 to "+v.most+": cabin "+v.front+" has "+(v.seats[v.front]||0)+" seats and "+(v.sold[v.front]||0)+" sold, cabin "+v.behind+" has "+(v.seats[v.behind]||0)+" seats and "+(v.sold[v.behind]||0)+" sold. In front of it "+v.sold_of_a_row+" seats of a row of "+v.row_seats+" are sold."; }
async function show(flight, from, scroll){
  let d; try{ const r=await fetch("/carrier/"+CODE+"/rm/flight?flight="+flight+"&board="+from); d=await r.json(); if(!r.ok) throw new Error(d.error||r.status); }catch(e){ $("#one").hidden=false; $("#obody").innerHTML="<p class='bad'>"+esc(e.message)+"</p>"; return; }
  open={flight,from}; $("#one").hidden=false;
  $("#otitle").innerHTML=esc(d.flight)+" "+esc(d.from)+"–"+esc(d.to)+" <span class='n muted'>STD "+esc(d.std)+" · "+esc(d.status)+" · at "+esc(d.clock)+"</span>";
  const w=d.window, gone=d.status==="departed"||d.status==="landed"||d.status==="cancelled", can=mine&&!gone, dis=can?"":" disabled";
  let h=(d.kinds?"<p class='how' style='margin-bottom:6px'>"+esc(kindsText(d.kinds))+"</p>":"")+"<p class='how' style='margin-bottom:6px'><b style='color:var(--plane)'>Sold under:</b> "+esc(d.words)+(d.sources.length?" <span class='muted'>("+d.sources.map(esc).join("; ")+")</span>":"")+". "+((d.rules||[]).length?"<b style='color:var(--plane)'>Rules:</b> "+d.rules.map(esc).join(" · ")+". ":"")+
    (w?"Its booking window booked <b style='color:var(--plane)'>"+esc(w.booked)+"</b> for "+money(w.fares)+", "+money(w.yield)+" a booking. Of them "+esc(w.no_shows)+" are expected not to come, "+esc(w.boarded)+" to fly"+(w.denied?", and "+esc(w.denied)+" to be denied boarding":"")+".":"")+" Revenue so far "+money(d.revenue)+".</p>"+
    (d.divider?"<div class='row'><span>"+esc(dividerText(d.divider))+"</span><label class='muted'>behind row <input id='o-row' type='number' min='0' max='"+esc(d.divider.most)+"' value='"+esc(d.divider.row)+"' style='width:64px'"+dis+"></label><button id='o-divider'"+dis+">move the divider</button></div>":"")+
    "<div class='row'><button id='o-lift'"+dis+">lift every hold on this flight</button><button id='o-scope'>set a strategy for this flight</button><span class='muted' id='omsg'>"+(mine?(gone?"This flight has gone: its limits are no longer set.":""):"Take the seat to set a hold.")+"</span></div>";
  d.cabins.forEach((c,ci)=>{
    h+="<div class='cab'><h3>Cabin "+esc(c.cabin)+"<span>"+esc(c.seats)+" seats · may hold "+esc(c.limit)+(c.limit_held?" <span class='tag'>held</span> (the optimiser: "+esc(c.optimal)+")":"")+" · "+esc(c.sold)+" booked · "+esc(cabinFigures(c))+" · next seat "+money(c.bid_price)+(c.network?" by the network programme":"")+
      (c.show_known?" · "+pct(c.show_rate)+" of the booked come, ± "+(c.show_deviation*100).toFixed(1)+" points · at this limit "+c.expected_denied.toFixed(1)+" denied and "+c.expected_spoiled.toFixed(1)+" seats empty are expected":"")+
      " · "+(c.learned?"sells by its record of "+esc(c.departures)+" departures":"sells by the tariff's fixed limits: "+esc(c.departures)+" departures on record, 7 needed")+(c.words&&c.words!==d.words?" · sold under: "+esc(c.words):"")+"</span></h3>"+
      "<div class='row' style='margin-bottom:6px'><span class='muted'>hold the cabin at</span><input type='number' id='cap-"+esc(ci)+"' placeholder='"+esc(c.limit)+"'><span class='muted'>bookings</span><button data-cap='"+esc(ci)+"' data-cabin='"+esc(c.cabin)+"'"+dis+">hold</button></div>"+
      "<table><thead><tr><th>class</th><th class='num'>fare</th><th class='num' title='what a seat sold in the class is worth to the carrier: its marginal revenue by the record'>worth</th><th class='num' title='the bookings this class and the classes below it may hold'>limit</th><th class='num'>optimiser</th><th class='num'>booked</th><th class='num'>may take</th><th class='num' title='bookings still expected in the class today'>to come</th><th>state</th><th></th></tr></thead><tbody>"+
      c.classes.map(x=>{ const shut=x.status==="UC"||x.status==="UN"; return "<tr><td><b style='color:var(--plane)'>"+esc(x.class)+"</b></td><td class='num'>"+(x.fare?money(x.fare):"<span class='muted'>none filed</span>")+"</td><td class='num'>"+money(x.value)+"</td><td class='num"+(x.held?" held":"")+"'>"+(x.authorized<0?"":esc(x.authorized))+"</td><td class='num'>"+(x.optimal<0?"":esc(x.optimal))+"</td><td class='num'>"+esc(x.sold)+"</td><td class='num"+(x.open?"":" zero")+"'>"+esc(x.open)+"</td><td class='num'>"+x.to_come.toFixed(1)+(x.spread?" ± "+x.spread.toFixed(1):"")+"</td><td>"+(shut?"<span class='tag'>closed by hand</span>":x.held?"<span class='tag'>held</span>":x.open?"on sale":"<span class='muted'>closed</span>")+"</td>"+
        "<td style='text-align:right'>"+(x.authorized<0?"":"<input type='number' min='0' id='au-"+esc(ci)+"-"+esc(x.class)+"' placeholder='"+esc(x.authorized)+"'> <button data-au='"+esc(ci)+"-"+esc(x.class)+"' data-class='"+esc(x.class)+"'"+dis+">hold</button> ")+(shut?"<button data-open='"+esc(x.class)+"'"+dis+">reopen</button>":"<button data-close='"+esc(x.class)+"'"+dis+">close</button>")+"</td></tr>"; }).join("")+"</tbody></table>"+
      (c.frames.length?"<div style='margin-top:10px'><div class='legend'><span><i style='background:#3987e5'></i>the record's departures, on average</span>"+(c.frames[0].last?"<span><i style='background:#d95926'></i>today's departure</span>":"")+"</div><svg class='viz' id='cv-"+esc(ci)+"' viewBox='0 0 760 250' role='img' aria-label='bookings in cabin "+esc(c.cabin)+" as they built up over the booking window'></svg>"+
        "<details><summary>the booking window, frame by frame: what the record booked in each class, what today's departure booked, and what the record holds back</summary><div class='scroll'><table><thead><tr><th>from days out</th>"+c.ladder.map(k=>"<th class='num'>"+esc(k)+"</th>").join("")+"</tr></thead><tbody>"+
        c.frames.map(f=>"<tr><td>"+esc(f.from)+"</td>"+c.ladder.map((k,i)=>"<td class='num"+(f.closed[i]?" shut":"")+"' title='"+esc(k)+" from "+esc(f.from)+" days out: the record booked "+f.record[i].toFixed(1)+(f.last?", today booked "+esc(f.last[i]):"")+(f.closed[i]?"; not on sale by the record or the strategy":"; "+esc(f.protect[i])+" seats held back from it")+"'>"+(f.last?esc(f.last[i])+" ":"")+"<span class='muted'>("+f.record[i].toFixed(1)+")</span></td>").join("")+"</tr>").join("")+"</tbody></table></div><p class='muted' style='margin:6px 0 0'>Each cell is today's bookings, with the record's average in brackets. A dim cell is a class that was not on sale in that frame.</p></details></div>":"")+"</div>";
  });
  h+="<div class='cab'><h3>Who is on the flight<span>its passengers by whole trip, from the carrier's record of trips</span></h3><div id='otrips'><p class='muted'>reading the trips' records…</p></div></div>";
  $("#obody").innerHTML=h;
  fetch("/carrier/"+CODE+"/rm/trips?flight="+flight+"&board="+from).then(r=>r.json().then(tr=>{ const el=document.getElementById("otrips"); if(!el) return; if(!r.ok){ el.innerHTML="<p class='muted'>"+esc(tr.error||"no record of trips")+"</p>"; return; }
    el.innerHTML=(tr.bid_price?"<p class='how' style='margin:0 0 6px'>The network programme's price of a seat on this leg, by days before departure: "+tr.frames.map((f,i)=>"<span title='from "+esc(f)+" days out'>"+esc(f)+": <b style='color:var(--plane)'>"+money(tr.bid_price[i])+"</b></span>").join(" · ")+"</p>":"")+(tr.trips.length?tripTable(tr,true):"<p class='muted'>No trip over this flight has a record yet.</p>"); })).catch(()=>{});
  d.cabins.forEach((c,ci)=>{ const svg=document.getElementById("cv-"+ci); if(svg) curve(svg,c); });
  const msg=$("#omsg"), base={flight:d.flight,board:d.from};
  $("#o-lift").onclick=()=>act(Object.assign({kind:"lift"},base),msg);
  if($("#o-divider")) $("#o-divider").onclick=()=>act(Object.assign({kind:"divider",row:+$("#o-row").value},base),msg);
  $("#o-scope").onclick=()=>{ $("#s-scope").value="flight"; scopeShow(); $("#s-flight").value=d.flight; $("#s-board").value=d.from; $("#s-protect").focus(); scrollTo({top:0,behavior:"smooth"}); };
  document.querySelectorAll("button[data-cap]").forEach(b=>b.onclick=()=>{ const v=document.getElementById("cap-"+b.dataset.cap).value; if(v==="") return; act(Object.assign({kind:"capacity",class:b.dataset.cabin,count:+v},base),msg); });
  document.querySelectorAll("button[data-au]").forEach(b=>b.onclick=()=>{ const v=document.getElementById("au-"+b.dataset.au).value; if(v==="") return; act(Object.assign({kind:"authorize",class:b.dataset.class,count:+v},base),msg); });
  document.querySelectorAll("button[data-close]").forEach(b=>b.onclick=()=>act(Object.assign({kind:"class",class:b.dataset.close,status:"C"},base),msg));
  document.querySelectorAll("button[data-open]").forEach(b=>b.onclick=()=>act(Object.assign({kind:"class",class:b.dataset.open,status:""},base),msg));
  document.querySelectorAll("#flights tr").forEach(tr=>tr.classList.toggle("sel",tr.dataset.f===flight&&tr.dataset.b===from));
  if(scroll) $("#one").scrollIntoView({behavior:"smooth",block:"start"});
}
let qt=null; $("#q").addEventListener("input",()=>{ clearTimeout(qt); qt=setTimeout(load,250); });
seat().then(load); setInterval(()=>{ seat(); load(); }, 20000);
</script>`
