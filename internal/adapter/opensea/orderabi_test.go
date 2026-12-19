package opensea

import (
	"context"
	"encoding/json"
	"math/big"
	"strings"
	"testing"

	"github.com/cockroachdb/crlib/testutils/require"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"

	"opensea-buyer/pkg/otel"
	"opensea-buyer/pkg/parse"
)

// Reproduces the structural shape of a real OpenSea fulfillment_data response
// for a bid accepted via Seaport's matchAdvancedOrders (confirmed against
// mainnet tx 0x2bc187742197b13d88ccbf7bb220c40c726a01fdc574fb011214f9a971928140:
// two orders — the bid and the seller's accept/listing side — netted together
// via a "fulfillments" array, which is how OpenSea splits the marketplace fee
// out of the bid's own WETH offer without the fulfiller ever paying it).
//
// This proves buildFulfillOrderCalldata currently mishandles that response:
// InputData has no field for "fulfillments" at all, so that data is silently
// dropped on unmarshal, and the matchAdvancedOrders branch only ever builds a
// single-order fulfillAdvancedOrder call from orders[0] — a different Seaport
// function entirely, which drops order[1] (the seller's side) completely.
func Test_BuildFulfillOrderCalldata_MatchAdvancedOrders_DropsSecondOrderAndFulfillments(t *testing.T) {
	otel.SilentModeInit()

	const (
		seaport     = "0x0000000000000068F116a894984e2DB1123eB395"
		weth        = "0xC02aaA39b223FE8D0A0e5C4F27eAD9083C756Cc2"
		zeroAddress = "0x0000000000000000000000000000000000000000"
		zeroHash    = "0x0000000000000000000000000000000000000000000000000000000000000000"
		bidder      = "0x2847e99be2cc0bbd689a81b1fcf74f92a3451a2b"
		seller      = "0x89a7b3774f9d9bfd30db6d29af2698b0e52809cc"
		salt1       = "0x01"
		salt2       = "0x02"
	)

	payload := `{
		"chain": 1,
		"to": "` + seaport + `",
		"function": "matchAdvancedOrders",
		"value": "0",
		"input_data": {
			"orders": [
				{
					"parameters": {
						"offerer": "` + bidder + `",
						"zone": "` + zeroAddress + `",
						"offer": [{"itemType": 1, "token": "` + weth + `", "identifierOrCriteria": "0", "startAmount": "1000000000000000000", "endAmount": "1000000000000000000"}],
						"consideration": [],
						"orderType": 0,
						"startTime": "0",
						"endTime": "9999999999",
						"zoneHash": "` + zeroHash + `",
						"salt": "` + salt1 + `",
						"conduitKey": "` + zeroHash + `",
						"totalOriginalConsiderationItems": "0",
						"counter": "0"
					},
					"numerator": "1",
					"denominator": "1",
					"signature": "0xaa",
					"extraData": ""
				},
				{
					"parameters": {
						"offerer": "` + seller + `",
						"zone": "` + zeroAddress + `",
						"offer": [],
						"consideration": [],
						"orderType": 0,
						"startTime": "0",
						"endTime": "9999999999",
						"zoneHash": "` + zeroHash + `",
						"salt": "` + salt2 + `",
						"conduitKey": "` + zeroHash + `",
						"totalOriginalConsiderationItems": "0",
						"counter": "0"
					},
					"numerator": "1",
					"denominator": "1",
					"signature": "",
					"extraData": ""
				}
			],
			"fulfillments": [
				{"offerComponents": [{"orderIndex": 0, "itemIndex": 0}], "considerationComponents": [{"orderIndex": 1, "itemIndex": 0}]}
			],
			"recipient": "` + seller + `"
		}
	}`

	var tx TransactionJSON
	require.NoError(t, json.Unmarshal([]byte(payload), &tx))

	// Both orders really are parsed by InputData...
	require.Equal(t, 2, len(tx.InputData.Orders))
	require.Equal(t, bidder, tx.InputData.Orders[0].Parameters.Offerer)
	require.Equal(t, seller, tx.InputData.Orders[1].Parameters.Offerer)

	// ...but there is nowhere in InputData for the "fulfillments" array to land:
	// re-marshaling what was actually captured never mentions it.
	captured, err := json.Marshal(tx.InputData)
	require.NoError(t, err)
	require.False(t, strings.Contains(string(captured), "fulfillment"))

	data, _, err := buildFulfillOrderCalldata(context.Background(), tx)
	require.NoError(t, err)

	parsed, err := abi.JSON(strings.NewReader(fulfillAdvancedOrderABI))
	require.NoError(t, err)

	// The produced calldata is a single-order fulfillAdvancedOrder call, not an
	// actual matchAdvancedOrders call — a different Seaport function entirely.
	require.Equal(t, parsed.Methods["fulfillAdvancedOrder"].ID, data[:4])

	args, err := parsed.Methods["fulfillAdvancedOrder"].Inputs.Unpack(data[4:])
	require.NoError(t, err)

	encoded, err := json.Marshal(args[0])
	require.NoError(t, err)

	// The seller's side (order[1]) never makes it into the call at all.
	require.False(t, strings.Contains(strings.ToLower(string(encoded)), strings.ToLower(seller)))
}

// Reproduces a real OpenSea fulfillment_data response for a single-order
// fulfillAdvancedOrder (the generic, non-match, non-basic-order path) and
// checks that buildFulfillOrderCalldata packs every field at the right
// position -- not just the shape of the call, but each scalar/address/hash
// inside parameters, offer/consideration items, criteriaResolvers,
// fulfillerConduitKey and recipient. Distinct values are used for every
// field of the same type (e.g. the two consideration recipients, the two
// token addresses) specifically to catch an argument-order/field-swap bug
// that reusing one value everywhere would miss.
func Test_BuildFulfillOrderCalldata_FulfillAdvancedOrder_PacksAllFields(t *testing.T) {
	otel.SilentModeInit()

	const (
		offerer     = "0xa1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1"
		zone        = "0xb2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2"
		offerToken  = "0xc3c3c3c3c3c3c3c3c3c3c3c3c3c3c3c3c3c3c3c3"
		considToken = "0xd4d4d4d4d4d4d4d4d4d4d4d4d4d4d4d4d4d4d4d4"
		recipient1  = "0xe5e5e5e5e5e5e5e5e5e5e5e5e5e5e5e5e5e5e5e5"
		recipient2  = "0xf6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6"
		topRecipient = "0xa7a7a7a7a7a7a7a7a7a7a7a7a7a7a7a7a7a7a7a7"

		zoneHash             = "0x1212121212121212121212121212121212121212121212121212121212121212"
		conduitKey           = "0x5656565656565656565656565656565656565656565656565656565656565656"
		fulfillerConduitKey  = "0x7878787878787878787878787878787878787878787878787878787878787878"
		criteriaProof        = "0x9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a"
	)

	payload := `{
		"chain": 1,
		"to": "0x0000000000000068F116a894984e2DB1123eB395",
		"function": "fulfillAdvancedOrder",
		"value": "777",
		"input_data": {
			"advancedOrder": {
				"parameters": {
					"offerer": "` + offerer + `",
					"zone": "` + zone + `",
					"offer": [
						{"itemType": 2, "token": "` + offerToken + `", "identifierOrCriteria": "101", "startAmount": "11", "endAmount": "22"}
					],
					"consideration": [
						{"itemType": 0, "token": "0x0000000000000000000000000000000000000000", "identifierOrCriteria": "0", "startAmount": "500", "endAmount": "500", "recipient": "` + recipient1 + `"},
						{"itemType": 1, "token": "` + considToken + `", "identifierOrCriteria": "0", "startAmount": "50", "endAmount": "50", "recipient": "` + recipient2 + `"}
					],
					"orderType": 2,
					"startTime": "1000",
					"endTime": "2000",
					"zoneHash": "` + zoneHash + `",
					"salt": "999999",
					"conduitKey": "` + conduitKey + `",
					"totalOriginalConsiderationItems": "2",
					"counter": "0"
				},
				"numerator": "1",
				"denominator": "1",
				"signature": "0xaabbccdd",
				"extraData": "0x1234"
			},
			"criteriaResolvers": [
				{"orderIndex": "0", "side": 1, "index": "0", "identifier": "77", "criteriaProof": ["` + criteriaProof + `"]}
			],
			"fulfillerConduitKey": "` + fulfillerConduitKey + `",
			"recipient": "` + topRecipient + `"
		}
	}`

	var tx TransactionJSON
	require.NoError(t, json.Unmarshal([]byte(payload), &tx))

	data, value, err := buildFulfillOrderCalldata(context.Background(), tx)
	require.NoError(t, err)
	require.True(t, value.Cmp(big.NewInt(777)) == 0)

	parsedABI, err := abi.JSON(strings.NewReader(fulfillAdvancedOrderABI))
	require.NoError(t, err)

	method := parsedABI.Methods["fulfillAdvancedOrder"]
	require.Equal(t, method.ID, data[:4])

	args, err := method.Inputs.Unpack(data[4:])
	require.NoError(t, err)
	require.Equal(t, 4, len(args))

	gotOrder := abi.ConvertType(args[0], new(abiAdvancedOrder)).(*abiAdvancedOrder)
	require.Equal(t, common.HexToAddress(offerer), gotOrder.Parameters.Offerer)
	require.Equal(t, common.HexToAddress(zone), gotOrder.Parameters.Zone)

	require.Equal(t, 1, len(gotOrder.Parameters.Offer))
	require.Equal(t, uint8(2), gotOrder.Parameters.Offer[0].ItemType)
	require.Equal(t, common.HexToAddress(offerToken), gotOrder.Parameters.Offer[0].Token)
	require.True(t, big.NewInt(101).Cmp(gotOrder.Parameters.Offer[0].IdentifierOrCriteria) == 0)
	require.True(t, big.NewInt(11).Cmp(gotOrder.Parameters.Offer[0].StartAmount) == 0)
	require.True(t, big.NewInt(22).Cmp(gotOrder.Parameters.Offer[0].EndAmount) == 0)

	require.Equal(t, 2, len(gotOrder.Parameters.Consideration))
	require.Equal(t, uint8(0), gotOrder.Parameters.Consideration[0].ItemType)
	require.Equal(t, common.Address{}, gotOrder.Parameters.Consideration[0].Token)
	require.True(t, big.NewInt(500).Cmp(gotOrder.Parameters.Consideration[0].StartAmount) == 0)
	require.True(t, big.NewInt(500).Cmp(gotOrder.Parameters.Consideration[0].EndAmount) == 0)
	require.Equal(t, common.HexToAddress(recipient1), gotOrder.Parameters.Consideration[0].Recipient)

	require.Equal(t, uint8(1), gotOrder.Parameters.Consideration[1].ItemType)
	require.Equal(t, common.HexToAddress(considToken), gotOrder.Parameters.Consideration[1].Token)
	require.True(t, big.NewInt(50).Cmp(gotOrder.Parameters.Consideration[1].StartAmount) == 0)
	require.True(t, big.NewInt(50).Cmp(gotOrder.Parameters.Consideration[1].EndAmount) == 0)
	require.Equal(t, common.HexToAddress(recipient2), gotOrder.Parameters.Consideration[1].Recipient)

	require.Equal(t, uint8(2), gotOrder.Parameters.OrderType)
	require.True(t, big.NewInt(1000).Cmp(gotOrder.Parameters.StartTime) == 0)
	require.True(t, big.NewInt(2000).Cmp(gotOrder.Parameters.EndTime) == 0)
	require.Equal(t, mustBytes32(t, zoneHash), gotOrder.Parameters.ZoneHash)
	require.True(t, big.NewInt(999999).Cmp(gotOrder.Parameters.Salt) == 0)
	require.Equal(t, mustBytes32(t, conduitKey), gotOrder.Parameters.ConduitKey)
	require.True(t, big.NewInt(2).Cmp(gotOrder.Parameters.TotalOriginalConsiderationItems) == 0)

	require.True(t, big.NewInt(1).Cmp(gotOrder.Numerator) == 0)
	require.True(t, big.NewInt(1).Cmp(gotOrder.Denominator) == 0)
	require.Equal(t, []byte{0xaa, 0xbb, 0xcc, 0xdd}, gotOrder.Signature)
	require.Equal(t, []byte{0x12, 0x34}, gotOrder.ExtraData)

	gotResolvers := *abi.ConvertType(args[1], new([]abiCriteriaResolver)).(*[]abiCriteriaResolver)
	require.Equal(t, 1, len(gotResolvers))
	require.True(t, big.NewInt(0).Cmp(gotResolvers[0].OrderIndex) == 0)
	require.Equal(t, uint8(1), gotResolvers[0].Side)
	require.True(t, big.NewInt(0).Cmp(gotResolvers[0].Index) == 0)
	require.True(t, big.NewInt(77).Cmp(gotResolvers[0].Identifier) == 0)
	require.Equal(t, 1, len(gotResolvers[0].CriteriaProof))
	require.Equal(t, mustBytes32(t, criteriaProof), gotResolvers[0].CriteriaProof[0])

	gotFulfillerConduitKey, ok := args[2].([32]byte)
	require.True(t, ok)
	require.Equal(t, mustBytes32(t, fulfillerConduitKey), gotFulfillerConduitKey)

	gotRecipient, ok := args[3].(common.Address)
	require.True(t, ok)
	require.Equal(t, common.HexToAddress(topRecipient), gotRecipient)
}

// Reproduces a real OpenSea fulfillment_data response for
// fulfillBasicOrder_efficient_6GL6yc (the gas-optimized basic-order path used
// when there is no criteria/match complexity) and checks that
// buildFulfillOrderCalldata packs every field of BasicOrderParameters at the
// right position, including both entries of additionalRecipients -- the
// mechanism Seaport uses to split marketplace/royalty fees out of the
// consideration without the fulfiller needing a standing approval for each
// recipient individually.
func Test_BuildFulfillOrderCalldata_FulfillBasicOrder_PacksAllFields(t *testing.T) {
	otel.SilentModeInit()

	const (
		offerer     = "0xb8b8b8b8b8b8b8b8b8b8b8b8b8b8b8b8b8b8b8b8"
		zone        = "0xc9c9c9c9c9c9c9c9c9c9c9c9c9c9c9c9c9c9c9c9"
		offerToken  = "0xd0d0d0d0d0d0d0d0d0d0d0d0d0d0d0d0d0d0d0d0"
		considToken = "0xe1e1e1e1e1e1e1e1e1e1e1e1e1e1e1e1e1e1e1e1"
		recipient1  = "0xe5e5e5e5e5e5e5e5e5e5e5e5e5e5e5e5e5e5e5e5"
		recipient2  = "0xf6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6f6"

		zoneHash             = "0xbcbcbcbcbcbcbcbcbcbcbcbcbcbcbcbcbcbcbcbcbcbcbcbcbcbcbcbcbcbcbcbc"
		offererConduitKey    = "0xf0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0"
		fulfillerConduitKey  = "0xa2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2"
		salt                 = "0xdededededededededededededededededededededededededededededededede"
	)

	payload := `{
		"chain": 1,
		"to": "0x0000000000000068F116a894984e2DB1123eB395",
		"function": "fulfillBasicOrder_efficient_6GL6yc",
		"value": "1000",
		"input_data": {
			"parameters": {
				"considerationToken": "` + considToken + `",
				"considerationIdentifier": "0",
				"considerationAmount": "900",
				"offerer": "` + offerer + `",
				"zone": "` + zone + `",
				"offerToken": "` + offerToken + `",
				"offerIdentifier": "55",
				"offerAmount": "1",
				"basicOrderType": 0,
				"startTime": "3000",
				"endTime": "4000",
				"zoneHash": "` + zoneHash + `",
				"salt": "` + salt + `",
				"offererConduitKey": "` + offererConduitKey + `",
				"fulfillerConduitKey": "` + fulfillerConduitKey + `",
				"totalOriginalAdditionalRecipients": "2",
				"additionalRecipients": [
					{"amount": "60", "recipient": "` + recipient1 + `"},
					{"amount": "40", "recipient": "` + recipient2 + `"}
				],
				"signature": "0xdeadbeef"
			}
		}
	}`

	var tx TransactionJSON
	require.NoError(t, json.Unmarshal([]byte(payload), &tx))

	data, value, err := buildFulfillOrderCalldata(context.Background(), tx)
	require.NoError(t, err)
	require.True(t, value.Cmp(big.NewInt(1000)) == 0)

	parsedABI, err := abi.JSON(strings.NewReader(fulfillBasicOrderABI))
	require.NoError(t, err)

	method := parsedABI.Methods["fulfillBasicOrder_efficient_6GL6yc"]
	require.Equal(t, method.ID, data[:4])

	args, err := method.Inputs.Unpack(data[4:])
	require.NoError(t, err)
	require.Equal(t, 1, len(args))

	got := abi.ConvertType(args[0], new(BasicOrderParameters)).(*BasicOrderParameters)

	require.Equal(t, common.HexToAddress(considToken), got.ConsiderationToken)
	require.True(t, big.NewInt(0).Cmp(got.ConsiderationIdentifier) == 0)
	require.True(t, big.NewInt(900).Cmp(got.ConsiderationAmount) == 0)
	require.Equal(t, common.HexToAddress(offerer), got.Offerer)
	require.Equal(t, common.HexToAddress(zone), got.Zone)
	require.Equal(t, common.HexToAddress(offerToken), got.OfferToken)
	require.True(t, big.NewInt(55).Cmp(got.OfferIdentifier) == 0)
	require.True(t, big.NewInt(1).Cmp(got.OfferAmount) == 0)
	require.Equal(t, uint8(0), got.BasicOrderType)
	require.True(t, big.NewInt(3000).Cmp(got.StartTime) == 0)
	require.True(t, big.NewInt(4000).Cmp(got.EndTime) == 0)
	require.Equal(t, mustBytes32(t, zoneHash), got.ZoneHash)
	require.True(t, mustBig(t, salt).Cmp(got.Salt) == 0)
	require.Equal(t, mustBytes32(t, offererConduitKey), got.OffererConduitKey)
	require.Equal(t, mustBytes32(t, fulfillerConduitKey), got.FulfillerConduitKey)
	require.True(t, big.NewInt(2).Cmp(got.TotalOriginalAdditionalRecipients) == 0)

	require.Equal(t, 2, len(got.AdditionalRecipients))
	require.True(t, big.NewInt(60).Cmp(got.AdditionalRecipients[0].Amount) == 0)
	require.Equal(t, common.HexToAddress(recipient1), got.AdditionalRecipients[0].Recipient)
	require.True(t, big.NewInt(40).Cmp(got.AdditionalRecipients[1].Amount) == 0)
	require.Equal(t, common.HexToAddress(recipient2), got.AdditionalRecipients[1].Recipient)

	require.Equal(t, []byte{0xde, 0xad, 0xbe, 0xef}, got.Signature)
}

func mustBytes32(t *testing.T, s string) [32]byte {
	t.Helper()

	b, err := parse.ParseBytes32(s)
	require.NoError(t, err)

	return b
}

func mustBig(t *testing.T, s string) *big.Int {
	t.Helper()

	n, err := parse.ParseBigErr(s)
	require.NoError(t, err)

	return n
}
