package sim

import (
	"math"
	"sort"
	"strings"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/world"
)

// scheduleView is a carrier's schedule by the day of the week, for the
// seat that plans its network.
type scheduleView struct {
	// Calendar says the days of the week count in this world. When it is
	// false each flight flies on each day, whatever its days say.
	Calendar bool `json:"calendar"`
	// Date and Weekday are the calendar date of the day that the world
	// flies. Flying and Off are the carrier's flights that the schedule
	// has on that day, and those that it does not have.
	Date    string `json:"date,omitempty"`
	Weekday string `json:"weekday,omitempty"`
	Flying  int    `json:"flying_today"`
	Off     int    `json:"off_today"`
	// Week is each day of the week from Monday, with the flights and the
	// seats that the schedule has on it.
	Week []scheduleDay `json:"week"`
	// Services is the carrier's flights that do not fly on each day, by
	// route and days, and ServicesMore the count of those left out of the
	// list.
	Services     []scheduleService `json:"services"`
	ServicesMore int               `json:"services_more,omitempty"`
	// Demand is the travellers of the day against an ordinary day, by the
	// purpose of the trip, and Kind the kind of day by which the carrier's
	// records of its flights are kept. See DayDemand in internal/market.
	Demand *dayDemand `json:"demand,omitempty"`
	Note   string     `json:"note"`
}

// scheduleDay is the schedule of 1 day of the week.
type scheduleDay struct {
	Day     string `json:"day"`
	Digit   string `json:"digit"`
	Flights int    `json:"flights"`
	Seats   int    `json:"seats"`
}

// scheduleService is the flights between 2 airports that fly on 1 set of
// days of the week.
type scheduleService struct {
	From    string   `json:"from"`
	To      string   `json:"to"`
	Days    string   `json:"days"`
	Flights []string `json:"flights"`
}

// dayDemand is the travellers of a day against an ordinary day.
type dayDemand struct {
	Business float64 `json:"business"`
	Leisure  float64 `json:"leisure"`
	Kind     string  `json:"kind_of_day"`
}

// scheduleServices is the most services that the view lists.
const scheduleServices = 200

var weekdayNames = []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}

// Schedule implements airline.Growth: a carrier's schedule by the day of
// the week.
func (w seatWorld) Schedule(carrier string) (any, bool) {
	s := w.s
	code := strings.ToUpper(carrier)
	flights := s.timetable(code)
	if len(flights) == 0 {
		return nil, false
	}
	v := scheduleView{Calendar: s.calendar, Week: make([]scheduleDay, 7), Services: []scheduleService{},
		Note: "A flight's days are the digits 1 for Monday to 7 for Sunday, and a flight with no days flies each day. The day is the UTC day on which the flight leaves. A flight that the schedule does not have on a day is not flown, is not sold and is not counted. Order a service for some days with the lever grow and its days. The days of a service that flies do not change."}
	if !s.calendar {
		v.Note = "This world flies each flight on each day: its calendar does not count. " + v.Note
	}
	per := world.Weekdays(flights)
	for i := range v.Week {
		v.Week[i] = scheduleDay{Day: weekdayNames[i], Digit: string(rune('1' + i)), Flights: per[i]}
	}
	by := map[string]*scheduleService{}
	var keys []string
	for _, f := range flights {
		for i := range v.Week {
			if f.Days == "" || strings.IndexByte(f.Days, byte('1'+i)) >= 0 {
				v.Week[i].Seats += f.Seats
			}
		}
		if fate := s.fateOf(f); fate.Off {
			v.Off++
		} else {
			v.Flying++
		}
		if f.Days == "" {
			continue
		}
		k := f.From + "/" + f.To + "/" + f.Days
		if by[k] == nil {
			by[k] = &scheduleService{From: f.From, To: f.To, Days: f.Days}
			keys = append(keys, k)
		}
		by[k].Flights = append(by[k].Flights, f.Carrier+f.Number)
	}
	sort.Strings(keys)
	for i, k := range keys {
		if i >= scheduleServices {
			v.ServicesMore = len(keys) - i
			break
		}
		v.Services = append(v.Services, *by[k])
	}
	if day := s.calendarDayOf(code); !day.IsZero() {
		v.Date, v.Weekday = day.Format("2006-01-02"), day.Weekday().String()
		b, l := market.DayDemand(day)
		v.Demand = &dayDemand{Business: math.Round(b*1000) / 1000, Leisure: math.Round(l*1000) / 1000, Kind: market.KindOfDay(day)}
	}
	return v, true
}

var _ airline.Growth = seatWorld{}
