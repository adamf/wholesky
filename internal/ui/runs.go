package ui

// RunsHTML is the runs' page: the world's clock and pace, the run in
// progress with its standings and its planned events, the form that
// starts a run, and the runs before it. {{NAV}} is the bar.
const RunsHTML = `<!doctype html><meta charset="utf-8"><title>wholesky: runs</title>
<meta name="viewport" content="width=device-width,initial-scale=1"><style>` + PageCSS + CSS + `
  [hidden] { display:none !important; }
  main { max-width:1280px; margin:0 auto; padding:16px 18px 80px; display:grid; gap:14px; }
  section { background:var(--card); border:1px solid var(--line); border-radius:6px; padding:12px 14px; min-width:0; }
  section h2 { margin:0 0 8px; font-size:10px; letter-spacing:.14em; text-transform:uppercase; color:#5b6b7d; font-weight:600; }
  section h2 .n { text-transform:none; letter-spacing:0; }
  .kpis { display:grid; grid-template-columns:repeat(auto-fit,minmax(130px,1fr)); gap:10px; }
  .kpi b { display:block; font-size:20px; color:var(--plane); font-weight:600; } .kpi span { color:#5b6b7d; font-size:11px; }
  .row { display:flex; gap:8px; align-items:center; flex-wrap:wrap; } .muted { color:#5b6b7d; }
  .form { display:flex; gap:10px; flex-wrap:wrap; align-items:end; }
  .form label { display:flex; flex-direction:column; gap:3px; color:#5b6b7d; font-size:11px; } .form input, .form select { min-width:70px; max-width:190px; }
  table { width:100%; border-collapse:collapse; font-size:12px; }
  th { text-align:left; color:#5b6b7d; font-weight:600; font-size:10px; letter-spacing:.1em; text-transform:uppercase; padding:4px 8px 4px 0; border-bottom:1px solid var(--line); }
  td { padding:5px 8px 5px 0; border-bottom:1px solid #111923; vertical-align:top; } td.num, th.num { text-align:right; font-variant-numeric:tabular-nums; }
  td a { color:var(--plane); } tr.auto td { color:#5b6b7d; } tr.click { cursor:pointer; } tr.click:hover td { background:#0f1721; }
  .who { font-size:10px; letter-spacing:.08em; text-transform:uppercase; border:1px solid var(--line); border-radius:3px; padding:0 5px; }
  .who.model { color:#b48fd9; border-color:#3a2d52; } .who.person { color:var(--hot); border-color:#1f3a2a; }
  button.on { border-color:var(--hot); color:var(--hot); } button.danger { border-color:var(--warn); color:var(--warn); } button:disabled { opacity:.4; cursor:default; }
  .how { color:#8ea2b6; max-width:120ch; margin:0 0 8px; } .how b { color:var(--plane); font-weight:600; }
  #msg { margin:8px 0 0; }
</style>
{{NAV}}
<div id="wsheld"></div>
<main>
<section><h2>The world now</h2>
<div class="kpis" id="now"></div>
<div class="row" style="margin-top:10px"><span class="muted">pace</span>
<button data-w="0">hold</button><button data-w="1">real time</button><button data-w="12">×12</button><button data-w="30">×30</button><button data-w="60">×60</button><button data-w="300">×300</button><button data-w="600">×600</button>
<span class="muted" style="margin-left:14px">the operator's key</span><input id="key" type="password" placeholder="the world's link secret" style="width:210px" autocomplete="off">
<span class="muted">Starting a run, stopping it, the pace and a planned event need it. A world started with no <code>-link-secret</code> writes its key in its log.</span></div>
<p id="msg" class="muted"></p></section>

<section><h2 id="st-title">Standings</h2>
<div style="overflow:auto"><table><thead><tr><th class="num">#</th><th>airline</th><th>seat</th><th class="num" title="the run's days that have closed">days</th><th class="num" id="th-value">score</th><th class="num">profit</th><th class="num">margin</th><th class="num" title="the margin of the airline's own days on autopilot before the run, at most 7 of them">its autopilot</th><th class="num" title="the run's margin less the airline's own on autopilot">against it</th><th class="num">score</th><th class="num" title="decisions answered, and left to the default">decisions</th><th></th></tr></thead><tbody id="standings"></tbody></table></div>
<p class="muted" id="st-note" style="margin:8px 0 0"></p></section>

<section id="events-sec" hidden><h2>Planned events <span class="n muted">of the run in progress</span></h2>
<table><thead><tr><th>day</th><th>at</th><th>event</th><th>what the world said</th></tr></thead><tbody id="events"></tbody></table>
<div class="form" style="margin-top:10px" id="addev"></div></section>

<section id="setup-sec"><h2>Start a run</h2>
<p class="how">A run is a stretch of the world's days with a name. It ends at the midnight after its last day, or when you stop it, and it is kept with its standings. The world flies its schedule each day of it: with the calendar, the flights of each day of the week, and with none, the same flights each day. The calendar moves: the price of fuel, the crews' hours, what each airline's revenue management has learned. Each day's travellers are a new draw. <b>A year is 365 days</b>: at 600 times real time a day is 2.4 minutes, so its days are 15 hours, and the writing of each day's bookings is on top of that. To see what a strategy does over many days in seconds, use the trial of the <a href="/ops/">revenue management desk</a>.</p>
<div class="form">
<label>name<input id="r-name" placeholder="Friday league" style="min-width:200px"></label>
<label title="0 runs until it is stopped">days<input id="r-days" type="number" min="0" max="3660" value="1"></label>
<label title="simulated minutes for each real minute; empty leaves the pace">pace ×<input id="r-warp" type="number" min="1" max="600" placeholder="as now"></label>
<label title="how long a seat has to answer a decision; empty leaves it">seconds to answer<input id="r-window" type="number" min="1" max="3600" placeholder="as now"></label>
<label title="how the run ranks its seats">scored by<select id="r-scoring"></select></label>
<label>&nbsp;<button id="start" class="primary">start the run</button></label>
</div>
<p class="how" id="scoring-note" style="margin-top:8px"></p>
<h2 style="margin-top:12px">Events planned for it <span class="n muted">weather, a ground stop, a closure, a sick-out, an aircraft gone technical</span></h2>
<table><thead><tr><th>day</th><th>at</th><th>event</th><th></th></tr></thead><tbody id="planned"><tr><td colspan="4" class="muted">none yet</td></tr></tbody></table>
<div class="form" style="margin-top:10px" id="planev"></div>
</section>

<section><h2>Runs before this one</h2>
<table><thead><tr><th>run</th><th>began</th><th class="num">days</th><th>scored by</th><th class="num">seats</th><th>first</th><th>how it ended</th></tr></thead><tbody id="past"><tr><td colspan="7" class="muted">none yet</td></tr></tbody></table>
<div id="one"></div></section>
</main>
<script>` + HeldJS + `
const $=s=>document.querySelector(s);
` + SafeJS + `
const hm=m=>{ m=Math.floor(m); return String(Math.floor(m/60)%24).padStart(2,"0")+":"+String(m%60).padStart(2,"0")+"z"; };
const big=d=>{ const a=Math.abs(d), sg=d<0?"-":""; return a>=1e6?sg+"$"+(a/1e6).toFixed(2)+"M":a>=1e4?sg+"$"+Math.round(a/1e3)+"k":sg+"$"+Math.round(a); };
const pts=x=>(x>0?"+":"")+(100*x).toFixed(1); const pct=x=>(100*x).toFixed(1)+"%";
const NOTES={"score":"The lobby's score: punctuality, completion and revenue for each seat flown against the world's, the mean of the run's days. It counts where an airline started: one with long routes and high fares has a better revenue position from its first minute.","profit":"The profit of the run's days, in money. A large airline makes more than a small one that is run better.","margin":"The run's profit over its revenue.","against autopilot":"The run's margin less the margin of the airline's own days on autopilot before the run, at most 7 of them. This takes out where the airline started, so 2 seats on airlines of different size and strength can be compared. The world must fly a day on autopilot before the run for an airline to have a baseline."};
try{ $("#key").value=localStorage.getItem("opkey")||""; }catch(e){}
$("#key").addEventListener("change",()=>{ try{ localStorage.setItem("opkey",$("#key").value); }catch(e){} });
const say=(t,ok)=>{ const m=$("#msg"); m.textContent=t; m.style.color=ok?"var(--hot)":"var(--warn)"; };
async function op(path, body){ const k=$("#key").value; if(!k){ say("Type the operator's key first.",false); $("#key").focus(); return null; }
  let r; try{ r=await fetch(path,{method:"POST",headers:{"content-type":"application/json","X-Skyd-Secret":k},body:JSON.stringify(body||{})}); }catch(e){ say(String(e),false); return null; }
  if(r.status===403){ say("That is not the operator's key.",false); return null; }
  let d={}; try{ d=await r.json(); }catch(e){} if(!r.ok){ say(d.error||("the world answered "+r.status),false); return null; } return d; }
document.querySelectorAll("button[data-w]").forEach(b=>b.onclick=async()=>{ const d=await op("/eye/time",{warp:+b.dataset.w}); if(d){ say("The pace is set.",true); load(); } });
/* The fields of an event, for the plan of a run to be started and for
   the run in progress. */
function eventForm(box, id, label, add){
  box.innerHTML="<label>day<input id='"+esc(id)+"-day' type='number' min='1' value='1' style='min-width:56px;max-width:70px'></label><label>at<input id='"+esc(id)+"-at' placeholder='14:00' style='max-width:80px'></label>"+
    "<label>kind<select id='"+esc(id)+"-kind'><option>weather</option><option>groundstop</option><option>closure</option><option>sickout</option><option>aog</option></select></label>"+
    "<label class='"+esc(id)+"-ap'>airport<input id='"+esc(id)+"-airport' placeholder='ORD' style='max-width:80px'></label><label class='"+esc(id)+"-cr'>carrier<input id='"+esc(id)+"-carrier' placeholder='UA' style='max-width:70px'></label><label class='"+esc(id)+"-fl'>flight<input id='"+esc(id)+"-flight' placeholder='UA0117' style='max-width:100px'></label>"+
    "<label>lasts, minutes<input id='"+esc(id)+"-dur' type='number' value='240' style='max-width:90px'></label><label class='"+esc(id)+"-fa' title='the share of the arrival rate that the weather leaves'>rate kept<input id='"+esc(id)+"-factor' type='number' step='0.05' value='0.5' style='max-width:80px'></label><label class='"+esc(id)+"-ra' title='the share of crews that call in sick'>sick share<input id='"+esc(id)+"-rate' type='number' step='0.01' value='0.12' style='max-width:80px'></label>"+
    "<label>&nbsp;<button id='"+esc(id)+"-add'>"+esc(label)+"</button></label>";
  const kind=()=>{ const k=$("#"+id+"-kind").value; const show=(c,on)=>document.querySelectorAll("."+id+"-"+c).forEach(e=>e.hidden=!on); show("ap",k==="weather"||k==="groundstop"||k==="closure"); show("cr",k==="sickout"); show("fl",k==="aog"); show("fa",k==="weather"); show("ra",k==="sickout"); };
  $("#"+id+"-kind").onchange=kind; kind();
  $("#"+id+"-add").onclick=()=>{ const k=$("#"+id+"-kind").value, e={day:+$("#"+id+"-day").value||1, at:$("#"+id+"-at").value.trim(), kind:k, duration:+$("#"+id+"-dur").value||180};
    if(k==="sickout"){ e.carrier=$("#"+id+"-carrier").value.trim().toUpperCase(); e.rate=+$("#"+id+"-rate").value||0.12; } else if(k==="aog"){ e.flight=$("#"+id+"-flight").value.trim().toUpperCase(); } else { e.airport=$("#"+id+"-airport").value.trim().toUpperCase(); if(k==="weather") e.factor=+$("#"+id+"-factor").value||0.5; }
    if(!/^\d{1,2}:\d{2}$/.test(e.at)){ say("An event's hour is HH:MM.",false); return; } add(e); };
}
const what=e=>esc(e.kind)+" "+esc(e.airport||e.carrier||e.flight||"")+(e.duration?", "+esc(e.duration)+" minutes":"")+(e.kind==="weather"&&e.factor?", "+Math.round(100*e.factor)+" % of the arrival rate kept":"")+(e.kind==="sickout"&&e.rate?", "+Math.round(100*e.rate)+" % of crews sick":"");
let plan=[];
function drawPlan(){ $("#planned").innerHTML=plan.length?plan.map((e,i)=>"<tr><td>"+esc(e.day)+"</td><td>"+esc(e.at)+"</td><td>"+what(e)+"</td><td><button data-rm='"+esc(i)+"'>remove</button></td></tr>").join(""):"<tr><td colspan='4' class='muted'>none yet</td></tr>"; document.querySelectorAll("button[data-rm]").forEach(b=>b.onclick=()=>{ plan.splice(+b.dataset.rm,1); drawPlan(); }); }
eventForm($("#planev"),"p","add it to the plan",e=>{ plan.push(e); plan.sort((a,b)=>a.day-b.day||a.at.localeCompare(b.at)); drawPlan(); });
eventForm($("#addev"),"a","plan it",async e=>{ const d=await op("/run/event",e); if(d){ say("The event is planned.",true); load(); } });
$("#start").onclick=async()=>{ const b={name:$("#r-name").value.trim(), days:+$("#r-days").value||0, scoring:$("#r-scoring").value, events:plan}; if($("#r-warp").value) b.warp=+$("#r-warp").value; if($("#r-window").value) b.decision_window_seconds=+$("#r-window").value;
  const d=await op("/run/start",b); if(d){ say("The run "+d.name+" has begun.",true); plan=[]; drawPlan(); load(); } };
function who(s){ if(!s.holder) return "<span class='muted'>autopilot</span>"; const k=s.kind==="model"?"model":"person"; return "<span class='who "+esc(k)+"' title='"+esc(s.model||"")+"'>"+esc(k)+"</span> "+esc(s.holder)+(s.model?" <span class='muted'>"+esc(s.model)+"</span>":"")+(s.released_at?" <span class='muted' title='the seat was given back before the run ended, and the autopilot ran the airline from then'>released day "+esc(s.released_day)+" at "+esc(s.released_at)+"</span>":""); }
function value(s, scoring){ if(!s.ranked) return "<span class='muted'>—</span>"; return scoring==="profit"?big(s.value):scoring==="margin"?pct(s.value):scoring==="against autopilot"?pts(s.value)+" points":s.value.toFixed(1); }
function rows(list, scoring, live){ return list.map(s=>"<tr class='"+(s.holder?"":"auto")+"'><td class='num'>"+esc(s.rank)+"</td><td><a href='/ops/"+esc(s.carrier)+"'>"+esc(s.carrier)+"</a> <span class='muted'>"+esc(s.name||"")+"</span></td><td>"+who(s)+"</td><td class='num'>"+esc(s.days)+"</td><td class='num'><b style='color:var(--plane)'>"+value(s,scoring)+"</b></td><td class='num'>"+(s.days?big(s.profit/100):"<span class='muted'>—</span>")+"</td><td class='num'>"+(s.days?pct(s.margin):"<span class='muted'>—</span>")+"</td><td class='num'>"+(s.baseline_days?pct(s.baseline)+" <span class='muted'>of "+esc(s.baseline_days)+"</span>":"<span class='muted'>no day yet</span>")+"</td><td class='num'>"+(s.versus==null?"<span class='muted'>—</span>":pts(s.versus))+"</td><td class='num'>"+s.score.toFixed(1)+"</td><td class='num'>"+(s.holder?esc(s.answered)+" / "+esc(s.defaulted)+(s.passed?" <span class='muted' title='events smaller than the seat asked about, which went to the autopilot'>+"+esc(s.passed)+"</span>":""):"")+"</td><td>"+(live&&s.holder&&!s.released_at?"<a href='/replay/"+esc(s.carrier)+"'>its run</a>":"")+"</td></tr>").join(""); }
let scoringsDone=false;
async function load(){
  let d; try{ d=await fetch("/runs.json").then(r=>r.json()); }catch(e){ return; }
  if(!scoringsDone){ scoringsDone=true; for(const s of d.scorings){ const o=document.createElement("option"); o.textContent=s; $("#r-scoring").appendChild(o); } $("#r-scoring").onchange=()=>{ $("#scoring-note").innerHTML="<b>"+esc($("#r-scoring").value)+".</b> "+esc(NOTES[$("#r-scoring").value]||""); }; $("#r-scoring").onchange(); }
  const run=d.run, tile=(v,l)=>"<div class='kpi'><b>"+esc(v)+"</b><span>"+esc(l)+"</span></div>";
  document.querySelectorAll("button[data-w]").forEach(b=>b.classList.toggle("on",+b.dataset.w===d.warp));
  $("#now").innerHTML=tile(hm(d.pos),"day "+(d.day+1)+" of this world")+tile(d.warp?"×"+d.warp:"held","pace against real time")+(run?tile(run.name,"run in progress")+tile("day "+run.day+(run.days?" of "+run.days:""),"of the run")+tile(run.scoring,"scored by")+"<div class='kpi'><b><button id='stop' class='danger'>stop the run</button></b><span>it is kept with its standings</span></div>":tile("none","run in progress"));
  if(run) $("#stop").onclick=async()=>{ const r=await op("/run/stop"); if(r){ say("The run "+r.name+" is over.",true); load(); } };
  const list=run?run.standings:d.world, scoring=run?run.scoring:"score";
  $("#st-title").innerHTML=run?"Standings of "+esc(run.name)+" <span class='n muted'>by "+esc(scoring)+", the seats first, then the airlines on autopilot</span>":"Standings <span class='n muted'>no run is in progress: the world's own day, by score</span>";
  $("#th-value").textContent=scoring;
  $("#standings").innerHTML=rows(list||[],scoring,true)||"<tr><td colspan='12' class='muted'>the world is still reading its airlines</td></tr>";
  $("#st-note").textContent=run&&!(list||[]).some(s=>s.days)?"No day of the run has closed yet. Profit and margin are of whole days, and the score is today's so far.":"";
  $("#events-sec").hidden=!run; $("#setup-sec").hidden=!!run;
  if(run) $("#events").innerHTML=(run.events||[]).length?run.events.map(e=>"<tr><td>"+esc(e.day)+"</td><td>"+esc(e.at)+"</td><td>"+what(e)+"</td><td>"+(e.result?esc(e.result):"<span class='muted'>on day "+esc(e.day)+"</span>")+"</td></tr>").join(""):"<tr><td colspan='4' class='muted'>none</td></tr>";
  $("#past").innerHTML=(d.past||[]).length?d.past.map(p=>"<tr class='click' data-id='"+esc(p.id)+"'><td><a>"+esc(p.name)+"</a></td><td>"+new Date(p.started).toLocaleString()+"</td><td class='num'>"+esc(p.days)+"</td><td>"+esc(p.scoring)+"</td><td class='num'>"+esc(p.seats)+"</td><td>"+esc(p.winner||"")+"</td><td>"+esc(p.why)+"</td></tr>").join(""):"<tr><td colspan='7' class='muted'>none yet</td></tr>";
  document.querySelectorAll("#past tr.click").forEach(tr=>tr.onclick=async()=>{ const p=await fetch("/run/"+tr.dataset.id).then(r=>r.json()); $("#one").innerHTML="<h2 style='margin-top:14px'>"+esc(p.name)+" <span class='n muted'>"+esc(p.id)+", by "+esc(p.scoring)+"</span></h2><div style='overflow:auto'><table><thead><tr><th class='num'>#</th><th>airline</th><th>seat</th><th class='num'>days</th><th class='num'>"+esc(p.scoring)+"</th><th class='num'>profit</th><th class='num'>margin</th><th class='num'>its autopilot</th><th class='num'>against it</th><th class='num'>score</th><th class='num'>decisions</th><th></th></tr></thead><tbody>"+rows(p.standings||[],p.scoring,false)+"</tbody></table></div>"+((p.events||[]).length?"<table style='margin-top:10px'><thead><tr><th>day</th><th>at</th><th>event</th><th>what the world said</th></tr></thead><tbody>"+p.events.map(e=>"<tr><td>"+esc(e.day)+"</td><td>"+esc(e.at)+"</td><td>"+what(e)+"</td><td>"+esc(e.result||"")+"</td></tr>").join("")+"</tbody></table>":""); });
}
load(); setInterval(load, 5000);
</script>`
