package rights

// What a carrier owes a passenger whom it seats in a lower cabin than the
// one that was bought.
//
//   - Regulation (EC) No 261/2004, Article 10(2): the carrier gives back,
//     within 7 days, 30 % of the price of the ticket for a flight of 1,500
//     kilometres or less, 50 % for a flight inside the Community of more
//     than 1,500 kilometres and for each other flight between 1,500 and
//     3,500 kilometres, and 75 % for each other flight. The Court of
//     Justice held in case C-255/15 that the price is that of the flight
//     on which the passenger was moved, without the taxes that do not
//     depend on the cabin. The text was read on legislation.gov.uk, which
//     has the Regulation as the Union adopted it.
//   - 14 CFR 250.6(c): a passenger who is seated in a section of the
//     aircraft other than the one on the ticket is owed no denied boarding
//     compensation, "except that a passenger seated in a section for
//     which a lower fare is charged shall be entitled to an appropriate
//     refund". Delta's contract of carriage, Rule 20, gives "a refund of
//     the difference in fare". The refund here is that difference.
//   - Where neither rule holds, the carrier gives back the difference in
//     fare. That is the world's own rule.
//
// A passenger whom the carrier seats in a higher cabin pays nothing more
// (Article 10(1)), and is owed nothing.

// Downgrade is what a carrier owes a passenger whom it seated in a lower
// cabin, in cents. paid is the fare that the passenger paid for the
// flight, and lower is the fare of the cabin that seated the passenger.
// km is the distance of the flight, and intra says that the flight is
// inside the Community.
func Downgrade(r Regime, km int, intra bool, paid, lower int64) int64 {
	if paid <= 0 {
		return 0
	}
	switch r {
	case EU261, UK261:
		switch {
		case km <= 1500:
			return paid * 30 / 100
		case intra || km <= 3500:
			return paid * 50 / 100
		}
		return paid * 75 / 100
	}
	return max(paid-max(lower, 0), 0)
}
