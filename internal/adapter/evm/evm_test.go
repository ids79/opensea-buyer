package evm

import (
	"math/big"
	"strings"
	"testing"

	"github.com/cockroachdb/crlib/testutils/require"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

// Guards against the exact class of bug that happened when the contract's
// executeAtomic grew a builderTip parameter: the ABI embedded in this package
// must be updated in lockstep, or every real on-chain call hits the wrong
// 4-byte selector and reverts. Checks every input's name and type, and the
// component field names of each tuple too — those are what
// CallABI/FundingABI/ApprovalABI rely on matching via abi.ConvertType.
func Test_ExecABIJSON_ExecuteAtomic_HasAllInputs(t *testing.T) {
	parsed, err := abi.JSON(strings.NewReader(execABIJSON))
	require.NoError(t, err)

	method, ok := parsed.Methods["executeAtomic"]
	require.True(t, ok)
	require.Equal(t, 6, len(method.Inputs))

	wantInputs := []struct {
		name, typ string
	}{
		{"operationId", "bytes32"},
		{"buy", "(address,uint256,bytes)"},
		{"funding", "(address,uint256,address)"},
		{"approval", "(uint8,address,address,uint256)"},
		{"sell", "(address,uint256,bytes)"},
		{"builderTip", "uint256"},
	}
	for i, want := range wantInputs {
		require.Equal(t, want.name, method.Inputs[i].Name)
		require.Equal(t, want.typ, method.Inputs[i].Type.String())
	}

	requireTupleFieldNames(t, method.Inputs[1].Type, []string{"target", "value", "data"})
	requireTupleFieldNames(t, method.Inputs[2].Type, []string{"token", "amount", "spender"})
	requireTupleFieldNames(t, method.Inputs[3].Type, []string{"itemType", "token", "operator", "identifier"})
	requireTupleFieldNames(t, method.Inputs[4].Type, []string{"target", "value", "data"})
}

func requireTupleFieldNames(t *testing.T, typ abi.Type, want []string) {
	t.Helper()
	require.Equal(t, len(want), len(typ.TupleRawNames))

	for i, name := range want {
		require.Equal(t, name, typ.TupleRawNames[i])
	}
}

// Packs a full executeAtomic call the same way Client.Execute does, then
// unpacks it back and checks every parameter round-trips with the right
// value at the right position. buy and sell use distinct values from each
// other specifically to catch an argument-order bug (e.g. the two Call legs
// swapped) that reusing the same values would miss.
func Test_ExecABIJSON_ExecuteAtomic_RoundTripsAllInputs(t *testing.T) {
	parsed, err := abi.JSON(strings.NewReader(execABIJSON))
	require.NoError(t, err)

	operID := common.HexToHash("0x01")
	buy := CallABI{Target: common.HexToAddress("0xaaaa"), Value: big.NewInt(100), Data: []byte{0x01, 0x02}}
	funding := FundingABI{
		Token:   common.HexToAddress("0xeeee"),
		Amount:  big.NewInt(555),
		Spender: common.HexToAddress("0xffff"),
	}
	approval := ApprovalABI{
		ItemType:   2,
		Token:      common.HexToAddress("0xbbbb"),
		Operator:   common.HexToAddress("0xcccc"),
		Identifier: big.NewInt(7),
	}
	sell := CallABI{Target: common.HexToAddress("0xdddd"), Value: big.NewInt(200), Data: []byte{0x03, 0x04, 0x05}}
	builderTip := big.NewInt(123456789)

	packed, err := parsed.Pack("executeAtomic", operID, buy, funding, approval, sell, builderTip)
	require.NoError(t, err)

	method := parsed.Methods["executeAtomic"]
	require.Equal(t, method.ID, packed[:4])

	args, err := method.Inputs.Unpack(packed[4:])
	require.NoError(t, err)
	require.Equal(t, 6, len(args))

	gotOperID, ok := args[0].([32]byte)
	require.True(t, ok)
	require.Equal(t, operID, common.Hash(gotOperID))

	gotBuy := abi.ConvertType(args[1], new(CallABI)).(*CallABI)
	require.Equal(t, buy.Target, gotBuy.Target)
	require.True(t, buy.Value.Cmp(gotBuy.Value) == 0)
	require.Equal(t, buy.Data, gotBuy.Data)

	gotFunding := abi.ConvertType(args[2], new(FundingABI)).(*FundingABI)
	require.Equal(t, funding.Token, gotFunding.Token)
	require.True(t, funding.Amount.Cmp(gotFunding.Amount) == 0)
	require.Equal(t, funding.Spender, gotFunding.Spender)

	gotApproval := abi.ConvertType(args[3], new(ApprovalABI)).(*ApprovalABI)
	require.Equal(t, approval.ItemType, gotApproval.ItemType)
	require.Equal(t, approval.Token, gotApproval.Token)
	require.Equal(t, approval.Operator, gotApproval.Operator)
	require.True(t, approval.Identifier.Cmp(gotApproval.Identifier) == 0)

	gotSell := abi.ConvertType(args[4], new(CallABI)).(*CallABI)
	require.Equal(t, sell.Target, gotSell.Target)
	require.True(t, sell.Value.Cmp(gotSell.Value) == 0)
	require.Equal(t, sell.Data, gotSell.Data)

	gotTip, ok := args[5].(*big.Int)
	require.True(t, ok)
	require.True(t, gotTip.Cmp(builderTip) == 0)
}

// Guards the approveToken entry added to execABIJSON for the standing
// WETH -> conduit approval set up once via ApproveToken/cmd/approve. Checks
// every input's name and type.
func Test_ExecABIJSON_ApproveToken_HasAllInputs(t *testing.T) {
	parsed, err := abi.JSON(strings.NewReader(execABIJSON))
	require.NoError(t, err)

	method, ok := parsed.Methods["approveToken"]
	require.True(t, ok)
	require.Equal(t, 3, len(method.Inputs))

	wantInputs := []struct {
		name, typ string
	}{
		{"token", "address"},
		{"spender", "address"},
		{"amount", "uint256"},
	}
	for i, want := range wantInputs {
		require.Equal(t, want.name, method.Inputs[i].Name)
		require.Equal(t, want.typ, method.Inputs[i].Type.String())
	}
}

// Packs an approveToken call the same way Client.ApproveToken does, then
// unpacks it back and checks every parameter round-trips at the right
// position. token and spender use distinct values from each other
// specifically to catch an argument-order bug (the two addresses swapped)
// that reusing the same value for both would miss.
func Test_ExecABIJSON_ApproveToken_RoundTripsAllInputs(t *testing.T) {
	parsed, err := abi.JSON(strings.NewReader(execABIJSON))
	require.NoError(t, err)

	token := common.HexToAddress("0xaaaa")
	spender := common.HexToAddress("0xbbbb")
	amount := big.NewInt(123456789)

	packed, err := parsed.Pack("approveToken", token, spender, amount)
	require.NoError(t, err)

	method := parsed.Methods["approveToken"]
	require.Equal(t, method.ID, packed[:4])

	args, err := method.Inputs.Unpack(packed[4:])
	require.NoError(t, err)
	require.Equal(t, 3, len(args))

	gotToken, ok := args[0].(common.Address)
	require.True(t, ok)
	require.Equal(t, token, gotToken)

	gotSpender, ok := args[1].(common.Address)
	require.True(t, ok)
	require.Equal(t, spender, gotSpender)

	gotAmount, ok := args[2].(*big.Int)
	require.True(t, ok)
	require.True(t, gotAmount.Cmp(amount) == 0)
}
