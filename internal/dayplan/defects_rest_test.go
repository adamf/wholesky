package dayplan

import (
	"reflect"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// restWorld is a schedule of United with aircraft that have days with no
// leg. The hub is Chicago. N1, N3 and N5 fly each day: N1 from Chicago to
// Boston and back, N3 and N5 from Minneapolis to Boston and back. 2
// aircraft or more end each day at Minneapolis, so it is a station on
// each day, and Denver and Boston are none.
//
// N2 flies from Minneapolis, N4 from Denver and N6 from Chicago, on the
// days 13457: each has no leg on a Tuesday. N6 leaves Chicago at 0010 and
// comes back at 2330. N10 flies from Minneapolis on the days 1457: it has
// no leg on a Tuesday and a Wednesday. N12 flies Denver, Boston and
// Minneapolis on a Monday, and Minneapolis, Boston and Chicago on a
// Wednesday: its first leg of the week by the minute is from Denver, and
// its first leg after a Tuesday is from Minneapolis.
func restWorld() *world.Manifest {
	on := func(days string, f world.Flight) world.Flight {
		f.Days = days
		return f
	}
	return &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg738("0001", "ORD", "BOS", 7*60, 9*60, "N1"),
		leg738("0002", "BOS", "ORD", 10*60, 12*60, "N1"),
		on("13457", leg738("0011", "MSP", "BOS", 6*60, 8*60+30, "N2")),
		on("13457", leg738("0012", "BOS", "MSP", 10*60+30, 13*60, "N2")),
		leg738("0021", "MSP", "BOS", 7*60, 9*60+30, "N3"),
		leg738("0022", "BOS", "MSP", 11*60+30, 14*60, "N3"),
		on("13457", leg738("0031", "DEN", "BOS", 6*60, 9*60+30, "N4")),
		on("13457", leg738("0032", "BOS", "DEN", 11*60, 15*60, "N4")),
		leg738("0041", "MSP", "BOS", 8*60, 10*60+30, "N5"),
		leg738("0042", "BOS", "MSP", 12*60+30, 15*60, "N5"),
		on("13457", leg738("0051", "ORD", "BOS", 10, 2*60+10, "N6")),
		on("13457", leg738("0052", "BOS", "ORD", 21*60+30, 23*60+30, "N6")),
		on("1457", leg738("0061", "MSP", "BOS", 9*60, 11*60+30, "N10")),
		on("1457", leg738("0062", "BOS", "MSP", 13*60+30, 16*60, "N10")),
		on("1", leg738("0071", "DEN", "BOS", 5*60, 8*60+30, "N12")),
		on("1", leg738("0072", "BOS", "MSP", 11*60, 13*60+30, "N12")),
		on("3", leg738("0073", "MSP", "BOS", 9*60+30, 12*60, "N12")),
		on("3", leg738("0074", "BOS", "ORD", 14*60, 16*60, "N12")),
	}}
}

// restMonday is the Monday, day 0, of the tests with restWorld.
var restMonday = time.Date(2027, 1, 25, 0, 0, 0, 0, time.UTC)

// An aircraft that has no leg on a day keeps its open defects, and a
// station where it stands does the work in that stand.
//
// Each defect is from the day before the Monday, day 0, with 10 days to
// close it. The work on an exterior light is 45 minutes and needs a part.
// 45 minutes of 2 mechanics at 90 dollars an hour are 135 dollars, the
// part is 400 dollars, and the sending of a part to a station that does
// not have it is 1,500. The work on a passenger seat is 60 minutes with no
// part: 180 dollars.
//
// N2 has a light whose part Minneapolis has ordered: it is there for a
// stand that begins on day 1 or later, so the night of the Monday does not
// close the defect. On the Tuesday N2 has no leg and stands at
// Minneapolis. That stand has the part, and closes the defect. On the
// Wednesday N2 has it as closed at Minneapolis for 2,035 dollars. N2 has
// a seat from 2 days before too, which the night of the Monday closes: on
// the Tuesday, when N2 has no leg, the list has it as closed for 180
// dollars.
//
// N4 has a light and stands at Denver. On the Tuesday the defect is open,
// and N4 is in the list of the carrier's defects though it has no leg. On
// the Wednesday the defect is still open, with the day on which it was
// found and its last day.
//
// N6 has a seat. The night of the Monday at Chicago is 40 minutes, and the
// work is 60: the defect stays open. The stand of the Tuesday goes on to
// 0010 on the Wednesday. Its work begins at the first minute of the
// Tuesday, and is done at 0100: 1,380 minutes before the Wednesday.
//
// N10 has a light whose part is at Minneapolis from day 2, and has flown
// 3 days since its check when the Monday ends. It came to Minneapolis at
// 1600 on the Monday. The stand of the Tuesday does not have the part: the
// Wednesday begins with a stand of 1,920 minutes, of which the 480 before
// the Tuesday are gone. The stand of the Wednesday has the part, and the
// work is done at 0045 on the Wednesday, 1,395 minutes before the
// Thursday: an aircraft that stood a day has had its check, so the second
// day of the stand does not give 6 hours to a check first. The Thursday
// begins with a stand of 3,360 minutes, of which 1,920 and the 45 of the
// work are gone.
//
// N12 has a light as N2 has. On the Tuesday it stands at Minneapolis, where
// its first leg of the Wednesday leaves, and not at Denver, where its
// first leg of the week by the minute leaves.
//
// Before, the Tuesday had no state for an aircraft with no leg, and the
// Wednesday began with each of them clean: no defect was closed, and no
// work was costed.
func TestAnAircraftThatRestsKeepsItsDefects(t *testing.T) {
	m := restWorld()
	light, seat := mxItem(t, "33-41"), mxItem(t, "25-21")
	ordered := func(lk string, day int) Defect {
		d := newDefect(lk, light, -1, 13*60, "MSP")
		d.PartAt, d.PartDay, d.Shipped = "MSP", day, true
		return d
	}
	for _, tail := range []string{"N2", "N10", "N12"} {
		if draw(tail+"#-1", "part", "MSP")%PartStock == 0 {
			t.Fatalf("Minneapolis has the part for %s in its store: the test needs a part that is sent", tail)
		}
	}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Calendar: restMonday, Checks: map[string]CheckState{
		"UA/N2":  {Days: 1, Since: 13*60 - 24*60, Used: mxBusy, Defects: []Defect{ordered("UA/N2", 1), newDefect("UA/N2", seat, -2, 13*60, "MSP")}},
		"UA/N4":  {Days: 1, Since: 15*60 - 24*60, Used: mxBusy, Defects: []Defect{newDefect("UA/N4", light, -1, 13*60, "DEN")}},
		"UA/N6":  {Days: 0, Since: 23*60 + 30 - 24*60, Used: mxBusy, Defects: []Defect{newDefect("UA/N6", seat, -1, 13*60, "BOS")}},
		"UA/N10": {Days: 2, Since: 16*60 - 24*60, Used: mxBusy, Defects: []Defect{ordered("UA/N10", 2)}},
		"UA/N12": {Days: 1, Since: 18*60 - 24*60, Used: mxBusy, Defects: []Defect{ordered("UA/N12", 1)}},
	}})
	stations := func(day string) {
		t.Helper()
		if st := p.Stations(m, "UA"); len(st) != 2 || st[0] != "MSP" || st[1] != "ORD" {
			t.Fatalf("the stations of the %s are %v, want MSP and ORD", day, st)
		}
	}
	stations("Monday")
	if ad := defectsOf(t, p, m, "N2", 24*60); len(ad.Open) != 2 || len(ad.Tonight) != 1 || ad.Tonight[0] != "N2#-2" {
		t.Fatalf("N2 at the end of the Monday: %+v, want 2 open and the seat closed in the night", ad)
	}
	for _, tail := range []string{"N4", "N6", "N10", "N12"} {
		if ad := defectsOf(t, p, m, tail, 24*60); len(ad.Open) != 1 || ad.Open[0].ID != tail+"#-1" || len(ad.Tonight) != 0 {
			t.Fatalf("%s at the end of the Monday: %+v", tail, ad)
		}
	}

	p.Rebuild(m, onTime)
	if flying, off := p.Flying(); flying != 6 || off != 12 || p.CalendarDay().Weekday() != time.Tuesday {
		t.Fatalf("on the %s %d flights fly and %d are off", p.CalendarDay().Weekday(), flying, off)
	}
	stations("Tuesday")
	// On the day of the stand each aircraft is in the list of the defects,
	// with where it stands when that is a station and what the stand
	// closes.
	for _, c := range []struct {
		tail, at string
		tonight  int
	}{{"N2", "MSP", 1}, {"N4", "", 0}, {"N6", "ORD", 1}, {"N10", "MSP", 0}, {"N12", "MSP", 1}} {
		ad := defectsOf(t, p, m, c.tail, 12*60)
		if len(ad.Open) != 1 || ad.Open[0].ID != c.tail+"#-1" || ad.NightAt != c.at || len(ad.Tonight) != c.tonight {
			t.Errorf("%s on the Tuesday, when it has no leg: %+v, want 1 open, the stand at %q and %d closed in it", c.tail, ad, c.at, c.tonight)
		}
	}
	if two := defectsOf(t, p, m, "N2", 12*60); len(two.Closed) != 1 || two.Closed[0].ID != "N2#-2" || two.Closed[0].At != "MSP" || two.Closed[0].Cost != 18000 {
		t.Errorf("the defects of N2 that the night of the Monday closed, on the Tuesday: %+v, want the seat at MSP for 18000 cents", two.Closed)
	}
	// A pass over a line with no leg on the day has no aircraft to work,
	// and the stand is as it was.
	was := p.Snapshot(m)
	p.work(m, []string{"UA/N2", "UA/N3"}, 12*60, true)
	if now := p.Snapshot(m); !reflect.DeepEqual(was.Maint["UA/N2"], now.Maint["UA/N2"]) || !reflect.DeepEqual(was.Night["UA/N2"], now.Night["UA/N2"]) {
		t.Errorf("N2 on the Tuesday after a pass over its line: %+v and %+v, want %+v and %+v as before", now.Maint["UA/N2"], now.Night["UA/N2"], was.Maint["UA/N2"], was.Night["UA/N2"])
	}

	p.Rebuild(m, onTime)
	if flying, off := p.Flying(); flying != 14 || off != 4 || p.CalendarDay().Weekday() != time.Wednesday {
		t.Fatalf("on the %s %d flights fly and %d are off", p.CalendarDay().Weekday(), flying, off)
	}
	stations("Wednesday")
	closed := func(now int, tail, at string, cost int64, done int) {
		t.Helper()
		ad := defectsOf(t, p, m, tail, now)
		if len(ad.Open) != 0 || len(ad.Closed) != 1 {
			t.Errorf("%s: %+v, want its defect closed by the stand of the day before", tail, ad)
			return
		}
		if d := ad.Closed[0]; d.ID != tail+"#-1" || d.At != at || d.Cost != cost || d.Done != done {
			t.Errorf("the defect %s of %s was closed at %q for %d cents at the minute %d, want %s for %d at %d", d.ID, tail, d.At, d.Cost, d.Done, at, cost, done)
		}
	}
	closed(0, "N2", "MSP", 203500, 45-24*60)
	closed(0, "N12", "MSP", 203500, 45-24*60)
	closed(0, "N6", "ORD", 18000, 60-24*60)
	four := defectsOf(t, p, m, "N4", 0)
	if len(four.Open) != 1 || len(four.Closed) != 0 {
		t.Fatalf("N4 on the Wednesday: %+v, want its defect open", four)
	}
	if d := four.Open[0]; d.ID != "N4#-1" || d.Day != -1 || d.Last != 9 {
		t.Errorf("the defect of N4 on the Wednesday is %s of day %d with the last day %d, want N4#-1 of day -1 with the last day 9", d.ID, d.Day, d.Last)
	}
	// The second day of the stand of N10 has the part.
	if ad := defectsOf(t, p, m, "N10", 12*60); len(ad.Open) != 1 || ad.NightAt != "MSP" || len(ad.Tonight) != 1 {
		t.Errorf("N10 on the Wednesday, the second day with no leg: %+v, want 1 open that the stand at MSP closes", ad)
	}
	began := func(day string, since, used, open int) {
		t.Helper()
		if c := p.Snapshot(m).Checks["UA/N10"]; c.Days != 0 || c.Since != since || c.Used != used || len(c.Defects) != open {
			t.Errorf("N10 begins the %s with %d days, a stand since %d with %d minutes used and %d open, want 0, %d, %d and %d", day, c.Days, c.Since, c.Used, len(c.Defects), since, used, open)
		}
	}
	began("Wednesday", -1920, 480, 1)
	p.Rebuild(m, onTime)
	began("Thursday", -3360, 1965, 0)
	closed(0, "N10", "MSP", 203500, 45-24*60)
	if pf := p.Flights[Key(m.Flights[12])]; pf.Cancelled || pf.DepDelay != 0 {
		t.Errorf("the first leg of N10 on the Thursday: %+v, want on time", pf)
	}
	// The day after, a defect that a stand closed is in no list.
	p.Rebuild(m, onTime)
	if ad := defectsOf(t, p, m, "N10", 0); len(ad.Open)+len(ad.Closed) != 0 {
		t.Errorf("N10 on the Friday: %+v, want no defect", ad)
	}
}

// An aircraft that the day before left away from its line stands where it
// was left, and a seat can choose for a defect of an aircraft that stands.
//
// The Monday left N4 at Chicago, the hub, which has each part. On the
// Tuesday N4 has no leg, and the list has its light as open, with the
// stand at Chicago. At 1000 the seat chooses to fix it: the work does not
// begin before the choice, and is done at 1045, 795 minutes before the
// Wednesday, for 135 dollars and the part at 400. No leg changes.
//
// The stand is as far as the first minute of the Wednesday, when a ferry
// can take N4 to its line. When N4 has 2 seats, and work has used 1,880
// minutes of the stand that began at 1500 on the Monday, 100 minutes are
// left: the stand closes the seat with the earlier last day, and the
// other stays open.
//
// N12 was left at Minneapolis, where its leg of 0930 on the Wednesday
// leaves: its stand is as far as that leg. When work has used 1,970
// minutes of the stand that began at 1330 on the Monday, 100 minutes are
// left to the first minute of the Wednesday and 570 more to the leg: the
// stand closes the 2 seats.
func TestASeatChoosesForAnAircraftThatStands(t *testing.T) {
	m := restWorld()
	light := mxItem(t, "33-41")
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Calendar: restMonday.AddDate(0, 0, 1), DayN: 1, Starts: map[string]string{"UA/N4": "ORD"},
		Checks: map[string]CheckState{"UA/N4": {Days: 1, Since: 15*60 - 24*60, Day: 1, Defects: []Defect{newDefect("UA/N4", light, -1, 13*60, "DEN")}}}})
	if ad := defectsOf(t, p, m, "N4", 9*60); len(ad.Open) != 1 || ad.NightAt != "ORD" || len(ad.Tonight) != 1 {
		t.Fatalf("N4 on a Tuesday that it stands at Chicago: %+v, want its defect closed in the stand at ORD", ad)
	}
	d, changed, err := p.FixDefect(m, "UA", "N4", "N4#-1", true, 10*60)
	if err != nil || d.ID != "N4#-1" || len(changed) != 0 {
		t.Fatalf("the choice for N4: %+v, %d legs changed, %v", d, len(changed), err)
	}
	if ad := defectsOf(t, p, m, "N4", 10*60); len(ad.Open) != 1 || ad.NightAt != "ORD" || len(ad.Tonight) != 1 {
		t.Errorf("N4 after the choice: %+v", ad)
	}
	p.Rebuild(m, onTime)
	ad := defectsOf(t, p, m, "N4", 0)
	if len(ad.Open) != 0 || len(ad.Closed) != 1 {
		t.Fatalf("N4 on the Wednesday: %+v, want its light closed", ad)
	}
	if c := ad.Closed[0]; c.At != "ORD" || c.Done != 10*60+45-24*60 || c.Cost != 53500 || c.Shipped {
		t.Errorf("the light of N4 was closed at %q at the minute %d for %d cents, want ORD, -795 and 53500", c.At, c.Done, c.Cost)
	}

	seat := mxItem(t, "25-21")
	for _, c := range []struct {
		tail, at    string
		since, used int
		tonight     int
	}{{"N4", "ORD", 15*60 - 24*60, 1880, 1}, {"N12", "MSP", 13*60 + 30 - 24*60, 1970, 2}} {
		lk := "UA/" + c.tail
		short := BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Calendar: restMonday.AddDate(0, 0, 1), DayN: 1, Starts: map[string]string{lk: c.at},
			Checks: map[string]CheckState{lk: {Days: 1, Since: c.since, Day: 1, Used: c.used,
				Defects: []Defect{newDefect(lk, seat, -1, 13*60, "DEN"), newDefect(lk, seat, -2, 13*60, "DEN")}}}})
		if ad := defectsOf(t, short, m, c.tail, 9*60); len(ad.Open) != 2 || ad.NightAt != c.at || len(ad.Tonight) != c.tonight || ad.Tonight[0] != c.tail+"#-2" {
			t.Errorf("%s with 100 minutes of its stand left to the Wednesday: %+v, want 2 open and %d closed in the stand at %s, the seat %s#-2 first", c.tail, ad, c.tonight, c.at, c.tail)
		}
	}
}

// A world that stops on a day and starts again has the stands of the day.
func TestASavedPlanKeepsTheAircraftThatStand(t *testing.T) {
	m := restWorld()
	q := BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Calendar: restMonday, Checks: map[string]CheckState{
		"UA/N4": {Days: 1, Since: 15*60 - 24*60, Used: mxBusy, Defects: []Defect{newDefect("UA/N4", mxItem(t, "33-41"), -1, 13*60, "DEN")}},
	}})
	q.Rebuild(m, onTime)
	saved := q.Snapshot(m)
	// An aircraft with no defect has no stand: N2, N6, N10 and N12 have no
	// leg on the Tuesday either.
	if st := stoodLines(saved.Night)["UA"]; len(st) != 1 || st[0] != "UA/N4" {
		t.Errorf("the aircraft that stand the Tuesday with a defect are %v, want UA/N4", st)
	}
	r := BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Calendar: restMonday.AddDate(0, 0, 1), DayN: 1})
	if err := r.Restore(m, saved); err != nil {
		t.Fatal(err)
	}
	if ad := defectsOf(t, r, m, "N4", 12*60); len(ad.Open) != 1 || ad.Open[0].ID != "N4#-1" {
		t.Errorf("N4 on the Tuesday of a world that started again: %+v", ad)
	}
	r.Rebuild(m, onTime)
	if ad := defectsOf(t, r, m, "N4", 0); len(ad.Open) != 1 || ad.Open[0].ID != "N4#-1" {
		t.Errorf("N4 on the Wednesday of a world that started again on the Tuesday: %+v", ad)
	}
}

// On a day on which no aircraft of the schedule has a leg, an aircraft
// with a defect has its stand.
//
// N1 flies from Chicago on a Monday only, and has a seat. The stand of the
// Tuesday closes it for 180 dollars. The Wednesday has it as closed, and
// the Thursday has no defect. The legs of N3 have a day that no week has:
// N3 stands at Chicago, where its first leg leaves, and has its seat
// closed too.
func TestAStandOnADayWithNoFlight(t *testing.T) {
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg738("0001", "ORD", "BOS", 7*60, 9*60, "N1"),
		leg738("0002", "BOS", "ORD", 10*60, 12*60, "N1"),
	}}
	m.Flights[0].Days, m.Flights[1].Days = "1", "1"
	for _, f := range m.Flights[:2] {
		f.Number, f.Tail, f.Days = "1"+f.Number[1:], "N3", "0"
		m.Flights = append(m.Flights, f)
	}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Calendar: restMonday.AddDate(0, 0, 1), DayN: 1, Checks: map[string]CheckState{
		"UA/N1": {Days: 1, Since: 12*60 - 24*60, Day: 1, Defects: []Defect{newDefect("UA/N1", mxItem(t, "25-21"), -1, 13*60, "BOS")}},
		"UA/N3": {Days: 1, Since: 12*60 - 24*60, Day: 1, Defects: []Defect{newDefect("UA/N3", mxItem(t, "25-21"), -1, 13*60, "BOS")}},
	}})
	if flying, off := p.Flying(); flying != 0 || off != 4 {
		t.Fatalf("on the Tuesday %d flights fly and %d are off", flying, off)
	}
	if ad := defectsOf(t, p, m, "N3", 12*60); len(ad.Open) != 1 || ad.NightAt != "ORD" || len(ad.Tonight) != 1 {
		t.Errorf("N3 on the Tuesday: %+v, want its seat closed in the stand at ORD", ad)
	}
	if ad := defectsOf(t, p, m, "N1", 12*60); len(ad.Open) != 1 || ad.NightAt != "ORD" || len(ad.Tonight) != 1 {
		t.Fatalf("N1 on the Tuesday: %+v, want its seat closed in the stand at ORD", ad)
	}
	p.Rebuild(m, onTime)
	if ad := defectsOf(t, p, m, "N1", 12*60); len(ad.Open) != 0 || len(ad.Closed) != 1 || ad.Closed[0].Cost != 18000 {
		t.Fatalf("N1 on the Wednesday: %+v, want its seat closed for 18000 cents", ad)
	}
	p.Rebuild(m, onTime)
	if ad := defectsOf(t, p, m, "N1", 12*60); len(ad.Open)+len(ad.Closed) != 0 {
		t.Errorf("N1 on the Thursday: %+v, want no defect", ad)
	}
}
