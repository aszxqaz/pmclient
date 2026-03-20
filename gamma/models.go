package gamma

// Market is a small, practical subset of the Gamma /markets response.
//
// Note: Gamma returns some fields as JSON-encoded strings (e.g. outcomes:
// '["Yes","No"]' rather than a JSON array). We keep those as strings and
// provide helpers to decode them.
type Market struct {
	ID            string `json:"id"`
	Slug          string `json:"slug"`
	Outcomes      string `json:"outcomes"`
	OutcomePrices string `json:"outcomePrices"`
	ClobTokenIDs  string `json:"clobTokenIds"`
}

type Event struct {
	ID      string      `json:"id"`
	Slug    string      `json:"slug"`
	Markets []MarketRef `json:"markets"`
}

// MarketRef is a minimal representation for nested market objects returned on some Gamma event endpoints.
type MarketRef struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
}
