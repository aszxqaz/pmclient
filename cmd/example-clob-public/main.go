package main

import (
	"context"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/aszxqaz/pmclient/clob"
)

func main() {
	var (
		token = flag.String("token", "", "CLOB token_id / asset_id to query (required)")
		side  = flag.String("side", "BUY", "Side for /price (BUY or SELL)")
	)
	flag.Parse()

	if strings.TrimSpace(*token) == "" {
		panic("missing -token")
	}

	sideUp := strings.ToUpper(strings.TrimSpace(*side))
	var s clob.Side
	switch sideUp {
	case "BUY":
		s = clob.SideBUY
	case "SELL":
		s = clob.SideSELL
	default:
		panic("invalid -side (must be BUY or SELL)")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// No auth is needed for public CLOB endpoints.
	c, err := clob.NewClient(clob.ClientOptions{
		ChainID: 137,
	})
	if err != nil {
		panic(err)
	}

	book, err := c.GetOrderBook(ctx, *token)
	if err != nil {
		panic(err)
	}
	price, err := c.GetPrice(ctx, *token, s)
	if err != nil {
		panic(err)
	}
	mid, err := c.GetMidpoint(ctx, *token)
	if err != nil {
		panic(err)
	}

	fmt.Println("Token:", *token)
	fmt.Println("Midpoint:", mid.Mid)
	fmt.Printf("Price(%s): %s\n", s, price.Price)
	fmt.Printf("Orderbook: bids=%d asks=%d tick_size=%s neg_risk=%v\n", len(book.Bids), len(book.Asks), book.TickSize, book.NegRisk)
}
