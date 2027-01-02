package airline

// answerJS is the script that each page of a seat uses to show the answer
// of a command: a lever, or the answer to a decision (refusal.go has the
// form of the answer). A page puts {{ANSWER}} in its script, and
// carrierPage puts this text there.
//
// A person at a page sees what a model reads in a tool. A command that
// the world carried out shows its result, each move that a thing made for
// it (the thing, the event, the state that it was in and the state that
// it is in) and the value that the lever set, before and after. A command
// that the world refused shows the sentence of the refusal, and for a
// refusal of a machine the state of the thing and the commands that can
// be asked of it, as the tool of a seat has them under can and in the
// words of the machine's sentence: "It can: swap, ferry." A thing with no
// command has "Nothing can be asked of it." Until 31 December 2026 a page
// showed the result or the error and no more, and the answer to a decision
// showed nothing when it was taken. Until 1 January 2027 the page said "it
// can: nothing more" for a thing with no command.
//
// named is the thing of a move or of a refusal in words: the class word
// and the subject, or the subject alone when it begins with an article
// (laws.Named has the rule).
//
// answerLines gives the answer as lines of text. showAnswer puts them in
// an element as text, so markup in a name is shown and not run.
const answerJS = `function named(x){ return /^(the|a|an|each) /.test(x.subject) ? x.subject : x.class+" "+x.subject; }
function moveText(m){ return named(m)+": "+m.on+" · was "+m.was+" · is "+m.is+(m.what?" · "+m.what:""); }
function answerLines(ok,d){ d=d||{}; const out=[];
  if(ok){ out.push((d.ok==="no move"?"? ":"✓ ")+(d.result||d.ok||"done"));
    (d.moves||[]).forEach(m=>out.push("moved: "+moveText(m)));
    if(d.was!==undefined&&d.is!==undefined) out.push("was: "+d.was+" · is: "+d.is);
    if(d.note) out.push(d.note);
    return out; }
  out.push("✕ "+(d.error||"the world did not answer"));
  const r=d.refusal;
  if(r) out.push(named(r)+" is "+r.is+" · asked: "+r.asked+" · "+((r.can||[]).length?"It can: "+r.can.join(", ")+".":"Nothing can be asked of it."));
  if(d.decided) out.push("the decision "+d.decided.id+" is closed with the answer "+d.decided.option+": it takes no second answer");
  (d.moves||[]).forEach(m=>out.push("made before it stopped: "+moveText(m)));
  return out; }
function showAnswer(el,ok,d){ if(!el) return; el.textContent=answerLines(ok,d).join("\n"); el.style.whiteSpace="pre-line"; el.style.color=ok?"var(--hot)":"var(--warn)"; }
`
