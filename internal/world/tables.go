package world

import (
	"errors"
	"io/fs"
	"sort"
	"strconv"
	"strings"
)

// The tables that the schedule by the local clock reads beside the route
// file. Each is in the data directory, and a directory without a table
// compiles without its rule. The schedule by the UTC clock reads none of
// them.
const (
	// statusFile says what became of each carrier of the route file since
	// 2014, each row with the page that says so.
	statusFile = "carrier-status.csv"
	// equipmentFile maps each equipment code of the route file to an
	// aircraft type of the world.
	equipmentFile = "route-equipment.csv"
	// weekdaysFile has the flights of each day of the week as a part of
	// the mean day, for each carrier of the on-time record of the United
	// States and for all of them (scripts/weekdays_bts.py).
	weekdaysFile = "us-weekdays.csv"
)

// allCarriers is the code of the row of the weekdays table for all
// carriers of the record.
const allCarriers = "*"

// readWeekdays reads the weekdays table: for each carrier, the flights
// of each day of the week from Monday to Sunday as a part of the
// carrier's mean day. A directory without the table has none.
func readWeekdays(path string) (map[string][7]float64, error) {
	rows, err := readTable(path)
	if err != nil || rows == nil {
		return nil, err
	}
	out := map[string][7]float64{}
	for _, r := range rows {
		var s [7]float64
		for d, name := range []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"} {
			s[d], _ = strconv.ParseFloat(r[name], 64)
		}
		out[r["carrier"]] = s
	}
	return out, nil
}

// carrierAgg is the routes of 1 designator of the route file. touch is
// the count of its routes from each airport.
type carrierAgg struct {
	name, country, icao string
	routes              []rawRoute
	touch               map[string]int
	// flown says the routes of the carrier outside the United States are
	// from the tables of the flights that were flown (flown.go).
	flown bool
}

// carrierStatus is 1 row of the status table.
type carrierStatus struct {
	// status is flying, ceased, merged, unchecked or unknown.
	status string
	// successor and successorName are the carrier that a merged carrier
	// became, or the new name of a carrier that was renamed.
	successor, successorName string
	note                     string
	// date is when it ceased or merged: a year, or a year and a month.
	date string
}

// readTable reads a table of the data directory with a header line, as
// rows by column name. A directory without the file has no rows.
func readTable(path string) ([]map[string]string, error) {
	r, f, err := openCSV(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	recs, err := r.ReadAll()
	if err != nil || len(recs) == 0 {
		return nil, err
	}
	var out []map[string]string
	for _, rec := range recs[1:] {
		row := map[string]string{}
		for i, name := range recs[0] {
			if i < len(rec) {
				row[name] = strings.TrimSpace(rec[i])
			}
		}
		out = append(out, row)
	}
	return out, nil
}

func readStatus(path string) (map[string]carrierStatus, error) {
	rows, err := readTable(path)
	if err != nil {
		return nil, err
	}
	out := map[string]carrierStatus{}
	for _, r := range rows {
		out[r["code"]] = carrierStatus{status: r["status"], successor: r["successor_code"], successorName: r["successor_name"], note: r["note"], date: r["date"]}
	}
	return out, nil
}

// foldCarriers gives the carriers of the route file what the status
// table says became of them.
//
//  1. A carrier that ceased is not in the world.
//  2. The routes of a carrier that merged go to its successor, when the
//     successor is another carrier of the world. A pair of airports that
//     the successor has already is not doubled: the successor's count of
//     routes at each airport, which gives a route its flights a day, is
//     of the joined network.
//  3. A carrier that merged into a new company with its own code stays,
//     with the successor's name.
//  4. A carrier whose successor is not a carrier of the world stays,
//     with the successor's code and name.
//  5. A carrier that merged with no code for the successor stays under
//     its code, with the successor's name.
//  6. A carrier that flies under a new name has that name. A carrier
//     that the table does not settle (unchecked, unknown) and a carrier
//     that the table does not have stay as they are.
//
// A successor that itself merged or ceased is followed to its end.
func foldCarriers(agg map[string]*carrierAgg, status map[string]carrierStatus) {
	// end is the code that a carrier's routes go to, the name of that
	// carrier when the table gives one, and whether it ceased.
	end := func(code string) (to, name string, gone bool) {
		for step := 0; step < 8; step++ {
			s, ok := status[code]
			switch {
			case !ok:
				return code, name, false
			case s.status == "ceased":
				return code, name, true
			case s.status != "merged" || s.successor == "":
				return code, name, false
			}
			code, name = s.successor, s.successorName
		}
		return code, name, false
	}
	codes := make([]string, 0, len(agg))
	for code := range agg {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		a := agg[code]
		to, name, gone := end(code)
		if gone {
			delete(agg, code)
			continue
		}
		if to == code {
			s := status[code]
			if s.successorName != "" && (s.status == "merged" || (s.status == "flying" && strings.Contains(s.note, "renamed"))) {
				a.name = s.successorName
			}
			continue
		}
		delete(agg, code)
		into := agg[to]
		if into == nil {
			if name != "" {
				a.name = name
			}
			a.icao = ""
			agg[to] = a
			continue
		}
		have := map[string]bool{}
		for _, r := range into.routes {
			have[r.src+"/"+r.dst] = true
		}
		for _, r := range a.routes {
			if !have[r.src+"/"+r.dst] {
				have[r.src+"/"+r.dst] = true
				into.routes = append(into.routes, r)
				into.touch[r.src]++
			}
		}
	}
}

// readEquipment reads the table of the equipment codes of the route
// file: each code with the type of the world that flies its routes. A
// code with no type is a freighter or a helicopter.
func readEquipment(path string) (map[string]string, error) {
	rows, err := readTable(path)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, r := range rows {
		out[r["code"]] = r["type"]
	}
	return out, nil
}

// typesOf is the types of the world that a route's row of the route file
// names, each once, in the order of the row. It is empty for a row with
// no code that the table has a type for.
func typesOf(table map[string]string, codes string) []string {
	var out []string
	for _, code := range strings.Fields(codes) {
		t := table[code]
		if t == "" {
			continue
		}
		seen := false
		for _, o := range out {
			seen = seen || o == t
		}
		if !seen {
			out = append(out, t)
		}
	}
	return out
}
