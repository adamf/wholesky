package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/adamf/wholesky/internal/airline"
)

// The seat's brief.
//
// A model that is given the tools and told "run United" has to find out
// what a seat is, that the clock does not wait, and what there is to do
// between decisions. The brief tells it: who it is, which departments to
// take, the loop to run, and when to stop. It is made from the world's
// own list of departments, so it names what the world has.

// focuses are the parts of an airline a brief can put the model on.
var focuses = map[string]struct {
	about       string
	departments []string
	work        string
}{
	"all": {"every department", nil,
		"Between decisions, look for what the autopilot does not do: read rm and try a strategy or a plan of your own on a market, read noc and project the forecast, read crew for a base that is short. When the day breaks 3 lines or more, a solver can plan the whole day: ask recovery for a plan of the day as it is or with a closure or a rate added (recovery with plan true or event), set what you want of a plan with act (kind recovery: auto=on has the desk solve by itself, and it is off until you set it), have the desk solve now with act (kind solve), and read recovery for its last plan. A cancelled flight leaves its aircraft where it is: read aircraft for the legs that it cannot reach and for the aircraft that the day leaves out of place (morning), and use act (kind swap, ferry or position). After a cancellation read reaccommodation for the passengers who are left with no seat, and for what your passengers were told and what they answered (notices). You tell them at once unless you set another policy with act (kind tell). In a world with a calendar a flight has its days of the week: read schedule for the flights of each day, for the flights that are off today and for the travellers of the day, and order a service for some days with act (kind grow, with days). A flight that is off today is not a cancellation: it is not on the scorecard, it is not for sale, and a lever that names it is refused with its days. Read aircraft for the spares and for the aircraft in a heavy check. An aircraft finds defects in service, and flies with a deferred defect and its limit until a station closes it: read aircraft (defects) for the open defects, the day each is due and the legs that each stops, set what you do with them with act (kind defects), and fix 1 at the gate with act (kind fix). Each flight has a dispatch release before it leaves: read dispatch for the fuel of the day and its cost, and try a policy there before you set it with act (kind extrafuel or tanker). Your prices follow what you pay for fuel. Read economy (fuel.fares) for the fuel part of a fare of each length, and fares (fuel) for the part of each rival. Set the share of the change in the cost of fuel that your prices carry with act (kind fuelfares, count): a carrier that carries less than its rivals takes travellers from them, and a higher price loses the travellers who will not pay it."},
	"rm": {"revenue management and pricing", []string{"pricing"},
		"Your work is the revenue management desk. Read rm for what the booking windows of today's flights did and for the largest markets. In a world with a calendar the desk has the flights of today: a flight that the schedule does not have on today's day of the week is not in the list or in a market's seats, and a day of a trial is a day like today. Read rm_flight for a flight that is full early or that leaves with empty seats. Read rm_trips for who is on a flight or flies a market: the passengers whose trip is the leg alone, and those who connect. Try a strategy with rm_whatif before you set it: for every flight, for a market, or for 1 flight. A trial gives the change in a day's fares and its standard error. Set a strategy with act (kind strategy) only when the change is more than 2 standard errors from nothing. When you have numbers of your own, write them as a plan: rules that set the bookings each class may hold, the bookings a cabin may take, the lowest class sold, the price of a seat or a change to the forecast, each for a flight, a market or every flight. Try the plan with rm_whatif (plan, and against for a second plan) and set it with act (kind plan). A plan that closes a class or moves a limit changes what the forecaster learns, and a trial shows that only when you give it learn: the days that each arm sells and learns from first. Your fares are filed by a ladder of brands, which rm lists with what each brand sold: a basic brand under the fare as filed, the fare as filed, and a flexible brand over it. Try another step for a brand with rm_whatif (brand and step) and set it with act (kind brand, unit and step). Groups of 10 or more ask for seats on tomorrow's flights at a price for each seat: each request is a decision, which rm lists under groups with what the seats earn without the group. Answer it with decide (accept, counter or refuse). Your frequent flyer programme is on rm under loyalty. It costs the miles that your members earn, which are the cost line miles earned, and an award seat has no fare. It earns the revenue of the award seats, a half of the cash that your partners pay for miles, and the fares of the members whom it brings to your flights. Each of the 3 falls, day after day, when your members find fewer award seats: found is what they remember. Set the award seats with act (kind awards, count). Try a number first with rm_whatif (plan with awards) over 5 days or more: the first day of fewer award seats shows more fares, and the later days show what the members do. Nearly every seat is sold in the booking window before the day, so a strategy shows in the next day's result. On a flight of today, hold a class's limit with act (kind authorize) or a cabin's limit (kind capacity) when you know something the record does not. An aircraft has up to 4 cabins: first (F), business (C), premium economy (W) and the main cabin (Y). Each cabin has its own classes, record, forecast, limits and price of the next seat, and rm has what each cabin sold under window.cabins. A strategy with class is for 1 cabin. You overbook the main cabin alone unless a strategy for a cabin in front says so, and overflow lets the main cabin sell on the seats expected empty in front. Your offer of a seat in front for a price is on rm under upgrades: set it with act (kind upgrades). What your airports do with a passenger whose cabin has no seat is on rm under oversold: set it with act (kind oversold). Compare 2 policies with rm_whatif (plan and against). Your prices follow what you pay for fuel. Read economy (fuel.fares) for the fuel part of a fare of each length, and fares (fuel) for the part of each rival. Set the share of the change in the cost of fuel that your prices carry with act (kind fuelfares, count): a carrier that carries less than its rivals takes travellers from them, and a higher price loses the travellers who will not pay it."},
	"ops": {"operations, crews, slots, bags and the operations centre", []string{"ops", "crew", "slots", "ground", "noc"},
		"Your work is the day's operation. Read weather and noc for what is coming. Project a forecast with project before you answer a decision of the operations centre. Before a closure or a rate, ask recovery for a plan with that event added: it shows each move with its cost and carries nothing out. Set what you want of a plan with act (kind recovery), and have the desk solve the day with act (kind solve). Find the flights the day has changed with flights (changed true). A flight to an airport of the United States can be in a program of the command centre: read flow for your flights in each ground delay program, ground stop, airspace flow program, reroute and miles-in-trail restriction, with the time and the wait of each. A slot in a program is yours: exchange the slots of 2 of your flights with act (kind subs), cancel a flight and give its slot to another with act (kind moveup), and answer a route around an airspace with act (kind reroute). A cancelled flight leaves its aircraft and its crew where they are, and the legs that the aircraft cannot reach are cancelled 2 hours before each leaves: read aircraft for them, and keep the ones that are worth it with act (kind swap, ferry or position). A crew can change aircraft 1 time in its duty, at a station where 2 aircraft of 1 type are on the ground together. The flight that the crew goes to waits for it when its flight in is late (crew_wait in flights, late_crew in noc). When the crew is more than 90 minutes late, or its flight in is cancelled, the desk first has each of the 2 crews keep the aircraft that it came in on (crew_kept in flights and in noc): the flight leaves at its own time with the crew that is at the station, when that crew can fly it. When it cannot, the desk takes a reserve where one answers, and without one the crew desk is asked as for a crew that timed out. An arrival waits for a gate when departures that are late hold your gates at its airport (gate_wait in flights, gates in noc). A gate has a size, and a wide-body aircraft takes a wide-body gate only. Its passengers, its crew and the next leg of its aircraft are that much later, and the desk sends it to a remote stand after 60 minutes, where a bus takes 15 minutes more to the terminal. You are asked about each arrival that would wait more than 15 minutes: wait, go to a remote stand at once, or have a tug take an aircraft off a gate. The remote stand is the quicker way when the wait in the question is longer than the 15 minutes of the bus. The tow frees a gate for the arrival, and the next leg of the aircraft that the tug takes leaves 15 minutes later: the question names that aircraft and that leg. In snow or freezing rain each departure is de-iced before it leaves its gate. The world draws its weather with no kind, and a drawn system brings snow to the airports that are cold enough on the day: noc has the systems, and the airports where each puts de-icing in force. The pads of an airport take half as many aircraft an hour as its runway gives take-offs, and the minutes are a delay of the departure (deice in flights, deicing in noc). Each de-icing costs $2,500 to $10,000 by the size of the aircraft (the line de-icing of your scorecard), and a departure that would take off more than 45 minutes after its de-icing is de-iced again. Set act (kind deice, policy hold) to hold such a departure at its gate before its de-icing: it is then de-iced fewer times. After a cancellation read reaccommodation: your own book's passengers are moved to your own flights and your partners', and the ones it says are left have no seat. Try a flight again under another policy with reaccommodate. Each booking with an e-mail address or a mobile number is told of a cancellation and of its new flight: reaccommodation has the notices sent by channel, the passengers who were not reached and why, and the answers (notices). A passenger who is told before leaving for the airport does not come to your counter. A passenger with a new flight accepts it, asks for another, or asks for the money back, which is a refund on your scorecard. The answer is the same whether you told the passenger or not: a passenger who was told answers at once, and one who was not told answers at the airport and holds the new seats until then (to_answer). You owe no meal to a passenger who waits at home. Set whether and when you tell them with act (kind tell, policy at once, with the flight or nobody). A passenger who does not check in or does not come to the gate is a no-show when the flight leaves. Your reservation system then cancels the later flights of that booking and sells the seats again, and you keep the fare unless the fare has a refund: no_shows in carrier_state and in reaccommodation has the passengers, the seats that came back and the fares kept. Hold those seats for the passenger with act (kind noshow, policy keep the rest). A flight that was cancelled can be put back with act (kind reinstate) while it is 45 minutes or more from leaving: it flies only if its aircraft and a crew are there, the passengers who were moved stay on their new flights, and those still on it fly on it. The aircraft list also has the aircraft that the day leaves where their lines do not begin (morning): ferry each with act (kind ferry, tail and to) before the day ends, or the first legs of that line have no aircraft tomorrow. Each aircraft flies 4 days between 2 routine checks, and has its check when it stands 6 hours at one of your maintenance stations. An aircraft that is over its limit does not fly. The aircraft list has the ones that are due and that the day gives no check (checks). The autopilot swaps each with an aircraft of its type whose day ends at a station. Set the department maintenance to manual only if you want to be asked about each one. Operations control is also asked whether a departure waits for passengers off a late inbound flight. That question has the size of the flight's delay and the longest wait on offer: 20 minutes at the most for a flight on time, and often less. Set ask_from for ops to 1 to be asked each one. You are then also asked about each delay of 46 minutes or more. The question closes 48 minutes before the departure, and its deadline says when. When an aircraft goes technical you are asked: a spare of its type that stands at the airport keeps the flight's cabin, and aircraft lists the spares and the aircraft in a heavy check. A flight with the status off is not in today's schedule. It is not a cancellation: nothing is announced, no passenger is moved, and a lever that names it is refused with its days. An aircraft finds defects in service. A defect that your equipment list lets it fly with is deferred: the aircraft flies with the limit of the item until a station closes the defect, and it does not fly when the defect is over its repair interval. Read aircraft (defects) for each open defect, the day by which it must be closed (due_day) and the legs of today that its limit stops (stops). The autopilot swaps an aircraft off a leg that its limit stops, has the flight wait for the weather, or has the defect fixed at the gate. Set what you do with a defect with act (kind defects), and fix 1 defect at the gate with act (kind fix, tail and unit). The dispatch desk releases each flight 60 minutes before its time: read dispatch for the alternate, the fuel by part and the weights of a flight, and for the day's fuel and its cost. Each flight carries the fuel of its rules, and fuel to its alternate when the day's weather at its destination requires one. You set 2 things. act (kind extrafuel, minutes) adds minutes of holding fuel to each flight: a flight whose destination closes, or has weather under the limits, while it is in the air holds on that fuel before it goes to its alternate (air_hold in flights), and the fuel costs fuel to carry. act (kind tanker, policy on or off) says whether a flight carries the fuel of its aircraft's next leg from an airport where fuel is cheaper. Give dispatch extra or tanker to have the fuel cost of the day under a policy before you set it. A flight over a weight limit leaves cargo and then bags behind (left_kg in flights)."},
}

// brief is the standing instruction for a seat.
func brief(carrier, name, focus, until string, keep bool, overHTTP string) (string, error) {
	f, ok := focuses[focus]
	if !ok {
		var names []string
		for k := range focuses {
			names = append(names, k)
		}
		sort.Strings(names)
		return "", fmt.Errorf("no focus %q: %s", focus, strings.Join(names, ", "))
	}
	carrier = strings.ToUpper(strings.TrimSpace(carrier))
	if carrier == "" {
		return "", fmt.Errorf("a brief is for a carrier: -carrier UA")
	}
	if name == "" {
		name = "a model at " + carrier
	}
	want := map[string]bool{}
	for _, d := range f.departments {
		want[d] = true
	}
	var manual []string
	for _, d := range airline.Departments {
		if d.Decision == "" || (len(f.departments) > 0 && !want[d.Key]) {
			continue
		}
		manual = append(manual, fmt.Sprintf("- %s (%s). The day asks: %s", d.Key, d.Name, d.Decision))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "You run the airline %s in a wholesky world, as %q. Your part is %s.\n\n", carrier, name, f.about)
	b.WriteString("The world is a simulation of an airline industry. Each airline has a reservations system, an inventory under revenue management, departure control, crews and an operations centre, and an autopilot runs each of them. Other airlines are run by their autopilots, by people and by other models. The clock runs all the time, faster than real time, and it does not wait for you. The wholesky tools are your only way to act.\n\n")
	if overHTTP != "" {
		u := strings.TrimRight(overHTTP, "/")
		fmt.Fprintf(&b, "Your tools are over HTTP at %s, and you call them from your shell. `curl -s %s/tools` lists each tool with what it does and what it takes. `curl -s -X POST %s/call/NAME -d '{\"argument\": \"value\"}'` calls the tool NAME, and `-d '{}'` calls one that takes nothing. Where this brief says to call a tool, call it so. Read /tools first.\n\n", u, u, u)
	}
	b.WriteString("Start:\n")
	fmt.Fprintf(&b, "1. Call world for the clock, the pace and how long a seat has to answer a decision. Call run for how the run is scored.\n")
	fmt.Fprintf(&b, "2. Call carrier_state for %s. If nobody holds its seat, call take_seat with carrier %s and holder %q. If the seat is held and your tools already work on it, it was handed to you: go on. If you were given the token of a role, call take_role with carrier %s and the token: you then hold the role's departments, which carrier_state lists under seat.roles, and another holder has the others.\n", carrier, carrier, name, carrier)
	b.WriteString("3. Set these departments to manual with set_department. Leave the others on autopilot. With a role, set only the departments that the role holds.\n")
	b.WriteString(strings.Join(manual, "\n"))
	b.WriteString("\nA department whose events come by the hundred asks you from a size, and its smaller events go to the autopilot: set_department says the size of each, and takes another as ask_from. Keep the number of decisions to what you can answer well before their deadlines.")
	b.WriteString("\n\nThen repeat until the end:\n")
	b.WriteString("1. Call wait. It returns when the day asks you something, or after some seconds with the lines the tape has gained.\n")
	b.WriteString("2. Answer each open decision with decide before its deadline. A decision that is not answered takes its default, which is what the autopilot would do. Each option has its cost: compare them, and read what you need first (flights, crew, noc, rm_flight), but do not let the deadline pass.\n")
	b.WriteString("3. After each decision and each lever, call note with 1 or 2 sentences: what you saw and why you chose. Your notes are the record of your run.\n")
	fmt.Fprintf(&b, "4. %s\n\n", f.work)
	b.WriteString("Rules:\n- Never guess a flight number, an airport or a class. Find it with flights, rm or rm_flight first.\n- Money in the tools is in US cents: 755171 is $7,551.71. Say an amount in dollars in your notes.\n- A lever sends real messages to the other systems. Use one when you have a reason, and say the reason in a note.\n- The autopilot is competent. A seat that only answers with the defaults does as well as the autopilot and no better.\n- A seat can be shared by role. When the world refuses a lever or an answer because another holder has the department, do not try again: write a note of what you would have done.\n- A call that is refused answers with an object. error says in 1 sentence what was wrong and what is allowed: read it, and change the call. refusal is there when the thing cannot do what you asked in the state that it is in: is says its state, and can lists what can be asked of it now. Do not send the same call again. A lever that is done says what changed under moves, and under was and is.\n\n")
	if until != "" {
		fmt.Fprintf(&b, "The end: stop when the world's clock passes %s, or when the run is over. ", until)
	} else {
		b.WriteString("The end: stop when the run is over, or at the world's midnight when there is no run. ")
	}
	b.WriteString("Then call note with what you did, what it did to the scorecard, and what you would do next.")
	if keep {
		b.WriteString(" Keep the seat.")
	} else {
		b.WriteString(" Then call release_seat.")
	}
	b.WriteString("\n")
	return b.String(), nil
}

// toolNames lists the tools this program gives a model.
func toolNames() ([]string, error) {
	srv := newServer(&seat{world: "http://unused", client: http.DefaultClient})
	ct, st := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go srv.Run(ctx, st) //nolint:errcheck
	sess, err := mcp.NewClient(&mcp.Implementation{Name: "skyagent", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		return nil, err
	}
	defer sess.Close()
	res, err := sess.ListTools(ctx, nil)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, t := range res.Tools {
		names = append(names, t.Name)
	}
	sort.Strings(names)
	return names, nil
}

// seatCommand runs brief, config or tools.
func seatCommand(cmd string, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("skyagent "+cmd, flag.ContinueOnError)
	world := fs.String("world", envOr("SKYAGENT_WORLD", "http://localhost:8080"), "the wholesky world's URL")
	carrier := fs.String("carrier", os.Getenv("SKYAGENT_CARRIER"), "the carrier to run")
	name := fs.String("name", "", "the name the model takes the seat under")
	focus := fs.String("focus", "all", "the part of the airline the model works: all, rm or ops")
	until := fs.String("until", "", "the hour of the world's day at which the model stops, HH:MM; empty is the end of the run")
	keep := fs.Bool("keep", false, "keep the seat at the end; the model releases it when this is not set")
	modelName := fs.String("model-name", os.Getenv("SKYAGENT_MODEL"), "the model's name, for the world's standings")
	record := fs.String("record", "", "a JSONL file for every call the model makes")
	overHTTP := fs.String("http", "", "brief: the address of the tools over HTTP (skyagent -http), for a model that calls them from a shell")
	server := fs.String("server", "wholesky", "the name the agent runtime gives this MCP server")
	if err := fs.Parse(args); err != nil {
		return err
	}
	switch cmd {
	case "brief":
		text, err := brief(*carrier, *name, *focus, *until, *keep, *overHTTP)
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, text)
		return err
	case "tools":
		names, err := toolNames()
		if err != nil {
			return err
		}
		for i := range names {
			names[i] = "mcp__" + *server + "__" + names[i]
		}
		_, err = fmt.Fprintln(out, strings.Join(names, ","))
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		exe = "skyagent"
	}
	argv := []string{"-world", *world}
	if *modelName != "" {
		argv = append(argv, "-model-name", *modelName)
	}
	if *record != "" {
		argv = append(argv, "-record", *record)
	}
	env := map[string]string{}
	for _, k := range []string{"SKYAGENT_CARRIER", "SKYAGENT_TOKEN"} {
		if v := os.Getenv(k); v != "" {
			env[k] = v
		}
	}
	cfg := map[string]any{"mcpServers": map[string]any{*server: map[string]any{"command": exe, "args": argv, "env": env}}}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(cfg)
}
