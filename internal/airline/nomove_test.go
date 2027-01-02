package airline

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/laws"
)

// doorWorld is a world of 1 flight for the tests of this file. Its cancel
// tells the move that it made. Its retime changes the flight and tells no
// move: the fault that the server does not call "done". Its fares sets a
// value and moves no thing.
type doorWorld struct {
	actWorld
	cancelled bool
	late      int
	mult      float64
}

var doors = &laws.Machine{Class: laws.ClassFlight, Name: "the flight of the tests of no move", Start: "scheduled", Moves: []laws.Move{
	{From: "scheduled", On: "cancel", To: "cancelled", Source: "the model"},
}}

func (w *doorWorld) Act(ctx context.Context, _ string, a Action) (string, error) {
	switch a.Kind {
	case "cancel":
		state := laws.State("scheduled")
		if w.cancelled {
			state = "cancelled"
		}
		made, err := doors.Make("UA0117 from ORD", state, "cancel", a.Reason)
		if err != nil {
			return "", err
		}
		w.cancelled = true
		Made(ctx, made)
		return "cancelled", nil
	case "retime":
		w.late = a.Minutes
		return fmt.Sprintf("retimed by %d minutes", a.Minutes), nil
	case "fares":
		w.mult = a.Multiplier
		return fmt.Sprintf("fares now ×%.2f", a.Multiplier), nil
	case "reaccommodate":
		// The policy, and a pass over a flight that tells no move.
		return "the policy is " + a.Policy, nil
	}
	return "", fmt.Errorf("no such lever in the test")
}

func (w *doorWorld) Policy(_ string, a Action) (string, bool) {
	if a.Kind == "fares" {
		return fmt.Sprintf("×%.2f", w.mult), true
	}
	return "", false
}

// A lever that moves a thing of a class answers "done" with a move, or it
// answers with a refusal. It does not answer "done" with no move.
//
// In the world of this test cancel tells its move: the answer is done
// with 1 move. A second cancel is refused by the machine. retime changes
// the flight and tells no move: the answer has "no move" in place of
// "done", with a note. fares names no class and moves no thing: its
// answer is done with was and is, and no moves.
//
// The levers that name a class in the table are counted here. On 1
// January 2027 they are 14: cancel, reinstate, retime, substitute and
// swap of the class flight, the 4 levers of a cabin, ready of a slot,
// ferry of an aircraft, and reserves, position and standby of a crew
// member. A lever whose author moves it to a machine names its class, and
// its author reads this test.
func TestALeverOfAClassSaysDoneWithAMove(t *testing.T) {
	var classed []string
	for _, a := range Actions {
		if a.Class != "" {
			classed = append(classed, a.Kind+" "+string(a.Class))
		}
	}
	if want := []string{"cancel flight", "reinstate flight", "retime flight", "substitute flight", "class cabin", "authorize cabin", "capacity cabin", "lift cabin", "divider cabin", "reaccommodate coupon", "ready slot", "reserves crew member", "swap flight", "ferry aircraft", "position crew member", "standby crew member"}; !reflect.DeepEqual(classed, want) {
		t.Errorf("the levers that name a class are %v, and this test was written for %v", classed, want)
	}
	reg := New(time.Minute)
	w := &doorWorld{mult: 1}
	mux := http.NewServeMux()
	(&Server{Reg: reg, World: w}).Routes(mux)
	_, token, err := reg.Take("UA", "the holder")
	if err != nil {
		t.Fatal(err)
	}
	post := func(body string) (int, map[string]any) {
		req := httptest.NewRequest("POST", "/carrier/UA/act", strings.NewReader(body))
		req.Header.Set("X-Seat-Token", token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out) //nolint:errcheck
		return rec.Code, out
	}
	move := []any{map[string]any{"class": "flight", "subject": "UA0117 from ORD", "was": "scheduled", "on": "cancel", "is": "cancelled", "what": "no crew"}}
	if code, out := post(`{"kind":"cancel","flight":"UA0117","board":"ORD","reason":"no crew"}`); code != 200 || out["ok"] != "done" || !reflect.DeepEqual(out["moves"], move) || out["note"] != nil {
		t.Errorf("the cancel answered %d %v, want done with its move", code, out)
	}
	if code, out := post(`{"kind":"cancel","flight":"UA0117","board":"ORD"}`); code != 409 || out["refusal"] == nil || out["ok"] != nil {
		t.Errorf("the second cancel answered %d %v, want the refusal of the machine", code, out)
	}
	code, out := post(`{"kind":"retime","flight":"UA0117","board":"ORD","minutes":30}`)
	if want := "the lever retime moves a flight, and the world told no move of one: it did not say what it changed. Read the flight again before you go on"; code != 200 || out["ok"] != NoMove || out["note"] != want || out["moves"] != nil || out["result"] != "retimed by 30 minutes" {
		t.Errorf("the retime that told no move answered %d %v, want %q with the note", code, out, NoMove)
	}
	if code, out := post(`{"kind":"fares","multiplier":0.9}`); code != 200 || out["ok"] != "done" || out["was"] != "×1.00" || out["is"] != "×0.90" || out["moves"] != nil || out["note"] != nil {
		t.Errorf("the fares lever answered %d %v, want done with was and is", code, out)
	}
	// reaccommodate is 2 levers with 1 name. With no flight it sets the
	// policy, which is a value: done, with no move. With a flight it moves
	// the passengers of the flight: the lever of this world tells no move,
	// and the answer does not say done.
	if code, out := post(`{"kind":"reaccommodate","policy":"own"}`); code != 200 || out["ok"] != "done" || out["note"] != nil {
		t.Errorf("the policy of reaccommodate answered %d %v, want done", code, out)
	}
	if code, out := post(`{"kind":"reaccommodate","policy":"own","flight":"UA0117","board":"ORD"}`); code != 200 || out["ok"] != NoMove ||
		out["note"] != "the lever reaccommodate moves a coupon, and the world told no move of one: it did not say what it changed. Read the coupon again before you go on" {
		t.Errorf("reaccommodate with a flight that told no move answered %d %v, want %q", code, out, NoMove)
	}
}

// A page of a seat shows the answer of a command as the machine says it.
// The pages that send a lever or answer a decision are the airline's page
// (with its part for the passengers) and the page of revenue management.
// Each has the script answerLines, and each place of a page that sends a
// command shows the answer with it: no place shows the result or the
// error alone.
//
// The script is run on the answers of the world's own server, with node.
// A cancel that is done gives the result and the move. A second cancel
// gives the sentence of the refusal, the state of the flight and what it
// can be asked. A retime that told no move has a question mark and the
// note. A decision that the world took and could not carry out says that
// it is closed.
func TestThePagesShowTheAnswerOfACommand(t *testing.T) {
	reg := New(time.Minute)
	w := &doorWorld{mult: 1}
	mux := http.NewServeMux()
	(&Server{Reg: reg, World: w}).Routes(mux)
	_, token, err := reg.Take("UA", "the holder")
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) string {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 {
			t.Fatalf("GET %s: %d", path, rec.Code)
		}
		return rec.Body.String()
	}
	sends := regexp.MustCompile(`/(act|decide)"`)
	for _, path := range []string{"/ops/UA", "/rm/UA"} {
		page := get(path)
		if !strings.Contains(page, "function answerLines(ok,d)") || strings.Contains(page, "{{ANSWER}}") {
			t.Errorf("GET %s has no script for the answer of a command", path)
		}
		if strings.Contains(page, "d.result||d.error") {
			t.Errorf("GET %s shows a result or an error alone in a place", path)
		}
		// Each statement that sends a command shows its answer. 1 line of
		// the airline's page has the address of a lever as text for a
		// person to read, and sends nothing.
		for _, line := range strings.Split(page, "\n") {
			if !sends.MatchString(line) {
				continue
			}
			for _, stmt := range strings.Split(line, "async ") {
				if sends.MatchString(stmt) && !strings.Contains(stmt, "showAnswer(") && !strings.Contains(stmt, "paxSaid(") && !strings.Contains(stmt, ".call\").textContent") {
					t.Errorf("GET %s sends a command and does not show its answer: %.160s", path, stmt)
				}
			}
		}
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	post := func(path, body string) (bool, string) {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("X-Seat-Token", token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code < 400, strings.TrimSpace(rec.Body.String())
	}
	type answer struct {
		ok   bool
		body string
	}
	var answers []answer
	add := func(ok bool, body string) { answers = append(answers, answer{ok, body}) }
	add(post("/carrier/UA/act", `{"kind":"cancel","flight":"UA0117","board":"ORD","reason":"no crew"}`))
	add(post("/carrier/UA/act", `{"kind":"cancel","flight":"UA0117","board":"ORD"}`))
	add(post("/carrier/UA/act", `{"kind":"retime","flight":"UA0117","board":"ORD","minutes":30}`))
	add(post("/carrier/UA/act", `{"kind":"fares","multiplier":0.9}`))
	add(post("/carrier/UA/act", `{"kind":"fares","multiplier":0.9,"from":"ORD"}`))
	// The refusal of a machine with commands, as the world answers a swap
	// of 2 aircraft that have no leg still to leave (the test of the swap
	// through the route in package sim has this body).
	// A refusal of a thing whose subject begins with an article: the page
	// leaves out the class word, as the sentence does. It is the answer of
	// the ready lever for a flight that no regulation holds.
	add(false, `{"error":"the slot of LH0511 from OUT is open and cannot be improved: no regulation and no program holds the flight: it has no controlled time. Nothing can be asked of it.","refusal":{"class":"slot","subject":"the slot of LH0511 from OUT","is":"open","asked":"be improved","why":"no regulation and no program holds the flight: it has no controlled time","can":[]}}`)
	add(false, `{"error":"aircraft N1 is on the ground, fit and cannot take a leg: N1 and N2 have no leg that has not left: a swap of the 2 changes nothing. It can: swap, ferry.","refusal":{"class":"aircraft","subject":"N1","is":"on the ground, fit","asked":"take a leg","why":"N1 and N2 have no leg that has not left: a swap of the 2 changes nothing","can":["swap","ferry"]}}`)
	// A decision whose choice the world cannot carry out.
	if err := reg.SetManual("UA", token, "ops", true); err != nil {
		t.Fatal(err)
	}
	go reg.AskThen(context.Background(), Decision{Carrier: "UA", Department: "ops", Title: "UA117 has no crew", Options: []Option{{Key: "cancel"}, {Key: "keep"}}, Default: "keep"}, //nolint:errcheck
		func(ctx context.Context, choice string) (string, error) {
			return w.Act(ctx, "UA", Action{Kind: choice})
		})
	var id string
	for end := time.Now().Add(10 * time.Second); id == "" && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if inbox := reg.Inbox("UA"); len(inbox) == 1 {
			id = inbox[0].ID
		}
	}
	add(post("/carrier/UA/decide", `{"id":"`+id+`","option":"cancel"}`))
	// The script of the page, and each answer through it.
	script := regexp.MustCompile(`(?s)function named.*?\nfunction showAnswer`).FindString(get("/ops/UA"))
	if script == "" {
		t.Fatal("the page has no script of the answer to run")
	}
	script = strings.TrimSuffix(script, "function showAnswer")
	for _, a := range answers {
		script += fmt.Sprintf("console.log(answerLines(%v,%s).join(\"\\n\")); console.log(\"--\");\n", a.ok, a.body)
	}
	file := filepath.Join(t.TempDir(), "answer.js")
	if err := os.WriteFile(file, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, file).CombinedOutput()
	if err != nil {
		t.Fatalf("the script of the answer does not run: %v\n%s", err, out)
	}
	want := strings.Join([]string{
		"✓ cancelled",
		"moved: flight UA0117 from ORD: cancel · was scheduled · is cancelled · no crew",
		"--",
		"✕ flight UA0117 from ORD is cancelled and cannot cancel. Nothing can be asked of it.",
		"flight UA0117 from ORD is cancelled · asked: cancel · Nothing can be asked of it.",
		"--",
		"? retimed by 30 minutes",
		"the lever retime moves a flight, and the world told no move of one: it did not say what it changed. Read the flight again before you go on",
		"--",
		"✓ fares now ×0.90",
		"was: ×1.00 · is: ×0.90",
		"--",
		"✕ the lever fares has from and no to: the 2 name 1 thing, and 1 of them alone names nothing. Give the 2, or neither where the lever takes none",
		"--",
		"✕ the slot of LH0511 from OUT is open and cannot be improved: no regulation and no program holds the flight: it has no controlled time. Nothing can be asked of it.",
		"the slot of LH0511 from OUT is open · asked: be improved · Nothing can be asked of it.",
		"--",
		"✕ aircraft N1 is on the ground, fit and cannot take a leg: N1 and N2 have no leg that has not left: a swap of the 2 changes nothing. It can: swap, ferry.",
		"aircraft N1 is on the ground, fit · asked: take a leg · It can: swap, ferry.",
		"--",
		"✕ flight UA0117 from ORD is cancelled and cannot cancel. Nothing can be asked of it.",
		"flight UA0117 from ORD is cancelled · asked: cancel · Nothing can be asked of it.",
		"the decision " + id + " is closed with the answer cancel: it takes no second answer",
		"--",
		"",
	}, "\n")
	if string(out) != want {
		t.Errorf("the page shows\n%s\nwant\n%s", out, want)
	}
}

// The same note 2 times is 1 line of the tape. Riley holds United and
// writes "the storm is 2 hours away" 3 times in 1 minute: the tape has it
// 1 time, and the second and the third answer say so. Another note is a
// new line, and the first text after it is a new line too. The same text
// 3 minutes later is a new line: a holder can say a thing again. Until 31
// December 2026 each call was a line, and a tool that sent a note again
// because the answer was lost wrote it 2 times.
func TestTheSameNoteIsWrittenOneTime(t *testing.T) {
	reg := New(time.Minute)
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	reg.Now = func() time.Time { return now }
	mux := http.NewServeMux()
	(&Server{Reg: reg, World: &actWorld{}}).Routes(mux)
	_, token, err := reg.Take("UA", "Riley")
	if err != nil {
		t.Fatal(err)
	}
	note := func(text string) string {
		req := httptest.NewRequest("POST", "/carrier/UA/note", strings.NewReader(`{"text":"`+text+`"}`))
		req.Header.Set("X-Seat-Token", token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out map[string]string
		json.Unmarshal(rec.Body.Bytes(), &out) //nolint:errcheck
		return out["ok"]
	}
	notes := func() int {
		n := 0
		for _, e := range reg.Tape("UA") {
			if e.Kind == "agent" {
				n++
			}
		}
		return n
	}
	steps := []struct {
		after time.Duration
		text  string
		said  string
		lines int
	}{
		{0, "the storm is 2 hours away", "noted", 1},
		{20 * time.Second, "the storm is 2 hours away", "noted already", 1},
		{20 * time.Second, "the storm is 2 hours away", "noted already", 1},
		{10 * time.Second, "I thin the schedule", "noted", 2},
		{10 * time.Second, "the storm is 2 hours away", "noted", 3},
		{NoteAgain - time.Second, "the storm is 2 hours away", "noted already", 3},
		{NoteAgain, "the storm is 2 hours away", "noted", 4},
	}
	for i, st := range steps {
		now = now.Add(st.after)
		if said := note(st.text); said != st.said || notes() != st.lines {
			t.Errorf("step %d, %q: the answer is %q and the tape has %d notes, want %q and %d", i+1, st.text, said, notes(), st.said, st.lines)
		}
	}
}

// The pages show 2 things that the tools have: what a child and an infant
// pay, on the page of revenue management, and the layout of an aircraft,
// in the flights of the airline's page and in the fleet of the operations
// centre.
//
// The script of the fares is run with node on the 2 rules of the model.
// International: a child pays 75 %, an infant on a lap 10 % and an infant
// in a seat 75 %. Inside the United States: 100 %, 0 % and 100 %.
func TestThePagesShowTheFaresOfAChildAndTheLayoutOfAnAircraft(t *testing.T) {
	mux := http.NewServeMux()
	(&Server{Reg: New(time.Minute), World: &doorWorld{mult: 1}}).Routes(mux)
	get := func(path string) string {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 {
			t.Fatalf("GET %s: %d", path, rec.Code)
		}
		return rec.Body.String()
	}
	rm := get("/rm/UA")
	if !strings.Contains(rm, `(d.kinds?"<p class='how' style='margin-bottom:6px'>"+esc(kindsText(d.kinds))+"</p>":"")`) {
		t.Errorf("the page of revenue management does not show the fares of a child and an infant of a departure")
	}
	if ops := get("/ops/UA"); !strings.Contains(ops, `(f.type?" "+f.type:"")+(f.cabins?" "+f.cabins:"")`) {
		t.Errorf("the flights of the airline's page do not show the layout of the aircraft")
	}
	if noc := nocHTML; !strings.Contains(noc, `cell(tr, a.type + (a.cabins ? " " + a.cabins : ""));`) {
		t.Errorf("the fleet of the operations centre does not show the layout of each aircraft")
	}
	script := regexp.MustCompile(`(?m)^function kindsText\(k\).*$`).FindString(rm)
	if script == "" {
		t.Fatal("the page of revenue management has no script for the fares of the kinds")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	file := filepath.Join(t.TempDir(), "kinds.js")
	script += `
console.log(kindsText({market:"international",child:0.75,lap_infant:0.1,seat_infant:0.75}));
console.log(kindsText({market:"United States",child:1,lap_infant:0,seat_infant:1}));
`
	if err := os.WriteFile(file, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, file).CombinedOutput()
	if err != nil {
		t.Fatalf("the script of the fares does not run: %v\n%s", err, out)
	}
	want := "Fares of a party (international): a child of 2 to 11 pays 75 % of the adult's fare, an infant on a lap 10 %, an infant in a seat 75 %.\n" +
		"Fares of a party (United States): a child of 2 to 11 pays 100 % of the adult's fare, an infant on a lap 0 %, an infant in a seat 100 %.\n"
	if string(out) != want {
		t.Errorf("the page shows\n%s\nwant\n%s", out, want)
	}
}

// The page of revenue management has the movable divider of a departure:
// 1 line with its row, the rows that the layout allows, and the seats and
// the bookings of the 2 cabins, with a field for the row and a button
// that sends the lever divider.
//
// The script is run with node on the view of British Airways' A319 with
// its divider behind row 2: 8 seats of business with 6 sold, and 131 of
// the main cabin with 84 sold.
func TestThePageOfRevenueManagementHasTheDivider(t *testing.T) {
	mux := http.NewServeMux()
	(&Server{Reg: New(time.Minute), World: &doorWorld{mult: 1}}).Routes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/rm/UA", nil))
	page := rec.Body.String()
	for _, want := range []string{`(d.divider?"<div class='row'><span>"+esc(dividerText(d.divider))+"</span>`, `id='o-row' type='number' min='0' max='"+esc(d.divider.most)+"'`,
		`$("#o-divider").onclick=()=>act(Object.assign({kind:"divider",row:+$("#o-row").value},base),msg);`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page of revenue management has no %s", want)
		}
	}
	// The answer of a lever of the panel is shown again after the panel is
	// drawn again.
	if !strings.Contains(page, `const again=msgEl&&msgEl.id?document.getElementById(msgEl.id):null; if(again&&again!==msgEl) showAnswer(again,ok,d);`) {
		t.Errorf("the page of revenue management does not keep the answer of a lever when it draws the departure again")
	}
	script := regexp.MustCompile(`(?m)^function dividerText\(v\).*$`).FindString(page)
	if script == "" {
		t.Fatal("the page has no script for the words of the divider")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	file := filepath.Join(t.TempDir(), "divider.js")
	script += `
console.log(dividerText({row:2,most:10,front:"C",behind:"Y",sold_of_a_row:4,row_seats:6,seats:{C:8,Y:131},sold:{C:6,Y:84}}));
console.log(dividerText({row:0,most:10,front:"C",behind:"Y",sold_of_a_row:4,row_seats:6,seats:{Y:143},sold:{Y:84}}));
`
	if err := os.WriteFile(file, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, file).CombinedOutput()
	if err != nil {
		t.Fatalf("the script of the divider does not run: %v\n%s", err, out)
	}
	want := "The divider stands behind row 2 of 0 to 10: cabin C has 8 seats and 6 sold, cabin Y has 131 seats and 84 sold. In front of it 4 seats of a row of 6 are sold.\n" +
		"The divider stands behind row 0 of 0 to 10: cabin C has 0 seats and 0 sold, cabin Y has 143 seats and 84 sold. In front of it 4 seats of a row of 6 are sold.\n"
	if string(out) != want {
		t.Errorf("the page shows\n%s\nwant\n%s", out, want)
	}
}

// The pages have 3 views that the tools have: the time of 1 flight as
// each party holds it and the line of 1 aircraft by the day of the week,
// on the page of the operations centre, and the figures of a cabin's
// machine, on the page of revenue management. Each script is run with
// node on a view by hand.
//
// BA0102 is told 1300 and 1440, and the plan then has 1330 and 1510: the
// 2 parties do not hold the plan's times. N1 flies 2 legs from Monday to
// Friday and 1 on a Sunday, and the world flies a Sunday. Cabin C is on
// sale, was authorised for 8 when it sold, and has 8 seats in the books.
func TestThePagesHaveTheTimesTheLineAndTheFiguresOfACabin(t *testing.T) {
	mux := http.NewServeMux()
	(&Server{Reg: New(time.Minute), World: &doorWorld{mult: 1}}).Routes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/rm/UA", nil))
	rm := rec.Body.String()
	for _, want := range []string{`id="tread"`, `id="trows"`, `id="lread"`, `id="lrows"`, `"/times?flight="`, `"/line?tail="`} {
		if !strings.Contains(nocHTML, want) {
			t.Errorf("the page of the operations centre has no %s", want)
		}
	}
	if !strings.Contains(rm, `+esc(cabinFigures(c))+`) {
		t.Errorf("the page of revenue management does not show the figures of a cabin's machine")
	}
	script := regexp.MustCompile(`(?m)^function (timesHead|timesRows|lineHead|lineRows)\(v\).*$`).FindAllString(nocHTML, -1)
	figures := regexp.MustCompile(`(?m)^function cabinFigures\(c\).*$`).FindString(rm)
	if len(script) != 4 || figures == "" {
		t.Fatalf("the pages have %d of the 4 scripts of the operations centre, and the script of the cabin %q", len(script), figures)
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	file := filepath.Join(t.TempDir(), "views.js")
	js := strings.Join(script, "\n") + "\n" + figures + `
const times={flight:"BA0102",from:"XAA",to:"XBB",std:"1200",sta:"1340",leaves:"1330",lands:"1510",told:true,parties:[
  {party:"departure control",holds:"holds a new time",dep:"1300",arr:"1440",agrees:false},{party:"distribution",holds:"holds a new time",dep:"1300",arr:"1440",agrees:false}]};
console.log(timesHead(times)); console.log(timesRows(times).map(r=>r.join(" | ")).join("\n"));
console.log(timesHead({flight:"BA0098",from:"XAA",to:"XBB",std:"0800",sta:"0940",leaves:"0800",lands:"0940",told:false,parties:[],note:"the carrier told no time of the flight today: each party holds the schedule"}));
const line={tail:"N1",type:"319",cabins:"C8Y131",by_week:true,today:"Sun",week:[
  {day:"Mon",digit:1,legs:[{flight:"UA0001",from:"ORD",to:"BOS",std:"0700",sta:"0900"},{flight:"UA0002",from:"BOS",to:"ORD",std:"1000",sta:"1200"}]},
  {day:"Sat",digit:6,legs:[]},{day:"Sun",digit:7,today:true,legs:[{flight:"UA0003",from:"ORD",to:"DEN",std:"0900",sta:"1130"}]}]};
console.log(lineHead(line)); console.log(lineRows(line).map(r=>r.join(" | ")).join("\n"));
console.log(cabinFigures({state:"on sale",most:8,in_books:8})); console.log(cabinFigures({state:"closed",most:0,in_books:-1}));
`
	if err := os.WriteFile(file, []byte(js), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, file).CombinedOutput()
	if err != nil {
		t.Fatalf("the scripts do not run: %v\n%s", err, out)
	}
	want := `BA0102 XAA–XBB: the plan has it leave at 1330 and land at 1510 (schedule 1200 and 1340). 2 of 2 parties do not hold that.
departure control | holds a new time | 1300 | 1440 | no
distribution | holds a new time | 1300 | 1440 | no
BA0098 XAA–XBB: the plan has it leave at 0800 and land at 0940 (schedule 0800 and 0940). the carrier told no time of the flight today: each party holds the schedule.
N1 319 C8Y131: the schedule has a line for each day of the week. Today is Sun.
Mon | UA0001 ORD–BOS 0700–0900 · UA0002 BOS–ORD 1000–1200
Sat | no leg
Sun (today) | UA0003 ORD–DEN 0900–1130
on sale · authorised for 8 at the most when it sold · 8 seats in the books
closed · the books were not read
`
	if string(out) != want {
		t.Errorf("the pages show\n%s\nwant\n%s", out, want)
	}
}
