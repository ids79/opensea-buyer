package parse

import (
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common/hexutil"
)

func ParseString(value string) string {
	if v := strings.TrimSpace(value); v != "" {
		return v
	}

	return ""
}

func ParseBool(value string) bool {
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "" {
		return false
	}

	x, err := strconv.ParseBool(v)

	return err == nil && x
}

func ParseInt(value string, def int) int {
	v := ParseString(value)
	if v == "" {
		return def
	}

	x, e := strconv.ParseInt(v, 10, 64)
	if e != nil || x <= 0 {
		return def
	}

	return int(x)
}

func ParseFloat(value string, def float64) float64 {
	v := ParseString(value)
	if v == "" {
		return def
	}

	x, e := strconv.ParseFloat(v, 64)
	if e != nil || x <= 0 {
		return def
	}

	return x
}

func ParseDur(value string, def time.Duration) time.Duration {
	v := ParseString(value)
	if v == "" {
		return def
	}

	d, e := time.ParseDuration(v)
	if e != nil {
		return def
	}

	return d
}

func ParseBig(value string) *big.Int {
	n := new(big.Int)

	v := strings.TrimSpace(value)

	if v == "" || v == "0" {
		return n
	}

	if _, ok := n.SetString(v, 10); !ok {
		return new(big.Int)
	}

	return n
}

func ParseBigErr(value string) (*big.Int, error) {
	n := new(big.Int)

	value = strings.TrimSpace(value)

	if value == "" || value == "0" {
		return n, nil
	}

	base := 10
	if strings.HasPrefix(value, "0x") || strings.HasPrefix(value, "0X") {
		base = 16
		value = value[2:]
	}

	if _, ok := n.SetString(value, base); !ok {
		return nil, fmt.Errorf("invalid big int %s", value)
	}

	if n.Sign() < 0 {
		return nil, fmt.Errorf("negative big int %s", value)
	}

	return n, nil
}

var ErrByte32IsEmpty error = errors.New("byte 32 is empty")

func ParseBytes32(value string) ([32]byte, error) {
	var out [32]byte

	value = strings.TrimSpace(value)
	if value == "" {
		return out, ErrByte32IsEmpty
	}

	decoded, err := hexutil.Decode(value)
	if err != nil {
		return out, err
	}

	if len(decoded) != 32 {
		return out, fmt.Errorf("expected 32 bytes, got %d", len(decoded))
	}

	copy(out[:], decoded)

	return out, nil
}

func DecodeHex(s string) ([]byte, error) {
	s = strings.TrimPrefix(s, "0x")
	if s == "" {
		return []byte{}, nil
	}

	b, err := hex.DecodeString(s)
	if err != nil {
		return nil, err
	}

	return b, nil
}

func ParseSet(s string) map[string]bool {
	out := map[string]bool{}

	for v := range strings.SplitSeq(s, ",") {
		v = strings.ToLower(strings.TrimSpace(v))
		if v != "" {
			out[v] = true
		}
	}

	return out
}
