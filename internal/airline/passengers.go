package airline

import (
	"fmt"
	"net/http"
	"strings"
)

// Passengers is the optional part of World that shows what became of the
// passengers of a carrier's cancelled flights: who has another way to
// travel, of what kind, and who is still on the cancelled flight.
type Passengers interface {
	// Reaccommodation is the carrier's cancelled flights of the day with
	// the count of each, or with a flight named that flight and each of
	// its bookings.
	Reaccommodation(carrier, flight, board string) (any, bool)
}

func (s *Server) reaccommodation(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	code := strings.ToUpper(r.PathValue("carrier"))
	p, ok := s.view().(Passengers)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world moves no passengers"))
		return
	}
	flight, board := r.URL.Query().Get("flight"), r.URL.Query().Get("board")
	v, ok := p.Reaccommodation(code, flight, board)
	if !ok {
		if flight != "" {
			fail(w, http.StatusNotFound, fmt.Errorf("%s from %s is not a cancelled flight of %s today", flight, board, code))
			return
		}
		fail(w, http.StatusNotFound, fmt.Errorf("%s moves no passengers here", code))
		return
	}
	writeJSON(w, v)
}

// passengersHTML is the carrier page's line for the passengers who did
// not come, and its list of the day's cancelled flights. The list is
// hidden while the day has none.
const passengersHTML = `<section class="wide" id="nssec"><h2>Passengers who did not come <span id="nsn" class="n muted"></span></h2>
<div id="nsline" class="muted" style="margin:0 0 8px;font-size:12px"></div></section>
<section class="wide" id="paxsec" hidden><h2>Cancelled flights: where the passengers went <span id="paxn" class="n muted"></span></h2>
<div id="paxtold" class="muted" style="margin:0 0 8px;font-size:12px"></div>
<div class="scroll"><table><thead><tr><th>flight</th><th>sector</th><th>STD</th><th>in our own book</th><th title="passengers that no pass has come to yet: they are on the flight still, and on a flight that was put back they fly on it. On the flight, moved, left and with the money back add up to the passengers in our own book">on the flight</th><th>moved</th><th>how</th><th title="bookings whose tickets were reissued for the flights that they now hold">tickets reissued</th><th title="passengers still on the cancelled flight: they have no seat under the policy">left</th><th title="passengers whom a notice reached, and those of them who were told before they left home">told</th><th title="what the bookings with a new flight answered: at once when they were told, and at the airport when they were not">answers</th><th title="passengers with a new flight who were not told, and have not been to the airport yet: they hold the new seats">to answer</th><th title="passengers who asked for the money back: their fares for the cancelled flight are on the line refunds">money back</th><th title="seats of the bookings that a distribution system holds and moves itself">elsewhere</th><th>policy</th><th>try again under, or put the flight back</th></tr></thead><tbody id="pax"></tbody></table></div>
<div id="paxlist" class="muted" style="margin-top:8px;font-size:11px"></div></section>
<section class="wide" id="latesec" hidden><h2>Long delays: what the passengers answered <span id="laten" class="n muted"></span></h2>
<div class="scroll"><table><thead><tr><th>flight</th><th>sector</th><th>STD</th><th title="the minutes by which the flight leaves late, as the carrier announced them">late by</th><th>in our own book</th><th title="passengers whose connection the delay breaks: they are not asked">connecting</th><th title="passengers whom a notice of the new times reached">told</th><th title="what the bookings answered: at once when they were told, and at the airport when they were not">answers</th><th title="passengers who were not told, and have not been to the airport yet">to answer</th><th title="passengers who asked for the money back: their fares are on the line refunds, and their seats are on sale again">money back</th><th title="passengers who asked for another flight and have one that lands sooner">another flight</th><th title="seats of the bookings that a distribution system holds">elsewhere</th></tr></thead><tbody id="late"></tbody></table></div>
<div id="latelist" class="muted" style="margin-top:8px;font-size:11px"></div></section>
<section class="wide" id="heldsec" hidden><h2>Bookings that a distribution system holds: who told the passengers <span id="heldn" class="n muted"></span></h2>
<div class="scroll"><table><thead><tr><th>system</th><th>booking</th><th>flight</th><th>the change</th><th title="the kind of agency that made the booking: ota an online agency, tmc a travel management company, agency a travel agent">agency</th><th>seats</th><th title="the minute at which the task came on the agency's queue">on the queue</th><th title="who told the passengers first: the carrier, the agency, or nobody before the airport">told by</th><th title="minutes from the task on the queue to the first word">after</th><th title="what the passengers said through the agency">answer</th></tr></thead><tbody id="held"></tbody></table></div></section>
`

// passengersJS fills the list every 5 seconds. A click on a flight lists
// its bookings, and the buttons pull the reaccommodate lever for it, or
// the reinstate lever. A flight that was put back stays in the list with
// the passengers who were moved.
const passengersJS = `let paxOpen=null;
async function pax(){
  let d; try{ const r=await fetch("/carrier/"+CODE+"/reaccom"); if(!r.ok) return; d=await r.json(); }catch(e){ return; }
  const mine=has("ops");
  const ns=d.no_shows||{};
  $("#nsn").textContent="· "+(ns.passengers||0)+" passengers in "+(ns.bookings||0)+" bookings · policy: "+(ns.policy||"");
  $("#nsline").innerHTML="A passenger who does not check in or does not come to the gate is a no-show when the flight leaves. Later flights cancelled for them: "+esc(ns.cancelled||0)+" · seats on our own flights back to sale: "+esc(ns.seats||0)+" · other carriers told: "+esc(ns.told||0)+" · fares kept: "+money(ns.kept||0)+" · fares paid back, on the line refunds: "+money(ns.refunded||0)+" · passengers whose booking another system holds: "+esc(ns.elsewhere||0)+" · their later flights: "+(ns.policies||[]).map(p=>"<button "+(p===ns.policy?"class='on' ":"")+(mine?"":"disabled title='take the seat to use the levers' ")+"data-pax='noshow' data-a='"+esc(p)+"'>"+esc(p)+"</button>").join(" ");
  late(d.delays||{}); heldElsewhere(d.distribution||{});
  const fl=d.flights||[]; $("#paxsec").hidden=!fl.length; if(!fl.length) return;
  $("#paxn").textContent="· "+d.moved+" of the "+d.seats+" passengers in our own book have another flight, "+d.left+" have none · tickets reissued for "+(d.reissued||0)+" bookings · policy: "+d.policy+(d.reinstated?" · "+d.reinstated+" flights put back":"");
  const how=b=>Object.entries(b||{}).sort((a,c)=>c[1]-a[1]).map(([k,v])=>v+" "+k).join(", ")||"—";
  const n=d.notices||{};
  $("#paxtold").innerHTML="Notices to the passengers, 1 for each contact · sent: "+esc(how(n.sent))+" · of: "+esc(how(n.by_kind))+" · for "+esc(n.passengers||0)+" passengers · not reached: "+esc(how(n.not_reached))+" · "+esc(d.told||0)+" passengers of cancelled flights were told, "+esc(d.home||0)+" before they left home · answers: "+esc(how(n.answers))+" · "+esc(d.to_answer||0)+" were not told and answer at the airport · "+esc(d.refunded||0)+" asked for the money back: "+money(d.refund_asked||0)+" · tell them "+(n.policies||[]).map(p=>"<button "+(p===n.policy?"class='on' ":"")+(mine?"":"disabled title='take the seat to use the levers' ")+"data-pax='tell' data-a='"+esc(p)+"'>"+esc(p)+"</button>").join(" ");
  $("#pax").innerHTML=fl.map(f=>"<tr class='"+(f.left?"late":"")+"'><td><a href='#' data-pax='show' data-a='"+esc(f.flight)+"' data-b='"+esc(f.board)+"'>"+esc(f.flight)+"</a></td><td>"+esc(f.board)+"–"+esc(f.off)+"</td><td>"+mmz(f.dep_min)+"</td><td>"+esc(f.seats)+" in "+esc(f.bookings)+" bookings</td><td>"+esc(f.on_flight||0)+"</td><td>"+esc(f.moved)+"</td><td class='wrap'>"+esc(how(f.by_kind))+"</td><td>"+esc(f.reissued||0)+"</td><td>"+(f.reinstated?"put back: "+esc(f.staying||0)+" fly on it":f.working?"working…":esc(f.left))+"</td><td>"+esc(f.told||0)+" ("+esc(f.home||0)+" at home)</td><td class='wrap'>"+esc(how(f.answers))+"</td><td>"+esc(f.to_answer||0)+"</td><td>"+esc(f.refunded||0)+"</td><td>"+esc(f.elsewhere)+"</td><td>"+esc(f.policy)+"</td><td>"+(f.reinstated?"<span class='muted'>the flight flies</span>":(d.policies||[]).map(p=>"<button "+(mine?"":"disabled title='take the seat to use the levers' ")+"data-pax='try' data-a='"+esc(f.flight)+"' data-b='"+esc(f.board)+"' data-c='"+esc(p)+"'>"+esc(p)+"</button>").join(" ")+" <button "+(mine?"":"disabled title='take the seat to use the levers' ")+"data-pax='back' data-a='"+esc(f.flight)+"' data-b='"+esc(f.board)+"'>put it back</button>")+"</td></tr>").join("");
  if(paxOpen) paxShow(paxOpen.flight, paxOpen.board);
}
async function paxShow(flight, board){
  paxOpen={flight,board}; let f; try{ const r=await fetch("/carrier/"+CODE+"/reaccom?flight="+encodeURIComponent(flight)+"&board="+encodeURIComponent(board)); if(!r.ok){ $("#paxlist").textContent=""; return; } f=await r.json(); }catch(e){ return; }
  $("#paxlist").innerHTML="<b>"+esc(f.flight)+" "+esc(f.board)+"–"+esc(f.off)+"</b>, each booking, the ones with no seat first:<br>"+(f.list||[]).slice(0,200).map(m=>esc(m.locator)+" · "+esc(m.seats)+" in "+esc(m.class||"?")+" → "+(m.left?"<span style='color:var(--warn)'>"+esc(m.left)+"</span>":esc(m.kind)+": "+esc((m.to||[]).join(", "))+(m.carrier?" · flown by "+esc(m.carrier):"")+(m.reissued?" · ticket reissued":"")+" · offered to land "+esc(m.late||0)+" min after the old arrival"+(m.early?", and to leave "+esc(m.early)+" min early":""))+(m.coupons?" · <span title='each ticket as the flights of its coupons with the status of each: O open, C checked in, L lifted (through the gate), F flown, A under another carrier&#39;s airport control, E exchanged for a ticket marked new, R refunded, S suspended (the passenger did not come, and we keep the fare)'>tickets: "+esc(m.coupons)+"</span>":"")+(m.told?" · told at "+mmz(m.told_at||0)+(m.home?", at home":", on the way"):" · not told")+(m.answer?" · answer"+(m.told?"":" at the airport")+": "+esc(m.answer):(m.answers_at?" · answers at the airport at "+mmz(m.answers_at):""))+(m.refunded?" · has the money back":"")).join("<br>");
}
function late(v){
  const dl=v.list||[]; $("#latesec").hidden=!dl.length; if(!dl.length) return;
  const how=b=>Object.entries(b||{}).sort((a,c)=>c[1]-a[1]).map(([k,x])=>x+" "+k).join(", ")||"—";
  $("#laten").textContent="· "+(v.passengers||0)+" passengers in our own book on "+(v.flights||0)+" flights · "+(v.told||0)+" told · answers: "+how(v.answers)+" · "+(v.to_answer||0)+" answer at the airport · "+(v.refunded||0)+" asked for the money back: "+money(v.refund_asked||0)+" · "+(v.moved||0)+" have another flight";
  $("#late").innerHTML=dl.map(f=>"<tr><td><a href='#' data-pax='late' data-a='"+esc(f.flight)+"' data-b='"+esc(f.board)+"'>"+esc(f.flight)+"</a></td><td>"+esc(f.board)+"–"+esc(f.off)+"</td><td>"+mmz(f.dep_min)+"</td><td>"+esc(f.dep_delay)+" min</td><td>"+esc(f.seats)+" in "+esc(f.bookings)+" bookings</td><td>"+esc(f.connecting||0)+"</td><td>"+esc(f.told||0)+"</td><td class='wrap'>"+(f.working?"working…":esc(how(f.answers)))+"</td><td>"+esc(f.to_answer||0)+"</td><td>"+esc(f.refunded||0)+"</td><td class='wrap'>"+esc(f.moved||0)+(f.moved?": "+esc(how(f.by_kind)):"")+"</td><td>"+esc(f.elsewhere||0)+"</td></tr>").join("");
}
function heldElsewhere(v){
  const l=v.list||[]; $("#heldsec").hidden=!(v.bookings>0); if(!(v.bookings>0)) return;
  const how=b=>Object.entries(b||{}).sort((a,c)=>c[1]-a[1]).map(([k,x])=>x+" "+k).join(", ")||"—";
  const kinds=Object.entries(v.kinds||{}).map(([k,x])=>k+": "+x.told+" of "+x.passengers+" told after "+Math.round(x.after_min||0)+" min").join(" · ");
  $("#heldn").textContent="· "+(v.passengers||0)+" passengers in "+(v.bookings||0)+" bookings · "+(v.told||0)+" told, by: "+how(v.by)+" · mean "+Math.round(v.after_min||0)+" min after the change · "+(v.to_tell||0)+" not told yet · answers: "+how(v.answers)+" · "+(v.refunded||0)+" with the money back · "+(v.left||0)+" with no flight · "+kinds;
  $("#held").innerHTML=l.slice(0,200).map(b=>"<tr><td>"+esc(b.system)+"</td><td>"+esc(b.locator)+"</td><td>"+esc(b.flight)+" "+esc(b.board)+"–"+esc(b.off)+"</td><td>"+esc(b.event)+"</td><td>"+esc(b.kind)+"</td><td>"+esc(b.seats)+"</td><td>"+mmz(b.queued_at||0)+"</td><td>"+(b.told?esc(b.told_by)+" at "+mmz(b.told_at||0):"not yet: the agency at "+mmz(b.tells_at||0))+"</td><td>"+(b.told?esc(b.after_min||0)+" min":"")+"</td><td class='wrap'>"+esc(b.answer||(b.left?"no flight was found":""))+(b.refunded?" · has the money back":"")+"</td></tr>").join("");
}
async function lateShow(flight, board){
  let f; try{ const r=await fetch("/carrier/"+CODE+"/reaccom?flight="+encodeURIComponent(flight)+"&board="+encodeURIComponent(board)); if(!r.ok){ $("#latelist").textContent=""; return; } f=await r.json(); }catch(e){ return; }
  $("#latelist").innerHTML="<b>"+esc(f.flight)+" "+esc(f.board)+"–"+esc(f.off)+"</b>, "+esc(f.dep_delay||0)+" minutes late, each booking:<br>"+(f.list||[]).slice(0,200).map(m=>esc(m.locator)+" · "+esc(m.seats)+" in "+esc(m.class||"?")+(m.connects?" · misses its flight onward, and is not asked":"")+(m.told?" · told at "+mmz(m.told_at||0):" · not told")+(m.answer?" · answer"+(m.told?"":" at the airport")+": "+esc(m.answer):(m.answers_at?" · answers at the airport at "+mmz(m.answers_at):""))+(m.kind?" → "+esc(m.kind)+": "+esc((m.to||[]).join(", "))+(m.carrier?" · flown by "+esc(m.carrier):""):"")+(m.refunded?" · has the money back":"")).join("<br>");
}
/* The answer of a lever of this part, as each page shows one (answerLines):
   a refusal each time, and a lever that was done when a thing made a move
   for it. */
function paxSaid(ok,d,always){ if(!ok||always||((d||{}).moves||[]).length) alert(answerLines(ok,d).join("\n")); }
async function paxNoShow(policy){ const {ok,d}=await post("/carrier/"+CODE+"/act",{kind:"noshow",policy}); paxSaid(ok,d); setTimeout(pax, 800); }
async function paxTell(policy){ const {ok,d}=await post("/carrier/"+CODE+"/act",{kind:"tell",policy}); paxSaid(ok,d); setTimeout(pax, 800); }
async function paxTry(flight, board, policy){ const {ok,d}=await post("/carrier/"+CODE+"/act",{kind:"reaccommodate",flight,board,policy}); paxSaid(ok,d); setTimeout(pax, 800); }
async function paxBack(flight, board){ const {ok,d}=await post("/carrier/"+CODE+"/act",{kind:"reinstate",flight,board}); paxSaid(ok,d,true); setTimeout(pax, 800); }
/* The buttons and the links of the lists have what they do in data
   attributes, and 1 listener calls it: the page has no script in its
   markup. */
document.addEventListener("click",e=>{ const t=e.target.closest("[data-pax]"); if(!t||t.disabled) return; if(t.tagName==="A") e.preventDefault(); const d=t.dataset, f={noshow:paxNoShow,tell:paxTell,show:paxShow,try:paxTry,back:paxBack,late:lateShow}[d.pax]; if(f) f(d.a,d.b,d.c); });
pax(); setInterval(pax, 5000);
`
