package airline

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/adamf/wholesky/internal/ui"
)

// The audit's routes and its page. Anyone reads the audit, as anyone
// reads a carrier's tape: it names holders and what they did, and it has
// no token in it. A request gets 1,000 records at the most. The check of
// the whole chain reads the audit's file from its start, so it is the
// operator's.

// auditMostRows is the most records that 1 request is given.
const auditMostRows = 1000

func (s *Server) auditRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /carrier/{carrier}/audit", s.auditOf)
	mux.HandleFunc("GET /audit.json", s.auditAll)
	mux.HandleFunc("GET /audit/check.json", s.auditCheck)
	mux.HandleFunc("GET /audit", s.auditPage)
	mux.HandleFunc("GET /audit/{carrier}", s.auditPage)
}

// auditOf is GET /carrier/{carrier}/audit: the records of 1 carrier, on
// the machine that runs it.
func (s *Server) auditOf(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	s.auditAnswer(w, r, strings.ToUpper(r.PathValue("carrier")))
}

// auditAll is GET /audit.json: the records of each carrier that this
// machine runs, or of the one that carrier names.
func (s *Server) auditAll(w http.ResponseWriter, r *http.Request) {
	s.auditAnswer(w, r, strings.ToUpper(r.URL.Query().Get("carrier")))
}

func (s *Server) auditAnswer(w http.ResponseWriter, r *http.Request, carrier string) {
	if s.Reg == nil || s.Reg.Audit == nil {
		fail(w, http.StatusNotFound, fmt.Errorf("this world keeps no audit"))
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 200
	}
	a := s.Reg.Audit
	recs, matched, err := a.Find(AuditFilter{Carrier: carrier, Department: q.Get("department"), Holder: q.Get("holder"), Kind: q.Get("kind"),
		Act: q.Get("act"), From: q.Get("from"), To: q.Get("to"), Limit: min(limit, auditMostRows)})
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	seq, hash, kept := a.Head()
	day := int64(0)
	if a.Clock != nil {
		day, _ = a.Clock()
	}
	writeJSON(w, map[string]any{
		"carrier": carrier, "records": recs, "matched": matched,
		// The last record of the world's chain: a reader who keeps its
		// hash can see later that the records up to it are the same.
		"head": map[string]any{"seq": seq, "hash": hash},
		// What the world has in memory to answer from: the day that it
		// flies and the closed days before it.
		"day": day, "kept": kept, "kept_days": a.KeepDays, "saved": a.Path() != "",
	})
}

// auditCheck is GET /audit/check.json: the check of the chain, for the
// operator.
func (s *Server) auditCheck(w http.ResponseWriter, r *http.Request) {
	if s.Operator == nil || !s.Operator(r) {
		fail(w, http.StatusForbidden, fmt.Errorf("the check of the audit reads its whole file: it needs the operator's key, in X-Skyd-Secret"))
		return
	}
	if s.Reg == nil || s.Reg.Audit == nil {
		fail(w, http.StatusNotFound, fmt.Errorf("this world keeps no audit"))
		return
	}
	writeJSON(w, s.Reg.Audit.Check())
}

func (s *Server) auditPage(w http.ResponseWriter, r *http.Request) {
	code := strings.ToUpper(r.PathValue("carrier"))
	if code != "" && !codeRe.MatchString(code) {
		http.NotFound(w, r)
		return
	}
	pageHeaders(w)
	if code == "" {
		// The audit of every carrier is a page of the world, with no
		// carrier's tabs.
		page := strings.ReplaceAll(auditHTML, "{{NAV}}", ui.Nav("audit"))
		page = strings.ReplaceAll(page, "{{TABS}}", "")
		w.Write([]byte(strings.ReplaceAll(page, "{{CARRIER}}", ""))) //nolint:errcheck
		return
	}
	w.Write([]byte(carrierPage(auditHTML, code, "audit"))) //nolint:errcheck
}

const auditHTML = `<!doctype html><meta charset="utf-8"><title>{{CARRIER}} audit: who changed what</title>
<meta name="viewport" content="width=device-width,initial-scale=1"><style>` + styleCSS + `
  main { grid-template-columns:1fr; } td.who b { color:var(--plane); font-weight:600; } td.val { white-space:normal; max-width:46ch; }
  tr.refused td { color:var(--warn); } tr.k-autopilot td { color:#7d90a3; } code { color:#8ea2b6; word-break:break-all; }
</style>
{{NAV}}{{TABS}}<div id="wsheld"></div>
<main>
<section class="wide"><h2>Audit <span class="n muted" id="an"></span></h2>
<p class="muted" style="margin:0 0 8px;max-width:120ch">Each change that a holder or the autopilot made: a lever, an answer to a decision, a decision that took its default, a department set to manual or back, a role given or taken. Each record has the world's day and minute, who made the change, the value before and after where a lever sets a policy, and the result or the refusal. The records are in 1 chain: each has the hash of the record before it. Days count from 0, as <code>/world.json</code> counts them.</p>
<div class="row" style="margin-bottom:8px"><input id="f-carrier" placeholder="carrier" style="width:70px"> <input id="f-department" placeholder="department" style="width:110px"> <input id="f-holder" placeholder="holder" style="width:140px">
<select id="f-kind"><option value="">person, model or autopilot</option><option>person</option><option>model</option><option>autopilot</option></select>
<select id="f-act"><option value="">each kind of change</option><option>lever</option><option>decision</option><option>default</option><option>department</option><option>role</option><option>seat</option></select>
<input id="f-from" placeholder="from: 3 or 3:0615" style="width:130px" title="a day of the world, a day and a time of it, or a wall clock time as 2026-12-25T10:00:00Z"> <input id="f-to" placeholder="to" style="width:130px"> <span class="muted" id="ashown"></span></div>
<div class="scroll" style="max-height:70vh"><table><thead><tr><th>#</th><th>day</th><th>time</th><th>wall clock</th><th>carrier</th><th>who</th><th>department</th><th>change</th><th>what</th><th>before</th><th>after</th><th>result or refusal</th></tr></thead><tbody id="arows"><tr><td colspan="12" class="muted">reading the audit…</td></tr></tbody></table></div>
<div class="muted" id="ahead" style="margin-top:8px;font-size:11px"></div>
<div class="row" style="margin-top:8px"><input id="opkey" type="password" placeholder="the operator's key" style="width:180px"> <button id="acheck">check the chain</button> <span id="acheckres" class="muted">The check reads each record that the world has saved, from the first.</span></div>
</section>
</main>
<script>` + ui.HeldJS + `
const CODE="{{CARRIER}}"; const $=s=>document.querySelector(s);
function esc(s){ return String(s==null?"":s).replace(/[&<>"']/g,c=>({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[c])); }
const hm=m=>String(Math.floor(m/60)%24).padStart(2,"0")+":"+String(Math.floor(m)%60).padStart(2,"0");
if(CODE){ $("#f-carrier").value=CODE; $("#f-carrier").disabled=true; }
try{ $("#opkey").value=localStorage.getItem("opkey")||""; }catch(e){}
function query(){ const p=new URLSearchParams(); for(const k of ["department","holder","kind","act","from","to"]){ const v=$("#f-"+k).value.trim(); if(v) p.set(k,v); } p.set("limit","500"); return p; }
async function load(){
  const p=query(); let url="/audit.json"; if(CODE) url="/carrier/"+CODE+"/audit"; else if($("#f-carrier").value.trim()) p.set("carrier",$("#f-carrier").value.trim().toUpperCase());
  let d; try{ const r=await fetch(url+"?"+p); d=await r.json(); if(!r.ok){ $("#arows").innerHTML="<tr><td colspan='12' class='muted'>"+esc(d.error||r.status)+"</td></tr>"; return; } }catch(e){ return; }
  const recs=(d.records||[]).slice().reverse();
  $("#an").textContent="· "+d.matched+" records match"+(recs.length<d.matched?", the last "+recs.length+" shown":"");
  $("#ashown").textContent="newest first";
  $("#arows").innerHTML=recs.map(r=>"<tr class='k-"+esc(r.kind)+(r.refused?" refused":"")+"'><td>"+r.seq+"</td><td>"+r.day+"</td><td>"+hm(r.minute)+"</td><td>"+esc(new Date(r.at).toLocaleString())+"</td><td><a href='/audit/"+esc(r.carrier)+"'>"+esc(r.carrier)+"</a></td><td class='who'><b>"+esc(r.holder)+"</b> <span class='who "+esc(r.kind==="model"?"model":r.kind==="person"?"person":"")+"' title='"+esc(r.model||"")+"'>"+esc(r.kind)+"</span>"+(r.role?" "+esc(r.role==="seat"?"the seat":"role "+r.role):"")+"</td><td>"+esc(r.department||"")+"</td><td>"+esc(r.act)+"</td><td class='val' title='"+esc(r.detail?JSON.stringify(r.detail):"")+"'>"+esc(r.what)+"</td><td class='val'>"+esc(r.before||"")+"</td><td class='val'>"+esc(r.after||"")+"</td><td class='val'>"+esc(r.refused?"refused: "+r.refused:(r.result||""))+"</td></tr>").join("")||"<tr><td colspan='12' class='muted'>no record matches</td></tr>";
  $("#ahead").innerHTML="The chain has "+d.head.seq+" records. The hash of the last is <code>"+esc(d.head.hash||"none")+"</code>. The world answers from the "+d.kept+" records of day "+d.day+" and the "+d.kept_days+" closed days before it. "+(d.saved?"Each record is saved in a file beside the world's state.":"This world has no state file: the records are in memory only.")+" As JSON: <a href='"+esc(url+"?"+p)+"'>"+esc(url)+"</a>.";
}
document.querySelectorAll("#f-carrier,#f-department,#f-holder,#f-kind,#f-act,#f-from,#f-to").forEach(i=>i.addEventListener("change",load));
$("#acheck").onclick=async()=>{ const key=$("#opkey").value; try{ localStorage.setItem("opkey",key); }catch(e){} const out=$("#acheckres"); out.textContent="checking…";
  let d={}; try{ const r=await fetch("/audit/check.json",{headers:{"X-Skyd-Secret":key}}); d=await r.json(); }catch(e){ out.textContent="the world did not answer"; return; }
  if(d.error){ out.textContent=d.error; out.style.color="var(--warn)"; return; }
  out.style.color=d.ok?"var(--hot)":"var(--warn)";
  out.textContent=d.ok?"The chain holds: "+d.records+" records, each follows the one before it.":"The chain breaks at line "+d.line+(d.seq?", record "+d.seq:"")+": "+d.why+". "+d.records+" records before it hold."; };
fetch("/carriers.json").then(r=>r.json()).then(d=>{ const c=(d.carriers||[]).find(c=>c.code===CODE); const n=document.getElementById("wsname"); if(c&&n) n.textContent=c.name||""; }).catch(()=>{});
load(); setInterval(load, 5000);
</script>`
