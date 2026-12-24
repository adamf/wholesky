package airport

import "time"

// Curfew is an airport's published night rule for the flights of an
// airline, as far as it closes the airport to them. The times are minutes
// of the airport's own clock. A ban runs from From to To, across
// midnight. A ban with From and To equal is no ban.
//
// DepGrace and ArrGrace are the minutes of the ban in which a flight may
// still leave or land when it was planned before the ban and is late: the
// airport's published leave for delayed flights. Sunday is the minutes by
// which the bans end later on a Sunday morning.
type Curfew struct {
	DepFrom, DepTo int
	ArrFrom, ArrTo int
	DepGrace       int
	ArrGrace       int
	Sunday         int
	// Rule is the document that has the rule.
	Rule string
}

func hm(h, m int) int { return h*60 + m }

// curfews is the airports whose published rule closes them to delayed
// flights at night, each from the airport's own document. Each rule was
// read on 23 December 2026.
//
// The table has only bans. It does not have a rule that is a count of
// movements or a limit of noise: London Heathrow has a quota of night
// movements and no ban
// (https://www.heathrow.com/company/local-community/noise/operations/night-flights),
// Amsterdam has a count of movements a year, Paris Charles de Gaulle has
// night slots and limits of noise, and Washington National has a limit of
// noise for each type of aircraft from 2200 to 0659, which its operator
// says is not a curfew
// (https://www.flyreagan.com/about-airport/aircraft-noise-information/dca-reagan-national-nighttime-noise-rule).
// Paris Orly has a ban, and its text could not be read: it is not in the
// table.
var curfews = map[string]Curfew{
	// John Wayne Airport, Phase 2 Commercial Airline Access Plan and
	// Regulation, as amended to 1 January 2026: departures 2200 to 0700
	// and arrivals 2300 to 0700, to 0800 on Sunday. Section 8.5.2 gives a
	// flight that was planned in the hours and is late up to 30 minutes,
	// with leave.
	"SNA": {DepFrom: hm(22, 0), DepTo: hm(7, 0), ArrFrom: hm(23, 0), ArrTo: hm(7, 0), DepGrace: 30, ArrGrace: 30, Sunday: 60,
		Rule: "https://files.ocair.com/media/2026-05/John%20Wayne%20Airport%20-%20Phase%202%20Commercial%20Airline%20Access%20Plan%20and%20Regulation%20-%20February%2024%202026.pdf"},
	// San Diego County Regional Airport Authority, Code section 9.40:
	// no departure from 2330 to 0630. It has no rule for arrivals.
	"SAN": {DepFrom: hm(23, 30), DepTo: hm(6, 30),
		Rule: "https://www.san.org/wp-content/uploads/2025/08/SDCRAA-Codes-as-of-2024-11-22.pdf"},
	// Long Beach Municipal Code chapter 16.43: air carriers are planned
	// from 0700 to 2200, and a violation from 2200 to 2300 is waived for a
	// delay that the carrier could not prevent.
	"LGB": {DepFrom: hm(22, 0), DepTo: hm(7, 0), ArrFrom: hm(22, 0), ArrTo: hm(7, 0), DepGrace: 60, ArrGrace: 60,
		Rule: "https://longbeach.gov/globalassets/lgb/resources/noise-abatement/chapter-16-43-lgb-noise-compatibility-ordinance"},
	// Aspen/Pitkin County Airport: no departure after 2230 and no arrival
	// after 2300, and the airport is closed to 0700.
	"ASE": {DepFrom: hm(22, 30), DepTo: hm(7, 0), ArrFrom: hm(23, 0), ArrTo: hm(7, 0),
		Rule: "https://www.aspenairport.com/noise-and-curfew/"},
	// Frankfurt: no planned flight from 2300 to 0500. A landing that was
	// planned before 2300 and is late may land to 2400. A take-off after
	// 2300 needs a permit for that flight. Hessian ministry of economics,
	// questions and answers on night flights, August 2018.
	"FRA": {DepFrom: hm(23, 0), DepTo: hm(5, 0), ArrFrom: hm(23, 0), ArrTo: hm(5, 0), ArrGrace: 60,
		Rule: "https://wirtschaft.hessen.de/sites/wirtschaft.hessen.de/files/2021-07/18-08-29_faq_nachtfluege_online_0.pdf"},
	// Zurich: operations end at 2300, and to 2330 for flights that are
	// late, until 0600.
	"ZRH": {DepFrom: hm(23, 0), DepTo: hm(6, 0), ArrFrom: hm(23, 0), ArrTo: hm(6, 0), DepGrace: 30, ArrGrace: 30,
		Rule: "https://www.flughafen-zuerich.ch/de/unternehmen/magazin/2025/politik_betriebszeiten"},
	// Munich, night flight rule of 23 March 2001: no movement from 0000
	// to 0500. The rule's limits on the hours before and after are counts
	// and quotas, and are not here.
	"MUC": {DepFrom: hm(0, 0), DepTo: hm(5, 0), ArrFrom: hm(0, 0), ArrTo: hm(5, 0),
		Rule: "https://www.regierung.oberbayern.bayern.de/mam/dokumente/bereich2/pfb/luft/flughafen_muc/2001-03-23_nachtflugregelung.pdf"},
	// Duesseldorf, permit of 9 November 2005: planned departures to 2200
	// and landings to 2300, until 0600. A late landing may land to 2330.
	"DUS": {DepFrom: hm(22, 0), DepTo: hm(6, 0), ArrFrom: hm(23, 0), ArrTo: hm(6, 0), ArrGrace: 30,
		Rule: "https://www.dus.com/de-de/konzern/nachbarn/transparenz/flugbetrieb/betriebszeiten"},
	// Hamburg: 2300 to 0600, and to 2400 for a delay that could not be
	// prevented.
	"HAM": {DepFrom: hm(23, 0), DepTo: hm(6, 0), ArrFrom: hm(23, 0), ArrTo: hm(6, 0), DepGrace: 60, ArrGrace: 60,
		Rule: "https://www.hamburg-airport.de/resource/blob/94866/dcbbcac9616de93ce9c1cfefa4dae7cf/bericht-nachtflugbeschraenkung-2026-07-data.pdf"},
	// Berlin Brandenburg, operating permit: 2330 to 0530. A landing that
	// was planned before 2330 may land to 2400.
	"BER": {DepFrom: hm(23, 30), DepTo: hm(5, 30), ArrFrom: hm(23, 30), ArrTo: hm(5, 30), ArrGrace: 30,
		Rule: "https://lubb.berlin-brandenburg.de/wp-content/uploads/auszug-aus-genehmigung-punkt-xi-flugbetriebliche-regelungen-2.pdf"},
	// Stuttgart: departures to 2300 and landings to 2330, until 0600. A
	// landing that was planned before 2330 may land to 2400.
	"STR": {DepFrom: hm(23, 0), DepTo: hm(6, 0), ArrFrom: hm(23, 30), ArrTo: hm(6, 0), ArrGrace: 30,
		Rule: "https://rps.baden-wuerttemberg.de/fileadmin/RP-Internet/Themenportal/Verkehr/Luftverkehr/_DocumentLibraries/Documents/Jahresberichte_Laermschutzbeauftragter/46_lsb2025.pdf"},
	// Geneva: 2400 to 0600, and to 0030 at the latest. Federal Office of
	// Civil Aviation, 25 November 2022.
	"GVA": {DepFrom: hm(0, 0), DepTo: hm(6, 0), ArrFrom: hm(0, 0), ArrTo: hm(6, 0), DepGrace: 30, ArrGrace: 30,
		Rule: "https://www.newsd.admin.ch/newsd/message/attachments/74109.pdf"},
	// Sydney Airport Curfew Act 1995: 2300 to 0600.
	"SYD": {DepFrom: hm(23, 0), DepTo: hm(6, 0), ArrFrom: hm(23, 0), ArrTo: hm(6, 0),
		Rule: "https://www.legislation.gov.au/C2004A04984/2020-12-16/2020-12-16/text/original/epub/OEBPS/document_1/document_1.html"},
	// Billy Bishop Toronto City Airport: 2300 to 0645.
	"YTZ": {DepFrom: hm(23, 0), DepTo: hm(6, 45), ArrFrom: hm(23, 0), ArrTo: hm(6, 45),
		Rule: "https://www.billybishopairport.com/community/noise-management-program/noise-management-policies/"},
	// Tokyo Narita, runway A: 0000 to 0600, and to 0030 for a delay that
	// the airline could not prevent.
	"NRT": {DepFrom: hm(0, 0), DepTo: hm(6, 0), ArrFrom: hm(0, 0), ArrTo: hm(6, 0), DepGrace: 30, ArrGrace: 30,
		Rule: "https://www.narita-airport.jp/ja/company/csr/curfew/"},
}

// CurfewOf is an airport's night rule, and false for an airport with
// none in the table.
func CurfewOf(iata string) (Curfew, bool) {
	c, ok := curfews[iata]
	return c, ok
}

// Curfews is the codes of the airports that have a night rule.
func Curfews() []string {
	out := make([]string, 0, len(curfews))
	for k := range curfews {
		out = append(out, k)
	}
	return out
}

// Closed says the airport is closed to a movement at a moment of its own
// clock, and for how many minutes from that moment. departure says the
// movement is a take-off, and not a landing. late says the flight was
// planned outside the ban and is late: it has the airport's grace.
func (c Curfew) Closed(local time.Time, departure, late bool) (closed bool, minutes int) {
	from, to, grace := c.ArrFrom, c.ArrTo, c.ArrGrace
	if departure {
		from, to, grace = c.DepFrom, c.DepTo, c.DepGrace
	}
	if from == to {
		return false, 0
	}
	if late {
		from = (from + grace) % (24 * 60)
	}
	at := local.Hour()*60 + local.Minute()
	// The morning on which the ban ends: this day when the moment is
	// after midnight, and the next day when it is before.
	morning := local.Weekday()
	in := false
	switch {
	case from > to && at >= from:
		in, morning = true, (morning+1)%7
	case from > to && at < to:
		in = true
	case from < to && at >= from && at < to:
		in = true
	}
	if morning == time.Sunday {
		// A longer Sunday morning: the ban of the night before runs on.
		if end := to + c.Sunday; !in && at < end && (from > to || at >= from) {
			in = true
		}
		to += c.Sunday
	}
	if !in {
		return false, 0
	}
	minutes = to - at
	if minutes <= 0 {
		minutes += 24 * 60
	}
	return true, minutes
}
