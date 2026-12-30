package pay

// Kind is what a payment buys.
type Kind string

const (
	KindPlan    Kind = "plan"    // a subscription plan
	KindTopup   Kind = "topup"   // money put into the wallet
	KindSeries  Kind = "series"  // a whole series, present and future episodes
	KindEpisode Kind = "episode" // one episode (a code) of a series
)

// Valid reports whether k is one of the kinds.
func (k Kind) Valid() bool {
	switch k {
	case KindPlan, KindTopup, KindSeries, KindEpisode:
		return true
	}
	return false
}

// Subject is what a payment is for, with the price it was opened at. Plan
// payments carry PlanID; a series or episode payment carries SeriesID (and
// CodeID for an episode); a top-up carries only the amount.
type Subject struct {
	Kind     Kind
	PlanID   int64
	SeriesID int64
	CodeID   string
	Title    string
	Currency Currency
	Amount   int64
	// DiscountID is the discount code the buyer applied, 0 for none. Amount
	// stays the price before it.
	DiscountID int
}

// Validate checks a subject before a payment is opened for it.
func (s Subject) Validate() error {
	switch {
	case !s.Kind.Valid():
		return invalid("unknown payment kind")
	case !s.Currency.Valid():
		return invalid("unknown currency")
	case s.Amount <= 0:
		return invalid("amount must be greater than zero")
	case s.Kind == KindPlan && s.PlanID <= 0:
		return invalid("a plan payment needs a plan")
	case (s.Kind == KindSeries || s.Kind == KindEpisode) && s.SeriesID <= 0:
		return invalid("a series payment needs a series")
	case s.Kind == KindEpisode && s.CodeID == "":
		return invalid("an episode payment needs an episode")
	}
	return nil
}

// PlanSubject is the subject of buying a plan.
func PlanSubject(p Plan) Subject {
	return Subject{Kind: KindPlan, PlanID: p.ID, Title: p.Title, Currency: p.Currency, Amount: p.PriceMinor}
}

// CompatibleCurrency reports whether a method can pay in the currency.
func CompatibleCurrency(m Method, c Currency) bool { return m.Valid() && m.Currency() == c }
