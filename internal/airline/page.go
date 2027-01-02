package airline

import "github.com/adamf/wholesky/internal/ui"

// The pages: a lobby to pick a carrier and the desk of one. Same palette
// as the eye; no framework; the API underneath is the one an agent uses,
// so what a person can do here is exactly what a model can.

const styleCSS = ui.PageCSS + ui.CSS + `
  header { display:flex; gap:18px; align-items:baseline; padding:12px 18px; border-bottom:1px solid var(--line); flex-wrap:wrap; }
  header b { color:var(--plane); letter-spacing:.08em; font-weight:600; }
  header i { font-style:normal; color:var(--hot); }
  main { padding:14px 18px 60px; display:grid; gap:14px; grid-template-columns: 1.2fr 1fr; }
  @media (max-width:1000px){ main { grid-template-columns:1fr; } }
  section { background:var(--card); border:1px solid var(--line); border-radius:6px; padding:12px 14px; min-width:0; }
  section h2 { margin:0 0 8px; font-size:10px; letter-spacing:.14em; text-transform:uppercase; color:#5b6b7d; font-weight:600; }
  section h2 .n { text-transform:none; letter-spacing:0; }
  .wide { grid-column: 1 / -1; }
  .kpis { display:grid; grid-template-columns: repeat(auto-fit, minmax(150px,1fr)); gap:10px; }
  .kpi b { display:block; font-size:20px; color:var(--plane); font-weight:600; }
  .kpi span { color:#5b6b7d; font-size:11px; }
  .kpi.bad b { color:var(--warn); } .kpi.good b { color:var(--hot); }
  table { width:100%; border-collapse:collapse; font-size:12px; }
  th { text-align:left; color:#5b6b7d; font-weight:600; font-size:10px; letter-spacing:.1em; text-transform:uppercase; padding:4px 6px; border-bottom:1px solid var(--line); }
  td { padding:4px 6px; border-bottom:1px solid #111923; vertical-align:top; white-space:nowrap; }
  td.wrap { white-space:normal; color:#7d90a3; font-size:11px; }
  tr.cancelled td { color:#7a4a4a; } tr.departed td, tr.landed td { color:#5b6b7d; } tr.late td.etd { color:var(--amber); }
  tr.picked td { background:#122030; }
  .scroll { overflow:auto; max-height:60vh; }
  button:active { transform:translateY(1px); background:#16212d; } button.busy { opacity:.55; cursor:progress; }
  button.danger { border-color:var(--warn); color:var(--warn); } button:disabled { opacity:.4; cursor:default; }
  input { cursor:text; width:110px; }
  .decision { border:1px solid #2a3a2a; border-left:3px solid var(--hot); border-radius:4px; padding:8px 10px; margin:6px 0; background:#0a1410; }
  .decision b { color:var(--plane); } .decision .detail { color:#7d90a3; margin:3px 0 6px; white-space:pre-wrap; }
  .decision .opts { display:flex; gap:6px; flex-wrap:wrap; } .decision .due { float:right; color:#5b6b7d; font-size:11px; }
  #tape { font-size:11px; max-height:34vh; overflow:auto; } #tape div { padding:1px 0; border-bottom:1px solid #0e151d; }
  #tape .t { color:#5b6b7d; margin-right:8px; } #tape .k-decision { color:var(--hot); } #tape .k-action { color:var(--amber); } #tape .k-incident { color:var(--warn); } #tape .k-agent { color:#c9d8e6; font-style:italic; border-left:2px solid var(--hot); padding-left:6px; }
  .muted { color:#5b6b7d; } .row { display:flex; gap:8px; align-items:center; flex-wrap:wrap; }
  .lobby td a { color:var(--plane); } .lobby tr:hover td { background:#0f1721; }
  .rank { color:#5b6b7d; }
  .star { color:#3d4c5c; font-size:14px; } .star.on, .star:hover { color:var(--amber); } tr.fav td { background:#0c1410; }
  .who { font-size:10px; letter-spacing:.08em; text-transform:uppercase; border:1px solid var(--line); border-radius:3px; padding:0 5px; color:#7d90a3; }
  .who.model { color:#b48fd9; border-color:#3a2d52; } .who.person { color:var(--hot); border-color:#1f3a2a; }
  .seatbar { display:flex; gap:12px; align-items:center; flex-wrap:wrap; border-left:3px solid var(--line); }
  .seatbar.mine { border-left-color:var(--hot); } .seatbar.theirs { border-left-color:var(--amber); }
  .seatbar .roles { flex-basis:100%; color:#8ea2b6; font-size:12px; } .seatbar .role { margin:4px 0; } .seatbar .give { margin-top:6px; }
  .seatbar b { color:var(--plane); } .seatbar pre { margin:6px 0 0; flex-basis:100%; padding:8px 10px; background:#080d13; border:1px solid var(--line); border-radius:4px; white-space:pre-wrap; word-break:break-all; color:#c9d8e6; font:12px/1.45 "SF Mono", ui-monospace, Menlo, monospace; }
  .deptgrid { display:grid; grid-template-columns:repeat(auto-fit,minmax(340px,1fr)); gap:12px; }
  .dept { border:1px solid var(--line); border-radius:5px; padding:10px 12px; background:#080d13; }
  .dept .head { display:flex; justify-content:space-between; align-items:center; gap:10px; margin-bottom:6px; }
  .dept .head em { font-style:normal; color:var(--plane); font-weight:600; }
  .dept p { margin:3px 0; color:#8ea2b6; font-size:12px; } .dept p b { color:#5b6b7d; font-weight:600; font-size:10px; letter-spacing:.1em; text-transform:uppercase; margin-right:6px; }
  .dept button.on { border-color:var(--amber); color:var(--amber); }
  .dept .more { margin-top:6px; }
  details.lever { border-top:1px solid #111923; padding:5px 0 2px; } details.lever summary { cursor:pointer; color:var(--amber); }
  details.lever summary span { color:#5b6b7d; margin-left:8px; font-size:11px; }
  details.lever .about { color:#7d90a3; font-size:11px; margin:4px 0 6px; white-space:normal; }
  details.lever .fields { display:flex; gap:8px; flex-wrap:wrap; align-items:end; }
  details.lever label { display:flex; flex-direction:column; gap:2px; color:#5b6b7d; font-size:10px; } details.lever label input, details.lever label select { width:auto; min-width:70px; max-width:170px; }
  details.lever .call { display:block; margin-top:6px; color:#5b6b7d; font-size:11px; white-space:normal; word-break:break-all; }
  details.lever .res { margin-top:4px; font-size:11px; }
`

var lobbyHTML = `<!doctype html><meta charset="utf-8"><title>wholesky: the airlines</title>
<meta name="viewport" content="width=device-width,initial-scale=1"><style>` + styleCSS + `</style>
` + ui.Nav("airlines") + `<div id="wsheld"></div>
<main>
<section class="wide"><h2>Take an airline</h2>
<p class="muted" style="margin:0 0 8px;max-width:110ch">The autopilot runs each airline. Take one, then choose the departments you run yourself. A manual department sends you a decision for each event, with a deadline. If you do not answer in time, the default applies. The table ranks every airline by the same score, with or without a seat. <a href="/#seat">What a seat runs</a> · <a href="/#players">How to add people and models</a></p>
<div class="row"><input id="holder" placeholder="your name" style="width:180px"> <span class="muted">then press take on an airline. Day <i id="clock" style="font-style:normal;color:var(--hot)">--:--</i>, pace ×<i id="warp" style="font-style:normal;color:var(--hot)">-</i>.</span></div>
</section>
<section class="wide lobby"><h2>Standings · <span id="n"></span> airlines</h2>
<div class="row" style="margin-bottom:8px"><input id="q" placeholder="find an airline: code, name, hub, world, seat holder" style="width:340px" autofocus> <label class="muted"><input type="checkbox" id="favonly" style="width:auto;vertical-align:middle"> favourites only</label> <label class="muted"><input type="checkbox" id="heldonly" style="width:auto;vertical-align:middle"> seats held only</label> <span class="muted" id="shown"></span></div>
<div class="scroll"><table><thead><tr><th></th><th>#</th><th>airline</th><th>hub</th><th>flights</th><th>flown</th><th>cxl</th><th title="departures within 15 minutes of schedule, of flights flown">on time</th><th title="passengers carried over seats flown">load</th><th title="the fares and fees of the flights that have left: a fare is revenue when its flight leaves">revenue</th><th>profit</th><th title="punctuality, completion and revenue for each seat against the world's">score</th><th>seat</th><th></th></tr></thead><tbody id="rows"><tr><td colspan="14" class="muted">reading every airline's scorecard…</td></tr></tbody></table></div>
</section>
</main>
<script>` + ui.HeldJS + `
const $=s=>document.querySelector(s); const money=c=>(c<0?"-$":"$")+Math.abs(c/100).toLocaleString(undefined,{maximumFractionDigits:0}); const pct=x=>(100*x).toFixed(0)+"%";
const mmz=m=>String(Math.floor(m/60)%24).padStart(2,"0")+":"+String(Math.floor(m)%60).padStart(2,"0")+"z";
let last=null, favs=new Set(), replays={};
/* A click is answered at once and answered once: the button dims until the
   world has replied, and a second click on it in that time is dropped. */
let clicked=null; document.addEventListener("click",e=>{ const b=e.target.closest("button"); if(!b) return; if(b.disabled||b.classList.contains("busy")){ e.stopImmediatePropagation(); e.preventDefault(); return; } clicked=b; }, true);
async function post(path, body, headers){ const b=clicked; if(b){ b.classList.add("busy"); b.disabled=true; } try{ const r=await fetch(path,{method:"POST",headers:headers||{"content-type":"application/json"},body:JSON.stringify(body)}); let d={}; try{ d=await r.json(); }catch(e){} return {ok:r.ok, status:r.status, d}; } catch(e){ return {ok:false, status:0, d:{error:String(e)}}; } finally{ if(b){ b.disabled=false; b.classList.remove("busy"); } } }
try{ favs=new Set(JSON.parse(localStorage.getItem("favs")||"[]")); }catch(e){}
function fav(code){ if(favs.has(code)) favs.delete(code); else favs.add(code); try{ localStorage.setItem("favs", JSON.stringify([...favs])); }catch(e){} render(); }
function matches(c,q){ if(!q) return true; const hay=[c.code,c.name,c.hub,c.world,c.seat&&c.seat.holder,c.seat&&c.seat.model].concat(((c.seat&&c.seat.roles)||[]).map(r=>r.holder)).filter(Boolean).join(" ").toLowerCase(); return q.split(/\s+/).every(w=>hay.includes(w)); }
function who(seat){ if(!seat) return "<span class='muted'>autopilot</span>"; const k=seat.kind==="model"?"model":"person"; const roles=seat.roles||[]; return "<span class='who "+esc(k)+"' title='"+esc(seat.model||"")+"'>"+esc(k)+"</span> "+esc(seat.holder)+(roles.length?" <span class='muted' title='"+esc(roles.map(r=>r.holder+" holds "+r.departments.join(", ")).join(". "))+"'>and "+esc(roles.length)+(roles.length===1?" role":" roles")+"</span>":""); }
function render(){
  if(!last) return; const d=last; const q=$("#q").value.trim().toLowerCase(); const only=$("#favonly").checked, held=$("#heldonly").checked;
  const ranked=d.carriers.map((c,i)=>({c,rank:i+1})).filter(x=>matches(x.c,q)&&(!only||favs.has(x.c.code))&&(!held||x.c.seat));
  ranked.sort((a,b)=>(favs.has(b.c.code)-favs.has(a.c.code))||(a.rank-b.rank));
  $("#shown").textContent=ranked.length===d.carriers.length?"":ranked.length+" of "+d.carriers.length;
  if(!ranked.length){ $("#rows").innerHTML="<tr><td colspan='14' class='muted'>no airline matches</td></tr>"; return; }
  $("#rows").innerHTML=ranked.map(({c,rank})=>{ const s=c.score; const star=favs.has(c.code); return "<tr"+(star?" class='fav'":"")+"><td><a href='#' class='star"+(star?" on":"")+"' title='"+(star?"drop from":"add to")+" favourites' data-fav='"+esc(c.code)+"'>"+(star?"★":"☆")+"</a></td><td class='rank'>"+esc(rank)+"</td><td><a href='/ops/"+esc(c.code)+"'>"+esc(c.code)+"</a> <span class='muted'>"+esc(c.name||"")+(c.world?" · "+esc(c.world):"")+(c.external?" · external":"")+"</span></td><td>"+esc(c.hub)+"</td><td>"+esc(c.flights)+"</td><td>"+esc(s.flown)+"</td><td>"+esc(s.cancelled)+"</td><td>"+(s.flown?pct(s.otp):"<span class='muted'>—</span>")+"</td><td>"+(s.seats?pct(s.load_factor):"<span class='muted'>—</span>")+"</td><td>"+money(s.revenue)+"</td><td>"+money(s.profit)+"</td><td><b>"+s.score.toFixed(1)+"</b></td><td>"+who(c.seat)+(c.seat?" <a class='muted' href='/replay/"+esc(c.code)+"' title='watch the run so far'>live</a>":"")+"</td><td>"+(c.seat?"":"<button data-take='"+esc(c.code)+"'>take</button>")+(replays[c.code]?" <a class='muted' href='/replay/"+esc(replays[c.code])+"' title='the last run in this seat'>replay</a>":"")+"</td></tr>"; }).join("");
}
async function loadReplays(){ try{ const r=await fetch("/recordings.json"); if(!r.ok) return; const d=await r.json(); const m={}; for(const x of (d.recordings||[])){ if(!x.live && !m[x.carrier]) m[x.carrier]=x.id; } replays=m; render(); }catch(e){} }
async function load(){
  let d; try{ const r=await fetch("/carriers.json"); if(!r.ok) throw new Error(r.status); d=await r.json(); }
  catch(e){ if(!last) $("#rows").innerHTML="<tr><td colspan='14' class='muted'>the world is not answering yet ("+esc(e.message)+"); trying again…</td></tr>"; return; }
  last=d; $("#clock").textContent=mmz(d.pos); $("#warp").textContent=d.warp; $("#n").textContent=d.carriers.length; render();
}
` + ui.SafeJS + `
$("#rows").addEventListener("click",e=>{ const s=e.target.closest("[data-fav]"); if(s){ e.preventDefault(); fav(s.dataset.fav); return; } const b=e.target.closest("button[data-take]"); if(b) take(b.dataset.take); });
$("#q").addEventListener("input", render); $("#favonly").addEventListener("change", render); $("#heldonly").addEventListener("change", render);
async function take(code){
  const holder=$("#holder").value.trim(); if(!holder){ $("#holder").focus(); $("#holder").style.borderColor="var(--amber)"; return; }
  const {ok,d}=await post("/carrier/"+code+"/take",{holder}); if(!ok){ alert(d.error||"the world did not answer"); return; }
  try{ localStorage.setItem("seat:"+code, d.token); localStorage.setItem("holder", holder); }catch(e){}
  location.href="/ops/"+code;
}
try{ $("#holder").value=localStorage.getItem("holder")||""; }catch(e){}
load(); loadReplays(); setInterval(load, 10000); setInterval(loadReplays, 60000);
</script>`

const opsHTML = `<!doctype html><meta charset="utf-8"><title>{{CARRIER}}: the airline</title>
<meta name="viewport" content="width=device-width,initial-scale=1"><style>` + styleCSS + `</style>
{{NAV}}{{TABS}}<div id="wsheld"></div>
<main>
<section class="wide seatbar" id="seatbar"><span class="muted">reading the seat…</span></section>
<section class="wide"><h2>Scorecard <span class="n muted" id="when"></span></h2><div class="kpis" id="kpis"></div><div class="muted" id="costs" style="margin-top:8px;font-size:11px"></div></section>
<section class="wide"><h2>Decisions <span id="inboxn" class="n muted"></span></h2><p id="said" class="res" aria-live="polite"></p><div id="inbox"><div class="muted">No open decisions.</div></div></section>
<section class="wide"><h2>Departments <span class="n muted">what the autopilot does in each, what it asks you when you run it, and its levers</span></h2><div class="deptgrid" id="depts"></div></section>
<section class="wide"><h2>Departures today <span id="fln" class="n muted"></span></h2>
<div class="row" style="margin-bottom:8px"><input id="fq" placeholder="find: flight, airport, status" style="width:240px"> <label class="muted"><input type="checkbox" id="touched" style="width:auto;vertical-align:middle"> only flights the day has changed</label> <span class="muted">Click a flight to put it in the levers.</span></div>
<div class="scroll"><table><thead><tr><th>flight</th><th>sector</th><th>STD</th><th>ETD</th><th>STA</th><th>aircraft</th><th>status</th><th title="for a cancelled flight: the passengers who are still on it">booked/seats</th><th>revenue</th><th>the day</th></tr></thead><tbody id="flights"></tbody></table></div></section>
<section class="wide"><h2>The business <span class="n muted">fuel, fleet, cash, and what a new service would earn</span></h2>
<div class="row" style="margin-bottom:8px"><button class="biz" data-v="economy">fuel and fleet</button> <button class="biz" data-v="finance">cash and orders</button> <span class="muted">the turnaround before:</span> <input id="tflight" placeholder="flight" style="width:84px"> <input id="tboard" placeholder="from" style="width:64px"> <button class="biz" data-v="turn">read it</button> <span class="muted">a new service:</span> <input id="gfrom" placeholder="from" style="width:64px"> <input id="gto" placeholder="to" style="width:64px"> <input id="gtype" placeholder="type: 320" style="width:84px" title="the aircraft type, as the lessors' offers in fuel and fleet name it: 320, 321, 738, 77W, AT7"> <input id="gdaily" type="number" min="1" value="1" style="width:56px" title="round trips a day"> <button class="biz" data-v="growth">project it</button> <span class="muted">crew member:</span> <input id="crewid" placeholder="employee number" style="width:130px"> <button class="biz" data-v="crew">read the record</button></div>
<div id="bizout" class="muted" style="font-size:11px">Each view is shown as the world gives it. Fuel and fleet is in US dollars. Cash and orders and a new service are in US cents: 755171 is $7,551.71. Cash and orders has the bridge: the carrier's revenue and cost in cents for a seat-mile, by line, beside the figure that the airlines of its kind published.</div>
<div class="row" style="margin-top:10px"><input id="notetext" placeholder="a note for the run's record: why you did what you did" style="flex:1;min-width:240px"> <button id="notego">add the note</button> <span id="noteres" class="muted"></span></div></section>
<section class="wide"><h2>The day as data <span class="n muted">for a spreadsheet or a program of your own</span></h2>
<div class="row"><select id="expday"></select> <span id="expsets" class="row"></span></div>
<div id="expout" class="muted" style="font-size:11px;margin-top:6px">The flights as the on-time record of the US Bureau of Transportation Statistics has them, the scorecard and its cost lines, the bookings by class and brand, the decisions and the audit, each as CSV and as JSON lines.</div></section>
` + passengersHTML + `<section class="wide"><h2>Tape <span class="n muted">what happened, newest first</span></h2><div id="tape"></div></section>
</main>
<script>` + ui.HeldJS + `
const CODE="{{CARRIER}}"; const $=s=>document.querySelector(s);
{{ANSWER}}
const money=c=>(c<0?"-$":"$")+Math.abs(c/100).toLocaleString(undefined,{maximumFractionDigits:0}); const pct=x=>(100*x).toFixed(0)+"%";
const mmz=m=>String(Math.floor(m/60)%24).padStart(2,"0")+":"+String(Math.floor(m)%60).padStart(2,"0")+"z";
` + ui.SafeJS + `
let token=""; try{ token=localStorage.getItem("seat:"+CODE)||""; }catch(e){}
const hdr=()=>({"content-type":"application/json","X-Seat-Token":token});
/* A click is answered at once and answered once: the button dims until the
   world has replied, and a second click on it in that time is dropped. */
let clicked=null; document.addEventListener("click",e=>{ const b=e.target.closest("button"); if(!b) return; if(b.disabled||b.classList.contains("busy")){ e.stopImmediatePropagation(); e.preventDefault(); return; } clicked=b; }, true);
async function post(path, body, headers){ const b=clicked; if(b){ b.classList.add("busy"); b.disabled=true; } try{ const r=await fetch(path,{method:"POST",headers:headers||hdr(),body:JSON.stringify(body)}); let d={}; try{ d=await r.json(); }catch(e){} return {ok:r.ok, status:r.status, d}; } catch(e){ return {ok:false, status:0, d:{error:String(e)}}; } finally{ if(b){ b.disabled=false; b.classList.remove("busy"); } } }
let state=null, picked=null, built=false, seatKey="", byKind={};
/* me is what the browser's token holds: the seat, a role of it, or nothing.
   has says whether it holds a department. gave is the token of the role
   that was given last, which the world says once. */
let me={}, gave="";
function has(k){ return !!(me.mine&&(me.departments||[]).includes(k)); }
function holderOf(seat,k){ return ((seat&&seat.holds)||{})[k]||(seat?seat.holder:""); }
function seatbar(seat){
  const mine=!!me.mine, whole=me.role==="seat";
  const key=(seat?seat.holder+"|"+seat.since+"|"+JSON.stringify(seat.roles||[]):"none")+"|"+mine+"|"+(me.role||"")+"|"+gave; if(key===seatKey) return; seatKey=key;
  const el=$("#seatbar"); el.className="wide seatbar"+(mine?" mine":seat?" theirs":"");
  const O=location.origin;
  if(!seat){ let h=""; try{ h=localStorage.getItem("holder")||""; }catch(e){}
    el.innerHTML="<span><b>Nobody holds "+CODE+".</b> The autopilot runs every department.</span> <input id='holder' placeholder='your name' value='"+esc(h)+"' style='width:160px'> <button class='primary' id='takebtn'>take the seat</button> <span class='muted'>or seat a model, from a copy of the repository:</span><pre>scripts/seat-model.sh -world "+esc(O)+" "+CODE+"</pre>";
    $("#takebtn").onclick=take; return; }
  const kindWords=seat.kind==="model"?"a model"+(seat.model?" ("+esc(seat.model)+")":""):"a person";
  const roles=seat.roles||[];
  if(mine&&whole){
    const free=(state.departments||[]).filter(d=>!(seat.holds||{})[d.key]);
    el.innerHTML="<span><b>You hold "+CODE+"</b> as "+esc(seat.holder)+". Set a department to manual to take its decisions. The levers work now.</span> <button class='danger' id='relbtn'>release the seat</button> <button id='handbtn'>hand it to a model</button><pre id='hand' hidden></pre>"
      +"<div class='roles'><b>Roles.</b> Give 1 department or more to another person or model, with a token of its own. That holder then acts in them and answers their decisions, and you do not, until you take them back."
      +roles.map(r=>"<div class='role'><span class='who "+(r.kind==="model"?"model":"person")+"' title='"+esc(r.model||"")+"'>"+(r.kind==="model"?"model":"person")+"</span> "+esc(r.holder)+" holds "+esc(r.departments.join(", "))+" <span class='muted'>role "+esc(r.id)+" · "+esc(r.answered)+" answered, "+esc(r.defaulted)+" left to the default</span> <button class='back' data-role='"+esc(r.id)+"'>take it back</button></div>").join("")
      +"<div class='row give'><input id='rholder' placeholder='name of the other holder' style='width:180px'> <select id='rkind'><option value='person'>a person</option><option value='model'>a model</option></select> <input id='rmodel' placeholder='which model' style='width:110px'> "
      +free.map(d=>"<label class='muted'><input type='checkbox' class='rdept' value='"+esc(d.key)+"' style='width:auto;vertical-align:middle'> "+esc(d.key)+"</label>").join(" ")+" <button id='givebtn'>give</button></div><pre id='gave'"+(gave?"":" hidden")+"></pre></div>";
    $("#relbtn").onclick=release;
    $("#handbtn").onclick=()=>{ const p=$("#hand"); p.hidden=!p.hidden; p.textContent="SKYAGENT_CARRIER="+CODE+" SKYAGENT_TOKEN="+token+" scripts/seat-model.sh -world "+O+" "+CODE+"\n\nThe token is the seat. Whoever has it runs "+CODE+". The model goes on from where you are."; };
    $("#gave").textContent=gave;
    $("#givebtn").onclick=give;
    el.querySelectorAll("button.back").forEach(b=>b.onclick=async()=>{ if(!confirm("Take role "+b.dataset.role+" back?")) return; const {ok,d}=await post("/carrier/"+CODE+"/roles/back",{role:b.dataset.role}); if(!ok) alert(d.error||"the world did not answer"); gave=""; load(); });
    return; }
  const rl=roles.map(r=>esc(r.holder)+" holds "+esc(r.departments.join(", "))).join(". ");
  if(mine){ el.innerHTML="<span><b>You hold a role of "+CODE+"</b> as "+esc(me.holder)+": "+esc((me.departments||[]).join(", "))+". "+esc(seat.holder)+" holds the seat. You act in your departments, and you read everything of the airline.</span> <button class='danger' id='relbtn'>give the role back</button>";
    $("#relbtn").onclick=release; return; }
  el.innerHTML="<span><b>"+esc(seat.holder)+" holds "+CODE+"</b>, "+kindWords+". You are watching. The seat has answered "+esc(seat.answered)+" decisions and left "+esc(seat.defaulted)+" to the default."+(seat.passed?" "+esc(seat.passed)+" smaller events went to the autopilot.":"")+(rl?" "+rl+".":"")+"</span> <a href='/replay/"+CODE+"'>watch the run →</a> <input id='roletok' placeholder='the token of a role, if you were given one' style='width:290px'> <button id='rolebtn'>take the role</button>";
  $("#rolebtn").onclick=async()=>{ const t=$("#roletok").value.trim(); if(!t) return; let r={}; try{ r=await fetch("/carrier/"+CODE+"/open",{headers:{"X-Seat-Token":t}}).then(r=>r.json()); }catch(e){} if(!r.mine){ alert("That token holds nothing of "+CODE+"."); return; } token=t; try{ localStorage.setItem("seat:"+CODE, t); }catch(e){} load(); };
}
async function give(){
  const holder=$("#rholder").value.trim(); const departments=[...document.querySelectorAll("input.rdept:checked")].map(i=>i.value);
  if(!holder){ $("#rholder").focus(); return; } if(!departments.length){ alert("Choose 1 department or more to give."); return; }
  const kind=$("#rkind").value; const {ok,d}=await post("/carrier/"+CODE+"/roles",{holder,kind,model:$("#rmodel").value.trim(),departments});
  if(!ok){ alert(d.error||"the world did not answer"); return; }
  gave="Role "+d.role.id+": "+holder+" holds "+departments.join(", ")+". Its token, which the world says 1 time:\n\n"+d.token+"\n\nA person enters it on this page, in the box beside the holder's name. A model takes it so:\n\nSKYAGENT_CARRIER="+CODE+" SKYAGENT_TOKEN="+d.token+" scripts/seat-model.sh -world "+location.origin+" -keep "+CODE+"\n\nWhoever has the token acts in those departments of "+CODE+".";
  load();
}
async function take(){ const h=($("#holder").value||"").trim(); if(!h){ $("#holder").focus(); return; } const {ok,d}=await post("/carrier/"+CODE+"/take",{holder:h},{"content-type":"application/json"}); if(!ok){ alert(d.error||"the world did not answer"); return; } token=d.token; try{ localStorage.setItem("seat:"+CODE, token); localStorage.setItem("holder", h);}catch(e){} load(); }
async function release(){ if(!confirm(me.role&&me.role!=="seat"?"Give your role of "+CODE+" back?":"Hand "+CODE+" back to the autopilot?")) return; await post("/carrier/"+CODE+"/release",{}); token=""; gave=""; try{ localStorage.removeItem("seat:"+CODE);}catch(e){} load(); }
function field(a,f){ const id="f-"+a.Kind+"-"+f.name; const lab=esc(f.label)+(f.optional?" (optional)":"");
  if(f.type==="select") return "<label>"+lab+"<select id='"+esc(id)+"' data-n='"+esc(f.name)+"'>"+(f.options||[]).map(o=>"<option value='"+esc(o)+"'>"+esc(o===""?(a.Kind==="class"?"back to the ladder":"none"):(a.Kind==="class"&&o==="C"?"closed":o))+"</option>").join("")+"</select></label>";
  return "<label>"+lab+"<input id='"+esc(id)+"' data-n='"+esc(f.name)+"' "+(f.type==="number"?"type='number' step='any' ":"")+"placeholder='"+esc(f.hint||"")+"'></label>"; }
function body(a){ const b={kind:a.Kind}; for(const f of a.fields){ const el=document.getElementById("f-"+a.Kind+"-"+f.name); if(!el) continue; let v=el.value.trim(); if(v==="") { if(f.type==="select") b[f.name]=""; continue; } if(f.type==="number") v=+v; else if(f.name!=="reason"&&f.name!=="choice"&&f.name!=="unit"&&f.name!=="policy"&&f.name!=="plan") v=String(v).toUpperCase(); b[f.name]=v; } return b; }
function build(){
  if(built||!state) return; built=true;
  const acts={}; (state.actions||[]).forEach(a=>{ (acts[a.department]=acts[a.department]||[]).push(a); });
  $("#depts").innerHTML=(state.departments||[]).map(d=>{
    const levers=(acts[d.key]||[]).map(a=>"<details class='lever' data-kind='"+esc(a.Kind)+"'><summary>"+esc(a.label)+"<span>"+esc(a.Needs)+"</span></summary><div class='about'>"+esc(a.About)+"</div><div class='fields'>"+a.fields.map(f=>field(a,f)).join("")+"<label>&nbsp;<button class='"+(a.danger?"danger":"primary")+" pull' data-kind='"+esc(a.Kind)+"'>"+esc(a.label)+"</button></label></div><code class='call'></code><div class='res muted'></div></details>").join("");
    const more=d.key==="pricing"?"<p id='fuelfares' hidden><b>fuel in your prices</b><span></span></p><div class='more'><a href='/rm/"+CODE+"'>Open the revenue management desk →</a></div>":d.key==="noc"||d.key==="crew"||d.key==="labour"?"<div class='more'><a href='/noc/"+CODE+"'>Open the operations centre →</a></div>":d.key==="ops"?"<div class='more'><a href='/noc/"+CODE+"'>Open the operations centre: every aircraft, the ones out of place, and the ferries →</a></div>":d.key==="maintenance"?"<div class='more'><a href='/noc/"+CODE+"'>Open the operations centre: the checks that are due, each aircraft's days since its check, and the open defects →</a></div>":"";
    return "<div class='dept' data-key='"+esc(d.key)+"'><div class='head'><em>"+esc(d.name)+"</em>"+(d.decision?"<button class='mode' data-key='"+esc(d.key)+"'>autopilot</button>":"<span class='muted'>levers only</span>")+"</div><p class='heldby' data-key='"+esc(d.key)+"' hidden></p><p><b>autopilot</b>"+esc(d.autopilot)+"</p>"+(d.decision?"<p><b>asks you</b>"+esc(d.decision)+"</p>":"")+(d.measure?"<p class='askfrom' data-key='"+esc(d.key)+"' hidden><b>asks from</b><input type='number' min='0' class='af' style='width:72px' data-key='"+esc(d.key)+"' aria-label='the least size that "+esc(d.name)+" asks you about'> "+esc(d.measure)+". A smaller event goes to the autopilot. 0 asks about each one.</p>":"")+levers+more+"</div>"; }).join("");
  byKind={}; (state.actions||[]).forEach(a=>byKind[a.Kind]=a);
  document.querySelectorAll("details.lever").forEach(det=>{ const a=byKind[det.dataset.kind]; const show=()=>{ det.querySelector(".call").textContent="POST /carrier/"+CODE+"/act  "+JSON.stringify(body(a)); }; det.addEventListener("input",show); det.addEventListener("toggle",show); });
  document.querySelectorAll("button.pull").forEach(b=>b.onclick=async()=>{ const a=byKind[b.dataset.kind]; const det=b.closest("details"); const res=det.querySelector(".res"); if(a.danger&&!confirm(a.label+"?")) return; res.textContent="sending…"; const {ok,d}=await post("/carrier/"+CODE+"/act",body(a)); showAnswer(res,ok,d); load(); fuelfares(); });
  document.querySelectorAll("button.mode").forEach(b=>b.onclick=async()=>{ const on=!b.classList.contains("on"); const {ok,d}=await post("/carrier/"+CODE+"/departments",{department:b.dataset.key,manual:on}); if(!ok) alert(d.error||"the world did not answer"); load(); });
  document.querySelectorAll("input.af").forEach(i=>i.onchange=async()=>{ const n=Math.max(0,Math.floor(+i.value||0)); const {ok,d}=await post("/carrier/"+CODE+"/departments",{department:i.dataset.key,ask_from:n}); if(!ok) alert(d.error||"the world did not answer"); load(); });
  fuelfares();
}
async function fuelfares(){ const el=document.getElementById("fuelfares"); if(!el) return; try{ const r=await fetch("/carrier/"+CODE+"/economy"); const d=await r.json(); const f=d&&d.fuel&&d.fuel.fares; if(f&&f.text){ el.hidden=false; el.querySelector("span").textContent=f.text; } }catch(e){} }
function fill(){ if(!picked) return; document.querySelectorAll("details.lever input[data-n='flight']").forEach(i=>i.value=picked.flight); document.querySelectorAll("details.lever input[data-n='board']").forEach(i=>{ if(i.id!=="f-standby-board") i.value=picked.from; }); document.querySelectorAll("details.lever[open]").forEach(d=>d.dispatchEvent(new Event("input"))); }
function flights(){
  if(!state) return; const q=$("#fq").value.trim().toLowerCase(), only=$("#touched").checked; const all=state.flights||[];
  const fl=all.filter(f=>{ const day=[f.delay,f.slot,f.retimed,f.substituted,f.cabin_moves,f.rushed,f.cancelled,f.reinstated,(f.diversion||{}).text,(f.runway_wait||f.gate_hold||f.divert||f.gate_wait||f.remote_stand)?f.airport:"",(f.alternate_required||f.left_kg||f.air_hold)?f.release:""].filter(Boolean).join(" "); if(only&&!day&&!(f.delay_min>=15)) return false; if(!q) return true; return (f.flight+" "+f.from+" "+f.to+" "+f.status+" "+(f.tail||"")+" "+(f.type||"")+" "+(f.cabins||"")+" "+(f.operator||"")+" "+day).toLowerCase().includes(q); });
  $("#fln").textContent="· "+(fl.length===all.length?all.length:fl.length+" of "+all.length);
  $("#flights").innerHTML=fl.slice(0,600).map(f=>{ const day=[f.delay,f.slot,f.crew,f.retimed,f.substituted,f.cabin_moves?"cabins: "+f.cabin_moves:"",f.rushed,f.cancelled,f.reinstated,f.airport,(f.diversion||{}).text,f.release?"release: "+f.release:""].filter(Boolean).join(" · "); const p=picked&&picked.flight===f.flight&&picked.from===f.from; return "<tr class='"+esc(f.status)+(f.delay_min>=15?" late":"")+(p?" picked":"")+"'><td><a href='#' data-pick='"+esc(f.flight)+"' data-from='"+esc(f.from)+"'>"+esc(f.flight)+"</a></td><td>"+esc(f.from)+"–"+esc(f.to)+"</td><td>"+esc(f.std)+"</td><td class='etd'>"+esc(f.etd)+(f.delay_min>0?" (+"+esc(f.delay_min)+")":"")+"</td><td>"+esc(f.sta||"")+"</td><td>"+esc((f.tail||"")+(f.type?" "+f.type:"")+(f.cabins?" "+f.cabins:"")+(f.operator?" · flown by "+f.operator:""))+"</td><td>"+esc(f.status)+"</td><td>"+esc(f.booked)+"/"+esc(f.seats)+(f.boarded?" · "+esc(f.boarded)+" boarded":"")+"</td><td>"+money(f.revenue)+"</td><td class='wrap'>"+esc(day)+"</td></tr>"; }).join("")+(fl.length>600?"<tr><td colspan='10' class='muted'>"+(fl.length-600)+" more: narrow the list with the box above</td></tr>":"");
}
function pick(f,b){ picked={flight:f,from:b}; fill(); flights(); }
async function load(){
  state=await fetch("/carrier/"+CODE+"/state").then(r=>r.json());
  me={}; if(token&&state.seat){ try{ me=await fetch("/carrier/"+CODE+"/open",{headers:{"X-Seat-Token":token}}).then(r=>r.json()); }catch(e){} }
  const s=state.score, seat=state.seat, mine=!!me.mine;
  seatbar(seat); build();
  $("#when").textContent="at "+mmz(state.pos)+", pace ×"+state.warp;
  const kpi=(v,l,cls,t)=>"<div class='kpi "+esc(cls||"")+"' title='"+esc(t||"")+"'><b>"+esc(v)+"</b><span>"+esc(l)+"</span></div>";
  $("#kpis").innerHTML=kpi(s.score.toFixed(1),"score","","punctuality, completion and revenue for each seat against the world's")+kpi(money(s.profit),"profit so far",s.profit<0?"bad":"good","the revenue of the flights that have left, less the costs so far")+kpi(money(s.revenue),"revenue so far","","the fares and fees of the flights that have left: a fare is revenue when its flight leaves, and what the sale cost is counted with it")+kpi(money(s.unflown||0),"sold, still to fly","","the fares sold for today's flights that have not left yet: they are not revenue until the flight leaves")+kpi(money(s.cost),"cost so far")+kpi(s.flown?pct(s.otp):"—","on time (D15)",s.flown&&s.otp<0.8?"bad":"good","departures within 15 minutes, of flights flown")+kpi(s.flown+"/"+s.flights,"flown")+kpi(s.cancelled,"cancelled",s.cancelled?"bad":"")+kpi(s.seats?pct(s.load_factor):"—","load factor","","passengers carried over seats flown")+kpi(s.delay_min+"m","delay minutes")+kpi(s.denied,"denied boarding",s.denied?"bad":"",s.volunteers+" of them volunteers")+kpi((s.no_shows||{}).passengers||0,"did not come","","passengers who did not check in or did not come to the gate: "+((s.no_shows||{}).seats||0)+" seats on later flights went back to sale, "+money((s.no_shows||{}).kept||0)+" of fares kept, "+money((s.no_shows||{}).refunded||0)+" paid back")+kpi(s.misconnected,"missed connections")+kpi(s.bags.Mishandled,"bags mishandled")+kpi(s.slots,"slots")+kpi(s.reserves,"reserve callouts");
  const sales=s.sales||{}, ch=Object.entries(sales.channels||{}).sort((a,b)=>b[1]-a[1]).map(([k,v])=>v+" "+k).join(", ");
  $("#costs").innerHTML=esc("costs: "+Object.entries(s.costs||{}).sort((a,b)=>b[1]-a[1]).map(([k,v])=>k+" "+money(v)).join(" · "))+"<br>"+esc("sales: "+(sales.tickets||0)+" tickets"+(ch?" ("+ch+")":"")+" · taxes collected "+money(sales.taxes_collected||0)+(sales.kept_from_partners?" · kept from partners "+money(sales.kept_from_partners):"")+(sales.paid_to_partners?" · paid to partners "+money(sales.paid_to_partners):"")+(sales.joint_venture?" · joint ventures "+money(sales.joint_venture):"")+(sales.carried_for_others?" · carried for other carriers "+money(sales.carried_for_others):"")+(Object.keys(sales.brands||{}).length?" · by brand "+Object.entries(sales.brands).sort((a,b)=>b[1].passengers-a[1].passengers).map(([k,v])=>k+" "+v.passengers+" passengers, "+money(v.fares)).join("; "):"")+" · extras "+money(s.ancillary||0)+(Object.keys(s.extras||{}).length?" ("+Object.entries(s.extras).sort((a,b)=>b[1]-a[1]).map(([k,v])=>k+" "+money(v)).join(", ")+")":""))+"<br>"+esc("the day: margin "+(100*(s.margin||0)).toFixed(1)+"% · "+(s.passengers||0)+" passengers carried · "+(s.on_time||0)+" on time · "+(s.remaining||0)+" flights still to leave · decisions: "+(s.decisions||0)+" asked, "+(s.defaulted||0)+" left to the default");
  const inbox=state.inbox||[]; $("#inboxn").textContent=(inbox.length?"· "+inbox.length+" open":"")+(seat&&seat.passed?" · "+seat.passed+" smaller events went to the autopilot":"");
  if(inbox.length) $("#inbox").innerHTML=inbox.map(d=>"<div class='decision'><span class='due'>"+esc(d.department)+" · due "+new Date(d.deadline).toLocaleTimeString()+"</span><b>"+esc(d.title)+"</b><div class='detail'>"+esc(d.detail)+"</div><div class='opts'>"+d.options.map(o=>"<button "+(has(d.department)?"":"disabled title='the holder of "+esc(d.department)+" answers this' ")+"data-decide='"+esc(d.id)+"' data-option='"+esc(o.key)+"' class='"+(o.key===d.default?"primary":"")+"'>"+esc(o.label)+(o.cost?" <span class=muted>"+money(o.cost)+"</span>":"")+(o.key===d.default?" (default)":"")+"</button>").join("")+"</div></div>").join("");
  else $("#inbox").innerHTML="<div class='muted'>No open decisions. "+(mine?"The day sends one when something happens in a department that you set to manual.":"A seat's holder gets them from the departments set to manual.")+"</div>";
  const manual=(seat&&seat.manual)||{};
  const other=k=>mine?holderOf(seat,k)+" holds this department":"take the seat to change this";
  document.querySelectorAll("button.mode").forEach(b=>{ const k=b.dataset.key, on=!!manual[k], can=has(k); b.classList.toggle("on",on); b.textContent=on?(can||!seat?"manual: you run it":"manual: "+holderOf(seat,k)+" runs it"):"autopilot"; b.disabled=!can; b.title=can?(on?"give it back to the autopilot":"take its decisions yourself"):other(k); });
  document.querySelectorAll("button.pull").forEach(b=>{ const k=(byKind[b.dataset.kind]||{}).department, can=has(k); b.disabled=!can; b.title=can?"":(mine?other(k):"take the seat to use the levers"); });
  document.querySelectorAll("p.heldby").forEach(p=>{ const h=((seat&&seat.holds)||{})[p.dataset.key]; p.hidden=!h; p.innerHTML=h?"<b>held by</b>"+esc(h)+(has(p.dataset.key)?", which is you":""):""; });
  const from=(seat&&seat.ask_from)||{};
  document.querySelectorAll("p.askfrom").forEach(p=>{ const k=p.dataset.key, i=p.querySelector("input"); p.hidden=!manual[k]; i.disabled=!has(k); if(document.activeElement!==i) i.value=from[k]==null?0:from[k]; });
  flights(); exportsLoad();
}
/* The day as data. The export needs the token of the seat or of a role, so
   the page asks for a file with the token in a header and saves what comes.
   The token is in no address. */
let expDays="";
async function exportsLoad(){
  if(!me.mine){ expDays=""; $("#expday").innerHTML=""; $("#expsets").innerHTML="<span class='muted'>Take the seat, or a role of it, to export the day: the export needs its token.</span>"; return; }
  let d; try{ const r=await fetch("/carrier/"+CODE+"/export",{headers:{"X-Seat-Token":token}}); if(!r.ok) return; d=await r.json(); }catch(e){ return; }
  const days=[d.days.day].concat(d.days.closed||[]); if(JSON.stringify(days)===expDays) return; expDays=JSON.stringify(days);
  const was=$("#expday").value;
  $("#expday").innerHTML=days.map((x,i)=>"<option value='"+esc(x)+"'>day "+esc(x)+(i?", closed":", as it stands now")+"</option>").join("");
  if(days.map(String).includes(was)) $("#expday").value=was;
  $("#expsets").innerHTML=d.sets.map(s=>"<span title='"+esc(s.about)+"'>"+esc(s.name)+" <button class='exp' data-f='"+esc(s.name)+".csv'>csv</button> <button class='exp' data-f='"+esc(s.name)+".jsonl'>jsonl</button></span>").join("")+"<span class='muted'>The world keeps "+esc(d.days.kept_days)+" closed days, and those of "+CODE+" take "+Math.round((d.days.kept_bytes||0)/1024)+" kB. Days count from 0.</span>";
  document.querySelectorAll("button.exp").forEach(b=>b.onclick=()=>exportGet(b.dataset.f));
}
async function exportGet(file){
  const day=$("#expday").value, path="/carrier/"+CODE+"/export/"+file+"?day="+encodeURIComponent(day), out=$("#expout");
  let r; try{ r=await fetch(path,{headers:{"X-Seat-Token":token}}); }catch(e){ out.textContent="the world did not answer"; return; }
  if(!r.ok){ let d={}; try{ d=await r.json(); }catch(e){} out.textContent=d.error||("the world answered "+r.status); return; }
  const blob=await r.blob(), a=document.createElement("a"); a.href=URL.createObjectURL(blob); a.download=CODE+"-day"+day+"-"+file; document.body.appendChild(a); a.click(); a.remove(); setTimeout(()=>URL.revokeObjectURL(a.href), 10000);
  out.textContent=r.headers.get("X-Export-Rows")+" rows of "+file+" of day "+day+", "+blob.size.toLocaleString()+" bytes. For a program, with the seat's token in a header: curl -H \"X-Seat-Token: $TOKEN\" "+location.origin+path;
}
// tree draws any answer of the world: an object as names and values, a
// list of objects as a table. The business views have many shapes, and
// this shows each as the world gives it.
function tree(v){
  if(v===null||v===undefined) return "";
  if(Array.isArray(v)){ if(!v.length) return "<span class='muted'>none</span>";
    if(typeof v[0]==="object"&&v[0]!==null&&!Array.isArray(v[0])){ const keys=[...new Set(v.flatMap(o=>Object.keys(o||{})))].slice(0,14);
      return "<div class='scroll'><table><thead><tr>"+keys.map(k=>"<th>"+esc(k.replace(/_/g," "))+"</th>").join("")+"</tr></thead><tbody>"+v.slice(0,80).map(o=>"<tr>"+keys.map(k=>"<td class='wrap'>"+leaf(o[k])+"</td>").join("")+"</tr>").join("")+"</tbody></table></div>"+(v.length>80?"<div class='muted'>"+(v.length-80)+" more</div>":""); }
    return esc(v.map(x=>typeof x==="number"?num(x):x).join(", ")); }
  if(typeof v==="object") return Object.entries(v).map(([k,x])=>(typeof x==="object"&&x!==null&&(!Array.isArray(x)||(x.length&&typeof x[0]==="object")))?"<div style='margin:8px 0 2px'><b>"+esc(k.replace(/_/g," "))+"</b></div>"+tree(x):"<span style='display:inline-block;margin:0 14px 2px 0'><b>"+esc(k.replace(/_/g," "))+"</b> "+(Array.isArray(x)?tree(x):leaf(x))+"</span>").join("");
  return leaf(v); }
function num(x){ return Number.isInteger(x)?esc(x.toLocaleString()):(Math.round(x*1000)/1000).toLocaleString(undefined,{maximumFractionDigits:3}); }
function leaf(x){ if(typeof x==="number") return num(x); if(typeof x==="object"&&x!==null) return esc(JSON.stringify(x)); return esc(x==null?"":String(x)); }
async function business(which){
  let url="/carrier/"+CODE+"/"+which;
  if(which==="growth"){ const f=$("#gfrom").value.trim().toUpperCase(), t=$("#gto").value.trim().toUpperCase(); const ty=$("#gtype").value.trim().toUpperCase(); if(!f||!t||!ty){ $("#bizout").textContent="a new service needs its 2 airports and an aircraft type: fuel and fleet lists the types that the lessors offer"; return; } url+="?from="+encodeURIComponent(f)+"&to="+encodeURIComponent(t)+"&type="+encodeURIComponent(ty)+"&daily="+encodeURIComponent($("#gdaily").value||"1"); }
  if(which==="turn"){ const f=$("#tflight").value.trim().toUpperCase(), b=$("#tboard").value.trim().toUpperCase(); if(!f||!b){ $("#bizout").textContent="give the flight and the airport that it leaves, as the departures board prints them"; return; } url+="?flight="+encodeURIComponent(f)+"&board="+encodeURIComponent(b); }
  if(which==="crew"){ const id=$("#crewid").value.trim(); if(!id){ $("#bizout").textContent="give the employee number, as the departures board and the operations centre print it"; return; } url+="/"+encodeURIComponent(id); }
  let d; try{ const r=await fetch(url); d=await r.json(); }catch(e){ $("#bizout").textContent="the world did not answer"; return; }
  const unit={economy:"US dollars: fuel prices are dollars a gallon, and rent, value, deposit and the hourly rates are whole dollars",finance:"amounts of money are in US cents: 755171 is $7,551.71. The bridge is in cents for a seat-mile",growth:"amounts of money are in US cents: 755171 is $7,551.71. The notes give dollars in words",turn:"times are minutes",crew:"times are minutes"}[which];
  $("#bizout").innerHTML="<div class='muted' style='margin-bottom:6px'>GET "+esc(url)+" · "+unit+"</div>"+(d&&d.error?"<span style='color:var(--warn)'>"+esc(d.error)+"</span>":tree(d));
}
document.querySelectorAll("button.biz").forEach(b=>b.onclick=()=>business(b.dataset.v));
$("#notego").onclick=async()=>{ const t=$("#notetext").value.trim(); if(!t) return; const {ok,d}=await post("/carrier/"+CODE+"/note",{text:t}); $("#noteres").textContent=ok?"noted":(d.error||"the world did not answer"); if(ok) $("#notetext").value=""; };
async function decide(id,option){ const card=clicked&&clicked.closest(".decision"); if(card){ card.querySelectorAll("button").forEach(b=>b.disabled=true); card.style.opacity=.5; } const {ok,d}=await post("/carrier/"+CODE+"/decide",{id,option}); showAnswer($("#said"),ok,d); load(); }
$("#flights").addEventListener("click",e=>{ const a=e.target.closest("[data-pick]"); if(a){ e.preventDefault(); pick(a.dataset.pick,a.dataset.from); } });
$("#inbox").addEventListener("click",e=>{ const b=e.target.closest("button[data-decide]"); if(b) decide(b.dataset.decide,b.dataset.option); });
$("#fq").addEventListener("input", flights); $("#touched").addEventListener("change", flights);
fetch("/carriers.json").then(r=>r.json()).then(d=>{ const c=(d.carriers||[]).find(c=>c.code===CODE); const n=document.getElementById("wsname"); if(c&&n) n.textContent=c.name||""; }).catch(()=>{});
const es=new EventSource("/carrier/"+CODE+"/events");
es.onmessage=e=>{ const ev=JSON.parse(e.data); const t=$("#tape"); const div=document.createElement("div"); div.className="k-"+ev.kind; div.innerHTML="<span class='t'>"+new Date(ev.at).toLocaleTimeString()+"</span>"+esc(ev.text); t.prepend(div); while(t.children.length>200) t.lastChild.remove(); if(ev.kind==="decision"||ev.kind==="decided"||ev.kind==="seat") load(); };
load(); setInterval(load, 5000);
` + passengersJS + `</script>`
