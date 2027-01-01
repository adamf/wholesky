package main

import (
	"context"
	"errors"
	"net/url"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The tool of the desk that solves the day.

type recoveryArgs struct {
	Carrier  string `json:"carrier,omitempty"`
	Plan     bool   `json:"plan,omitempty" jsonschema:"true asks the solver for a plan of the day as it is. Carries nothing out"`
	Event    string `json:"event,omitempty" jsonschema:"an event to add to the day of the plan and to nothing else: closure or rate"`
	Airport  string `json:"airport,omitempty" jsonschema:"IATA code of the airport of the event"`
	In       int    `json:"in,omitempty" jsonschema:"minutes from the present to the start of the event"`
	Duration int    `json:"duration,omitempty" jsonschema:"minutes that the event lasts, 180 when not given"`
	Rate     int    `json:"rate,omitempty" jsonschema:"for a rate: the arrivals in an hour that the airport takes"`
	Seconds  int    `json:"seconds,omitempty" jsonschema:"the most seconds that the solver works, 60 at the most; the desk's own limit when not given"`
}

// recoveryText is what the recovery tool says of itself.
const recoveryText = "The desk that solves the day: a plan for the rest of your day when it breaks, for the aircraft and the passengers of all your flights together. A time is in minutes (min) and money in US cents. " +
	"With no argument: policy (passengers, cost and morning: the weights of what the passengers have, of what the day's flying costs and of what the day leaves for the next one, where 1 is the cost as the world charges it; cancels: the most flights that a plan may cancel over those that the day has cancelled for the desk to carry it out with no question to you; auto: true when the desk solves the day by itself, false when it solves only on the lever solve); " +
	"trouble (the lines of yours that the day has broken now: an aircraft with a leg that has no aircraft or no crew, or that leaves more than late_min minutes late), solve_at (the lines in trouble from which the desk solves the day by itself; under that it mends each line alone with the aircraft of the station), clock, carrier, and last: the last plan that the desk made by itself. " +
	"With plan true, or with event: plan is a plan that the solver makes now, and nothing is carried out. event closure with airport, in and duration has the plan for the day with that airport closed; event rate with rate has it with that many arrivals an hour. Use it before a storm or a closure to see what the day would cost and which flights the plan would cancel. " +
	"A plan has at (the time of the world), why, event, the size of the problem (flights that have not landed, aircraft, parties and passengers: the bookings of your own book with their trips), cost and before (the day under the plan and the day with no move, as the solver counts them), bound (a cost that no plan can be under: the distance from cost to bound is the most that a better plan could save), " +
	"lines (each line of the cost by name, with cost under the plan and before with no move), count and before_count (cancelled flights, late flights, delay_min, the passengers with no_seat today, those who are missed: they miss a connection, those who are moved to other flights of yours, pax_delay_min, ferries, and aircraft_out: aircraft that end the day where they must not), " +
	"count and before_count have also passengers (the passengers of the day) and kept (those who fly the flights that they had): passengers is the sum of kept, moved and no_seat. not_in_day is the passengers of bookings with no flight that has not landed: no count of the plan has them. " +
	"book is how much of your book the plan was made from: read (day: 1 read of the bookings of the day; flights: 1 read for each flight; counts: the count of each flight's passengers, where the world has no book of yours), flights (your flights of today), unread (flights whose bookings could not be read), limited (flights whose read gave as many bookings as 1 read takes, so more can be in the book), " +
	"sold (the seats that your book has sold on the flights of today), in_parties (the passengers of the plan's parties on those flights), short (flights where the 2 are not equal), missing (seats sold that are in no party), whole (true when no flight is unread or limited and each flight's parties have its seats sold) and error (the first failure of a read). " +
	"A plan whose book is not whole has a part of your passengers: it moves the others with no count, and the desk carries no such plan out. It mends line by line and says so in why. Ask for the plan again when the book answers, or use the levers swap, ferry, cancel and reaccommodate by hand. " +
	"solve_ms (the milliseconds that the solver took), stopped (its limit of time ended the search, and the plan is the best that it had), steps, and moves. " +
	"A move has kind (delay, cancel, swap, ferry or spare), flight (number and airport of departure), aircraft and was (the aircraft that flies it and the one that the day had), minutes, from and to (of a ferry), forced (the plan did not choose it: the day forces it), cost (what the move costs in the plan, with its passengers), saves (the fall of the day's cost with the step that has the move), why (what that step changed), " +
	"passengers and connecting (the passengers of the flight, and those with another flight in their trip today: a plan that cancels a flight of local passengers in place of one whose passengers connect shows it here). " +
	"last has also choice (take: the desk carried the plan out; lines: it mended line by line; leave: the day stayed as it was) and done: steps (the levers pulled, in words), swapped, held, ferried and refused (moves that the day did not take), then and then_cost (the day after the plan was carried out, as the solver counts it: it is other than count and cost where the day's own rules for crews, queues and gates gave another day). " +
	"What you can do: act with kind recovery and policy sets what you want of a plan, for example policy \"passengers=2 cancels=0\" weighs the passengers double and has each plan that cancels a flight come to you as a decision, and policy \"auto=on\" has the desk solve the day by itself when 3 lines or more are in trouble (a carrier that sets nothing has auto=off: its desk solves only on the lever solve). act with kind solve has the desk solve the day now and carry the plan out. " +
	"The decision that the desk sends has 3 answers: take, lines or leave, with the cost of the day under the plan and with no move. The levers swap, ferry, cancel, retime and reinstate change 1 flight by hand."

func addRecoveryTool(srv *mcp.Server, s *seat) {
	addTool(srv, &mcp.Tool{Name: "recovery", Description: recoveryText},
		func(ctx context.Context, _ *mcp.CallToolRequest, a recoveryArgs) (*mcp.CallToolResult, any, error) {
			code, err := s.carrier(a.Carrier)
			if err != nil {
				return nil, nil, err
			}
			// An event has its kind and its airport. The numbers are of the
			// event, and a number under 0 is none of them.
			if err := errors.Join(both("event", a.Event, "airport", a.Airport), oneOf("event", a.Event, "closure", "rate"),
				count("in", a.In), count("duration", a.Duration), count("rate", a.Rate), count("seconds", a.Seconds)); err != nil {
				return nil, nil, err
			}
			q := url.Values{}
			if a.Plan {
				q.Set("plan", "1")
			}
			if a.Event != "" {
				q.Set("event", a.Event)
				q.Set("airport", a.Airport)
			}
			for name, n := range map[string]int{"in": a.In, "duration": a.Duration, "rate": a.Rate, "seconds": a.Seconds} {
				if n > 0 {
					q.Set(name, strconv.Itoa(n))
				}
			}
			path := "/carrier/" + code + "/recovery"
			if len(q) > 0 {
				path += "?" + q.Encode()
			}
			out, err := s.call(ctx, "GET", path, nil)
			if err != nil {
				return nil, nil, err
			}
			return money(out), nil, nil
		})
}
