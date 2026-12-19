package airline

import "github.com/adamf/wholesky/internal/ui"

// rmHTML is a carrier's revenue management desk: what its booking windows
// did, the strategies in force, a trial of another, its markets, its
// departures, and one departure class by class and frame by frame.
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
<label>&nbsp;<button id="try" class="primary">try it</button></label><label>&nbsp;<button id="set">set it</button></label>
</div><p class="muted" id="smsg" style="margin:6px 0 0"></p>
<div class="form" style="margin-top:12px"><label title="how the carrier reads its flights' booking records: by which class was the lowest on sale (fare adjusted), by each class's bookings over the time it was on sale (unconstrained), or by each class's bookings as they are (sales as demand)">forecaster<select id="fc"><option>fare adjusted</option><option>unconstrained</option><option>sales as demand</option></select></label><label>&nbsp;<button id="fcset">set the forecaster</button></label></div>
</section>

<section><h2>Trial <span class="n muted" id="twhat">the same days' booking windows, sold both ways</span></h2>
<div id="trial"><p class="muted">Fill in a strategy and press try it. A trial changes nothing, and needs no seat.</p></div></section>

<section class="wide"><h2>Markets <span class="n muted">the largest by seats, both directions together. Click one to set a strategy for it</span></h2>
<div class="scroll" style="max-height:30vh"><table><thead><tr><th>market</th><th class="num">flights</th><th class="num">seats</th><th class="num">booked</th><th class="num">booked/seats</th><th class="num">revenue</th><th class="num">revenue a seat</th><th>strategy</th></tr></thead><tbody id="markets"></tbody></table></div></section>

<section class="wide"><h2>Departures <span class="n muted" id="fln"></span></h2>
<div class="row" style="margin-bottom:8px"><input id="q" placeholder="find: flight, airport, market as DEN-ORD, status" style="width:330px"> <span class="muted">With nothing typed the list is the flights still to leave. Click a flight for its classes.</span></div>
<div class="scroll" style="max-height:44vh"><table><thead><tr><th>flight</th><th>sector</th><th>STD</th><th>status</th><th class="num">booked</th><th class="num" title="the bookings the cabins may hold">limit</th><th class="num">seats</th><th class="num">booked/seats</th><th title="the lowest class on sale in the main cabin">lowest on sale</th><th class="num" title="the price of the next seat in the main cabin">bid price</th><th class="num">revenue</th><th>strategy and holds</th></tr></thead><tbody id="flights"></tbody></table></div></section>

<section class="wide" id="one" hidden><h2 id="otitle">A departure</h2><div id="obody"></div></section>
</main>
<div id="tip"></div>
<script>` + ui.HeldJS + `
const CODE="{{CODE}}"; const $=s=>document.querySelector(s);
function esc(s){ return String(s==null?"":s).replace(/[&<>"]/g,c=>({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;"}[c])); }
const money=c=>(c<0?"-$":"$")+Math.abs(c/100).toLocaleString(undefined,{maximumFractionDigits:0});
const big=c=>{ const d=Math.abs(c/100), s=c<0?"-":""; return d>=1e6?s+"$"+(d/1e6).toFixed(2)+"M":d>=1e4?s+"$"+Math.round(d/1e3)+"k":s+"$"+Math.round(d); };
const pct=x=>(100*x).toFixed(1)+"%"; const n0=x=>Math.round(x).toLocaleString();
let token=""; try{ token=localStorage.getItem("seat:"+CODE)||""; }catch(e){}
let desk=null, mine=false, open=null, clicked=null;
document.addEventListener("click",e=>{ const b=e.target.closest("button"); if(!b) return; if(b.disabled||b.classList.contains("busy")){ e.stopImmediatePropagation(); e.preventDefault(); return; } clicked=b; }, true);
async function send(path, body){ const b=clicked; if(b){ b.classList.add("busy"); b.disabled=true; } try{ const r=await fetch(path,{method:"POST",headers:{"content-type":"application/json","X-Seat-Token":token},body:JSON.stringify(body)}); let d={}; try{ d=await r.json(); }catch(e){} return {ok:r.ok,d}; } catch(e){ return {ok:false,d:{error:String(e)}}; } finally{ if(b){ b.disabled=false; b.classList.remove("busy"); } } }
async function act(body, msgEl){ const {ok,d}=await send("/carrier/"+CODE+"/act", body); const t=(ok?"✓ ":"✕ ")+(d.result||d.error||""); if(msgEl){ msgEl.textContent=t; msgEl.style.color=ok?"var(--hot)":"var(--warn)"; } await load(); if(open) await show(open.flight, open.from); return ok; }
const tile=(v,l,cls,t)=>"<div class='kpi "+(cls||"")+"' title='"+esc(t||"")+"'><b>"+v+"</b><span>"+l+"</span></div>";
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
  $("#kpis").innerHTML=(w?tile(n0(w.booked),"booked in today's windows")+tile(pct(w.load_factor),"of seats fly full","","passengers who come and have a seat, over the seats")+tile(money(w.yield),"fare a booking")+tile(big(w.fares),"fares sold")+tile(n0(w.limit-w.seats),"bookings over the seats","","the bookings the cabins were authorised over their seats")+tile(n0(w.no_shows),"expected not to come")+tile(n0(w.denied),"expected denied boarding",w.denied?"bad":"")+tile(n0(w.spoiled),"seats expected to spoil","","seats that leave empty from a cabin that had reached its limit")
    :tile("none","booking windows sold","","this world was started with no fill, so every seat is sold on the day"))+tile(d.learned+"/"+d.cabins,"cabins sell by their own record","","a flight sells under the tariff's fixed limits until its record holds 7 departures");
  $("#fc").value=d.forecaster;
  const fl=$("#s-floor"); if(fl.options.length<=1){ const o=document.createElement("option"); o.textContent="every class"; fl.appendChild(o); for(const c of d.ladder){ const x=document.createElement("option"); x.textContent=c; fl.appendChild(x); } }
  $("#scopes").innerHTML=d.scopes.length?d.scopes.map(s=>"<div><b>"+esc(s.what)+"</b><span>"+esc(s.words)+"</span><button data-scope='"+esc(s.scope)+"' class='clr'"+(mine?"":" disabled")+">clear</button></div>").join(""):"<div class='muted'>No strategy is set. Every flight sells as its own record sets"+(d.overbooks?"":", and "+CODE+" does not overbook")+".</div>";
  document.querySelectorAll("button.clr").forEach(b=>b.onclick=()=>{ const s=b.dataset.scope, body={kind:"strategy",status:"clear"}; if(s.includes("/")){ const p=s.split("/"); body.flight=CODE+p[0]; body.board=p[1]; } else if(s){ const p=s.split("-"); body.from=p[0]; body.to=p[1]; } act(body,$("#smsg")); });
  $("#markets").innerHTML=d.markets.map(m=>"<tr class='click' data-m='"+m.market+"'><td>"+m.market+"</td><td class='num'>"+m.flights+"</td><td class='num'>"+n0(m.seats)+"</td><td class='num'>"+n0(m.booked)+"</td><td class='num'>"+pct(m.booked/Math.max(m.seats,1))+"</td><td class='num'>"+big(m.revenue)+"</td><td class='num'>"+money(m.revenue/Math.max(m.seats,1))+"</td><td class='held'>"+esc(m.strategy||"")+"</td></tr>").join("");
  document.querySelectorAll("#markets tr").forEach(tr=>tr.onclick=()=>{ const p=tr.dataset.m.split("-"); $("#s-scope").value="market"; scopeShow(); $("#s-from").value=p[0]; $("#s-to").value=p[1]; $("#q").value=tr.dataset.m; load(); $("#s-protect").focus(); });
  $("#fln").textContent="· "+(d.matched>d.flights.length?d.flights.length+" shown of "+d.matched+" that match, of "+d.of:d.matched+" of "+d.of);
  $("#flights").innerHTML=d.flights.map(f=>{ const sel=open&&open.flight===f.flight&&open.from===f.from; return "<tr class='click"+(sel?" sel":"")+"' data-f='"+f.flight+"' data-b='"+f.from+"'><td>"+f.flight+"</td><td>"+f.from+"–"+f.to+"</td><td>"+f.std+"</td><td>"+f.status+"</td><td class='num'>"+f.booked+"</td><td class='num'>"+f.limit+"</td><td class='num'>"+f.seats+"</td><td class='num'>"+pct(f.booked/Math.max(f.seats,1))+"</td><td>"+(f.lowest||"<span class='muted'>none</span>")+"</td><td class='num'>"+money(f.bid_price)+"</td><td class='num'>"+money(f.revenue)+"</td><td class='held'>"+(f.held?"<span class='tag'>held</span> ":"")+esc(f.strategy||"")+"</td></tr>"; }).join("")||"<tr><td colspan='12' class='muted'>no departure matches</td></tr>";
  document.querySelectorAll("#flights tr.click").forEach(tr=>tr.onclick=()=>show(tr.dataset.f,tr.dataset.b,true));
}
async function seat(){ try{ const w=await fetch("/world.json").then(r=>r.json()); const s=(w.seats||[]).find(s=>s.carrier===CODE); mine=!!(s&&token);
  $("#seatline").innerHTML=s?(mine?"You hold "+CODE+": the holds and the strategy are yours to set.":esc(s.holder)+" holds "+CODE+". You can read the desk and run a trial."):"Nobody holds "+CODE+". <a href='/ops/"+CODE+"'>Take the seat</a> to set a hold or a strategy. You can read the desk and run a trial without it.";
  $("#set").disabled=!mine; $("#fcset").disabled=!mine; const n=document.getElementById("wsname"); if(n&&!n.textContent){ const c=await fetch("/carriers.json").then(r=>r.json()); const me=(c.carriers||[]).find(c=>c.code===CODE); if(me) n.textContent=me.name||""; } }catch(e){} }
$("#set").onclick=()=>{ const b=strategyBody(); b.kind="strategy"; act(b,$("#smsg")); };
$("#fcset").onclick=()=>act({kind:"forecaster",policy:$("#fc").value},$("#smsg"));
$("#try").onclick=async()=>{ const b=strategyBody(); b.days=+$("#s-days").value; $("#trial").innerHTML="<p class='muted'>selling "+b.days+" days of booking windows twice…</p>"; const {ok,d}=await send("/carrier/"+CODE+"/rm/whatif", b); if(!ok){ $("#trial").innerHTML="<p class='bad'>"+esc(d.error||"the trial failed")+"</p>"; return; } trial(d); };
function trial(t){
  $("#twhat").textContent=t.what+", "+t.days+" days, in "+t.took;
  const row=(l,a,b,f,better)=>{ const d=b-a; const cls=d===0?"":((d>0)===(better>0)?"good":"bad"); return "<tr><td>"+l+"</td><td class='num'>"+f(a)+"</td><td class='num'><b>"+f(b)+"</b></td><td class='num "+(better?cls:"")+"'>"+(d>0?"+":"")+f(d)+"</td></tr>"; };
  const tbl=(a,b,title)=>"<table class='cmp'><thead><tr><th>"+title+"</th><th class='num'>in force</th><th class='num'>tried</th><th class='num'>change</th></tr></thead><tbody>"+
    row("fares sold a day",a.fares,b.fares,big,1)+row("booked a day",a.booked,b.booked,n0,0)+row("fly a day",a.boarded,b.boarded,n0,1)+
    "<tr><td>of seats fly full</td><td class='num'>"+pct(a.load_factor)+"</td><td class='num'><b>"+pct(b.load_factor)+"</b></td><td class='num'>"+((b.load_factor-a.load_factor)*100).toFixed(1)+" points</td></tr>"+
    row("fare a booking",a.yield,b.yield,money,1)+row("bookings over the seats",a.limit-a.seats,b.limit-b.seats,n0,0)+row("denied boarding a day",a.denied,b.denied,n0,-1)+row("seats spoiled a day",a.spoiled,b.spoiled,n0,-1)+"</tbody></table>";
  const d=t.fares, n=t.net, sure=Math.abs(d.mean)>2*d.se;
  $("#trial").innerHTML="<p style='margin:0 0 8px'><b style='color:var(--plane)'>"+esc(t.what)+"</b>: "+esc(t.now)+" → <b style='color:var(--plane)'>"+esc(t.tried)+"</b></p>"+
    "<div class='kpis' style='margin-bottom:8px'>"+tile((d.mean>0?"+":"")+big(d.mean),"fares a day, ± "+big(d.se),d.mean>0?"good":d.mean<0?"bad":"","the change in a day's fares with its standard error over "+t.days+" days")+tile((d.share*100).toFixed(2)+"%","of the fares in force")+tile((n.mean>0?"+":"")+big(n.mean),"after denied boardings","","each denied boarding counted at "+t.denied_cost+" average fares, as the carrier counts it when it sets a limit")+tile(sure?"clear":"within the noise","over "+t.days+" days",sure?"good":"","clear when the change is more than 2 standard errors from nothing")+"</div>"+
    tbl(t.in_force,t.trial,"every flight of "+CODE)+(t.scope_in_force?"<div style='height:8px'></div>"+tbl(t.scope_in_force,t.scope_trial,esc(t.what)+" alone"):"")+"<p class='muted' style='margin:8px 0 0'>"+esc(t.note)+"</p>";
}
const tip=$("#tip"); function tipAt(x,y,head,lines){ tip.innerHTML="<b>"+esc(head)+"</b>"+lines.map(esc).join("<br>"); tip.style.display="block"; tip.style.left=Math.min(x+14,innerWidth-230)+"px"; tip.style.top=(y+14)+"px"; }
const NS="http://www.w3.org/2000/svg"; function el(n,a,p){ const e=document.createElementNS(NS,n); for(const k in a) e.setAttribute(k,a[k]); if(p) p.appendChild(e); return e; }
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
async function show(flight, from, scroll){
  let d; try{ const r=await fetch("/carrier/"+CODE+"/rm/flight?flight="+flight+"&board="+from); d=await r.json(); if(!r.ok) throw new Error(d.error||r.status); }catch(e){ $("#one").hidden=false; $("#obody").innerHTML="<p class='bad'>"+esc(e.message)+"</p>"; return; }
  open={flight,from}; $("#one").hidden=false;
  $("#otitle").innerHTML=esc(d.flight)+" "+d.from+"–"+d.to+" <span class='n muted'>STD "+d.std+" · "+esc(d.status)+" · at "+d.clock+"</span>";
  const w=d.window, gone=d.status==="departed"||d.status==="landed"||d.status==="cancelled", can=mine&&!gone, dis=can?"":" disabled";
  let h="<p class='how' style='margin-bottom:6px'><b style='color:var(--plane)'>Sold under:</b> "+esc(d.words)+(d.sources.length?" <span class='muted'>("+d.sources.map(esc).join("; ")+")</span>":"")+". "+
    (w?"Its booking window booked <b style='color:var(--plane)'>"+w.booked+"</b> for "+money(w.fares)+", "+money(w.yield)+" a booking. Of them "+w.no_shows+" are expected not to come, "+w.boarded+" to fly"+(w.denied?", and "+w.denied+" to be denied boarding":"")+".":"")+" Revenue so far "+money(d.revenue)+".</p>"+
    "<div class='row'><button id='o-lift'"+dis+">lift every hold on this flight</button><button id='o-scope'>set a strategy for this flight</button><span class='muted' id='omsg'>"+(mine?(gone?"This flight has gone: its limits are no longer set.":""):"Take the seat to set a hold.")+"</span></div>";
  d.cabins.forEach((c,ci)=>{
    h+="<div class='cab'><h3>Cabin "+c.cabin+"<span>"+c.seats+" seats · may hold "+c.limit+(c.limit_held?" <span class='tag'>held</span> (the optimiser: "+c.optimal+")":"")+" · "+c.sold+" booked · next seat "+money(c.bid_price)+(c.network?" by the network programme":"")+
      (c.show_known?" · "+pct(c.show_rate)+" of the booked come, ± "+(c.show_deviation*100).toFixed(1)+" points · at this limit "+c.expected_denied.toFixed(1)+" denied and "+c.expected_spoiled.toFixed(1)+" seats empty are expected":"")+
      " · "+(c.learned?"sells by its record of "+c.departures+" departures":"sells by the tariff's fixed limits: "+c.departures+" departures on record, 7 needed")+"</span></h3>"+
      "<div class='row' style='margin-bottom:6px'><span class='muted'>hold the cabin at</span><input type='number' id='cap-"+ci+"' placeholder='"+c.limit+"'><span class='muted'>bookings</span><button data-cap='"+ci+"' data-cabin='"+c.cabin+"'"+dis+">hold</button></div>"+
      "<table><thead><tr><th>class</th><th class='num'>fare</th><th class='num' title='what a seat sold in the class is worth to the carrier: its marginal revenue by the record'>worth</th><th class='num' title='the bookings this class and the classes below it may hold'>limit</th><th class='num'>optimiser</th><th class='num'>booked</th><th class='num'>may take</th><th class='num' title='bookings still expected in the class today'>to come</th><th>state</th><th></th></tr></thead><tbody>"+
      c.classes.map(x=>{ const shut=x.status==="UC"||x.status==="UN"; return "<tr><td><b style='color:var(--plane)'>"+x.class+"</b></td><td class='num'>"+(x.fare?money(x.fare):"<span class='muted'>none filed</span>")+"</td><td class='num'>"+money(x.value)+"</td><td class='num"+(x.held?" held":"")+"'>"+(x.authorized<0?"":x.authorized)+"</td><td class='num'>"+(x.optimal<0?"":x.optimal)+"</td><td class='num'>"+x.sold+"</td><td class='num"+(x.open?"":" zero")+"'>"+x.open+"</td><td class='num'>"+x.to_come.toFixed(1)+(x.spread?" ± "+x.spread.toFixed(1):"")+"</td><td>"+(shut?"<span class='tag'>closed by hand</span>":x.held?"<span class='tag'>held</span>":x.open?"on sale":"<span class='muted'>closed</span>")+"</td>"+
        "<td style='text-align:right'>"+(x.authorized<0?"":"<input type='number' min='0' id='au-"+ci+"-"+x.class+"' placeholder='"+x.authorized+"'> <button data-au='"+ci+"-"+x.class+"' data-class='"+x.class+"'"+dis+">hold</button> ")+(shut?"<button data-open='"+x.class+"'"+dis+">reopen</button>":"<button data-close='"+x.class+"'"+dis+">close</button>")+"</td></tr>"; }).join("")+"</tbody></table>"+
      (c.frames.length?"<div style='margin-top:10px'><div class='legend'><span><i style='background:#3987e5'></i>the record's departures, on average</span>"+(c.frames[0].last?"<span><i style='background:#d95926'></i>today's departure</span>":"")+"</div><svg class='viz' id='cv-"+ci+"' viewBox='0 0 760 250' role='img' aria-label='bookings in cabin "+c.cabin+" as they built up over the booking window'></svg>"+
        "<details><summary>the booking window, frame by frame: what the record booked in each class, what today's departure booked, and what the record holds back</summary><div class='scroll'><table><thead><tr><th>from days out</th>"+c.ladder.map(k=>"<th class='num'>"+k+"</th>").join("")+"</tr></thead><tbody>"+
        c.frames.map(f=>"<tr><td>"+f.from+"</td>"+c.ladder.map((k,i)=>"<td class='num"+(f.closed[i]?" shut":"")+"' title='"+k+" from "+f.from+" days out: the record booked "+f.record[i].toFixed(1)+(f.last?", today booked "+f.last[i]:"")+(f.closed[i]?"; not on sale by the record or the strategy":"; "+f.protect[i]+" seats held back from it")+"'>"+(f.last?f.last[i]+" ":"")+"<span class='muted'>("+f.record[i].toFixed(1)+")</span></td>").join("")+"</tr>").join("")+"</tbody></table></div><p class='muted' style='margin:6px 0 0'>Each cell is today's bookings, with the record's average in brackets. A dim cell is a class that was not on sale in that frame.</p></details></div>":"")+"</div>";
  });
  $("#obody").innerHTML=h;
  d.cabins.forEach((c,ci)=>{ const svg=document.getElementById("cv-"+ci); if(svg) curve(svg,c); });
  const msg=$("#omsg"), base={flight:d.flight,board:d.from};
  $("#o-lift").onclick=()=>act(Object.assign({kind:"lift"},base),msg);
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
