package pay

import (
	"strconv"
	"strings"
)

// The order reference the payment engine keeps with each payment. It says what
// is being bought; the price is read again from the database whenever it
// matters.
//
//	plan|<plan>|<discount>|<forCode>
//	series|<series>|<discount>|<forCode>
//	episode|<series>|<code>|<discount>|<forCode>
//	topup|<currency>|<amount>

// Order is a parsed reference.
type Order struct {
	Subject Subject
	ForCode string
}

const orderSep = "|"

// Ref writes the reference of buying subj to open forCode.
func (o Order) Ref() string {
	s := o.Subject
	d := strconv.Itoa(s.DiscountID)
	var parts []string
	switch s.Kind {
	case KindTopup:
		parts = []string{string(s.Kind), string(s.Currency), strconv.FormatInt(s.Amount, 10)}
	case KindSeries:
		parts = []string{string(s.Kind), strconv.FormatInt(s.SeriesID, 10), d, o.ForCode}
	case KindEpisode:
		parts = []string{string(s.Kind), strconv.FormatInt(s.SeriesID, 10), s.CodeID, d, o.ForCode}
	default:
		parts = []string{string(KindPlan), strconv.FormatInt(s.PlanID, 10), d, o.ForCode}
	}
	return strings.Join(parts, orderSep)
}

// ParseOrder reads a reference written by Ref; ErrInvalid for anything else.
func ParseOrder(ref string) (Order, error) {
	p := strings.Split(ref, orderSep)
	bad := func() (Order, error) { return Order{}, invalid("unknown order") }
	var o Order
	o.Subject.Kind = Kind(p[0])
	num := func(s string) int64 {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 0 {
			return -1
		}
		return n
	}
	switch {
	case o.Subject.Kind == KindTopup && len(p) == 3:
		o.Subject.Currency, o.Subject.Amount = Currency(p[1]), num(p[2])
		if !o.Subject.Currency.Valid() || o.Subject.Amount <= 0 {
			return bad()
		}
		return o, nil
	case o.Subject.Kind == KindPlan && len(p) == 4:
		o.Subject.PlanID = num(p[1])
	case o.Subject.Kind == KindSeries && len(p) == 4:
		o.Subject.SeriesID = num(p[1])
	case o.Subject.Kind == KindEpisode && len(p) == 5:
		o.Subject.SeriesID, o.Subject.CodeID = num(p[1]), p[2]
		if o.Subject.CodeID == "" {
			return bad()
		}
	default:
		return bad()
	}
	id := num(p[len(p)-2])
	if id < 0 || o.Subject.PlanID < 0 || o.Subject.SeriesID < 0 {
		return bad()
	}
	o.Subject.DiscountID, o.ForCode = int(id), p[len(p)-1]
	return o, nil
}
