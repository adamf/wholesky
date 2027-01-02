package rights

import "testing"

func eur(v float64) int64 { return int64(v*EURinUSD*100 + 0.5) }

// Article 7(1) by band, Article 5(3) for weather, Article 7(2) halving.
func TestEU261(t *testing.T) {
	cases := []struct {
		name string
		d    Disruption
		comp int64
	}{
		{"short cancellation, crew", Disruption{Regime: EU261, KM: 900, Cause: Crew, Cancelled: true}, eur(250)},
		{"medium, three hours late, technical", Disruption{Regime: EU261, KM: 2000, Cause: Technical, ArrDelay: 185}, eur(400)},
		{"long-haul, four hours late", Disruption{Regime: EU261, KM: 6000, Cause: Carrier, ArrDelay: 240}, eur(600)},
		{"intra-EU beyond 3500 stays in the middle band", Disruption{Regime: EU261, KM: 3700, Intra: true, Cause: Crew, Cancelled: true}, eur(400)},
		{"two hours fifty-nine late is not compensated", Disruption{Regime: EU261, KM: 900, Cause: Crew, ArrDelay: 179}, 0},
		{"weather is extraordinary", Disruption{Regime: EU261, KM: 900, Cause: Weather, Cancelled: true}, 0},
		{"ATC is extraordinary", Disruption{Regime: EU261, KM: 6000, Cause: ATC, ArrDelay: 400}, 0},
		{"rerouted, arriving within two hours: nothing", Disruption{Regime: EU261, KM: 900, Cause: Crew, Cancelled: true, Rerouted: true, ArrDelay: 90}, 0},
		{"rerouted, two hours late: half", Disruption{Regime: EU261, KM: 900, Cause: Crew, Cancelled: true, Rerouted: true, ArrDelay: 120}, eur(250) / 2},
		{"rerouted long-haul, five hours late: full", Disruption{Regime: EU261, KM: 6000, Cause: Crew, Cancelled: true, Rerouted: true, ArrDelay: 300}, eur(600)},
		{"UK in pounds", Disruption{Regime: UK261, KM: 900, Cause: Crew, Cancelled: true}, 27940},
		{"US pays no compensation", Disruption{Regime: US, KM: 900, Cause: Crew, Cancelled: true}, 0},
	}
	for _, c := range cases {
		if got := For(c.d).Compensation; got != c.comp {
			t.Errorf("%s: %d, want %d", c.name, got, c.comp)
		}
	}
}

// Article 6(1) and 9: care after two, three or four hours, whatever the
// cause; a hotel for a night.
func TestCare(t *testing.T) {
	if o := For(Disruption{Regime: EU261, KM: 900, Cause: Weather, DepDelay: 120}); o.Care != mealCents {
		t.Errorf("weather still owes care: %+v", o)
	}
	if o := For(Disruption{Regime: EU261, KM: 2000, Cause: Weather, DepDelay: 150}); o.Care != 0 {
		t.Errorf("a medium flight's care starts at three hours: %+v", o)
	}
	if o := For(Disruption{Regime: EU261, KM: 900, Cause: Weather, Cancelled: true, Overnight: true}); o.Care != mealCents+hotelCents {
		t.Errorf("overnight: %+v", o)
	}
	// US: the carriers' commitments cover only what they caused.
	if o := For(Disruption{Regime: US, KM: 900, Cause: Weather, Cancelled: true, Overnight: true}); o.Care != 0 {
		t.Errorf("US weather: %+v", o)
	}
	if o := For(Disruption{Regime: US, KM: 900, Cause: Crew, Cancelled: true, Overnight: true}); o.Care != mealCents+hotelCents {
		t.Errorf("US crew: %+v", o)
	}
}

// 14 CFR 260.2: a significant delay is three hours domestic, six
// international.
func TestUSRefundThresholds(t *testing.T) {
	if For(Disruption{Regime: US, Domestic: true, ArrDelay: 179}).RefundRight || !For(Disruption{Regime: US, Domestic: true, ArrDelay: 180}).RefundRight {
		t.Error("domestic threshold")
	}
	if For(Disruption{Regime: US, ArrDelay: 359}).RefundRight || !For(Disruption{Regime: US, ArrDelay: 360}).RefundRight {
		t.Error("international threshold")
	}
}

// Article 3: departing a member state, or arriving in one on its carrier.
func TestRegime(t *testing.T) {
	for _, c := range []struct {
		from, to, carrier string
		want              Regime
	}{
		{"Germany", "United States", "United States", EU261},
		{"United States", "Germany", "United States", US},
		{"United States", "Germany", "Germany", EU261},
		{"United Kingdom", "Spain", "Ireland", UK261},
		{"Japan", "Australia", "Japan", None},
		{"Turkey", "Switzerland", "Switzerland", EU261},
	} {
		if got := Of(c.from, c.to, c.carrier); got != c.want {
			t.Errorf("%s-%s on a %s carrier: %s, want %s", c.from, c.to, c.carrier, got, c.want)
		}
	}
}

// 14 CFR 250.5, worked by hand. A fare of $180 one way on a domestic
// flight: nothing when the alternative arrives 45 minutes late, twice
// the fare ($360) at 90 minutes, 4 times ($720) at 2 hours 30. A fare of
// $700 meets the limits: $1,075 and $2,150. On a flight to another
// country the first tier runs to 4 hours.
func TestDeniedBoardingUnitedStates(t *testing.T) {
	us := func(fare int64, wait int, intra bool) Bumped {
		return Bumped{Regime: US, KM: 1000, Intra: intra, Outbound: true, Fare: fare, Wait: wait}
	}
	for _, c := range []struct {
		name string
		b    Bumped
		want int64
	}{
		{"45 minutes", us(18000, 45, true), 0},
		{"1 hour exactly", us(18000, 60, true), 0},
		{"90 minutes", us(18000, 90, true), 36000},
		{"2 hours exactly", us(18000, 120, true), 72000},
		{"2 hours 30", us(18000, 150, true), 72000},
		{"$700 at 90 minutes", us(70000, 90, true), 107500},
		{"$700 at 5 hours", us(70000, 300, true), 215000},
		{"abroad at 3 hours 20", us(18000, 200, false), 36000},
		{"abroad at 5 hours", us(18000, 300, false), 72000},
	} {
		if got := DeniedBoarding(c.b).Compensation; got != c.want {
			t.Errorf("%s: %d cents, want %d", c.name, got, c.want)
		}
	}
	// A smaller aircraft, or a flight that leaves from a foreign airport,
	// owes no compensation. Care is still owed for a long wait.
	smaller := us(18000, 300, true)
	smaller.Smaller = true
	if o := DeniedBoarding(smaller); o.Compensation != 0 || o.Care != mealCents {
		t.Errorf("a smaller aircraft: %+v; want no compensation and a meal", o)
	}
	inbound := us(18000, 300, false)
	inbound.Outbound = false
	if o := DeniedBoarding(inbound); o.Compensation != 0 {
		t.Errorf("a flight from a foreign airport: %+v; want no compensation", o)
	}
	night := us(18000, 600, true)
	night.Overnight = true
	if o := DeniedBoarding(night); o.Compensation != 72000 || o.Care != mealCents+hotelCents || !o.RefundRight {
		t.Errorf("overnight: %+v; want $720, a meal and a hotel", o)
	}
}

// Regulation 261, Article 4(3) with Article 7. A flight of 1,000 km:
// 250 euros, which is $270.00, or half ($135.00) when the alternative
// arrives within 2 hours. A flight of 6,000 km out of the Union: 600
// euros ($648.00), or half within 4 hours. The cause does not matter, so
// a smaller aircraft owes the same.
func TestDeniedBoardingEurope(t *testing.T) {
	for _, c := range []struct {
		name string
		b    Bumped
		want int64
	}{
		{"1,000 km, 5 hours", Bumped{Regime: EU261, KM: 1000, Intra: true, Outbound: true, Wait: 300}, 27000},
		{"1,000 km, 100 minutes", Bumped{Regime: EU261, KM: 1000, Intra: true, Outbound: true, Wait: 100}, 13500},
		{"6,000 km, 5 hours", Bumped{Regime: EU261, KM: 6000, Outbound: true, Wait: 300}, 64800},
		{"6,000 km, 3 hours 30", Bumped{Regime: EU261, KM: 6000, Outbound: true, Wait: 210}, 32400},
		{"a smaller aircraft", Bumped{Regime: EU261, KM: 1000, Intra: true, Outbound: true, Wait: 300, Smaller: true}, 27000},
	} {
		o := DeniedBoarding(c.b)
		if o.Compensation != c.want || o.Care != mealCents {
			t.Errorf("%s: %+v, want %d cents and a meal", c.name, o, c.want)
		}
	}
	if o := DeniedBoarding(Bumped{Regime: None, KM: 1000, Fare: 18000, Wait: 300}); o.Compensation != 0 || o.Care != 0 {
		t.Errorf("under no regime: %+v", o)
	}
}

// A carrier offers a volunteer twice the fare, to the first tier's limit.
func TestOffer(t *testing.T) {
	if got := Offer(18000); got != 36000 {
		t.Errorf("a $180 fare: %d cents, want 36000", got)
	}
	if got := Offer(70000); got != 107500 {
		t.Errorf("a $700 fare: %d cents, want 107500", got)
	}
}

// A passenger who waits at home is owed no care, and the compensation is
// as it is for any passenger. A short flight under Regulation 261 is
// cancelled for a crew, and the passenger is put on a flight that arrives
// 3 hours late: the compensation is 250 euros, 27,000 cents. A passenger
// at the airport is owed a meal too, 1,500 cents, and a hotel of 15,000
// cents when the wait runs past the night: 16,500 cents of care. A
// passenger at home is owed 0 cents of care in both cases.
//
// In the United States the carrier's commitment is the same meal and the
// same hotel when the carrier caused the cancellation, and the passenger
// at home has neither. The right to the money back does not change.
func TestAPassengerWhoWaitsAtHomeIsOwedNoCare(t *testing.T) {
	d := Disruption{Regime: EU261, KM: 900, Cause: Crew, Cancelled: true, Rerouted: true, ArrDelay: 180, DepDelay: 180}
	if o := For(d); o.Compensation != 27000 || o.Care != 1500 || !o.RefundRight {
		t.Errorf("at the airport: %+v, want 27000 of compensation, 1500 of care and the right to the money", o)
	}
	d.AtHome = true
	if o := For(d); o.Compensation != 27000 || o.Care != 0 || !o.RefundRight {
		t.Errorf("at home: %+v, want 27000 of compensation, no care and the right to the money", o)
	}
	d.AtHome, d.Overnight = false, true
	if o := For(d); o.Care != 16500 {
		t.Errorf("at the airport past the night: %d of care, want 16500", o.Care)
	}
	d.AtHome = true
	if o := For(d); o.Care != 0 || o.Compensation != 27000 {
		t.Errorf("at home past the night: %+v, want no care and 27000 of compensation", o)
	}
	us := Disruption{Regime: US, KM: 900, Cause: Crew, Cancelled: true, Overnight: true, Domestic: true}
	if o := For(us); o.Care != 16500 || !o.RefundRight {
		t.Errorf("the United States, at the airport: %+v, want 16500 of care", o)
	}
	us.AtHome = true
	if o := For(us); o.Care != 0 || !o.RefundRight {
		t.Errorf("the United States, at home: %+v, want no care and the right to the money", o)
	}
}

// The length of a delay from which a passenger may have the money back.
// Regulation 261, Article 6(1)(iii): a departure at least 5 hours late,
// whatever the distance and the cause. The United Kingdom's copy says the
// same. Where no rule is in force the world takes the same 5 hours. The
// arrival does not count under these 3, and it is what counts in the
// United States (TestUSRefundThresholds).
func TestTheRefundRightForADelay(t *testing.T) {
	for _, r := range []Regime{EU261, UK261, None} {
		if For(Disruption{Regime: r, KM: 900, Cause: Weather, DepDelay: 299, ArrDelay: 600}).RefundRight {
			t.Errorf("%s: a departure 299 minutes late gives the money back", r)
		}
		if !For(Disruption{Regime: r, KM: 6000, Cause: Weather, DepDelay: 300}).RefundRight {
			t.Errorf("%s: a departure 300 minutes late does not give the money back", r)
		}
		if !For(Disruption{Regime: r, Cancelled: true}).RefundRight {
			t.Errorf("%s: a cancellation does not give the money back", r)
		}
	}
	if For(Disruption{Regime: US, Domestic: true, DepDelay: 600, ArrDelay: 100}).RefundRight {
		t.Error("United States: a departure 10 hours late with an arrival 100 minutes late gives the money back")
	}
}

// The compensation for a cancelled flight by the re-routing, with each
// boundary worked by hand. The passenger is told on the day, so Article
// 5(1)(c)(iii) is the rule: no compensation when the new flights leave no
// more than 1 hour before the old departure and land less than 2 hours
// after the old arrival. Article 7(2) gives half when they land no more
// than 2, 3 or 4 hours late, by the distance.
//
// Article 7(1) is EUR 250, 400 and 600 by the distance. At 1.08 dollars
// that is 27,000, 43,200 and 64,800 cents, and the halves are 13,500,
// 21,600 and 32,400. The United Kingdom's 220 pounds at 1.27 are 27,940
// cents, and half is 13,970.
func TestTheCompensationByTheNewFlight(t *testing.T) {
	re := func(r Regime, km, early, late int) Disruption {
		return Disruption{Regime: r, KM: km, Cause: Technical, Cancelled: true, Rerouted: true, EarlyBy: early, ArrDelay: late}
	}
	for _, c := range []struct {
		name string
		d    Disruption
		want int64
	}{
		{"no re-routing", Disruption{Regime: EU261, KM: 900, Cause: Technical, Cancelled: true, ArrDelay: 0}, 27000},
		{"on time", re(EU261, 900, 0, 0), 0},
		{"119 minutes late", re(EU261, 900, 0, 119), 0},
		{"120 minutes late", re(EU261, 900, 0, 120), 13500},
		{"121 minutes late", re(EU261, 900, 0, 121), 27000},
		{"60 minutes early, on time", re(EU261, 900, 60, 0), 0},
		{"61 minutes early, on time", re(EU261, 900, 61, 0), 13500},
		{"61 minutes early, 120 late", re(EU261, 900, 61, 120), 13500},
		{"61 minutes early, 121 late", re(EU261, 900, 61, 121), 27000},
		{"2,000 km, 119 late", re(EU261, 2000, 0, 119), 0},
		{"2,000 km, 120 late", re(EU261, 2000, 0, 120), 21600},
		{"2,000 km, 180 late", re(EU261, 2000, 0, 180), 21600},
		{"2,000 km, 181 late", re(EU261, 2000, 0, 181), 43200},
		{"6,000 km, 240 late", re(EU261, 6000, 0, 240), 32400},
		{"6,000 km, 241 late", re(EU261, 6000, 0, 241), 64800},
		{"United Kingdom, 120 late", re(UK261, 900, 0, 120), 13970},
		{"United Kingdom, 121 late", re(UK261, 900, 0, 121), 27940},
		{"United States", re(US, 900, 90, 500), 0},
	} {
		if got := For(c.d).Compensation; got != c.want {
			t.Errorf("%s: %d cents, want %d", c.name, got, c.want)
		}
	}
	// Weather takes the compensation away whatever the new flight is.
	w := re(EU261, 900, 90, 500)
	w.Cause = Weather
	if got := For(w).Compensation; got != 0 {
		t.Errorf("a cancellation for weather: %d cents, want 0", got)
	}
}

// Canada's rules, with the amounts of the Canadian Transportation
// Agency's page. A Canadian dollar is 0.73 dollars of the United States in
// the world.
//
//   - A crew that times out is within the carrier's control. An arrival
//     200 minutes late is 400 Canadian dollars at a large carrier: 29,200
//     cents. 370 minutes is 700: 51,100 cents. 540 minutes is 1,000:
//     73,000 cents. 179 minutes is nothing.
//   - A small carrier pays 125, 250 and 500: 9,125, 18,250 and 36,500
//     cents.
//   - Weather is outside the carrier's control: no compensation and no
//     care. An aircraft that goes technical is required for safety: no
//     compensation, and a meal of 1,500 cents from a departure 2 hours
//     late.
//   - The right to the money back is from a departure 3 hours late, which
//     is the model's number, and for each cancellation.
//
// A passenger who had the minimum connecting time and missed the flight
// is owed for no disruption of a flight. The passenger is 4 hours late at
// the final destination of a booking of 1,720 km. Regulation 261 owes
// the meal, 1,500 cents, and a hotel of 15,000 for a night, and no
// compensation. Canada's rules and the rule of the United States owe
// nothing. With the carrier's delay as the cause the same passenger is
// owed 400 euros and the meal, 44,700 cents, 400 Canadian dollars and the
// meal, 30,700, and the meal under the rule of the United States.
func TestAMissedConnectionWithNoDisruptionOfAFlight(t *testing.T) {
	for _, c := range []struct {
		regime           Regime
		none, night, own int64
	}{
		{EU261, 1500, 16500, 44700},
		{Canada, 0, 0, 30700},
		{US, 0, 0, 1500},
	} {
		d := Disruption{Regime: c.regime, KM: 1720, Intra: true, Domestic: true, Cause: NoDisruption, ArrDelay: 240, DepDelay: 240}
		if o := For(d); o.Compensation != 0 || o.Care != c.none {
			t.Errorf("%s, no disruption of a flight: %d cents of compensation and %d of care, want 0 and %d", c.regime, o.Compensation, o.Care, c.none)
		}
		d.Overnight = true
		if o := For(d); o.Compensation != 0 || o.Care != c.night {
			t.Errorf("%s, no disruption of a flight and a night: %d cents of compensation and %d of care, want 0 and %d", c.regime, o.Compensation, o.Care, c.night)
		}
		d.Overnight, d.Cause = false, Carrier
		if o := For(d); o.Compensation+o.Care != c.own {
			t.Errorf("%s, the carrier's delay: %d cents, want %d", c.regime, o.Compensation+o.Care, c.own)
		}
	}
	if !NoDisruption.Extraordinary() || NoDisruption.ForSafety() {
		t.Error("no disruption of a flight is a cause that the carrier did not control, and is not a cause for safety")
	}
}

func TestTheRulesOfCanada(t *testing.T) {
	late := func(arr int, cause Cause, small bool) Owed {
		return For(Disruption{Regime: Canada, KM: 3300, Intra: true, Cause: cause, ArrDelay: arr, DepDelay: arr, Small: small})
	}
	for _, c := range []struct {
		arr   int
		small bool
		want  int64
	}{{179, false, 0}, {180, false, 29200}, {200, false, 29200}, {359, false, 29200}, {360, false, 51100}, {370, false, 51100}, {539, false, 51100}, {540, false, 73000},
		{200, true, 9125}, {370, true, 18250}, {540, true, 36500}} {
		if got := late(c.arr, Crew, c.small).Compensation; got != c.want {
			t.Errorf("an arrival %d minutes late, small carrier %v: %d cents, want %d", c.arr, c.small, got, c.want)
		}
	}
	if o := late(400, Weather, false); o.Compensation != 0 || o.Care != 0 || !o.RefundRight {
		t.Errorf("weather, 400 minutes: %+v, want no compensation, no care and the right to the money", o)
	}
	if o := late(400, Technical, false); o.Compensation != 0 || o.Care != 1500 {
		t.Errorf("an aircraft that went technical, 400 minutes: %+v, want no compensation and a meal", o)
	}
	if o := late(119, Crew, false); o.Care != 0 || o.RefundRight {
		t.Errorf("119 minutes: %+v, want no meal and no right to the money", o)
	}
	if o := late(120, Crew, false); o.Care != 1500 || o.RefundRight {
		t.Errorf("120 minutes: %+v, want a meal and no right to the money", o)
	}
	if o := late(179, Crew, false); o.RefundRight {
		t.Errorf("179 minutes gives the right to the money: %+v", o)
	}
	if o := late(180, Crew, false); !o.RefundRight {
		t.Errorf("180 minutes gives no right to the money: %+v", o)
	}
	if o := For(Disruption{Regime: Canada, Cause: Carrier, Cancelled: true, Rerouted: true, ArrDelay: 60, Overnight: true}); !o.RefundRight || o.Compensation != 0 || o.Care != 16500 {
		t.Errorf("a cancellation with a new flight 60 minutes late, over the night: %+v, want the right to the money, no compensation, a meal and a hotel", o)
	}
	for _, c := range []struct {
		from, to, carrier string
		want              Regime
	}{
		{"Canada", "Canada", "Canada", Canada},
		{"Canada", "United States", "United States", Canada},
		{"United States", "Canada", "United States", Canada},
		{"Mexico", "Japan", "Canada", Canada},
		{"France", "Canada", "Canada", EU261},
		{"Canada", "France", "France", EU261},
		{"Canada", "France", "Canada", Canada},
		{"United Kingdom", "Canada", "Canada", UK261},
		{"United States", "Mexico", "United States", US},
	} {
		if got := Of(c.from, c.to, c.carrier); got != c.want {
			t.Errorf("a flight from %s to %s by a carrier of %s is under %s, want %s", c.from, c.to, c.carrier, got, c.want)
		}
	}
	if !Intra(Canada, "Canada", "Canada") || Intra(Canada, "Canada", "United States") {
		t.Error("a flight is domestic in Canada when its 2 ends are there")
	}
}
