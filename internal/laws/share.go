package laws

import (
	"fmt"
	"sort"
	"strings"
)

// The share: money that 2 or more parties have a part of.
//
// The sum of the world is the money of 1 coupon: what 1 passenger paid
// for 1 leg. The bill between 2 carriers, the pool of a joint venture and
// the commission of an agency are made of it. So the class has a machine
// for the money of a coupon and a machine for a pool, and 1 function,
// MoneyMoves, that gives the lines of each move for each party. Each
// ledger of the world writes those lines and no other.
//
// The rules and their sources are in docs/research/shared-money.md. The
// carrier that issued a ticket holds the money as a debt to the
// passenger (14 CFR part 241, section 6, account 2160). A coupon is
// revenue when it is flown, of the carrier that flew it. A coupon that
// is not flown is revenue of no carrier that was to fly it.
//
// Until 31 December 2026 each ledger had its own rule. The revenue
// ledger wrote the part of the carrier that was to fly at the sale. The
// pool of a venture counted the seats of a flight that was cancelled. A
// carrier that flew a passenger whom another carrier had moved had no
// line for the money, and the first carrier had the cost.

// The states of the money of a coupon.
const (
	// MoneyPriced is a fare that is quoted and not paid.
	MoneyPriced State = "priced"
	// MoneyHeld is the debt of the carrier that issued the ticket: the
	// air traffic liability. No carrier has revenue.
	MoneyHeld State = "held"
	// MoneyUnflown is the money of a coupon whose flight left without
	// the passenger. It is still the debt, and the rule of the fare says
	// what it becomes.
	MoneyUnflown State = "unflown"
	// MoneyEarned is the money of a coupon that was flown.
	MoneyEarned State = "earned"
	// MoneyKept is the money of a coupon that was not flown and that
	// the rule of its fare does not give back.
	MoneyKept State = "kept"
	// MoneyRefunded is money that went back to the passenger.
	MoneyRefunded State = "refunded"
	// MoneyExchanged is money that paid for a new coupon.
	MoneyExchanged State = "exchanged"
)

// The events of the money of a coupon.
const (
	MoneySell     Event = "sell"
	MoneyEarn     Event = "earn"
	MoneyNoShow   Event = "no show"
	MoneyRefund   Event = "refund"
	MoneyExchange Event = "exchange"
	MoneyKeep     Event = "keep"
)

// CouponMoney is the machine of the money of a coupon.
var CouponMoney = Register(&Machine{
	Class: ClassShare, Name: "the money of a coupon", Start: MoneyPriced,
	Moves: []Move{
		{From: MoneyPriced, On: MoneySell, To: MoneyHeld,
			Needs:  []string{"the fare is the fare of the passenger's kind", "the cabin's count gave the seat", "1 carrier issues the ticket", "the leg is named by the carrier and the number that fly it"},
			Source: "14 CFR part 241, section 6, account 2160 (a): the value of unused transportation sold"},
		{From: MoneyHeld, On: MoneyEarn, To: MoneyEarned,
			Needs:  []string{"the passenger was on board of a flight that left", "the flight that flew is named"},
			Source: "14 CFR part 241, section 6, account 2160 (b); the carriers' statements of revenue"},
		{From: MoneyHeld, On: MoneyNoShow, To: MoneyUnflown,
			Needs:  []string{"the flight left", "the coupon was not lifted"},
			Source: "the agency pages of Air Canada and of Qantas on a passenger who did not come, read as search excerpts"},
		{From: MoneyHeld, On: MoneyRefund, To: MoneyRefunded,
			Needs:  []string{"the coupon is open or under airport control", "the carrier that issued the ticket makes the refund", "the fare's rule gives the money back, or the law does"},
			Source: "Travelport's table of coupon statuses; Virgin Atlantic, conditions of carriage, article 10.4 (c)"},
		{From: MoneyHeld, On: MoneyExchange, To: MoneyExchanged, By: "reaccommodate",
			Needs:  []string{"the coupon is open or under airport control", "a new coupon takes the value"},
			Source: "Travelport, EXCH: the value was used as payment for a new transaction"},
		{From: MoneyUnflown, On: MoneyKeep, To: MoneyKept,
			Needs:  []string{"the fare's rule gives no money back after the flight left"},
			Source: "Air Canada's page for agencies; Delta's words on breakage, read as search excerpts"},
		{From: MoneyUnflown, On: MoneyRefund, To: MoneyRefunded,
			Needs:  []string{"the fare's rule gives the money back after the flight left, less its fee", "the carrier that issued the ticket makes the refund"},
			Source: "Qantas's page for agencies, read as a search excerpt; Virgin Atlantic, article 10.4 (c)"},
		{From: MoneyUnflown, On: MoneyExchange, To: MoneyExchanged, By: "reaccommodate",
			Needs:  []string{"the fare's rule lets the value pay for a new ticket, less its fee"},
			Source: "Qantas's page for agencies, read as a search excerpt"},
	},
})

// Account is a line of the ledger of a party.
type Account string

// The accounts.
const (
	// AccountPaid is the passenger's: what the passenger paid, less what
	// came back.
	AccountPaid Account = "paid"
	// AccountDebt is the debt of the carrier that issued the ticket to
	// the passenger.
	AccountDebt Account = "debt"
	// AccountRevenue is a carrier's revenue.
	AccountRevenue Account = "revenue"
	// AccountTaxes is the taxes that the carrier that issued the ticket
	// holds for the governments and the airports.
	AccountTaxes Account = "taxes held"
	// AccountOwed is what the carrier that issued the ticket owes the
	// carrier that flew, and AccountBill the bill of the carrier that
	// flew. The 2 are 1 amount.
	AccountOwed Account = "owed to the carrier that flew"
	AccountBill Account = "bill"
	// The cost of the sale to the carrier that issued the ticket.
	AccountCostCommission Account = "cost of sale: commission"
	AccountCostSystem     Account = "cost of sale: booking fee"
	AccountCostPayment    Account = "cost of sale: payment"
	// The agency's lines: its commission from the carrier, its incentive
	// from the distribution system, and its fee from the traveller.
	AccountCommission Account = "commission"
	AccountIncentive  Account = "incentive"
	AccountAgencyFee  Account = "fee"
	// AccountBookingFee is what the distribution system has of its fee.
	AccountBookingFee Account = "booking fee"
)

// The parties that are not a carrier or an agency.
const (
	PartyPassenger = "the passenger"
	PartySystem    = "the distribution system"
)

// Money is the money of 1 coupon: what 1 passenger paid for 1 leg.
type Money struct {
	// ID names the coupon: the document and the number of the coupon.
	ID    string
	State State
	// Issued is the carrier that issued the ticket. Flies is the carrier
	// that is to fly the leg, and after the move earn the carrier that
	// flew it. Flight is the number that the carrier that flies has for
	// the leg, whatever number it was sold under, and Board where the
	// leg begins.
	Issued, Flies string
	Flight, Board string
	// Kind is the kind of the passenger. Value is the coupon's part of
	// the fare of that kind, Fee the fee of the carrier that issued the
	// ticket, and Taxes the taxes, in cents.
	Kind              Kind
	Value, Fee, Taxes int64
	// Charge is what the carrier that issued the ticket keeps of Value
	// when another carrier flew the coupon, in hundredths of a per cent.
	// It is 0 between 2 partners of a joint venture.
	Charge int
	// Agency is the agency that sold the ticket, or "". Commission is
	// what the carrier pays it, System the booking fee of the
	// distribution system, Incentive the part of System that the system
	// gives the agency, Payment the cost of the payment and AgencyFee
	// what the agency charged the traveller.
	Agency                                            string
	Commission, System, Incentive, Payment, AgencyFee int64
	// Penalty is the fee of the fare's rule that a refund or an exchange
	// took, and OwnCause says that the refund or the exchange was for
	// the carrier's own cause. The moves set them.
	Penalty  int64
	OwnCause bool
}

// Leg names the leg of a coupon as the ledgers do: the carrier that
// flies, its number with no zeros in front, and the boarding point.
func (c Money) Leg() string { return LegName(c.Flies, c.Flight, c.Board) }

// LegName names a leg: the carrier that flies it, the number with no
// zeros in front, and the boarding point.
func LegName(carrier, number, board string) string {
	return strings.ToUpper(carrier) + strings.TrimLeft(number, "0") + "/" + strings.ToUpper(board)
}

// CodeshareForm is the form of a codeshare between the carrier that
// sells a seat under its own flight number and the carrier that flies
// it. The names are those of the page that the stream of the cabin read
// (Wikipedia, "Codeshare agreement").
type CodeshareForm string

// The forms. The world sells free flow: the carrier that flies has each
// seat, the carrier that sells asks it for each sale, and the money of a
// coupon is by Charge. A block is not built: the carrier that sells then
// pays for a fixed number of seats, sold or not, and the lines of its
// coupons are another table.
const (
	FreeFlow       CodeshareForm = "free flow"
	CappedFreeFlow CodeshareForm = "capped free flow"
	BlockSpace     CodeshareForm = "block space"
)

// charge is the part of the value that the carrier that issued the
// ticket keeps when another carrier flew the coupon.
func (c Money) charge() int64 { return c.Value * int64(c.Charge) / 10000 }

// MoneyFacts is the facts of the world that a move of the money of a
// coupon needs.
type MoneyFacts struct {
	// For sell. Fare is the fare of the passenger's kind by the tariff,
	// and Seat says that the cabin's count gave the seat, or that the
	// passenger is an infant on a lap and needs none.
	Fare int64
	Seat bool
	// For earn and no show. Left says that the flight left, and Lifted
	// that the passenger was on board. Flew and Number are the carrier
	// that flew the leg and its number for it.
	Left, Lifted bool
	Flew, Number string
	// For refund and exchange. Open says that the coupon is open or
	// under airport control. By is the carrier that makes the refund.
	// Gives says that the rule of the fare, or the law, gives the money
	// back or lets it pay for a new ticket. Penalty is the fee of the
	// rule. OwnCause says that the carrier's own cause is the reason: no
	// fee is taken, and the agency keeps its commission.
	Open     bool
	By       string
	Gives    bool
	Penalty  int64
	OwnCause bool
}

// Line is 1 line of a ledger: an amount in an account of a party, for a
// coupon. Leg is the leg of a line of revenue that was earned by flying.
type Line struct {
	Coupon  string
	Party   string
	Account Account
	Leg     string
	Amount  int64
}

// MoneyMoves makes a move of the money of a coupon. It gives the coupon
// after the move, the move that was made and the lines of the move for
// each party. A move that the table does not have, or whose needs do not
// hold, gives a *Refusal, and the coupon and the ledgers stay as they
// are.
func MoneyMoves(c Money, on Event, f MoneyFacts) (Money, Made, []Line, error) {
	refuse := func(why string, args ...any) (Money, Made, []Line, error) {
		return c, Made{}, nil, CouponMoney.Refuse(c.ID, c.State, on, fmt.Sprintf(why, args...))
	}
	if _, ok := CouponMoney.Move(c.State, on); !ok {
		return c, Made{}, nil, CouponMoney.Refuse(c.ID, c.State, on, "")
	}
	var lines []Line
	line := func(party string, a Account, amount int64) {
		if amount != 0 {
			lines = append(lines, Line{Coupon: c.ID, Party: party, Account: a, Amount: amount})
		}
	}
	what := ""
	next := c
	all := c.Value + c.Fee
	switch on {
	case MoneySell:
		switch {
		case c.Issued == "":
			return refuse("no carrier issues the ticket")
		case c.Flies == "" || c.Flight == "" || c.Board == "":
			return refuse("the leg has no carrier and number that fly it")
		case c.Value != f.Fare:
			return refuse("the value is %d and the fare of %s is %d", c.Value, kindWords(c.Kind), f.Fare)
		case !f.Seat:
			return refuse("the cabin's count gave no seat")
		case c.Value < 0 || c.Fee < 0 || c.Taxes < 0:
			return refuse("an amount is under 0")
		}
		if c.Agency == "" && (c.AgencyFee != 0 || c.Incentive != 0) {
			return refuse("no agency sold the ticket, and an agency's fee or incentive is on it")
		}
		line(PartyPassenger, AccountPaid, all+c.Taxes+c.AgencyFee)
		line(c.Issued, AccountDebt, all)
		line(c.Issued, AccountTaxes, c.Taxes)
		line(c.Issued, AccountCostCommission, c.Commission)
		line(c.Issued, AccountCostSystem, c.System)
		line(c.Issued, AccountCostPayment, c.Payment)
		if c.Agency != "" {
			line(c.Agency, AccountCommission, c.Commission)
			line(c.Agency, AccountIncentive, c.Incentive)
			line(c.Agency, AccountAgencyFee, c.AgencyFee)
		}
		line(PartySystem, AccountBookingFee, c.System-c.Incentive)
		what = fmt.Sprintf("%s holds %d", c.Issued, all)
	case MoneyEarn:
		switch {
		case !f.Left:
			return refuse("the flight has not left")
		case !f.Lifted:
			return refuse("the passenger was not on board")
		case f.Flew == "" || f.Number == "":
			return refuse("the flight that flew has no name")
		}
		next.Flies, next.Flight = f.Flew, f.Number
		leg := next.Leg()
		line(c.Issued, AccountDebt, -all)
		if strings.EqualFold(f.Flew, c.Issued) {
			lines = append(lines, Line{Coupon: c.ID, Party: c.Issued, Account: AccountRevenue, Leg: leg, Amount: all})
			what = fmt.Sprintf("%s flew %s and has %d", f.Flew, leg, all)
			break
		}
		kept := c.charge()
		line(c.Issued, AccountRevenue, kept+c.Fee)
		line(c.Issued, AccountOwed, c.Value-kept)
		lines = append(lines, Line{Coupon: c.ID, Party: f.Flew, Account: AccountRevenue, Leg: leg, Amount: c.Value - kept})
		line(f.Flew, AccountBill, c.Value-kept)
		what = fmt.Sprintf("%s flew %s and has %d, %s keeps %d", f.Flew, leg, c.Value-kept, c.Issued, kept+c.Fee)
	case MoneyNoShow:
		switch {
		case !f.Left:
			return refuse("the flight has not left")
		case f.Lifted:
			return refuse("the passenger was on board")
		}
		what = fmt.Sprintf("%s still holds %d", c.Issued, all)
	case MoneyKeep:
		if f.Gives {
			return refuse("the fare's rule gives the money back")
		}
		line(c.Issued, AccountDebt, -all)
		line(c.Issued, AccountRevenue, all)
		what = fmt.Sprintf("%s keeps %d", c.Issued, all)
	case MoneyRefund, MoneyExchange:
		penalty := f.Penalty
		if f.OwnCause {
			penalty = 0
		}
		switch {
		case c.State == MoneyHeld && !f.Open:
			return refuse("the coupon is not open: the passenger is checked in or on board")
		case !f.Gives && !f.OwnCause:
			return refuse("the fare's rule does not allow it, and the carrier's own cause is not the reason")
		case on == MoneyRefund && !strings.EqualFold(f.By, c.Issued):
			return refuse("%s issued the ticket, and %q cannot make its refund", c.Issued, f.By)
		case penalty < 0 || penalty > all:
			return refuse("the fee of the rule is %d, and the coupon has %d", penalty, all)
		}
		next.Penalty, next.OwnCause = penalty, f.OwnCause
		line(c.Issued, AccountDebt, -all)
		line(c.Issued, AccountRevenue, penalty)
		line(c.Issued, AccountTaxes, -c.Taxes)
		back := all - penalty + c.Taxes
		if on == MoneyRefund {
			// The agency's fee to the traveller and the cost of the
			// payment go back with a refund. No page that was read says
			// so: it is the model's.
			if c.Agency != "" {
				back += c.AgencyFee
				line(c.Agency, AccountAgencyFee, -c.AgencyFee)
			}
			line(c.Issued, AccountCostPayment, -c.Payment)
			if !f.OwnCause {
				// The commission goes back with a refund, unless the
				// carrier's own cause is the reason (Delta's policy).
				line(c.Issued, AccountCostCommission, -c.Commission)
				if c.Agency != "" {
					line(c.Agency, AccountCommission, -c.Commission)
				}
			}
		}
		line(PartyPassenger, AccountPaid, -back)
		what = fmt.Sprintf("%d went back, %s keeps the fee %d", back, c.Issued, penalty)
		if on == MoneyExchange {
			what = fmt.Sprintf("%d pays for a new coupon, %s keeps the fee %d", back, c.Issued, penalty)
		}
	}
	made, err := CouponMoney.Make(c.ID, c.State, on, what)
	if err != nil {
		return c, Made{}, nil, err
	}
	next.State = made.Is
	return next, made, lines, nil
}

// NoShow is the money of a coupon whose flight left without the
// passenger. The coupon is not flown, so no carrier earned it by flying.
// The rule of its fare gives 1 of 3: the carrier that issued the ticket
// keeps the fare (keep), gives it back less the fee of the rule
// (refund), or lets it pay for a new ticket less the fee (exchange). then
// is that event. The carrier that was to fly has no part of a fare that
// is kept.
func NoShow(c Money, refundable, exchangeable bool) (then Event) {
	switch {
	case refundable:
		return MoneyRefund
	case exchangeable:
		return MoneyExchange
	}
	return MoneyKeep
}

// The invariants of the money of a coupon and of a pool, as values of
// Law. A book that breaks one is a Violation, the 1 type of a broken
// invariant (laws.go). S5, a move is made 1 time, and P4, a coupon is in
// a pool only when it is earned, are the machines': they have no value.
const (
	// SharePartsAddUp is S1: the parts of a coupon add up.
	SharePartsAddUp Law = "S1"
	// ShareEarnedByFlying is S2: revenue is earned by flying.
	ShareEarnedByFlying Law = "S2"
	// ShareOnlyWhoFlew is S3: a carrier that did not fly has no part.
	ShareOnlyWhoFlew Law = "S3"
	// ShareOneName is S4: a flight has 1 name.
	ShareOneName Law = "S4"
	// ShareBillOfEarned is S6: a bill is of an earned coupon.
	ShareBillOfEarned Law = "S6"
	// ShareCommission is S7: the agency's commission.
	ShareCommission Law = "S7"
	// PoolPartsAddUp is P1: the parts add up to the pool.
	PoolPartsAddUp Law = "P1"
	// PoolPaymentsAreZero is P2: the payments add up to 0.
	PoolPaymentsAreZero Law = "P2"
	// PoolOnlyWhoFlew is P3: a partner that flew no seat has no part.
	PoolOnlyWhoFlew Law = "P3"
)

// MoneyViolations holds the lines of 1 coupon against the invariants of
// the money of a coupon: S1, the parts add up; S2, revenue is earned by
// flying; S3, a carrier that did not fly has no part; S4, a flight has 1
// name; S6, a bill is of an earned coupon; S7, the agency's commission.
// S5, a move is made 1 time, is the machine's: a second event is
// refused.
func MoneyViolations(c Money, lines []Line) []Violation {
	var out []Violation
	bad := func(law Law, text string, args ...any) {
		out = append(out, Violation{Law: law, Subject: c.ID, Text: fmt.Sprintf(text, args...)})
	}
	sum := map[Account]int64{}
	revenue := map[string]int64{}
	for _, l := range lines {
		sum[l.Account] += l.Amount
		if l.Account == AccountRevenue {
			revenue[strings.ToUpper(l.Party)] += l.Amount
			if l.Leg != "" && l.Leg != c.Leg() {
				bad(ShareOneName, "revenue of %d is on the leg %s, and the flight that flew is %s", l.Amount, l.Leg, c.Leg())
			}
		}
	}
	all := c.Value + c.Fee
	// S1: what the passenger paid is the debt, the revenue, the taxes
	// that are held and the agency's fee, and nothing more.
	if got := sum[AccountDebt] + sum[AccountRevenue] + sum[AccountTaxes] + sum[AccountAgencyFee]; got != sum[AccountPaid] {
		bad(SharePartsAddUp, "the passenger paid %d, and the debt, the revenue, the taxes and the agency's fee are %d", sum[AccountPaid], got)
	}
	if sum[AccountOwed] != sum[AccountBill] {
		bad(SharePartsAddUp, "the carrier that issued the ticket owes %d, and the bill of the carrier that flew is %d", sum[AccountOwed], sum[AccountBill])
	}
	if sum[AccountCostCommission] != sum[AccountCommission] && c.Agency != "" {
		bad(SharePartsAddUp, "the carrier paid a commission of %d, and the agency has %d", sum[AccountCostCommission], sum[AccountCommission])
	}
	// S2: revenue is earned by flying.
	want, debt := int64(0), int64(0)
	switch c.State {
	case MoneyHeld, MoneyUnflown:
		debt = all
	case MoneyEarned, MoneyKept:
		want = all
	case MoneyRefunded, MoneyExchanged:
		want = c.Penalty
	}
	if sum[AccountRevenue] != want {
		bad(ShareEarnedByFlying, "the money is %s and the carriers have revenue of %d from it: it is %d in that state", c.State, sum[AccountRevenue], want)
	}
	if sum[AccountDebt] != debt {
		bad(ShareEarnedByFlying, "the money is %s and the debt is %d: it is %d in that state", c.State, sum[AccountDebt], debt)
	}
	// S3: a carrier that did not fly has no part.
	issued, flew := strings.ToUpper(c.Issued), strings.ToUpper(c.Flies)
	for party, amount := range revenue {
		if amount == 0 || party == issued || (c.State == MoneyEarned && party == flew) {
			continue
		}
		bad(ShareOnlyWhoFlew, "%s has revenue of %d, and it did not issue the ticket and did not fly the coupon", party, amount)
	}
	if c.State == MoneyEarned && flew != issued {
		if got, want := revenue[flew], c.Value-c.charge(); got != want {
			bad(ShareOnlyWhoFlew, "%s flew the coupon and has %d: its part is %d", flew, got, want)
		}
	}
	// S6: a bill is of an earned coupon that another carrier flew.
	bill := int64(0)
	if c.State == MoneyEarned && flew != issued {
		bill = c.Value - c.charge()
	}
	if sum[AccountBill] != bill {
		bad(ShareBillOfEarned, "the bill is %d: for money that is %s it is %d", sum[AccountBill], c.State, bill)
	}
	// S7: the agency has its commission, less that of a refund for the
	// passenger's own cause.
	if c.Agency != "" {
		commission := c.Commission
		switch {
		case c.State == MoneyPriced, c.State == MoneyRefunded && !c.OwnCause:
			commission = 0
		}
		if sum[AccountCommission] != commission {
			bad(ShareCommission, "the agency %s has a commission of %d: for money that is %s it is %d", c.Agency, sum[AccountCommission], c.State, commission)
		}
	}
	return out
}

// Book is coupons with the lines of their moves. A test walks it, and
// the check of a running world holds it against the invariants.
type Book struct {
	coupons map[string]*Money
	lines   map[string][]Line
	order   []string
}

// NewBook is an empty book.
func NewBook() *Book {
	return &Book{coupons: map[string]*Money{}, lines: map[string][]Line{}}
}

// Add puts a coupon that is priced in the book. A second coupon with
// the ID of another is refused.
func (b *Book) Add(c Money) error {
	if _, dup := b.coupons[c.ID]; dup || c.ID == "" {
		return fmt.Errorf("laws: the book has a coupon %q already, or the coupon has no name", c.ID)
	}
	c.State = MoneyPriced
	b.coupons[c.ID] = &c
	b.order = append(b.order, c.ID)
	return nil
}

// Move makes a move of the money of a coupon of the book and writes its
// lines. A refusal changes nothing.
func (b *Book) Move(id string, on Event, f MoneyFacts) (Made, error) {
	c := b.coupons[id]
	if c == nil {
		return Made{}, fmt.Errorf("laws: the book has no coupon %q", id)
	}
	next, made, lines, err := MoneyMoves(*c, on, f)
	if err != nil {
		return Made{}, err
	}
	*c = next
	b.lines[id] = append(b.lines[id], lines...)
	return made, nil
}

// Money is the money of a coupon of the book as it is now.
func (b *Book) Money(id string) (Money, bool) {
	c := b.coupons[id]
	if c == nil {
		return Money{}, false
	}
	return *c, true
}

// Lines is the lines of a coupon, in the order of its moves.
func (b *Book) Lines(id string) []Line { return append([]Line(nil), b.lines[id]...) }

// Sum is the sum of an account of a party over each coupon of the book.
func (b *Book) Sum(party string, a Account) int64 {
	var n int64
	for _, id := range b.order {
		for _, l := range b.lines[id] {
			if l.Account == a && strings.EqualFold(l.Party, party) {
				n += l.Amount
			}
		}
	}
	return n
}

// LegRevenue is the revenue that was earned by flying on a leg.
func (b *Book) LegRevenue(leg string) int64 {
	var n int64
	for _, id := range b.order {
		for _, l := range b.lines[id] {
			if l.Account == AccountRevenue && l.Leg == leg {
				n += l.Amount
			}
		}
	}
	return n
}

// Violations holds each coupon of the book against the invariants.
func (b *Book) Violations() []Violation {
	var out []Violation
	for _, id := range b.order {
		out = append(out, MoneyViolations(*b.coupons[id], b.lines[id])...)
	}
	return out
}

// The states and the events of the pool of a joint venture.
const (
	PoolOpen    State = "open"
	PoolDivided State = "divided"
	PoolSettled State = "settled"

	PoolDivide Event = "divide"
	PoolSettle Event = "settle"
)

// VenturePool is the machine of the pool of a joint venture.
var VenturePool = Register(&Machine{
	Class: ClassShare, Name: "the pool of a joint venture", Start: PoolOpen,
	Moves: []Move{
		{From: PoolOpen, On: PoolDivide, To: PoolDivided,
			Needs:  []string{"the period ended", "2 or more partners flew seats on the venture's routes", "the parts are those of the venture's agreement"},
			Source: "the pooling: Navan's glossary and DWU Consulting. The division by the capacity that was flown: the model. No page gives the formula of a venture"},
		{From: PoolDivided, On: PoolSettle, To: PoolSettled,
			Needs:  []string{"the payments between the partners add up to 0"},
			Source: "Navan's glossary: the difference is equalized according to a pre-negotiated formula"},
	},
})

// Agreement is the rule by which a venture divides its pool. No free
// page gives the rule of a venture: 3 pages say that it is a formula
// that the partners agreed. A venture of the world names its agreement,
// and another rule is another Agreement.
type Agreement struct {
	Name string
	// Parts is each partner's part of a pool, from the seats that each
	// flew a kilometre on the venture's routes in the period. The parts
	// add up to the pool.
	Parts func(pool int64, flown map[string]float64) map[string]int64
}

// ByCapacityFlown divides a pool by each partner's part of the seats
// that the partners flew a kilometre on the venture's routes. It is the
// model's estimate, and it is not the name of a rule of an agreement. A
// flight that was cancelled flew no seat.
var ByCapacityFlown = Agreement{Name: "by the capacity that was flown", Parts: byCapacity}

func byCapacity(pool int64, flown map[string]float64) map[string]int64 {
	var partners []string
	var all float64
	for c, k := range flown {
		if k > 0 {
			partners = append(partners, c)
			all += k
		}
	}
	sort.Strings(partners)
	out := map[string]int64{}
	var given int64
	for i, c := range partners {
		part := int64(float64(pool) * flown[c] / all)
		if i == len(partners)-1 {
			part = pool - given // the last partner has the cents of the rounding
		}
		given += part
		out[c] = part
	}
	return out
}

// Pool is the pool of a joint venture for 1 period: what its partners
// earned by flying on its routes, and the seats that each flew.
type Pool struct {
	Venture   string
	State     State
	Agreement Agreement
	// Earned is the value of the earned coupons of each partner's
	// flights on the routes, in cents, and Flown the seats that each
	// partner flew a kilometre there.
	Earned map[string]int64
	Flown  map[string]float64
	// Parts is each partner's part of the pool, and Payments what each
	// receives: its part less what it earned itself. They are set by
	// the move divide.
	Parts    map[string]int64
	Payments map[string]int64
}

// NewPool is an open pool of a venture under an agreement.
func NewPool(venture string, a Agreement) *Pool {
	return &Pool{Venture: venture, State: PoolOpen, Agreement: a, Earned: map[string]int64{}, Flown: map[string]float64{}}
}

// Flight adds a flight of a partner on the venture's routes: its seats,
// its distance and the value of its earned coupons. left says that the
// flight left. A flight that did not leave flew no seat and earned no
// coupon, so it adds nothing: this is the whole of "a partner that
// cancels its flight still has the full part of the pool".
func (p *Pool) Flight(partner string, left bool, seats, km int, earned int64) {
	if !left || p.State != PoolOpen {
		return
	}
	p.Flown[partner] += float64(seats) * float64(km)
	p.Earned[partner] += earned
}

// Total is the pool: what the partners that flew earned on the routes.
func (p *Pool) Total() int64 {
	var n int64
	for c, v := range p.Earned {
		if p.Flown[c] > 0 {
			n += v
		}
	}
	return n
}

// Divide ends the period and gives each partner its part by the
// venture's agreement.
func (p *Pool) Divide() (Made, error) {
	if _, ok := VenturePool.Move(p.State, PoolDivide); !ok {
		return Made{}, VenturePool.Refuse(p.Venture, p.State, PoolDivide, "")
	}
	var flew []string
	for c, k := range p.Flown {
		if k > 0 {
			flew = append(flew, c)
		}
	}
	sort.Strings(flew)
	if len(flew) < 2 {
		return Made{}, VenturePool.Refuse(p.Venture, p.State, PoolDivide,
			fmt.Sprintf("%d of the partners flew seats on its routes (%s), and a pool has 2 or more", len(flew), strings.Join(flew, ", ")))
	}
	if p.Agreement.Parts == nil {
		return Made{}, VenturePool.Refuse(p.Venture, p.State, PoolDivide, "the venture has no agreement that divides its pool")
	}
	pool := p.Total()
	p.Parts = p.Agreement.Parts(pool, p.Flown)
	p.Payments = map[string]int64{}
	for _, c := range flew {
		p.Payments[c] = p.Parts[c] - p.Earned[c]
	}
	made, err := VenturePool.Make(p.Venture, p.State, PoolDivide, fmt.Sprintf("%d between %s, %s", pool, strings.Join(flew, ", "), p.Agreement.Name))
	if err != nil {
		return Made{}, err
	}
	p.State = made.Is
	return made, nil
}

// Settle makes the payments between the partners.
func (p *Pool) Settle() (Made, error) {
	if _, ok := VenturePool.Move(p.State, PoolSettle); !ok {
		return Made{}, VenturePool.Refuse(p.Venture, p.State, PoolSettle, "")
	}
	var sum int64
	for _, v := range p.Payments {
		sum += v
	}
	if sum != 0 {
		return Made{}, VenturePool.Refuse(p.Venture, p.State, PoolSettle, fmt.Sprintf("the payments add up to %d", sum))
	}
	made, err := VenturePool.Make(p.Venture, p.State, PoolSettle, "")
	if err != nil {
		return Made{}, err
	}
	p.State = made.Is
	return made, nil
}

// Violations holds a pool against its invariants: P1, the parts add up
// to the pool; P2, the payments add up to 0; P3, a partner that flew no
// seat has no part. P4, a coupon is in a pool only when it is earned, is
// Flight's: a flight that did not leave adds nothing.
func (p *Pool) Violations() []Violation {
	var out []Violation
	bad := func(law Law, text string, args ...any) {
		out = append(out, Violation{Law: law, Subject: p.Venture, Text: fmt.Sprintf(text, args...)})
	}
	for c, v := range p.Earned {
		if v != 0 && p.Flown[c] <= 0 {
			bad(PoolOnlyWhoFlew, "%s earned %d on the routes and flew no seat there", c, v)
		}
	}
	if p.State == PoolOpen {
		return out
	}
	var parts, payments int64
	for c, v := range p.Parts {
		parts += v
		if v != 0 && p.Flown[c] <= 0 {
			bad(PoolOnlyWhoFlew, "%s flew no seat on the routes and has a part of %d", c, v)
		}
	}
	for _, v := range p.Payments {
		payments += v
	}
	if pool := p.Total(); parts != pool {
		bad(PoolPartsAddUp, "the parts add up to %d, and the pool is %d", parts, pool)
	}
	if payments != 0 {
		bad(PoolPaymentsAreZero, "the payments add up to %d", payments)
	}
	return out
}
