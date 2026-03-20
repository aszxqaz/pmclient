package clob

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

type CreateLimitOrderOptions struct {
	TickSize string // "0.1", "0.01", "0.001", "0.0001"
	NegRisk  bool

	// Optional order params.
	Expiration *uint64
	Nonce      *uint64 // onchain cancellation nonce
	FeeRateBps *uint64
	Taker      *string // optional taker address; nil means 0x0 (public order)

	// OrderType: default "GTC"
	OrderType string

	// deferExec: default false
	DeferExec *bool
}

type roundingConfig struct {
	priceDec  int
	sizeDec   int
	amountDec int
}

var roundCfg = map[string]roundingConfig{
	"0.1":    {priceDec: 1, sizeDec: 2, amountDec: 3},
	"0.01":   {priceDec: 2, sizeDec: 2, amountDec: 4},
	"0.001":  {priceDec: 3, sizeDec: 2, amountDec: 5},
	"0.0001": {priceDec: 4, sizeDec: 2, amountDec: 6},
}

func decimalPlaces(d decimal.Decimal) int32 {
	// shopspring/decimal stores decimal as coefficient * 10^exp.
	// For 1.23 exp=-2 => decimal places = 2.
	exp := d.Exponent()
	if exp >= 0 {
		return 0
	}
	return -exp
}

func roundNormal(num decimal.Decimal, decimals int) decimal.Decimal {
	if decimalPlaces(num) <= int32(decimals) {
		return num
	}
	// JS uses Math.round (half-up).
	return num.Round(int32(decimals))
}

func roundDown(num decimal.Decimal, decimals int) decimal.Decimal {
	if decimalPlaces(num) <= int32(decimals) {
		return num
	}
	// Truncate toward zero; for non-negative values this matches floor.
	return num.Truncate(int32(decimals))
}

func roundUp(num decimal.Decimal, decimals int) decimal.Decimal {
	if decimalPlaces(num) <= int32(decimals) {
		return num
	}
	trunc := num.Truncate(int32(decimals))
	if trunc.Equal(num) {
		return num
	}
	inc := decimal.NewFromInt(1).Shift(-int32(decimals)) // 1 / 10^decimals
	return trunc.Add(inc)
}

func parseDecimal(s string) (decimal.Decimal, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return decimal.Zero, fmt.Errorf("empty decimal")
	}
	return decimal.NewFromString(s)
}

func parseUnitsFixed6(d decimal.Decimal) (string, error) {
	// parseUnits(num, 6) => integer string in fixed-math with 6 decimals.
	scaled := d.Shift(collateralTokenDecimals).Truncate(0)
	// Ensure it no longer has fractional part.
	if !scaled.Equal(scaled.Truncate(0)) {
		return "", fmt.Errorf("value not representable with 6 decimals: %s", d.String())
	}
	return scaled.String(), nil
}

func generateOrderSalt() (int64, error) {
	// Mimic clob-client generateOrderSalt():
	// Math.round(Math.random() * Date.now()).toString()
	max := uint64(time.Now().UnixMilli())
	if max < 1 {
		max = 1
	}
	// random in [0, max).
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, err
	}
	rnd := new(big.Int).SetBytes(b[:]).Uint64()
	out := int64(rnd % max)
	return out, nil
}

func sideToUint8(s Side) (uint8, error) {
	switch s {
	case SideBUY:
		return 0, nil
	case SideSELL:
		return 1, nil
	default:
		return 0, fmt.Errorf("invalid side: %q", s)
	}
}

func zeroAddress() string {
	return "0x0000000000000000000000000000000000000000"
}

// CreateAndPostLimitOrder builds an EIP-712 signed limit order (EOA signatureType=0 supported)
// and posts it to POST /order.
func (c *Client) CreateAndPostLimitOrder(ctx context.Context, tokenID string, side Side, price string, size string, opts CreateLimitOrderOptions) (*SendOrderResponse, error) {
	if err := c.requireTradingReady(); err != nil {
		return nil, err
	}

	cfg, ok := roundCfg[opts.TickSize]
	if !ok {
		return nil, fmt.Errorf("unsupported tickSize %q (supported: 0.1,0.01,0.001,0.0001)", opts.TickSize)
	}

	pDec, err := parseDecimal(price)
	if err != nil {
		return nil, fmt.Errorf("parse price: %w", err)
	}
	sizeDec, err := parseDecimal(size)
	if err != nil {
		return nil, fmt.Errorf("parse size: %w", err)
	}

	rawPrice := roundNormal(pDec, cfg.priceDec)

	var rawMakerAmt decimal.Decimal
	var rawTakerAmt decimal.Decimal
	switch side {
	case SideBUY:
		// Matches clob-client helpers.ts getOrderRawAmounts for BUY.
		rawTakerAmt = roundDown(sizeDec, cfg.sizeDec)
		rawMakerAmt = rawTakerAmt.Mul(rawPrice)
		if decimalPlaces(rawMakerAmt) > int32(cfg.amountDec) {
			rawMakerAmt = roundUp(rawMakerAmt, cfg.amountDec+4)
			if decimalPlaces(rawMakerAmt) > int32(cfg.amountDec) {
				rawMakerAmt = roundDown(rawMakerAmt, cfg.amountDec)
			}
		}
	case SideSELL:
		rawMakerAmt = roundDown(sizeDec, cfg.sizeDec)
		rawTakerAmt = rawMakerAmt.Mul(rawPrice)
		if decimalPlaces(rawTakerAmt) > int32(cfg.amountDec) {
			rawTakerAmt = roundUp(rawTakerAmt, cfg.amountDec+4)
			if decimalPlaces(rawTakerAmt) > int32(cfg.amountDec) {
				rawTakerAmt = roundDown(rawTakerAmt, cfg.amountDec)
			}
		}
	default:
		return nil, fmt.Errorf("invalid side %q", side)
	}

	makerAmount, err := parseUnitsFixed6(rawMakerAmt)
	if err != nil {
		return nil, fmt.Errorf("makerAmount: %w", err)
	}
	takerAmount, err := parseUnitsFixed6(rawTakerAmt)
	if err != nil {
		return nil, fmt.Errorf("takerAmount: %w", err)
	}

	exp := uint64(0)
	if opts.Expiration != nil {
		exp = *opts.Expiration
	}
	orderNonce := uint64(0)
	if opts.Nonce != nil {
		orderNonce = *opts.Nonce
	}
	feeRateBps := uint64(0)
	if opts.FeeRateBps != nil {
		feeRateBps = *opts.FeeRateBps
	}

	taker := zeroAddress()
	if opts.Taker != nil && strings.TrimSpace(*opts.Taker) != "" {
		addr := strings.TrimSpace(*opts.Taker)
		addr = strings.TrimPrefix(addr, "0x")
		addr = strings.TrimPrefix(addr, "0X")
		taker = "0x" + strings.ToLower(addr)
	}

	// Determine which verifyingContract to use.
	contractCfg, err := getContractConfig(c.ChainID)
	if err != nil {
		return nil, err
	}
	verifyingContract := contractCfg.exchange
	if opts.NegRisk {
		verifyingContract = contractCfg.negRiskExchange
	}

	salt, err := c.generateSalt()
	if err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}

	sideU8, err := sideToUint8(side)
	if err != nil {
		return nil, err
	}

	// Build the typed-data signature.
	signature, err := signOrderEIP712(c.privateKeyHex, c.ChainID, verifyingContract, orderSigningInput{
		Salt:          strconv.FormatInt(salt, 10),
		Maker:         c.funderAddress,
		Signer:        c.signerAddress,
		Taker:         taker,
		TokenID:       tokenID,
		MakerAmount:   makerAmount,
		TakerAmount:   takerAmount,
		Expiration:    strconv.FormatUint(exp, 10),
		Nonce:         strconv.FormatUint(orderNonce, 10),
		FeeRateBps:    strconv.FormatUint(feeRateBps, 10),
		Side:          sideU8,
		SignatureType: uint8(c.signatureType),
	})
	if err != nil {
		return nil, fmt.Errorf("sign order: %w", err)
	}

	expStr := strconv.FormatUint(exp, 10)
	nonceStr := strconv.FormatUint(orderNonce, 10)
	feeRateStr := strconv.FormatUint(feeRateBps, 10)

	order := Order{
		Maker:         c.funderAddress,
		Signer:        c.signerAddress,
		Taker:         taker,
		TokenID:       tokenID,
		MakerAmount:   makerAmount,
		TakerAmount:   takerAmount,
		Side:          side,
		Expiration:    expStr,
		Nonce:         nonceStr,
		FeeRateBps:    feeRateStr,
		Signature:     signature,
		Salt:          salt,
		SignatureType: c.signatureType,
	}

	orderType := opts.OrderType
	if orderType == "" {
		orderType = "GTC"
	}
	deferExec := false
	if opts.DeferExec != nil {
		deferExec = *opts.DeferExec
	}

	reqBody := SendOrderRequest{
		Order:     order,
		Owner:     c.l2Creds.APIKey,
		OrderType: orderType,
		DeferExec: deferExec,
	}

	_, respBody, err := c.doJSON(ctx, http.MethodPost, "/order", nil, reqBody, true)
	if err != nil {
		return nil, err
	}

	var out SendOrderResponse
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, fmt.Errorf("decode /order response: %w", err)
	}
	return &out, nil
}

// CancelOrder cancels a single open order via DELETE /order.
func (c *Client) CancelOrder(ctx context.Context, orderID string) (*CancelOrdersResponse, error) {
	if err := c.requireTradingReady(); err != nil {
		return nil, err
	}
	payload := CancelOrderPayload{OrderID: orderID}
	_, respBody, err := c.doJSON(ctx, http.MethodDelete, "/order", nil, payload, true)
	if err != nil {
		return nil, err
	}
	var out CancelOrdersResponse
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, fmt.Errorf("decode cancel response: %w", err)
	}
	return &out, nil
}

// CancelAll cancels all open orders for the authenticated user.
func (c *Client) CancelAll(ctx context.Context) (*CancelOrdersResponse, error) {
	if err := c.requireTradingReady(); err != nil {
		return nil, err
	}
	_, respBody, err := c.doJSON(ctx, http.MethodDelete, "/cancel-all", nil, nil, true)
	if err != nil {
		return nil, err
	}
	var out CancelOrdersResponse
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, fmt.Errorf("decode cancel-all response: %w", err)
	}
	return &out, nil
}
