package eye

import (
	"net/http"

	"github.com/adamf/wholesky/internal/ui"
)

func (e *Eye) page(w http.ResponseWriter, r *http.Request) {
	ui.WritePage(w, pageHTML)
}

// The scope. One canvas, no dependencies. A world-spanning manifest renders as
// an orthographic globe -- drag to spin it, scroll to zoom, and the continents
// draw themselves from airport density alone; a regional manifest renders
// flat. Aircraft are flown by movement messages, halos are queue items, and
// clicking an airport offers the one control the sky answers to.
var pageHTML = `<!doctype html>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>wholesky — the eye</title>
<style>
  :root { --bg:#06090d; --ink:#9fb4c8; --dim:#3d4c5c; --hot:#5fd38d; --warn:#e05a5a; --plane:#e8eef4; }
  html,body { margin:0; height:100%; background:var(--bg); color:var(--ink);
    font:13px/1.4 "SF Mono", ui-monospace, Menlo, monospace; overflow:hidden; }
` + ui.CSS + `
  #wsnav { position:fixed; top:0; left:0; right:0; background:#06090df2; }
  #wsheld { position:fixed; top:36px; left:0; right:0; z-index:5; display:none; padding:7px 16px; background:#1b1708; border-bottom:1px solid #4a3f12; color:#e0b93c; }
  #wsheld b { color:#f3d77a; font-weight:600; }
  #bar { position:fixed; top:36px; left:0; right:0; display:flex; gap:16px; align-items:baseline;
    padding:10px 16px; background:linear-gradient(#06090df2,#06090d00); z-index:2; pointer-events:none;
    white-space:nowrap; flex-wrap:nowrap; overflow:hidden; }
  @media (max-width:1100px){ #bar .tot { display:none; } }
  #bar b { color:var(--plane); font-weight:600; letter-spacing:.08em; }
  #bar span i { font-style:normal; color:var(--hot); }
  #bar .qps i { font-size:16px; }
  #bar .tot { color:#5b6b7d; } #bar .tot i { color:#8fa6bc; }
  #bar a { color:#8fa6bc; text-decoration:none; pointer-events:auto; }
  #bar a.nav:first-of-type { margin-left:auto; }
  #bar a:hover { color:#e8eef4; }
  #simctl a { padding:0 3px; } #simctl a.on { color:var(--hot); }
  #legend { position:fixed; right:16px; top:80px; z-index:3; background:#0b1118ee;
    border:1px solid #1d2836; border-radius:6px; padding:10px 14px; max-width:290px;
    font-size:12px; line-height:1.55; }
  #legend b { color:var(--plane); }
  #legend .k { display:inline-block; width:14px; text-align:center; }
  #legend .x { float:right; cursor:pointer; color:#5b6b7d; } #legend .x:hover { color:#e8eef4; }
  canvas { display:block; width:100vw; height:100vh; cursor:grab; }
  canvas.drag { cursor:grabbing; }
  #panel { position:fixed; left:16px; bottom:16px; background:#0b1118ee; border:1px solid #1d2836;
    border-radius:6px; padding:12px 14px; z-index:3; display:none; min-width:210px; max-width:min(440px,calc(100vw - 32px));
    max-height:min(72vh,calc(100vh - 100px)); overflow:auto; }
  #panel h4 { margin:10px 0 3px; font-size:10px; letter-spacing:.12em; text-transform:uppercase; color:#5b6b7d; font-weight:600; }
  #panel .row { color:var(--ink); margin:1px 0; }
  #panel .pax { font-family:ui-monospace,Menlo,monospace; font-size:11px; color:var(--dim); white-space:pre; overflow-x:auto; margin:2px 0; }
  #panel .pax i { color:var(--ink); font-style:normal; }
  #panel pre { font-size:10px; color:var(--dim); background:#0a0f15; border:1px solid #1d2836; padding:6px; margin:4px 0; overflow:auto; max-height:200px; }
  #panel a.tog { color:#5fd38d; cursor:pointer; }
  #panel b { color:var(--plane); font-size:15px; }
  #panel .sub { color:var(--dim); margin:2px 0 10px; }
  #panel button { font:inherit; padding:5px 14px; border-radius:4px; border:1px solid #2a3a4e;
    background:#101a26; color:var(--ink); cursor:pointer; }
  #panel button.close { border-color:#5a2a2a; color:#e08a8a; }
  #panel button:hover { filter:brightness(1.3); }
  #closedlist { position:fixed; right:16px; bottom:16px; z-index:2; text-align:right; }
  #closedlist div { color:var(--warn); margin-top:4px; }
</style>
` + ui.Nav("sky") + `<div id="wsheld"></div>
<div id="bar">
  <span id="modes" style="pointer-events:auto"><a id="m-sky" style="color:#e8eef4">sky</a> · <a id="m-net">net</a></span>
  <span id="netmodes" style="pointer-events:auto;display:none"><a id="l-web" style="color:#e8eef4">web</a> · <a id="l-ring">ring</a></span>
  <span class="qps" title="live messages per second crossing the switch">msg/s <i id="qps">–</i></span>
  <span title="aircraft currently in the air, flown by movement messages">airborne <i id="air">0</i></span>
  <span id="simctl" title="the sim day's clock and speed; reservations keep flowing while paused">
    day <i id="simclk">--:--</i>
    <a id="w0" title="pause the day">⏸</a><a id="w60" title="one hour per minute">▶</a><a id="w300" title="five hours per minute">▶▶</a><a id="w600" title="ten hours per minute">▶▶▶</a></span>
  <span class="tot" title="running totals since this world booted">since boot — msgs <i id="msg">0</i> · mvts <i id="mvt">0</i> · bkgs <i id="bkg">0</i></span>
  <span class="tot" id="money" title="aloft: what every ticket on an aircraft in the air was sold for, synthetic tariff · sold: everything purchased since boot" style="display:none">aloft <i id="aloft">$0</i> · sold <i id="sold">$0</i><span id="settledwrap" style="display:none"> · <a href="/settlement.json" style="color:inherit" title="settled: the BSP's daily HOT to every airline, gross of the documents the agents sold">settled <i id="settled">$0</i></a></span></span>
  <a class="nav" id="legendlink">what do the marks mean? →</a>
</div>
<div id="legend" style="display:none"></div>
<div id="panel"></div>
<div id="closedlist"></div>
<canvas id="c"></canvas>
<script>` + ui.HeldJS + `</script>
<script>
"use strict";
const cv=document.getElementById("c"), cx=cv.getContext("2d");
const panel=document.getElementById("panel"), closedEl=document.getElementById("closedlist");
let W=0,H=0,DPR=1;
function size(){ DPR=devicePixelRatio||1; W=innerWidth; H=innerHeight;
  cv.width=W*DPR; cv.height=H*DPR; cx.setTransform(DPR,0,0,DPR,0,0); }
addEventListener("resize",()=>{ size(); edgesDirty=true; settleFrames=0; }); size();

let world=null, globe=false, anchor=null, mode="sky", land=null;
fetch("/eye/land.json").then(r=>r.json()).then(l=>{ land=l; });
const rates=new Map(); let netPos=null;
let netLayout="web";
const edgesE=new Map();   // "SRC>DST" -> {w} smoothed conversation weight
const flows=[];           // sampled conversations in flight
const phys=new Map();     // code -> {x,y,vx,vy} for the web layout
let physSeeded=false;
const planes=new Map(), pulses=[], blips=[];
let prevMsgTotal=null, prevMsgAt=0, qpsEMA=null;
let simWarp=null, pausedMs=0, lastFrameW=0;
let edgesDirty=true, settleFrames=0;
let netZoom=1, netPanX=0, netPanY=0;
const fmtN=n=> n>=1e6?(n/1e6).toFixed(1)+"m" : n>=1e4?(n/1e3).toFixed(0)+"k" : n;

function setWarpUI(w){
  if(simWarp===0 && w>0 && pausedMs>0){
    for(const p of planes.values()){
      if(p._dep!==undefined){ p._dep+=pausedMs; p._arr+=pausedMs; }
    }
    pausedMs=0;
  }
  simWarp=w;
  for(const id of ["w0","w60","w300","w600"])
    document.getElementById(id).classList.toggle("on", "w"+w===id);
}
/* The clock is the operator's: the first use asks for the world's key
   (SKYD_LINK_SECRET) and the browser keeps it. A refused key is asked for
   again. Visitors see the clock; they do not get to stop everyone's day. */
function opKey(again){
  let k=null; try{ k=localStorage.getItem("opkey"); }catch(e){}
  if(!k||again){ k=prompt("operator key (the world's link secret)"); if(k){ try{ localStorage.setItem("opkey",k); }catch(e){} } }
  return k;
}
for(const w of [0,60,300,600]){
  document.getElementById("w"+w).onclick=async()=>{
    const k=opKey(false); if(!k) return;
    const r=await fetch("/eye/time",{method:"POST",headers:{"Content-Type":"application/json","X-Skyd-Secret":k},
      body:JSON.stringify({warp:w})});
    if(r.status===403){ try{ localStorage.removeItem("opkey"); }catch(e){} alert("that is not the operator key"); return; }
    if(r.ok) setWarpUI(w);
  };
}

/* The explainer. Shown until dismissed once; the link brings it back. */
const LEGEND_SKY=
  "<span class='x' data-do='hidelegend'>✕</span><b>the sky</b><br>"+
  "Every mark on the globe comes from a message on the switch.<br>"+
  "<span class='k' style='color:#e8eef4'>➤</span> an aircraft. It departs and lands when its carrier's MVT messages cross the switch<br>"+
  "<span class='k' style='color:#e0b93c'>➤</span> a diverted aircraft (a DIV message named its alternate)<br>"+
  "<span class='k' style='color:#5fd38d'>·</span> sparks: messages to and from a carrier's home: <i style='color:#5fd38d'>green</i> reservations · <i style='color:#e0b93c'>amber</i> movements · <i style='color:#e05a5a'>red</i> schedule<br>"+
  "<span class='k' style='color:#e8eef4'>◌</span> an expanding ring: an arrival<br>"+
  "<span class='k' style='color:#e05a5a'>◎</span> a red halo: a closed airport. Its size is the number of bookings on the queue for rework<br>"+
  "<span class='k' style='color:#8caadc'>◌</span> a dashed blue disc: a weather system in force. The airports under it accept arrivals at the fraction shown, and the Network Manager gives every flight into them a slot (SAM, a calculated take-off time)<br>"+
  "<b>click</b> an airport to close or reopen it · <b>click</b> an aircraft to see the bookings riding it · drag to spin, scroll to zoom";
const LEGEND_NET=
  "<span class='x' data-do='hidelegend'>✕</span><b>the logical web</b><br>"+
  "The same world as a network diagram of the systems that exchange messages.<br>"+
  "<span class='k' style='color:#5fd38d'>●</span> a distribution system (GDS)<br>"+
  "<span class='k' style='color:#5b7a95'>●</span> a carrier, sized by its number of open conversations. Carriers with none sit on the outer ring<br>"+
  "<span class='k' style='color:#82afd7'>—</span> a conversation. Bright lines are carrier-to-carrier interline. Faint lines lead to a GDS<br>"+
  "<span class='k'>·</span> moving dots: sampled messages on their edges: <i style='color:#5fd38d'>green</i> reservations · <i style='color:#e0b93c'>amber</i> movements · <i style='color:#5f96be'>blue</i> availability · <i style='color:#e05a5a'>red</i> schedule<br>"+
  "<b>drag</b> to pan · <b>scroll</b> to zoom · <b>click</b> a node for its console";
function showLegend(){
  document.getElementById("legend").innerHTML = mode==="net"?LEGEND_NET:LEGEND_SKY;
  document.getElementById("legend").style.display="block";
}
function hideLegend(){
  document.getElementById("legend").style.display="none";
  try{ localStorage.setItem("eye-legend-seen","1"); }catch(e){}
}
document.getElementById("legendlink").onclick=showLegend;
let seen=false; try{ seen=!!localStorage.getItem("eye-legend-seen"); }catch(e){}
if(!seen) addEventListener("load",showLegend);
const closed=new Map(); // iata -> halo count
let weather={cells:[],regulations:[],pos:0}; // the day plan's weather, refreshed each minute
let simMin=-1; // the sim day's clock in minutes, from the stream
const mmz=m=>String(Math.floor(m/60)%24).padStart(2,"0")+":"+String(m%60).padStart(2,"0")+"z";
function loadWeather(){ fetch("/eye/weather.json").then(r=>r.json()).then(w=>{ weather=w; }).catch(()=>{}); }
loadWeather(); setInterval(loadWeather, 60000);
const D=Math.PI/180;

/* view state */
let rot={lam:10*D, phi:-45*D};      // globe rotation (centre lon/lat)
let zoom=1, auto=true, flatFit=null;

function span(apts){
  let lo=180,hi=-180;
  for(const a of apts){ lo=Math.min(lo,a.lon); hi=Math.max(hi,a.lon); }
  return hi-lo;
}
function fitFlat(apts){
  let lo=[90,180],hi=[-90,-180];
  for(const a of apts){ lo[0]=Math.min(lo[0],a.lat); lo[1]=Math.min(lo[1],a.lon);
    hi[0]=Math.max(hi[0],a.lat); hi[1]=Math.max(hi[1],a.lon); }
  const mid=(lo[0]+hi[0])/2, k=Math.cos(mid*D);
  const pad=0.07, sX=(hi[1]-lo[1])*k, sY=hi[0]-lo[0];
  const s=Math.min(W*(1-2*pad)/sX,(H-60)*(1-2*pad)/sY);
  const ox=(W-sX*s)/2, oy=(H-sY*s)/2+20;
  return (lat,lon)=>[ox+(lon-lo[1])*k*s, oy+(hi[0]-lat)*s, 1];
}
/* orthographic: returns [x,y,visible] */
function projGlobe(lat,lon){
  const R=Math.min(W,H-40)*0.46*zoom;
  const phi=lat*D, lam=lon*D;
  const cosc=Math.sin(-rot.phi)*Math.sin(phi)+Math.cos(-rot.phi)*Math.cos(phi)*Math.cos(lam-rot.lam);
  const x=R*Math.cos(phi)*Math.sin(lam-rot.lam);
  const y=R*(Math.cos(-rot.phi)*Math.sin(phi)-Math.sin(-rot.phi)*Math.cos(phi)*Math.cos(lam-rot.lam));
  return [W/2+x, H/2+20-y, cosc>0?1:0];
}
const proj=(lat,lon)=> globe?projGlobe(lat,lon):flatFit(lat,lon);

let HUBS=new Set(["1G"]);
fetch("/eye/world.json").then(r=>r.json()).then(w=>{
  world=w;
  if(w.hubs&&w.hubs.length) HUBS=new Set(w.hubs);
  globe=span(w.airports)>150;
  flatFit=fitFlat(w.airports);
  /* A globe looks at where the world is. It opened on Europe, and a world
     of the United States was a few marks on its edge. The middle of the
     airports is the centre, and when 9 airports in 10 lie in a part of the
     globe, that part fills the view and the globe stays where it is. */
  if(globe&&w.airports.length){
    let X=0,Y=0,Z=0;
    for(const a of w.airports){ const p=a.lat*D,l=a.lon*D; X+=Math.cos(p)*Math.cos(l); Y+=Math.cos(p)*Math.sin(l); Z+=Math.sin(p); }
    const n=Math.hypot(X,Y,Z)||1, lat0=Math.asin(Z/n), lon0=Math.atan2(Y,X);
    const ang=w.airports.map(a=>{ const p=a.lat*D,l=a.lon*D;
      return Math.acos(Math.max(-1,Math.min(1,Math.sin(lat0)*Math.sin(p)+Math.cos(lat0)*Math.cos(p)*Math.cos(l-lon0)))); }).sort((a,b)=>a-b);
    const r90=ang[Math.floor(ang.length*0.9)];
    if(r90<1.2){ rot={lam:lon0, phi:-lat0}; auto=false; zoom=Math.max(1,Math.min(3.2,0.85/Math.sin(Math.max(r90,0.2)))); }
  }
  const lhr=w.airports.find(a=>a.iata==="LHR");
  anchor=lhr?[lhr.lat,lhr.lon]:[w.airports[0].lat,w.airports[0].lon];
  return fetch("/eye/planes.json");
}).then(r=>r.json()).then(ps=>{ for(const p of ps) planes.set(p.flight,p); connect(); });

function connect(){
  const es=new EventSource("/eye/stream");
  es.onmessage=ev=>{
    const d=JSON.parse(ev.data);
    if(d.t==="dep") planes.set(d.plane.flight,d.plane);
    else if(d.t==="arr"){ const p=planes.get(d.flight);
      if(p){ const q=proj(p.to_lat,p.to_lon); if(q[2]) blips.push({x:q[0],y:q[1],t:now()}); }
      planes.delete(d.flight); }
    else if(d.t==="pulse"){ if(pulses.length<500) pulses.push({peer:d.peer,dir:d.dir,kind:d.kind,t:now()}); }
    else if(d.t==="flow"){ if(flows.length<300) flows.push({src:d.src,dst:d.dst,kind:d.kind,t:now()}); }
    else if(d.t==="close"){ closed.set(d.airport, closed.get(d.airport)||0); renderClosed(); }
    else if(d.t==="halo"){ closed.set(d.airport, d.count); renderClosed(); }
    else if(d.t==="reopen"){ closed.delete(d.airport); renderClosed(); }
    else if(d.t==="stats"){ air.textContent=d.airborne; mvt.textContent=fmtN(d.movements);
      bkg.textContent=fmtN(d.bookings); msg.textContent=fmtN(d.messages);
      if(d.aloft!==undefined||d.sold!==undefined){ document.getElementById("money").style.display="";
        const usd=c=>"$"+Math.round((c||0)/100).toLocaleString();
        document.getElementById("aloft").textContent=usd(d.aloft); document.getElementById("sold").textContent=usd(d.sold);
        if(d.settled){ document.getElementById("settledwrap").style.display=""; document.getElementById("settled").textContent=usd(d.settled); } }
      /* live rate: the delta between two-second snapshots, lightly smoothed */
      const nowW=Date.now();
      if(prevMsgTotal!==null && nowW>prevMsgAt){
        const r=Math.max(0,(d.messages-prevMsgTotal)/((nowW-prevMsgAt)/1000));
        qpsEMA = qpsEMA===null ? r : qpsEMA*0.4+r*0.6;
        qps.textContent=qpsEMA.toFixed(0);
      }
      prevMsgTotal=d.messages; prevMsgAt=nowW;
      if(d.sim!==undefined){ simclk.textContent=d.sim; const mm=/^(\d+):(\d+)/.exec(String(d.sim)); if(mm) simMin=+mm[1]*60+ +mm[2]; }
      if(d.warp!==undefined) setWarpUI(d.warp);
      if(d.rates){ rates.clear(); for(const [p,n] of Object.entries(d.rates)) rates.set(p,n/2); }
      if(d.edges){
        /* Conversations pulse -- an AVS cycle every minute, bookings in
           bursts -- so the web remembers minutes, not seconds: a slow decay
           with fresh counts folded on top. Keys are parsed once, here, so
           the render loop never splits a string. */
        for(const v of edgesE.values()) v.w*=0.96;
        for(const [k,n] of Object.entries(d.edges)){
          let e=edgesE.get(k);
          if(!e){ const gt=k.indexOf(">"); e={w:0,a:k.slice(0,gt),b:k.slice(gt+1)}; edgesE.set(k,e); }
          e.w=Math.min(60,Math.max(e.w,n));
        }
        for(const [k,v] of edgesE) if(v.w<0.08) edgesE.delete(k);
        edgesDirty=true; settleFrames=0;
      }
      if(d.closed){ closed.clear(); for(const [a,n] of Object.entries(d.closed)) closed.set(a,n); renderClosed(); } }
  };
  es.onerror=()=>{ es.close(); setTimeout(connect,2000); };
}

function renderClosed(){
  closedEl.innerHTML=[...closed.entries()]
    .map(([a,n])=>"<div>"+esc(a)+" CLOSED · "+esc(n)+" bookings queued</div>").join("");
}

const now=()=>performance.now();
const hubPos=code=>{
  if(!world) return null;
  if(HUBS.has(code)) return anchor;
  const c=(world.carriers||[]).find(c=>c.code===code);
  return c?[c.lat,c.lon]:null;
};

document.getElementById("m-sky").onclick=()=>setMode("sky");
document.getElementById("m-net").onclick=()=>setMode("net");
document.getElementById("l-web").onclick=()=>setNetLayout("web");
document.getElementById("l-ring").onclick=()=>setNetLayout("ring");
function setMode(m){ mode=m; panel.style.display="none";
  document.getElementById("m-sky").style.color=m==="sky"?"#e8eef4":"#3d4c5c";
  document.getElementById("m-net").style.color=m==="net"?"#e8eef4":"#3d4c5c";
  document.getElementById("netmodes").style.display=m==="net"?"":"none";
  settleFrames=0;
  if(document.getElementById("legend").style.display!=="none") showLegend(); }
function setNetLayout(l){ netLayout=l; settleFrames=0;
  document.getElementById("l-web").style.color=l==="web"?"#e8eef4":"#3d4c5c";
  document.getElementById("l-ring").style.color=l==="ring"?"#e8eef4":"#3d4c5c"; }

/* net layout: the star the network actually is. Carriers on a ring ordered by
   hub longitude (the globe's geography, flattened), the switch at the centre,
   the GDS on its own short spoke. */
function layoutNet(){
  if(!world) return null;
  const cxp=W/2, cyp=(H+30)/2, R=Math.min(W,H-60)*0.40;
  const cs=[...(world.carriers||[])].sort((a,b)=>a.lon-b.lon);
  const pos=new Map();
  cs.forEach((c,i)=>{
    const a=-Math.PI/2 + i/cs.length*2*Math.PI;
    pos.set(c.code,[cxp+R*Math.cos(a), cyp+R*Math.sin(a)]);
  });
  pos.set("1X",[cxp,cyp]);
  const hubs=[...HUBS];
  hubs.forEach((h,i)=>{
    const a=Math.PI/2 + (i-(hubs.length-1)/2)*0.5;
    pos.set(h,[cxp+R*0.45*Math.cos(a), cyp+R*0.45*Math.sin(a)]);
  });
  return pos;
}

/* interaction: drag to rotate the globe (pan does nothing flat), wheel zooms, click selects */
let drag=null;
cv.addEventListener("mousedown",e=>{ drag={x:e.clientX,y:e.clientY,moved:false}; cv.classList.add("drag"); });
addEventListener("mousemove",e=>{
  if(!drag) return;
  const dx=e.clientX-drag.x, dy=e.clientY-drag.y;
  if(Math.abs(dx)+Math.abs(dy)>3) drag.moved=true;
  if(mode==="net"){ netPanX+=dx; netPanY+=dy; }
  else if(globe){ auto=false;
    rot.lam-=dx/(140*zoom); rot.phi+=dy/(140*zoom);
    rot.phi=Math.max(-1.4,Math.min(1.4,rot.phi)); }
  drag.x=e.clientX; drag.y=e.clientY;
});
addEventListener("mouseup",e=>{
  cv.classList.remove("drag");
  if(drag&&!drag.moved) pick(e.clientX,e.clientY);
  drag=null;
});
cv.addEventListener("wheel",e=>{ e.preventDefault(); auto=false;
  if(mode==="net"){
    const f=e.deltaY<0?1.12:0.9;
    const nz=Math.max(.4,Math.min(8,netZoom*f)), r=nz/netZoom;
    // zoom about the cursor, so the point under it stays put
    netPanX=e.clientX-(e.clientX-netPanX)*r;
    netPanY=e.clientY-(e.clientY-netPanY)*r;
    netZoom=nz;
    return;
  }
  zoom=Math.max(.6,Math.min(6,zoom*(e.deltaY<0?1.12:0.9))); },{passive:false});

function planeAt(x,y){
  const nowMs=Date.now()-pausedMs;
  let best=null,bd=11*11;
  for(const p of planes.values()){
    if(p._dep===undefined){ p._dep=Date.parse(p.departed); p._arr=Date.parse(p.arriving); }
    const dep=p._dep, arr=p._arr;
    let f=(nowMs-dep)/Math.max(1,arr-dep); f=Math.max(0,Math.min(1,f));
    const lat=p.from_lat+(p.to_lat-p.from_lat)*f, lon=p.from_lon+(p.to_lon-p.from_lon)*f;
    const q=proj(lat,lon); if(!q[2]) continue;
    const d=(q[0]-x)**2+(q[1]-y)**2;
    if(d<bd){ bd=d; best=p; }
  }
  return best;
}
const hhmm=m=>{ m=((m%1440)+1440)%1440; return String(Math.floor(m/60)).padStart(2,"0")+":"+String(m%60).padStart(2,"0"); };
const tclock=t=>{ if(!t) return ""; const d=new Date(t); return isNaN(d)?"":esc(String(d.getUTCHours()).padStart(2,"0"))+":"+esc(String(d.getUTCMinutes()).padStart(2,"0"))+"z"; };
const kg=n=>Number(n||0).toLocaleString()+" kg";
` + ui.SafeJS + `
async function showFlight(p){
  const head="<b>"+esc(p.flight)+"</b><div class='sub'>"+esc(p.reg)+" · "+esc(p.from)+" → "+esc(p.to)+
    (p.diverted?" · <span style='color:#e0b93c'>DIVERTED</span>":"")+"</div>";
  panel.innerHTML=head+"<div class='sub'>asking the carrier…</div>";
  panel.style.display="block";
  let recs=[], dcs=null, fl=null;
  try{ const d=await fetch("/eye/flight/"+p.flight+"?from="+encodeURIComponent(p.from)).then(r=>r.json()); recs=d.records||[]; dcs=d.dcs||null; fl=d.flight||null; }catch(e){}
  const cc=p.flight.slice(0,2);
  let html=head;
  // -- the schedule, and what the day recorded
  if(fl){
    html+="<h4>schedule</h4><div class='row'>STD "+hhmm(fl.dep_min)+" → STA "+hhmm(fl.arr_min)+" · block "+Math.floor(fl.block_min/60)+"h"+String(fl.block_min%60).padStart(2,"0")+" · "+esc(fl.km.toLocaleString())+" km</div>"+
      "<div class='row'>"+esc(fl.equipment)+(dcs&&dcs.version?" "+esc(dcs.version):"")+" · "+esc(fl.seats)+" seats"+(fl.tail?" · "+esc(fl.tail):"")+(dcs&&dcs.crew?" · crew "+esc(dcs.crew):"")+"</div>"+
      (fl.marketing?"<div class='row'>sold as "+esc(fl.marketing)+esc((fl.marketing_number||"").replace(/^0+/,""))+", operated by "+esc(cc)+"</div>":"");
    const a=fl.actual;
    if(a){
      const codes=[["carrier",a.carrier],["weather",a.weather],["NAS",a.nas],["security",a.security],["late aircraft",a.late_aircraft]].filter(x=>x[1]).map(x=>x[0]+" "+x[1]+"m");
      html+="<h4>recorded</h4><div class='row'>"+(a.cancelled?"<span style='color:#e08a8a'>cancelled</span>"+(a.cancel_code?" ("+({A:"carrier",B:"weather",C:"NAS",D:"security"}[a.cancel_code]||esc(a.cancel_code))+")":"")
        :"departed "+(a.dep_delay>0?"+"+esc(a.dep_delay)+"m":a.dep_delay<0?esc(a.dep_delay)+"m":"on time")+" · arrived "+(a.arr_delay>0?"+"+esc(a.arr_delay)+"m":a.arr_delay<0?esc(a.arr_delay)+"m":"on time"))+
        (a.diverted?" · <span style='color:#e0b93c'>diverted"+(a.diverted_to?" to "+esc(a.diverted_to):"")+"</span>":"")+"</div>"+
        (codes.length?"<div class='sub' style='margin:0'>delay attributed: "+esc(codes.join(", "))+"</div>":"");
    }
  }
  // -- departure control
  if(dcs){
    const c=dcs.counts;
    html+="<h4>departure control · <a href='/node/"+esc(cc)+"/' target='_blank' style='color:#5fd38d'>"+esc(cc)+" board</a></h4>";
    html+="<div class='row'>"+(dcs.cancelled?"<span style='color:#e08a8a'>cancelled</span>"+(dcs.cancel_reason?" · "+esc(dcs.cancel_reason):""):esc(dcs.state.replace("_"," ")))+
      " · opened "+tclock(dcs.opened_at)+(dcs.checkin_closed_at?" · check-in closed "+tclock(dcs.checkin_closed_at):"")+(dcs.closed_at?" · closed "+tclock(dcs.closed_at):"")+"</div>";
    html+="<div class='row'>PNL "+esc(dcs.parts)+" part"+(dcs.parts==1?"":"s")+(dcs.complete?"":" (incomplete)")+" · "+esc(dcs.adls)+" ADL"+(dcs.adls==1?"":"s")+" · "+esc(dcs.total)+" names</div>";
    html+="<div class='row'>"+(c.listed?esc(c.listed)+" listed · ":"")+esc(c.accepted)+" accepted · "+esc(c.boarded)+" boarded"+
      (c.standby?" · "+esc(c.standby)+" standby":"")+(c.noshow?" · "+esc(c.noshow)+" no-show":"")+(c.offloaded?" · "+esc(c.offloaded)+" offloaded":"")+"</div>";
    html+="<div class='row'>"+esc(c.bags)+" bags "+kg(c.bag_kilos)+(dcs.infants?" · "+esc(dcs.infants)+" inf":"")+(dcs.children?" · "+esc(dcs.children)+" chd":"")+
      (dcs.inbound?" · "+esc(dcs.inbound)+" connecting in":"")+(dcs.onward?" · "+esc(dcs.onward)+" onward":"")+"</div>";
    if(dcs.cabins&&dcs.cabins.length) html+=dcs.cabins.map(k=>"<div class='row'>"+esc(k.compartment)+" · "+esc(k.seats)+" seats · "+esc(k.listed)+" listed · "+esc(k.flying)+" holding seats · rows "+esc(k.rows)+"</div>").join("");
    if(dcs.ssrs) html+="<div class='row'>SSR "+Object.entries(dcs.ssrs).sort((a,b)=>b[1]-a[1]).map(([k,v])=>esc(k)+" "+esc(v)).join(" · ")+"</div>";
    if(dcs.alert_list&&dcs.alert_list.length) html+=dcs.alert_list.slice(0,6).map(a=>"<div class='row' style='color:#e0b93c'>⚠ "+esc(a.code)+" "+esc(a.detail)+"</div>").join("");
    const L=dcs.load;
    if(L){
      html+="<h4>load</h4><div class='row'>"+esc(L.adults)+"/"+esc(L.children)+"/"+esc(L.infants)+" pax "+kg(L.pax_weight)+
        (L.by_compartment?" ("+Object.entries(L.by_compartment).map(([k,v])=>esc(k)+esc(v)).join(" "):"")+") · bags "+kg(L.bag_kilos)+" · cargo "+kg(L.cargo)+" · mail "+kg(L.mail)+"</div>"+
        "<div class='row'>DOW "+kg(L.dow)+" · traffic "+kg(L.traffic_load)+" · ZFW "+kg(L.zfw)+"</div>"+
        "<div class='row'>fuel "+kg(L.takeoff_fuel)+" (trip "+kg(L.trip_fuel)+") · TOW "+kg(L.tow)+" · LAW "+kg(L.law)+"</div>"+
        (L.holds?"<div class='row'>holds "+Object.entries(L.holds).map(([k,v])=>esc(k)+" "+esc(v)).join(" · ")+(L.ulds?" · "+esc(L.ulds.filter(u=>u.id).length)+" ULDs":"")+"</div>":"");
      if(dcs.bags){ const b=dcs.bags; html+="<div class='row'>bags at the door: "+esc(b.loaded)+" loaded"+((b.unaccompanied||[]).length?" · <span style='color:#e0b93c'>"+esc(b.unaccompanied.length)+" unaccompanied, pulled</span>":"")+((b.not_loaded||[]).length?" · "+esc(b.not_loaded.length)+" short-shipped, to follow":"")+"</div>"; }
      if(dcs.substituted) html+="<div class='row' style='color:#e0b93c'>aircraft substituted: "+esc(dcs.substituted)+"</div>";
      if(dcs.retimed) html+="<div class='row' style='color:#e0b93c'>retimed: "+esc(dcs.retimed)+"</div>";
      if(dcs.rushed) html+="<div class='row'>bags: "+esc(dcs.rushed)+"</div>";
      if(dcs.traced) html+="<div class='row'>tracing: "+esc(dcs.traced)+"</div>";
      if(dcs.slot) html+="<div class='row'>slot: "+esc(dcs.slot)+"</div>";
      if(dcs.delay) html+="<div class='row'>delay: "+esc(dcs.delay)+"</div>";
      if(dcs.crew_duty) html+="<div class='row'>crew: "+esc(dcs.crew_duty)+"</div>";
      if(dcs.apis) html+="<div class='row'>advance passenger information: "+esc(dcs.apis)+" travellers sent to the border agency at the door</div>";
      if(dcs.pnrgov) html+="<div class='row'>PNR push: "+esc(dcs.pnrgov)+" records to the state's passenger information unit</div>";
      if(dcs.loadsheet) html+="<div class='row'><a class='tog' data-do='toggle'>loadsheet</a></div><pre style='display:none'>"+esc(dcs.loadsheet)+"</pre>";
    }
    const o=dcs.ops;
    if(o&&(o.callsign||o.flight_plan||o.ats)){
      html+="<h4>operations</h4><div class='row'>"+esc(o.callsign||"")+(o.icao_type?" · "+esc(o.icao_type):"")+(o.aftn?" · "+esc(o.aftn):"")+"</div>"+
        "<div class='row'>flight plan "+(o.flight_plan?"filed":"not filed")+(o.ats?" · from ATS: "+Object.entries(o.ats).map(([k,v])=>esc(k)+(v>1?" ×"+esc(v):"")).join(", "):" · nothing from ATS yet")+"</div>";
    }
    if(dcs.passengers&&dcs.passengers.length){
      html+="<h4>manifest · "+esc(dcs.total)+" names</h4>";
      html+=dcs.passengers.slice(0,40).map(x=>"<div class='pax'><i>"+esc(x.name).padEnd(22).slice(0,22)+"</i> "+esc(x.class)+" "+esc((x.seat||"—").padEnd(4))+" "+
        esc(x.status.padEnd(9))+(x.sequence?" #"+esc(String(x.sequence).padStart(3)):"     ")+(x.bags?" "+esc(x.bags)+"bag"+(x.bags>1?"s":""):"")+
        (x.coupon?" <span title='the status of the coupon for this flight: O open, C checked in, L lifted (through the gate), F flown, A under another carrier&#39;s airport control, E exchanged, R refunded'>cpn "+esc(x.coupon)+"</span>":"")+(x.category?" "+esc(x.category):"")+(x.ssrs?" "+esc(x.ssrs):"")+(x.inbound?" ex "+esc(x.inbound):"")+(x.onward?" → "+esc(x.onward):"")+(x.reason?" ("+esc(x.reason)+")":"")+"</div>").join("");
      if(dcs.total>40) html+="<div class='sub'>… and "+(dcs.total-40)+" more on the <a href='/node/"+esc(cc)+"/' target='_blank' style='color:#5fd38d'>departures board</a></div>";
    }
  } else {
    html+="<div class='sub' style='margin-top:6px'>"+(fl?"not under departure control here":"not a scheduled flight in this world")+"</div>";
  }
  // -- the bookings behind the names
  html+="<h4>bookings</h4>";
  const fated=recs.filter(r=>r.queue);
  if(fated.length){
    const rebooked=fated.filter(r=>!r.waiting&&/rebooked/.test(r.queue)).length, waiting=fated.filter(r=>r.waiting).length, other=fated.length-rebooked-waiting;
    const wasCancelled=!!(fl&&fl.actual&&fl.actual.cancelled)||!!(dcs&&dcs.cancelled);
    html+="<div class='row' style='color:#e0b93c'>"+(wasCancelled?"after the cancellation: ":"worked from a queue: ")+esc(rebooked)+" rebooked"+(waiting?" · "+esc(waiting)+" still on the queue for a person":"")+(other?" · "+other+" worked otherwise":"")+"</div>";
  }
  html+=recs.length? "<div class='sub' style='margin:0 0 2px'>"+esc(recs.length)+" records</div>"+recs.slice(0,14).map(r=>
    "<div class='sub' style='margin:1px 0'><a href='/node/"+esc(r.gds)+"/' target='_blank' style='color:#5fd38d'>"+esc(r.locator)+
    "</a> "+esc(r.surname)+(r.party>1?" ×"+esc(r.party):"")+" · "+esc(r.status)+" · "+esc(r.gds)+(r.fare?" · "+esc(r.fare):"")+
    (r.queue?"<div style='margin-left:12px;color:"+(r.waiting?"#e08a8a":"#e0b93c")+"'>"+(r.waiting?"waiting: ":"")+esc(r.queue)+"</div>":"")+"</div>").join("")
    : "<div class='sub'>no bookings held on this flight</div>";
  panel.innerHTML=html;
}
function pick(x,y){
  if(!world) return;
  if(mode==="net"){ pickNode(x,y); return; }
  const pl=planeAt(x,y);
  if(pl){ showFlight(pl); return; }
  let best=null,bd=12*12;
  for(const a of world.airports){
    const p=proj(a.lat,a.lon); if(!p[2]) continue;
    const d=(p[0]-x)**2+(p[1]-y)**2;
    if(d<bd){ bd=d; best=a; }
  }
  if(!best){ panel.style.display="none"; return; }
  const isClosed=closed.has(best.iata);
  panel.innerHTML="<b>"+esc(best.iata)+"</b><div class='sub'>"+esc(best.n)+" daily flight movements"+
    (isClosed?" · <span style='color:#e05a5a'>CLOSED</span>":"")+"</div>"+
    "<button class='"+(isClosed?"":"close")+"' data-do='chaos' data-action='"+(isClosed?"reopen":"close")+"' data-airport='"+esc(best.iata)+"'>"+
    (isClosed?"REOPEN "+esc(best.iata):"CLOSE "+esc(best.iata))+"</button>";
  panel.style.display="block";
}
function pickNode(x,y){
  if(!netPos) return;
  x=(x-netPanX)/netZoom; y=(y-netPanY)/netZoom;
  let best=null,bd=14*14;
  for(const [code,p] of netPos){
    const d=(p[0]-x)**2+(p[1]-y)**2;
    if(d<bd){ bd=d; best=code; }
  }
  if(!best){ panel.style.display="none"; return; }
  const c=(world.carriers||[]).find(c=>c.code===best);
  const name=best==="1X"?"the switch":HUBS.has(best)?best+" · gds":best;
  const rate=(rates.get(best)||0).toFixed(1);
  const consoleHref=best==="1X"?"/switch/":"/node/"+best+"/";
  panel.innerHTML="<b>"+esc(name)+"</b><div class='sub'>"+esc(rate)+" msg/s on this link</div>"+
    "<a href='"+weblink(consoleHref)+"' target='_blank' style='color:#5fd38d;pointer-events:auto'>open console →</a> · "+
    "<a href='/fleet' target='_blank' style='color:#3d4c5c;pointer-events:auto'>fleet</a>";
  panel.style.display="block";
}
/* The legend's cross, the loadsheet's switch and the button of an airport
   have what they do in data attributes, and 1 listener calls it: the page
   has no script in its markup. */
document.addEventListener("click",e=>{ const t=e.target.closest("[data-do]"); if(!t) return; const d=t.dataset;
  if(d.do==="hidelegend") hideLegend();
  if(d.do==="toggle"){ const x=t.parentNode.nextSibling; x.style.display=x.style.display==="none"?"block":"none"; }
  if(d.do==="chaos") window.chaos(d.action,d.airport); });
window.chaos=(action,iata)=>{
  fetch("/eye/chaos",{method:"POST",headers:{"content-type":"application/json"},
    body:JSON.stringify({action,airport:iata})}).then(()=>{ panel.style.display="none"; });
};

let drawNet=null;
function draw(){
  requestAnimationFrame(draw);
  if(!world) return;
  cx.clearRect(0,0,W,H);
  const t=now();
  if(mode==="net"&&drawNet){ drawNet(t); return; }
  if(globe&&auto) rot.lam+=0.00035;

  /* the ocean disc, then the shore */
  if(globe){
    const R=Math.min(W,H-40)*0.46*zoom;
    const g=cx.createRadialGradient(W/2-R*0.3,H/2-R*0.3,R*0.1,W/2,H/2+20,R);
    g.addColorStop(0,"#0a1220"); g.addColorStop(1,"#060b12");
    cx.fillStyle=g; cx.beginPath(); cx.arc(W/2,H/2+20,R,0,7); cx.fill();
    cx.strokeStyle="#1a2634"; cx.lineWidth=1.2;
    cx.beginPath(); cx.arc(W/2,H/2+20,R,0,7); cx.stroke();
  }
  if(land){
    cx.strokeStyle=globe?"#2c3f52":"#22323f"; cx.lineWidth=1;
    for(const line of land){
      cx.beginPath(); let pen=false;
      for(const [lon,lat] of line){
        const p=proj(lat,lon);
        if(p[2]){ pen?cx.lineTo(p[0],p[1]):cx.moveTo(p[0],p[1]); pen=true; } else pen=false;
      }
      cx.stroke();
    }
  }
  cx.strokeStyle="#101820"; cx.lineWidth=1;
  for(let lon=-180;lon<180;lon+=15){
    cx.beginPath(); let pen=false;
    for(let lat=-85;lat<=85;lat+=3){
      const p=proj(lat,lon);
      if(p[2]){ pen?cx.lineTo(p[0],p[1]):cx.moveTo(p[0],p[1]); pen=true; } else pen=false;
    } cx.stroke();
  }
  for(let lat=-75;lat<=75;lat+=15){
    cx.beginPath(); let pen=false;
    for(let lon=-180;lon<=180;lon+=3){
      const p=proj(lat,lon);
      if(p[2]){ pen?cx.lineTo(p[0],p[1]):cx.moveTo(p[0],p[1]); pen=true; } else pen=false;
    } cx.stroke();
  }

  /* airports: density draws the continents */
  for(const a of world.airports){
    const p=proj(a.lat,a.lon); if(!p[2]) continue;
    const r=Math.min(3.5,0.8+Math.log1p(a.n)/2.6);
    cx.fillStyle="#26364a"; cx.beginPath(); cx.arc(p[0],p[1],r,0,7); cx.fill();
    if(a.n>140&&zoom>0.9){ cx.fillStyle="#4a5b6d"; cx.font="10px ui-monospace"; cx.fillText(a.iata,p[0]+5,p[1]+3); }
  }

  /* weather: the day plan's cells in force now, and the airports they regulate */
  if(globe&&weather.cells){
    const pos=simMin>=0?simMin:weather.pos;
    for(const c of weather.cells){
      const active=pos>=c.start&&pos<c.end, soon=!active&&pos<c.start&&c.start-pos<180;
      if(!active&&!soon) continue;
      const p=proj(c.lat,c.lon); if(!p[2]) continue;
      const q=proj(c.lat+c.radius_km/111,c.lon); const r=Math.max(8,Math.hypot(q[0]-p[0],q[1]-p[1]));
      cx.fillStyle=active?"rgba(120,150,200,.13)":"rgba(120,150,200,.05)";
      cx.beginPath(); cx.arc(p[0],p[1],r,0,7); cx.fill();
      cx.strokeStyle=active?"rgba(140,170,220,.55)":"rgba(140,170,220,.25)"; cx.lineWidth=1; cx.setLineDash([4,4]);
      cx.beginPath(); cx.arc(p[0],p[1],r,0,7); cx.stroke(); cx.setLineDash([]);
      cx.fillStyle="rgba(160,185,225,.9)"; cx.font="11px ui-monospace";
      cx.fillText("WX "+c.name+" · arrivals ×"+c.factor.toFixed(2)+(active?"":" from "+mmz(c.start)), p[0]-r*0.7, p[1]-r-6);
    }
  }

  /* closed airports: pulsing rings sized by their queue halo */
  for(const [iata,n] of closed){
    const a=world.airports.find(x=>x.iata===iata); if(!a) continue;
    const p=proj(a.lat,a.lon); if(!p[2]) continue;
    const base=6+Math.min(34,Math.log1p(n)*6), pulse=1+0.12*Math.sin(t/300);
    cx.strokeStyle="rgba(224,90,90,.8)"; cx.lineWidth=1.6;
    cx.beginPath(); cx.arc(p[0],p[1],base*pulse,0,7); cx.stroke();
    cx.strokeStyle="rgba(224,90,90,.25)";
    cx.beginPath(); cx.arc(p[0],p[1],base*pulse+7,0,7); cx.stroke();
    cx.fillStyle="#e05a5a"; cx.font="11px ui-monospace";
    cx.fillText(iata+" ✕ "+n, p[0]+base+10, p[1]+4);
  }

  /* message pulses along hub -> anchor */
  for(let i=pulses.length-1;i>=0;i--){
    const q=pulses[i], f=(t-q.t)/900;
    if(f>=1){ pulses.splice(i,1); continue; }
    const hp=hubPos(q.peer); if(!hp) continue;
    const from=q.dir==="in"?hp:anchor, to=q.dir==="in"?anchor:hp;
    const lat=from[0]+(to[0]-from[0])*f, lon=from[1]+(to[1]-from[1])*f;
    const p=proj(lat,lon); if(!p[2]) continue;
    cx.fillStyle=q.kind==="MVT"?"rgba(224,185,60,.8)":
      (q.kind==="ASM"||q.kind==="SSM")?"rgba(224,90,90,.9)":"rgba(95,211,141,.8)";
    cx.beginPath(); cx.arc(p[0],p[1],1.6,0,7); cx.fill();
  }

  /* landing blips */
  for(let i=blips.length-1;i>=0;i--){
    const b=blips[i], f=(t-b.t)/1200;
    if(f>=1){ blips.splice(i,1); continue; }
    cx.strokeStyle="rgba(232,238,244,"+(1-f)*.7+")";
    cx.beginPath(); cx.arc(b.x,b.y,3+f*14,0,7); cx.stroke();
  }

  /* aircraft. While the day is paused, sim time stands still but wall time
     does not: the pause accumulates, and on resume every airborne plane's
     schedule slides forward by exactly the time the world stood still. */
  const wallNow=Date.now();
  if(lastFrameW && simWarp===0) pausedMs+=wallNow-lastFrameW;
  lastFrameW=wallNow;
  const nowMs=wallNow-pausedMs;
  for(const p of planes.values()){
    if(p._dep===undefined){ p._dep=Date.parse(p.departed); p._arr=Date.parse(p.arriving); }
    const dep=p._dep, arr=p._arr;
    let f=(nowMs-dep)/Math.max(1,arr-dep); f=Math.max(0,Math.min(1,f));
    const lat=p.from_lat+(p.to_lat-p.from_lat)*f, lon=p.from_lon+(p.to_lon-p.from_lon)*f;
    const q=proj(lat,lon); if(!q[2]) continue;
    const q2=proj(p.to_lat,p.to_lon);
    const ang=q2[2]?Math.atan2(q2[1]-q[1],q2[0]-q[0]):0;
    const back=proj(p.from_lat+(lat-p.from_lat)*0.72, p.from_lon+(lon-p.from_lon)*0.72);
    if(back[2]){ cx.strokeStyle="rgba(232,238,244,.12)";
      cx.beginPath(); cx.moveTo(back[0],back[1]); cx.lineTo(q[0],q[1]); cx.stroke(); }
    cx.save(); cx.translate(q[0],q[1]); cx.rotate(ang);
    cx.fillStyle=p.diverted?"#e0b93c":"#e8eef4"; cx.beginPath();
    cx.moveTo(4,0); cx.lineTo(-3,2.4); cx.lineTo(-1.4,0); cx.lineTo(-3,-2.4); cx.closePath(); cx.fill();
    cx.restore();
  }
}
/* --- the logical web ---------------------------------------------------
   Nodes are systems that converse: the GDS and the carriers. The switch is
   plumbing and never appears. Edge weight is the smoothed conversation rate;
   the dots riding the edges are sampled real conversations. Two layouts of
   the same graph: a force-directed sprawl, and a ring with chords. */

function ringPositions(){
  const cxp=W/2, cyp=(H+30)/2, R=Math.min(W,H-60)*0.40;
  const cs=[...(world.carriers||[])].sort((a,b)=>a.lon-b.lon);
  const pos=new Map();
  cs.forEach((c,i)=>{
    const a=-Math.PI/2 + i/cs.length*2*Math.PI;
    pos.set(c.code,[cxp+R*Math.cos(a), cyp+R*Math.sin(a)]);
  });
  const hubs=[...HUBS];
  hubs.forEach((h,i)=>{
    const a=(i/Math.max(1,hubs.length))*2*Math.PI;
    pos.set(h,[cxp+40*Math.cos(a), cyp+40*Math.sin(a)]);
  });
  return pos;
}

function seedPhys(){
  const ring=ringPositions();
  for(const [code,p] of ring){
    if(!phys.has(code)) phys.set(code,{x:p[0]+(Math.random()-.5)*40,y:p[1]+(Math.random()-.5)*40,vx:0,vy:0});
  }
  physSeeded=true;
}

/* The web's cast is recomputed only when the edges change (every stats
   tick at most), never per frame: membership, the active array, the degree
   count and the parked ring are all cached. The physics itself cools -- once
   the sprawl stops moving it stops being simulated, and fresh conversations
   reheat it. This page once split three thousand edge keys per node per
   frame; a full net view now costs a settled layout almost nothing. */
let webCache=null;
function rebuildWeb(){
  const cxp=W/2, cyp=(H+30)/2;
  const inWeb=new Set(HUBS);
  const deg=new Map();
  for(const e of edgesE.values()){
    inWeb.add(e.a); inWeb.add(e.b);
    deg.set(e.a,(deg.get(e.a)||0)+1);
    deg.set(e.b,(deg.get(e.b)||0)+1);
  }
  const active=[...phys.entries()].filter(([c])=>inWeb.has(c));
  const parked=new Map();
  const all=(world.carriers||[]).filter(c=>!inWeb.has(c.code)).sort((a,b)=>a.lon-b.lon);
  const R=Math.min(W,H-60)*0.47;
  all.forEach((c,i)=>{
    const a=-Math.PI/2 + i/Math.max(1,all.length)*2*Math.PI;
    parked.set(c.code,[cxp+R*Math.cos(a), cyp+R*Math.sin(a)]);
  });
  webCache={inWeb,deg,active,parked};
  edgesDirty=false;
}

function stepPhys(){
  if(!physSeeded) seedPhys();
  if(edgesDirty||!webCache) rebuildWeb();
  const {inWeb,active,parked}=webCache;
  const cxp=W/2, cyp=(H+30)/2;
  // Cooled? Serve the settled layout without simulating anything.
  const settled = settleFrames>30;
  if(!settled){
  const K=2100;
  let maxV=0;
  for(let it=0;it<2;it++){
    // repulsion
    for(let i=0;i<active.length;i++){
      const a=active[i][1];
      for(let j=i+1;j<active.length;j++){
        const b=active[j][1];
        let dx=a.x-b.x, dy=a.y-b.y;
        let d2=dx*dx+dy*dy; if(d2<25) d2=25;
        if(d2>90000) continue; // beyond 300px repulsion is noise
        const f=K/d2, d=Math.sqrt(d2);
        dx/=d; dy/=d;
        a.vx+=dx*f; a.vy+=dy*f; b.vx-=dx*f; b.vy-=dy*f;
      }
    }
    // springs along conversations, stronger for louder ones
    for(const e of edgesE.values()){
      const a=phys.get(e.a), b=phys.get(e.b);
      if(!a||!b) continue;
      const hub=HUBS.has(e.a)||HUBS.has(e.b);
      const dx=b.x-a.x, dy=b.y-a.y, d=Math.max(1,Math.hypot(dx,dy));
      const rest=hub?170:80-Math.min(40,Math.log1p(e.w)*12);
      // A GDS holds a spring to nearly every carrier; unnormalised, five
      // hundred springs crush the web into a star. Hub springs are softened
      // so the carrier-to-carrier springs get to shape the clusters.
      let f=(d-rest)*0.004*Math.min(3,0.5+Math.log1p(e.w));
      if(hub) f*=0.18;
      a.vx+=dx/d*f; a.vy+=dy/d*f; b.vx-=dx/d*f; b.vy-=dy/d*f;
    }
    // gravity, heavier for the hubs so the web hangs off them
    for(const [code,a] of active){
      const g=HUBS.has(code)?0.05:0.02;
      a.vx+=(cxp-a.x)*g; a.vy+=(cyp-a.y)*g;
      a.vx*=0.66; a.vy*=0.66;
      a.x+=a.vx; a.y+=a.vy;
      const v=Math.abs(a.vx)+Math.abs(a.vy);
      if(v>maxV) maxV=v;
    }
  }
  if(maxV<0.06) settleFrames++; else settleFrames=0;
  }
  const pos=new Map(parked);
  for(const [code,a] of phys){ if(inWeb.has(code)) pos.set(code,[a.x,a.y]); }
  return pos;
}

function edgePoint(p1,p2,f,curved){
  if(!curved){ return [p1[0]+(p2[0]-p1[0])*f, p1[1]+(p2[1]-p1[1])*f]; }
  const cxp=W/2, cyp=(H+30)/2;
  const mx=(p1[0]+p2[0])/2, my=(p1[1]+p2[1])/2;
  const qx=mx+(cxp-mx)*0.5, qy=my+(cyp-my)*0.5; // pull chords toward centre
  const u=1-f;
  return [u*u*p1[0]+2*u*f*qx+f*f*p2[0], u*u*p1[1]+2*u*f*qy+f*f*p2[1]];
}

const kindColor=k=> k==="MVT"||k==="MVA"||k==="DIV" ? "rgba(224,185,60," :
  k==="ACARS" ? "rgba(127,208,255," : k==="ATS"||k==="AFTN" ? "rgba(255,210,127," :
  k==="ASM"||k==="SSM" ? "rgba(224,90,90," :
  k==="AVS" ? "rgba(95,150,190," : "rgba(95,211,141,";

drawNet=function(t){
  const curved = netLayout==="ring";
  netPos = curved ? ringPositions() : stepPhys();
  cx.save();
  cx.translate(netPanX,netPanY);
  cx.scale(netZoom,netZoom);

  /* edges: the conversations. Everyone talks to the GDS -- that is the known
     truth, drawn as faint wallpaper; the ink goes to the carrier-to-carrier
     web, which is the part worth reading. */
  for(const e of edgesE.values()){
    const p1=netPos.get(e.a), p2=netPos.get(e.b);
    if(!p1||!p2) continue;
    const hub=HUBS.has(e.a)||HUBS.has(e.b);
    let al=Math.min(.5,.04+Math.log1p(e.w)*.09);
    let wd=Math.min(3,.3+Math.log1p(e.w)*.55);
    if(hub){ al*=0.22; wd=Math.min(wd,0.8); }
    else { al=Math.min(.8,al*1.9); }
    cx.strokeStyle=hub?"rgba(95,120,150,"+al+")":"rgba(130,175,215,"+al+")";
    cx.lineWidth=wd;
    cx.beginPath();
    if(curved){
      const cxp=W/2, cyp=(H+30)/2;
      const mx=(p1[0]+p2[0])/2, my=(p1[1]+p2[1])/2;
      cx.moveTo(p1[0],p1[1]);
      cx.quadraticCurveTo(mx+(cxp-mx)*0.5, my+(cyp-my)*0.5, p2[0],p2[1]);
    } else {
      cx.moveTo(p1[0],p1[1]); cx.lineTo(p2[0],p2[1]);
    }
    cx.stroke();
  }

  /* sampled conversations riding their edges */
  for(let i=flows.length-1;i>=0;i--){
    const q=flows[i], f=(t-q.t)/800;
    if(f>=1){ flows.splice(i,1); continue; }
    const p1=netPos.get(q.src), p2=netPos.get(q.dst);
    if(!p1||!p2) continue;
    const p=edgePoint(p1,p2,f,curved);
    cx.fillStyle=kindColor(q.kind)+".9)";
    cx.beginPath(); cx.arc(p[0],p[1],1.9,0,7); cx.fill();
  }

  /* nodes: sized by how many conversations they hold */
  const degs=(webCache&&webCache.deg)||new Map();
  for(const [code,p] of netPos){
    if(HUBS.has(code)) continue;
    const deg=degs.get(code)||0, r=1.4+Math.min(6,Math.log1p(deg)*1.7);
    const rate=rates.get(code)||0;
    cx.fillStyle=rate>0.5?"#5b7a95":"#3a4d63";
    cx.beginPath(); cx.arc(p[0],p[1],r,0,7); cx.fill();
    if(deg>2||rate>3){
      cx.fillStyle="#7d93aa"; cx.font="10px ui-monospace";
      cx.fillText(code,p[0]+r+3,p[1]+3);
    }
  }
  for(const code of HUBS){
    const g=netPos.get(code);
    if(!g) continue;
    cx.fillStyle="#5fd38d"; cx.beginPath(); cx.arc(g[0],g[1],8,0,7); cx.fill();
    cx.strokeStyle="rgba(95,211,141,.5)"; cx.lineWidth=1.4;
    cx.beginPath(); cx.arc(g[0],g[1],12+2*Math.sin(t/400),0,7); cx.stroke();
    cx.fillStyle="#9fb4c8"; cx.font="11px ui-monospace";
    cx.fillText(code+" · gds",g[0]+16,g[1]+4);
  }
  cx.restore();
};
draw();
</script>
`
