package clob

import (
	"crypto/ecdsa"
	"fmt"
	"strings"

	"github.com/ethereum/go-ethereum/crypto"
)

func privateKeyFromHex(hexKey string) (*ecdsa.PrivateKey, error) {
	hexKey = strings.TrimSpace(hexKey)
	if strings.HasPrefix(hexKey, "0x") || strings.HasPrefix(hexKey, "0X") {
		hexKey = hexKey[2:]
	}
	// crypto.HexToECDSA expects hex without 0x.
	return crypto.HexToECDSA(hexKey)
}

func signerAddressFromPrivateKeyHex(hexKey string) (string, error) {
	priv, err := privateKeyFromHex(hexKey)
	if err != nil {
		return "", fmt.Errorf("parse private key: %w", err)
	}
	pub := priv.PublicKey
	addr := crypto.PubkeyToAddress(pub)
	return "0x" + strings.ToLower(addr.Hex()[2:]), nil
}
