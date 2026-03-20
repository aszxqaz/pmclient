package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/aszxqaz/pmclient/ws"
)

func main() {
	var (
		assets = flag.String("assets", "", "Comma-separated asset/token IDs to subscribe to (required)")
		n      = flag.Int("n", 5, "How many market events to print before exiting")
		level  = flag.Int("level", 2, "Subscription level (1,2,3); defaults to 2")
	)
	flag.Parse()

	if strings.TrimSpace(*assets) == "" {
		panic("missing -assets")
	}

	tokenIDs := strings.Split(*assets, ",")
	var assetsIDs []string
	for _, t := range tokenIDs {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		assetsIDs = append(assetsIDs, t)
	}
	if len(assetsIDs) == 0 {
		panic("no asset IDs provided")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	mc, err := ws.DialMarket(ctx, "")
	if err != nil {
		panic(err)
	}
	defer mc.Close()

	l := *level
	err = mc.Subscribe(ctx, ws.MarketSubscribeRequest{
		AssetsIDs: assetsIDs,
		Type:      "market",
		Level:     &l,
	})
	if err != nil {
		panic(err)
	}

	printed := 0
	for ev := range mc.Events() {
		fmt.Printf("event_type=%s\n", ev.EventType)

		// Best-effort pretty print the raw message.
		var any map[string]any
		if err := json.Unmarshal(ev.Raw, &any); err == nil {
			b, _ := json.MarshalIndent(any, "", "  ")
			fmt.Println(string(b))
		} else {
			fmt.Println(string(ev.Raw))
		}

		printed++
		if printed >= *n {
			return
		}
	}
}
