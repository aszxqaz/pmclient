package clob

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"unicode/utf8"

	"github.com/ethereum/go-ethereum/crypto"
)

const msgToSign = "This message attests that I control the given wallet"

func keccak256(b []byte) []byte {
	return crypto.Keccak256(b)
}

func hashString(s string) []byte {
	// EIP-712 uses keccak256(utf8Bytes(value))
	// Ensure string is valid UTF-8 (Go strings are UTF-8 by definition, but keep safe).
	if !utf8.ValidString(s) {
		s = string([]rune(s))
	}
	return keccak256([]byte(s))
}

func leftPadTo32(in []byte) []byte {
	if len(in) >= 32 {
		return in[len(in)-32:]
	}
	out := make([]byte, 32)
	copy(out[32-len(in):], in)
	return out
}

func encodeAddress(addrHex string) ([]byte, error) {
	addrHex = strings.TrimSpace(addrHex)
	addrHex = strings.TrimPrefix(addrHex, "0x")
	addrHex = strings.TrimPrefix(addrHex, "0X")
	if addrHex == "" {
		return nil, fmt.Errorf("empty address")
	}
	b, err := hex.DecodeString(addrHex)
	if err != nil {
		return nil, fmt.Errorf("decode address hex: %w", err)
	}
	if len(b) != 20 {
		return nil, fmt.Errorf("address must be 20 bytes, got %d", len(b))
	}
	// left pad to 32 bytes
	return leftPadTo32(b), nil
}

func encodeUint256FromString(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, fmt.Errorf("empty uint")
	}
	// Support both decimal ("123") and hex ("0xabc...") inputs.
	n := new(big.Int)
	if _, ok := n.SetString(s, 0); !ok {
		return nil, fmt.Errorf("invalid uint256: %q", s)
	}
	return leftPadTo32(n.Bytes()), nil
}

func domainSeparatorClobAuth(chainID int64) ([]byte, error) {
	// Domain: EIP712Domain(string name,string version,uint256 chainId)
	typeHash := keccak256([]byte("EIP712Domain(string name,string version,uint256 chainId)"))

	nameHash := hashString("ClobAuthDomain")
	versionHash := hashString("1")
	chainIDEnc, err := encodeUint256FromString(fmt.Sprintf("%d", chainID))
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	buf.Write(typeHash)
	buf.Write(nameHash)
	buf.Write(versionHash)
	buf.Write(chainIDEnc)
	return keccak256(buf.Bytes()), nil
}

func structHashClobAuth(signerAddress string, timestamp int64, nonce uint64) ([]byte, error) {
	// Type: ClobAuth(address address,string timestamp,uint256 nonce,string message)
	typeHash := keccak256([]byte("ClobAuth(address address,string timestamp,uint256 nonce,string message)"))

	addrEnc, err := encodeAddress(signerAddress)
	if err != nil {
		return nil, err
	}
	tsHash := hashString(fmt.Sprintf("%d", timestamp))
	nonceEnc, err := encodeUint256FromString(fmt.Sprintf("%d", nonce))
	if err != nil {
		return nil, err
	}
	msgHash := hashString(msgToSign)

	var buf bytes.Buffer
	buf.Write(typeHash)
	buf.Write(addrEnc)
	buf.Write(tsHash)
	buf.Write(nonceEnc)
	buf.Write(msgHash)
	return keccak256(buf.Bytes()), nil
}

func buildDigestClobAuth(chainID int64, signerAddress string, timestamp int64, nonce uint64) ([]byte, error) {
	domainSep, err := domainSeparatorClobAuth(chainID)
	if err != nil {
		return nil, err
	}
	structHash, err := structHashClobAuth(signerAddress, timestamp, nonce)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	buf.Write([]byte{0x19, 0x01})
	buf.Write(domainSep)
	buf.Write(structHash)
	digest := keccak256(buf.Bytes())
	if len(digest) != 32 {
		return nil, fmt.Errorf("unexpected digest length %d", len(digest))
	}
	return digest, nil
}

// buildClobEip712Signature produces the L1 EIP-712 signature used for /auth/api-key and /auth/derive-api-key.
func buildClobEip712Signature(privateKeyHex string, chainID int64, signerAddress string, timestamp int64, nonce uint64) (string, error) {
	priv, err := privateKeyFromHex(privateKeyHex)
	if err != nil {
		return "", fmt.Errorf("parse private key: %w", err)
	}
	digest, err := buildDigestClobAuth(chainID, signerAddress, timestamp, nonce)
	if err != nil {
		return "", err
	}
	sig, err := crypto.Sign(digest, priv)
	if err != nil {
		return "", fmt.Errorf("sign digest: %w", err)
	}
	return "0x" + hex.EncodeToString(sig), nil
}

// --- Order EIP-712 ---

func domainSeparatorOrder(chainID int64, verifyingContract string) ([]byte, error) {
	// Domain: EIP712Domain(string name,string version,uint256 chainId,address verifyingContract)
	typeHash := keccak256([]byte("EIP712Domain(string name,string version,uint256 chainId,address verifyingContract)"))

	nameHash := hashString("Polymarket CTF Exchange")
	versionHash := hashString("1")
	chainIDEnc, err := encodeUint256FromString(fmt.Sprintf("%d", chainID))
	if err != nil {
		return nil, err
	}
	verifyingEnc, err := encodeAddress(verifyingContract)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	buf.Write(typeHash)
	buf.Write(nameHash)
	buf.Write(versionHash)
	buf.Write(chainIDEnc)
	buf.Write(verifyingEnc)
	return keccak256(buf.Bytes()), nil
}

type orderSigningInput struct {
	Salt          string // uint256
	Maker         string // address
	Signer        string // address
	Taker         string // address
	TokenID       string // uint256
	MakerAmount   string // uint256
	TakerAmount   string // uint256
	Expiration    string // uint256
	Nonce         string // uint256
	FeeRateBps    string // uint256
	Side          uint8
	SignatureType uint8
}

func structHashOrder(in orderSigningInput) ([]byte, error) {
	// Type: Order(uint256 salt,address maker,address signer,address taker,uint256 tokenId,uint256 makerAmount,uint256 takerAmount,uint256 expiration,uint256 nonce,uint256 feeRateBps,uint8 side,uint8 signatureType)
	typeHash := keccak256([]byte("Order(uint256 salt,address maker,address signer,address taker,uint256 tokenId,uint256 makerAmount,uint256 takerAmount,uint256 expiration,uint256 nonce,uint256 feeRateBps,uint8 side,uint8 signatureType)"))

	saltEnc, err := encodeUint256FromString(in.Salt)
	if err != nil {
		return nil, err
	}
	makerEnc, err := encodeAddress(in.Maker)
	if err != nil {
		return nil, err
	}
	signerEnc, err := encodeAddress(in.Signer)
	if err != nil {
		return nil, err
	}
	takerEnc, err := encodeAddress(in.Taker)
	if err != nil {
		return nil, err
	}
	tokenIDEnc, err := encodeUint256FromString(in.TokenID)
	if err != nil {
		return nil, err
	}
	makerAmountEnc, err := encodeUint256FromString(in.MakerAmount)
	if err != nil {
		return nil, err
	}
	takerAmountEnc, err := encodeUint256FromString(in.TakerAmount)
	if err != nil {
		return nil, err
	}
	expEnc, err := encodeUint256FromString(in.Expiration)
	if err != nil {
		return nil, err
	}
	nonceEnc, err := encodeUint256FromString(in.Nonce)
	if err != nil {
		return nil, err
	}
	feeRateEnc, err := encodeUint256FromString(in.FeeRateBps)
	if err != nil {
		return nil, err
	}
	sideEnc, err := encodeUint256FromString(fmt.Sprintf("%d", in.Side))
	if err != nil {
		return nil, err
	}
	sigTypeEnc, err := encodeUint256FromString(fmt.Sprintf("%d", in.SignatureType))
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	buf.Write(typeHash)
	buf.Write(saltEnc)
	buf.Write(makerEnc)
	buf.Write(signerEnc)
	buf.Write(takerEnc)
	buf.Write(tokenIDEnc)
	buf.Write(makerAmountEnc)
	buf.Write(takerAmountEnc)
	buf.Write(expEnc)
	buf.Write(nonceEnc)
	buf.Write(feeRateEnc)
	buf.Write(sideEnc)
	buf.Write(sigTypeEnc)
	return keccak256(buf.Bytes()), nil
}

func buildDigestOrder(chainID int64, verifyingContract string, in orderSigningInput) ([]byte, error) {
	domainSep, err := domainSeparatorOrder(chainID, verifyingContract)
	if err != nil {
		return nil, err
	}
	structHash, err := structHashOrder(in)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.Write([]byte{0x19, 0x01})
	buf.Write(domainSep)
	buf.Write(structHash)
	return keccak256(buf.Bytes()), nil
}

func signOrderEIP712(privateKeyHex string, chainID int64, verifyingContract string, in orderSigningInput) (string, error) {
	priv, err := privateKeyFromHex(privateKeyHex)
	if err != nil {
		return "", fmt.Errorf("parse private key: %w", err)
	}
	digest, err := buildDigestOrder(chainID, verifyingContract, in)
	if err != nil {
		return "", err
	}
	sig, err := crypto.Sign(digest, priv)
	if err != nil {
		return "", fmt.Errorf("sign digest: %w", err)
	}
	return "0x" + hex.EncodeToString(sig), nil
}
