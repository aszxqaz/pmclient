package clob

import "fmt"

// exchange/negRiskExchange are the CTF Exchange verifying contracts used for EIP-712 order signatures.
// Source: Polymarket clob-client config.ts
type contractConfig struct {
	exchange        string
	negRiskExchange string
}

const collateralTokenDecimals = 6

var contractConfigs = map[int64]contractConfig{
	137: {
		exchange:        "0x4bFb41d5B3570DeFd03C39a9A4D8dE6Bd8B8982E",
		negRiskExchange: "0xC5d563A36AE78145C45a50134d48A1215220f80a",
	},
	80002: {
		exchange:        "0xdFE02Eb6733538f8Ea35D585af8DE5958AD99E40",
		negRiskExchange: "0xC5d563A36AE78145C45a50134d48A1215220f80a",
	},
}

func getContractConfig(chainID int64) (contractConfig, error) {
	cfg, ok := contractConfigs[chainID]
	if !ok {
		return contractConfig{}, fmt.Errorf("unsupported chainID: %d", chainID)
	}
	return cfg, nil
}
