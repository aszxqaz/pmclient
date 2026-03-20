package main

import (
	"context"
	"flag"
	"fmt"
	"time"

	"github.com/aszxqaz/pmclient/gamma"
)

func main() {
	var (
		limit  = flag.Int("limit", 5, "Gamma: max markets to return")
		offset = flag.Int("offset", 0, "Gamma: offset for pagination")
		active = flag.Bool("active", true, "Gamma: active markets only")
		closed = flag.Bool("closed", false, "Gamma: closed markets only")
	)
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	g := gamma.NewClient(nil)
	markets, err := g.ListMarkets(ctx, gamma.ListMarketsParams{
		Limit:  *limit,
		Offset: *offset,
		Active: &[]bool{*active}[0],
		Closed: &[]bool{*closed}[0],
	})
	if err != nil {
		panic(err)
	}
	if len(markets) == 0 {
		fmt.Println("No markets returned.")
		return
	}

	for _, m := range markets {
		outcomes, _ := m.OutcomesList()
		prices, _ := m.OutcomePricesList()
		tokenIDs, _ := m.ClobTokenIDsList()

		fmt.Println("Market:", m.Slug, "(id:", m.ID, ")")
		for i := range outcomes {
			tok := ""
			if i < len(tokenIDs) {
				tok = tokenIDs[i]
			}
			price := ""
			if i < len(prices) {
				price = prices[i]
			}
			fmt.Printf("  - %s: price=%s tokenID=%s\n", outcomes[i], price, tok)
		}
	}
}
