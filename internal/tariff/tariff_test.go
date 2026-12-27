package tariff

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/fare"
	"github.com/adamf/jetway/pkg/inventory"

	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/refdata"
	"github.com/adamf/wholesky/internal/world"

	"strings"
)

func usAirport(code string, lat, lon float64) world.Airport {
	return world.Airport{IATA: code, Country: "United States", TZ: "America/New_York", Lat: lat, Lon: lon}
}

// The fare line is the report's. Fit the average one-way fare against
// distance over the Consumer Airfare Report's four quarters, weighted by
// passengers, and hold the package's constants against the fit; the same
// for the share of the market's fare the lowest-fare carrier charges.
func TestTheFareLineIsFittedToTheReport(t *testing.T) {
	var sw, sx, sy, sxx, sxy, low float64
	for _, m := range refdata.CityPairs() {
		w, x, y := m.Passengers, float64(m.Miles), m.Fare
		sw += w
		sx += w * x
		sy += w * y
		sxx += w * x * x
		sxy += w * x * y
		low += w * m.LowestFare / m.Fare
	}
	b := (sw*sxy - sx*sy) / (sw*sxx - sx*sx)
	a := (sy - b*sx) / sw
	t.Logf("fit: fare = %.1f + %.4f a mile; the lowest-fare carrier charges %.3f of the market's fare", a, b, low/sw)
	if math.Abs(a-FareBase) > 2 || math.Abs(b-FarePerMile) > 0.002 || math.Abs(low/sw-LowestShare) > 0.01 {
		t.Errorf("the constants are %.1f + %.4f a mile and %.3f; the report gives %.1f + %.4f and %.3f", FareBase, FarePerMile, LowestShare, a, b, low/sw)
	}
	// Miami to New York, 1,118 miles: the report's fare was 238 dollars
	// in the first quarter of 2026 and the line gives 240.
	if f := MarketFare(1799); f < 232 || f > 246 {
		t.Errorf("the line at 1,118 miles: %.0f", f)
	}
}

// The report's fare is the price of a ticket with its taxes. A carrier
// at the level of the market files base fares that the taxes of a
// nonstop trip bring to the report's line.
func TestTheBaseFareAndItsTaxesAreTheReportsLine(t *testing.T) {
	// 1,000 miles: the line is 153.00 + 77.40 = 230.40 dollars. Less the
	// 15.40 dollars of 1 segment, 1 security fee and 1 facility charge it
	// is 215.00, and over 1.075 it is 200.00. 2,500 miles: 346.50 less
	// 15.40 is 331.10, and over 1.075 it is 308.00.
	for _, c := range []struct {
		km   int
		want float64
	}{{1609, 200}, {4023, 308}} {
		if got := NetFare(c.km); math.Abs(got-c.want) > 0.05 {
			t.Errorf("the line without the taxes at %d km is %.2f, want %.2f", c.km, got, c.want)
		}
		if back := NetFare(c.km)*1.075 + 15.40; math.Abs(back-MarketFare(c.km)) > 0.005 {
			t.Errorf("at %d km the base fare and its taxes are %.2f, and the line is %.2f", c.km, back, MarketFare(c.km))
		}
	}
	m := &world.Manifest{
		Airports: []world.Airport{usAirport("BNA", 36.1, -86.7), usAirport("DCA", 38.9, -77.0)},
		Flights:  []world.Flight{{Carrier: "DL", Number: "1202", From: "BNA", To: "DCA", KM: 904}},
	}
	tf := FromManifest(m)
	// Delta at the level of the market: the multiplier takes its own level
	// out.
	tf.SetMultiplier("DL", 1/Level("DL"))
	// 904 km is 561.7 miles. The line is 153.00 + 43.48 = 196.48 dollars,
	// and without the taxes (196.48 - 15.40) / 1.075 = 168.44. The lowest
	// regular fare is 168.44 / 1.21 = 139.21, filed as 139 dollars. Full
	// fare is 3.6 times 139.21 = 501.14, filed as 501 dollars.
	if v := LowestFare(tf, "DL", "BNA", "DCA"); v != 13900 {
		t.Errorf("the lowest regular fare is %d cents, want 13900", v)
	}
	// What a traveller will pay is measured from the same 139 dollars.
	if v := tf.BaseFare("BNA", "DCA", 904); v != 13900 {
		t.Errorf("the market's reference fare is %d cents, want 13900", v)
	}
	// The mean fare of the travellers is 1.21 times the lowest: 139 times
	// 1.21 is 168.19, with the excise 180.80, and with 15.40 it is
	// 196.20. The line is 196.48, and the dollar that the filing drops is
	// up to 1.31 of it.
	if all := 139*MixRatio()*1.075 + 15.40; all > MarketFare(904) || all < MarketFare(904)-1.31 {
		t.Errorf("the mean fare with its taxes is %.2f, and the line is %.2f", all, MarketFare(904))
	}
	dep := time.Date(2025, 11, 26, 8, 0, 0, 0, time.UTC)
	q, err := fare.Price(tf, fare.Request{Segments: []fare.Segment{{Carrier: "DL", Origin: "BNA", Destination: "DCA", Class: "Y", Depart: dep}}, Passengers: []fare.PaxType{fare.Adult}, Purchased: dep.Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	// 501.00 dollars, 37.58 of excise (7.5 % is 37.575), and 5.30, 5.60
	// and 4.50: 553.98.
	if q.Base.Amount != 50100 || q.Taxes.Amount != 3758+1540 || q.Total.Amount != 55398 {
		t.Errorf("full fare %d, taxes %d, total %d; want 50100, 5298 and 55398", q.Base.Amount, q.Taxes.Amount, q.Total.Amount)
	}
}

func TestLadderPricesFromDistanceAndCloses(t *testing.T) {
	m := &world.Manifest{
		Airports: []world.Airport{usAirport("BNA", 36.1, -86.7), usAirport("DCA", 38.9, -77.0), usAirport("SFO", 37.6, -122.4), usAirport("SEA", 47.4, -122.3)},
		Flights:  []world.Flight{{Carrier: "WN", Number: "2554", From: "BNA", To: "DCA", KM: 904}, {Carrier: "OO", Number: "3991", From: "SFO", To: "SEA", KM: 1092, Marketing: "DL", MarketingNumber: "3991"}},
	}
	tf := FromManifest(m)
	fares := tf.Fares("WN", "BNA", "DCA")
	if len(fares) != len(ladder) || fares[4].Class != "Y" || fares[4].Basis != "YOW" {
		t.Fatalf("ladder: %+v", fares)
	}
	// 562 miles: the market averages 196 dollars with the taxes and 168
	// without. A low-cost carrier's lowest regular fare is about 107 and
	// its full fare 3.6 times that.
	y, v := fares[4].OneWay.Amount, fares[11].OneWay.Amount
	if fares[11].Class != "V" || v < 9600 || v > 11800 || y < 3*v || y > 4*v {
		t.Errorf("lowest regular fare %d, full fare %d", v, y)
	}
	// The fares descend in each cabin. The 3 classes of premium economy
	// are after the 14 that the ladder had.
	for i := 1; i < len(fares); i++ {
		if cabins.Of(fares[i].Class) != cabins.Of(fares[i-1].Class) {
			continue
		}
		if fares[i].OneWay.Amount > fares[i-1].OneWay.Amount {
			t.Errorf("the ladder should descend: %s %d after %s %d", fares[i].Class, fares[i].OneWay.Amount, fares[i-1].Class, fares[i-1].OneWay.Amount)
		}
	}
	// The market is inside 1 region. The discount class of the front
	// cabin is 0.65 of its level: 1.11 x 0.65 = 0.72 of full fare, which
	// is 2.6 times the lowest regular fare. The 2 classes of the front
	// cabin with a refund are over full fare Y.
	at := map[string]int64{}
	for _, f := range fares {
		at[f.Class] = f.OneWay.Amount
	}
	if d := float64(at["D"]) / float64(at["V"]); d < 2.55 || d > 2.65 {
		t.Errorf("class D is %.2f times the lowest regular fare inside a region, want 2.6", d)
	}
	if at["C"] <= at["Y"] || at["J"] <= at["C"] || at["F"] <= at["J"] || at["D"] >= at["Y"] {
		t.Errorf("the front cabin inside a region: F %d, J %d, C %d, D %d against full fare %d", at["F"], at["J"], at["C"], at["D"], at["Y"])
	}
	for _, c := range []struct {
		class string
		long  bool
		want  float64
	}{{"D", true, 1.11}, {"D", false, 1.11 * 0.65}, {"C", false, 1.39}, {"J", false, 1.67}, {"F", false, 2.50}, {"Y", false, 1}} {
		for _, s := range ladder {
			if s.class == c.class && math.Abs(s.level(c.long)-c.want) > 1e-9 {
				t.Errorf("class %s, between 2 regions %v: level %.4f, want %.4f", c.class, c.long, s.level(c.long), c.want)
			}
		}
	}
	if got := strings.Join(Ladder(), ""); got != "FJCDYBMHQKLVSNWET" {
		t.Errorf("the ladder is %s", got)
	}
	if got := strings.Join(ByCabin(), ""); got != "FJCDWETYBMHQKLVSN" {
		t.Errorf("the classes by cabin are %s", got)
	}
	if got := strings.Join(ClassesOf("W"), ""); got != "WET" {
		t.Errorf("the classes of premium economy are %s", got)
	}
	// The marketing carrier has the market too, and a network carrier
	// files its contract fares beside the public ones.
	dl := tf.Fares("DL", "SFO", "SEA")
	if len(dl) != len(ladder)+2 || len(tf.Fares("DL", "BNA", "DCA")) != 0 {
		t.Errorf("codeshare markets belong to the marketing carrier as well: %d fares", len(dl))
	}
	// A network carrier's ladder sits above a low-cost carrier's.
	if net, low := carrierFare("DL"), carrierFare("WN"); net <= low || carrierFare("FR") >= low {
		t.Errorf("carrier levels: network %.2f, low-cost %.2f, ultra-low-cost %.2f", net, low, carrierFare("FR"))
	}
	dep := time.Date(2025, 11, 26, 8, 0, 0, 0, time.UTC)
	// Booked six weeks out, K sells; booked the day before, only the full fares do.
	if q, err := fare.Price(tf, fare.Request{Segments: []fare.Segment{{Carrier: "WN", Origin: "BNA", Destination: "DCA", Class: "K", Depart: dep}}, Passengers: []fare.PaxType{fare.Adult}, Purchased: dep.AddDate(0, 0, -42)}); err != nil || q.Passengers[0].Segments[0].Basis != "KA14" {
		t.Errorf("K six weeks out: %v %v", q, err)
	}
	var nf *fare.ErrNoFare
	if _, err := fare.Price(tf, fare.Request{Segments: []fare.Segment{{Carrier: "WN", Origin: "BNA", Destination: "DCA", Class: "K", Depart: dep}}, Passengers: []fare.PaxType{fare.Adult}, Purchased: dep.AddDate(0, 0, -1)}); !errors.As(err, &nf) {
		t.Errorf("K the day before should fail advance purchase: %v", err)
	}
	q, err := fare.Price(tf, fare.Request{Segments: []fare.Segment{{Carrier: "WN", Origin: "BNA", Destination: "DCA", Class: "Y", Depart: dep}}, Passengers: []fare.PaxType{fare.Adult}, Purchased: dep.Add(-time.Hour)})
	if err != nil {
		t.Fatalf("Y sells to the last minute: %v", err)
	}
	// A domestic US ticket in 2026: 7.5 per cent, 5.30 a segment, 5.60
	// security, 4.50 facility charge.
	if want := q.Base.Scale(0.075).Amount + 530 + 560 + 450; q.Taxes.Amount != want {
		t.Errorf("US domestic taxes %d, want %d", q.Taxes.Amount, want)
	}
	au := Authorizations("Y", 174)
	if au[0].Class != "Y" || au[0].Authorized != 174 || au[len(au)-1].Class != "N" || au[len(au)-1].Authorized != 31 {
		t.Errorf("authorisations: %+v", au)
	}
}

// A carrier sells a through fare between two points it connects, a little
// under a nonstop over the same distance and well under its two local
// fares added up; a partner's flight may ride it; and a carrier that is
// no partner gets no through fare, so the connection costs the two local
// fares.
func TestThroughFaresAndPartners(t *testing.T) {
	m := &world.Manifest{
		Airports: []world.Airport{usAirport("DEN", 39.9, -104.7), usAirport("ORD", 42.0, -87.9), usAirport("BOS", 42.4, -71.0), usAirport("MIA", 25.8, -80.3)},
		Flights: []world.Flight{
			{Carrier: "UA", From: "DEN", To: "ORD", KM: 1430}, {Carrier: "UA", From: "ORD", To: "BOS", KM: 1390},
			{Carrier: "AC", From: "ORD", To: "MIA", KM: 1930}, {Carrier: "AA", From: "ORD", To: "MIA", KM: 1930},
		},
	}
	tf := FromManifest(m)
	tf.Partners = func(c string) []string {
		switch c {
		case "UA":
			return []string{"AC"}
		case "AC":
			return []string{"UA"}
		}
		return nil
	}
	low := func(fs []fare.Fare) int64 {
		for _, f := range fs {
			if f.Class == "V" {
				return f.OneWay.Amount
			}
		}
		return 0
	}
	thru := tf.Fares("UA", "DEN", "BOS")
	if len(thru) == 0 || len(thru[0].Routing.Via) != 1 || thru[0].Routing.Via[0] != "ORD" {
		t.Fatalf("UA's through fare Denver to Boston by way of Chicago: %+v", thru)
	}
	locals := low(tf.Fares("UA", "DEN", "ORD")) + low(tf.Fares("UA", "ORD", "BOS"))
	if got := low(thru); got >= locals*8/10 || got < locals*5/10 {
		t.Errorf("through fare %d against two local fares of %d", got, locals)
	}
	// Priced as one fare component over both flights.
	dep := time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)
	segs := []fare.Segment{
		{Carrier: "UA", Origin: "DEN", Destination: "ORD", Class: "V", Depart: dep, Arrive: dep.Add(150 * time.Minute)},
		{Carrier: "UA", Origin: "ORD", Destination: "BOS", Class: "V", Depart: dep.Add(4 * time.Hour)},
	}
	q, err := fare.Price(tf, fare.Request{Segments: segs, Passengers: []fare.PaxType{fare.Adult}, Purchased: dep.AddDate(0, 0, -40)})
	if err != nil || len(q.Components) != 1 || q.Base.Amount != low(thru) {
		t.Fatalf("the connection prices on the through fare: %v %v", q, err)
	}
	// Denver to Miami: United to Chicago, then its partner Air Canada.
	joint := tf.Fares("UA", "DEN", "MIA")
	if len(joint) == 0 || len(joint[0].Rule.Carriers) != 1 || joint[0].Rule.Carriers[0] != "AC" {
		t.Fatalf("a joint fare over the partner's flight: %+v", joint)
	}
	segs[1] = fare.Segment{Carrier: "AC", Origin: "ORD", Destination: "MIA", Class: "V", Depart: dep.Add(4 * time.Hour)}
	onPartner, err := fare.Price(tf, fare.Request{Segments: segs, Passengers: []fare.PaxType{fare.Adult}, Purchased: dep.AddDate(0, 0, -40)})
	if err != nil || len(onPartner.Components) != 1 {
		t.Fatalf("United and its partner on one fare: %v %v", onPartner, err)
	}
	// The same journey with American, no partner of United's: two fares,
	// and more money. Alliances took a quarter off interline fares when
	// they began.
	segs[1].Carrier = "AA"
	apart, err := fare.Price(tf, fare.Request{Segments: segs, Passengers: []fare.PaxType{fare.Adult}, Purchased: dep.AddDate(0, 0, -40)})
	if err != nil || len(apart.Components) != 2 || apart.Base.Amount <= onPartner.Base.Amount*115/100 {
		t.Errorf("two carriers that are not partners: %d in %d fares, against %d with a partner", apart.Base.Amount, len(apart.Components), onPartner.Base.Amount)
	}
	if len(tf.Fares("AA", "DEN", "MIA")) != 0 {
		t.Error("American sells Denver to Miami and flies only Chicago to Miami")
	}
}

// A network carrier's cheapest long-haul fares are round-trip fares with
// a Saturday night; a low-cost carrier's are not. A web fare is for the
// carrier's own channels, a contract fare for its account, and a
// carrier's surcharge rides the ticket as its own money.
func TestFencesChannelsAndSurcharges(t *testing.T) {
	uk := world.Airport{IATA: "LHR", Country: "United Kingdom", TZ: "Europe/London", Lat: 51.47, Lon: -0.45}
	m := &world.Manifest{
		Airports: []world.Airport{uk, usAirport("JFK", 40.64, -73.78), {IATA: "EDI", Country: "United Kingdom", TZ: "Europe/London", Lat: 55.95, Lon: -3.37}},
		Flights: []world.Flight{{Carrier: "BA", From: "LHR", To: "JFK", KM: 5540}, {Carrier: "BA", From: "JFK", To: "LHR", KM: 5540},
			{Carrier: "DY", From: "LHR", To: "JFK", KM: 5540}, {Carrier: "BA", From: "LHR", To: "EDI", KM: 530}},
	}
	tf := FromManifest(m)
	tf.Surcharge = func(carrier string, km int, intl bool) int64 {
		if carrier == "BA" && km > 4000 {
			return 12000
		}
		return 0
	}
	by := func(fs []fare.Fare, basis string) *fare.Fare {
		for i := range fs {
			if fs[i].Basis == basis {
				return &fs[i]
			}
		}
		return nil
	}
	ba, dy := tf.Fares("BA", "LHR", "JFK"), tf.Fares("DY", "LHR", "JFK")
	if v := by(ba, "VLX21"); v == nil || !v.RoundTrip || !v.Rule.SaturdayNight {
		t.Errorf("British Airways' lowest transatlantic fare is a round trip with a Saturday night: %+v", ba)
	}
	if v := by(dy, "VA21"); v == nil || v.RoundTrip || v.Rule.SaturdayNight {
		t.Errorf("a low-cost carrier's ladder has no Saturday night: %+v", dy)
	}
	if v := by(tf.Fares("BA", "LHR", "EDI"), "VA21"); v == nil || v.RoundTrip {
		t.Error("a domestic fare was fenced like a long-haul one")
	}
	if s := by(ba, "SLX21WEB"); s == nil || len(s.Rule.Sale.Channels) != 2 {
		t.Errorf("the web fare is filed for the carrier's own channels: %+v", s)
	}
	corp, pub := by(ba, "MCORP"), by(ba, "MA3")
	if corp == nil || pub == nil || corp.OneWay.Amount >= pub.OneWay.Amount || corp.Rule.Sale.Accounts[0] != CorporateAccount {
		t.Errorf("the contract fare: %+v against %+v", corp, pub)
	}
	// One way to New York in full fare from London: the duty for a flight
	// over 2,000 miles and the carrier's surcharge, which is its own.
	dep := time.Date(2026, 6, 10, 11, 0, 0, 0, time.UTC)
	q, err := fare.Price(tf, fare.Request{Segments: []fare.Segment{{Carrier: "BA", Origin: "LHR", Destination: "JFK", Class: "Y", Depart: dep}}, Passengers: []fare.PaxType{fare.Adult}, Purchased: dep.AddDate(0, 0, -5)})
	if err != nil || q.CarrierFees.Amount != 12000 || q.Taxes.Amount != 2340+560+12000 {
		t.Errorf("London to New York: taxes %v of which the carrier's %v (%v)", q.Taxes, q.CarrierFees, err)
	}
	q, err = fare.Price(tf, fare.Request{Segments: []fare.Segment{{Carrier: "BA", Origin: "LHR", Destination: "EDI", Class: "Y", Depart: dep}}, Passengers: []fare.PaxType{fare.Adult}, Purchased: dep.AddDate(0, 0, -5)})
	if err != nil || q.Taxes.Amount != 1000 || q.CarrierFees.Amount != 0 {
		t.Errorf("London to Edinburgh: the domestic duty: %v (%v)", q.Taxes, err)
	}
	// With a Saturday night the round trip sells in V; home on Thursday it
	// does not.
	out := fare.Segment{Carrier: "BA", Origin: "LHR", Destination: "JFK", Class: "V", Depart: dep}
	back := fare.Segment{Carrier: "BA", Origin: "JFK", Destination: "LHR", Class: "V", Depart: dep.AddDate(0, 0, 7)}
	if _, err := fare.Price(tf, fare.Request{Segments: []fare.Segment{out, back}, Passengers: []fare.PaxType{fare.Adult}, Purchased: dep.AddDate(0, 0, -40)}); err != nil {
		t.Errorf("a week in New York on the round-trip fare: %v", err)
	}
	back.Depart = dep.AddDate(0, 0, 1)
	var nf *fare.ErrNoFare
	if _, err := fare.Price(tf, fare.Request{Segments: []fare.Segment{out, back}, Passengers: []fare.PaxType{fare.Adult}, Purchased: dep.AddDate(0, 0, -40)}); !errors.As(err, &nf) || nf.Reason != "Saturday night stay required" {
		t.Errorf("home the next day: %v", err)
	}
}

// The forecast fed to EMSR-b closes the deep discounts on a 737 while
// full fare sells to the seat and the ladder nests.
func TestForecastClosesTheDeepDiscounts(t *testing.T) {
	fc := Forecast("Y", 174)
	if len(fc) != 10 || fc[0].Class != "Y" || fc[0].Fare != 1 || fc[9].Class != "N" {
		t.Fatalf("forecast: %+v", fc)
	}
	var total float64
	for _, c := range fc {
		total += c.Mean
	}
	if total < 190 || total > 193 {
		t.Errorf("demand a tenth above the cabin: %.1f", total)
	}
	lv := inventory.EMSRb(174, fc)
	if lv[0].Class != "Y" || lv[0].Authorized != 174 {
		t.Errorf("Y to the seat: %+v", lv)
	}
	for i := 1; i < len(lv); i++ {
		if lv[i].Authorized > lv[i-1].Authorized {
			t.Errorf("does not nest: %+v", lv)
		}
	}
	if n := lv[len(lv)-1]; n.Class != "N" || n.Authorized > 17 {
		t.Errorf("the deepest discount is nearly shut: %+v", lv)
	}
	if b := lv[1]; b.Class != "B" || b.Authorized < 130 {
		t.Errorf("the class under full fare stays wide open: %+v", lv)
	}
	if c := Forecast("C", 48); len(c) != 3 || c[0].Class != "J" {
		t.Errorf("business cabin: %+v", c)
	}
}

// The forecaster reads the curve: at the start of the selling window the
// pickup forecast is the baseline; at the door it is what was sold; a
// flight selling behind its curve reopens the deep discount.
func TestPickupFollowsTheBookingCurve(t *testing.T) {
	base := Forecast("Y", 174)
	start := Pickup("Y", 174, nil, 1)
	for i := range base {
		if start[i] != base[i] {
			t.Fatalf("at the start of the window the forecast is the baseline: %+v vs %+v", start[i], base[i])
		}
	}
	sold := map[string]int{"Y": 10, "B": 12, "K": 20}
	door := Pickup("Y", 174, sold, 0)
	for _, c := range door {
		if float64(sold[c.Class]) != c.Mean || c.StdDev != 0 {
			t.Errorf("at the door the forecast is what sold: %+v", c)
		}
	}
	// Behind the curve: halfway to departure with a quarter of the seats
	// sold, the deepest discount has room again.
	behind := inventory.EMSRb(174, Pickup("Y", 174, map[string]int{"Y": 8, "M": 10, "Q": 12, "N": 10}, 0.5))
	static := inventory.EMSRb(174, Forecast("Y", 174))
	var nBehind, nStatic int
	for _, l := range behind {
		if l.Class == "N" {
			nBehind = l.Authorized
		}
	}
	for _, l := range static {
		if l.Class == "N" {
			nStatic = l.Authorized
		}
	}
	if nBehind <= nStatic {
		t.Errorf("behind the curve N should reopen: %d vs static %d", nBehind, nStatic)
	}
	// Priced, the fares are money: Y at the market's full fare, N at its share.
	priced := PickupPriced("Y", 174, nil, 1, 20000)
	if priced[0].Class != "Y" || priced[0].Fare != 20000 || priced[len(priced)-1].Fare != Share("N")*20000 {
		t.Errorf("priced fares: %v %v", priced[0], priced[len(priced)-1])
	}
	// A class sold outside the mix is still demand.
	odd := Pickup("Y", 10, map[string]int{"Z": 2}, 0.5)
	found := false
	for _, c := range odd {
		if c.Class == "Z" && c.Mean == 2 {
			found = true
		}
	}
	if !found {
		t.Errorf("an off-ladder class sold is not forecast: %+v", odd)
	}
}

// A carrier's pricing decision scales its whole ladder and nobody else's.
func TestMultiplierScalesOneCarriersFares(t *testing.T) {
	m := &world.Manifest{Flights: []world.Flight{
		{Carrier: "BA", From: "LHR", To: "JFK", KM: 5550}, {Carrier: "VS", From: "LHR", To: "JFK", KM: 5550},
	}}
	tf := FromManifest(m)
	base := tf.Fares("BA", "LHR", "JFK")[0].OneWay
	other := tf.Fares("VS", "LHR", "JFK")[0].OneWay
	tf.SetMultiplier("ba", 1.5)
	if got := tf.Fares("BA", "LHR", "JFK")[0].OneWay; got.Amount != base.Amount*3/2 && got.Amount < base.Amount*14/10 {
		t.Errorf("BA full fare %v after a 1.5 multiplier on %v", got, base)
	}
	if got := tf.Fares("VS", "LHR", "JFK")[0].OneWay; got.Amount != other.Amount {
		t.Errorf("VS moved: %v -> %v", other, got)
	}
	tf.SetMultiplier("BA", 0)
	if got := tf.Fares("BA", "LHR", "JFK")[0].OneWay; got.Amount != base.Amount || tf.Multiplier("BA") != 1 {
		t.Errorf("filing not restored: %v", got)
	}
}

// A market multiplier scales one carrier's fares on one market on top of
// the carrier's own, and nowhere else.
func TestMarketMultiplierIsOneMarketsAlone(t *testing.T) {
	m := &world.Manifest{Flights: []world.Flight{
		{Carrier: "BA", From: "LHR", To: "JFK", KM: 5550}, {Carrier: "BA", From: "LHR", To: "BOS", KM: 5250},
	}}
	tf := FromManifest(m)
	jfk, bos := tf.Fares("BA", "LHR", "JFK")[0].OneWay.Amount, tf.Fares("BA", "LHR", "BOS")[0].OneWay.Amount
	tf.SetMarketMultiplier("BA", "LHR", "JFK", 0.8)
	if got := tf.Fares("BA", "LHR", "JFK")[0].OneWay.Amount; got >= jfk || tf.EffectiveMultiplier("BA", "LHR", "JFK") != 0.8 {
		t.Errorf("JFK market not cut: %d from %d", got, jfk)
	}
	if got := tf.Fares("BA", "LHR", "BOS")[0].OneWay.Amount; got != bos {
		t.Errorf("BOS moved: %d from %d", got, bos)
	}
	tf.SetMultiplier("BA", 1.5)
	if e := tf.EffectiveMultiplier("BA", "LHR", "JFK"); e < 1.19 || e > 1.21 {
		t.Errorf("carrier and market multipliers compound: %.2f", e)
	}
	tf.SetMarketMultiplier("BA", "LHR", "JFK", 0)
	if tf.EffectiveMultiplier("BA", "LHR", "JFK") != 1.5 {
		t.Error("market restored to the carrier's filing")
	}
}

// Who stays away. A fare that can be refunded has twice the no-shows of
// one that cannot. Over the classes a main cabin sells, the average is
// 0.092*0.17 + 0.908*0.085 = 0.093 of bookings, against the "about 10
// percent" of the Government Accountability Office's report (GAO-20-191).
func TestNoShowByFare(t *testing.T) {
	for class, want := range map[string]float64{"F": 0.17, "J": 0.17, "C": 0.17, "Y": 0.17, "D": 0.085, "B": 0.085, "Q": 0.085, "N": 0.085, "?": 0.085} {
		if got := NoShow(class); got != want {
			t.Errorf("class %s: %.3f of bookings do not come, want %.3f", class, got, want)
		}
	}
	var booked, away float64
	for _, d := range Forecast("Y", 180) {
		booked += d.Mean
		away += d.Mean * NoShow(d.Class)
	}
	if rate := away / booked; rate < 0.09 || rate > 0.10 {
		t.Errorf("over a main cabin's classes %.4f of bookings do not come, want 0.093", rate)
	}
}
