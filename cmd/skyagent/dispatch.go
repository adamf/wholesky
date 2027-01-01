package main

import (
	"context"
	"net/url"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The tool of the dispatch desk.

type dispatchArgs struct {
	Carrier string `json:"carrier,omitempty"`
	Flight  string `json:"flight,omitempty" jsonschema:"a flight of the day, e.g. UA0117, for its release in full"`
	Board   string `json:"board,omitempty" jsonschema:"boarding point IATA code of that flight"`
	Extra   *int   `json:"extra,omitempty" jsonschema:"a trial: minutes of holding fuel over the rules, 0 to 120. Sets nothing"`
	Tanker  string `json:"tanker,omitempty" jsonschema:"a trial: on or off, for fuel for the next leg. Sets nothing"`
}

// dispatchText is what the dispatch tool says of itself.
const dispatchText = "The dispatch desk: the release of each of your flights before it leaves. A weight is in kg (kilograms), a time in minutes (min), and money in US cents. " +
	"With no argument: policy (extra_min: the minutes of holding fuel that each flight carries over its rules, and tanker: whether a flight carries fuel for the next leg of its aircraft), policy_text, and day: the releases that the desk has given so far, in numbers. " +
	"day has flights; alternate_required (the flights whose rules require an alternate with the day's weather at the destination) and alternate_carried (those that carry fuel to one); block_kg (the fuel at the gates), burn_kg (the fuel burned) and fuel_cost (the fuel that each flight takes at its gate at the price of that airport: it is your scorecard's fuel line); extra_kg (your extra minutes as fuel) and carry_kg (the fuel burned to carry fuel); tankered, tanker_kg and tanker_saving (the flights that carry fuel for their next legs, that fuel, and what it saves); left_behind, cargo_left_kg and bags_left_kg (the flights that are over a weight limit and leave cargo, and then checked bags, behind); over (the flights that are still over a limit, most often the fuel that the tanks hold); held and diverted (the flights that held in the air for a destination that took no landing, and those that then went to their alternates). " +
	"releases is the releases with something to say: an alternate that the rules require, payload left behind, a limit that the flight is over, fuel for the next leg, or a hold in the air. It has 200 at most: the flights that held in the air are first, then the flights that leave payload or are over a limit, then the others, each group in the order of the flights' times. " +
	"With flight and board: flight is the release of that flight in full. released is the time at which the desk gave it, 60 minutes before the flight's time; with no released it is what the desk would give now, and it can change. rules is the rules that the fuel follows (14 CFR 121.639 for a flight of a carrier of the United States inside the 48 contiguous states, 121.645 or 121.641 for its other flights, and the European scheme, CAT.OP.MPA.181, for each other carrier). route_min is the minutes in the air, with the minutes of a route around an airspace. alternate is the nearest airport that is open and suitable for the type, alternate_km its distance from the destination, alternate_required whether the rules require it, and alternate_why the reason. The parts of the fuel: taxi_kg, trip_kg (carry_kg of it is the fuel that carries fuel), contingency_kg, alternate_kg (0 when the rules require no alternate), final_reserve_kg, extra_kg (your extra_min), tanker_kg (fuel for the next leg, with tanker_saving) and block_kg, the total. hold_min is the minutes that the flight can hold at its destination before it must leave for its alternate, and endurance_min the time that its fuel lasts from the take-off. zero_fuel_kg, takeoff_kg and landing_kg are the weights, and max_zero_fuel_kg, max_takeoff_kg, max_landing_kg and tanks_kg the limits. passengers and cargo_kg are what it carries; cargo_left_kg and bags_left_kg what it leaves behind; over each limit that it is still over. tanker_in_kg is the fuel that the leg before carried for it, and fuel_cost the price of the fuel that it takes at its gate. air_hold_min is the minutes that it held in the air and flew to its alternate, and landed the airport where it landed in place of its own. " +
	"With extra or tanker: trial is the money of a policy before you set it. in_force and trial are the day under each policy, worked out for all your flights of the day that fly, with the fields of day. saving is the fuel cost in force less the fuel cost of the trial: it is negative when the trial costs more. text says the same in words. A trial sets nothing. " +
	"What you can do: act with kind extrafuel and minutes sets the extra minutes. More minutes let a flight hold longer when its destination closes or has weather under the limits, before it goes to its alternate, where its passengers cost you the way on and what the law owes them. They cost fuel to carry on each flight. act with kind tanker and policy on or off sets the fuel for the next leg. A release that the desk has given does not change."

func addDispatchTool(srv *mcp.Server, s *seat) {
	addTool(srv, &mcp.Tool{Name: "dispatch", Description: dispatchText},
		func(ctx context.Context, _ *mcp.CallToolRequest, a dispatchArgs) (*mcp.CallToolResult, any, error) {
			code, err := s.carrier(a.Carrier)
			if err != nil {
				return nil, nil, err
			}
			if err := both("flight", a.Flight, "board", a.Board); err != nil {
				return nil, nil, err
			}
			q := url.Values{}
			if a.Flight != "" {
				q.Set("flight", a.Flight)
				q.Set("board", a.Board)
			}
			if a.Extra != nil {
				q.Set("extra", strconv.Itoa(*a.Extra))
			}
			if a.Tanker != "" {
				q.Set("tanker", a.Tanker)
			}
			path := "/carrier/" + code + "/dispatch"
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
