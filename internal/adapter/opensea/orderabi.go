package opensea

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"

	json_pkg "opensea-buyer/pkg/json"
	"opensea-buyer/pkg/otel/tracer"
	"opensea-buyer/pkg/parse"
)

const fulfillAdvancedOrderABI = `[
	{
		"inputs": [
			{
				"components": [
					{
						"components": [
							{"internalType":"address","name":"offerer","type":"address"},
							{"internalType":"address","name":"zone","type":"address"},
							{
								"components": [
									{"internalType":"enum ItemType","name":"itemType","type":"uint8"},
									{"internalType":"address","name":"token","type":"address"},
									{"internalType":"uint256","name":"identifierOrCriteria","type":"uint256"},
									{"internalType":"uint256","name":"startAmount","type":"uint256"},
									{"internalType":"uint256","name":"endAmount","type":"uint256"}
								],
								"internalType":"struct OfferItem[]",
								"name":"offer",
								"type":"tuple[]"
							},
							{
								"components": [
									{"internalType":"enum ItemType","name":"itemType","type":"uint8"},
									{"internalType":"address","name":"token","type":"address"},
									{"internalType":"uint256","name":"identifierOrCriteria","type":"uint256"},
									{"internalType":"uint256","name":"startAmount","type":"uint256"},
									{"internalType":"uint256","name":"endAmount","type":"uint256"},
									{"internalType":"address payable","name":"recipient","type":"address"}
								],
								"internalType":"struct ConsiderationItem[]",
								"name":"consideration",
								"type":"tuple[]"
							},
							{"internalType":"enum OrderType","name":"orderType","type":"uint8"},
							{"internalType":"uint256","name":"startTime","type":"uint256"},
							{"internalType":"uint256","name":"endTime","type":"uint256"},
							{"internalType":"bytes32","name":"zoneHash","type":"bytes32"},
							{"internalType":"uint256","name":"salt","type":"uint256"},
							{"internalType":"bytes32","name":"conduitKey","type":"bytes32"},
							{"internalType":"uint256","name":"totalOriginalConsiderationItems","type":"uint256"}
						],
						"internalType":"struct OrderParameters",
						"name":"parameters",
						"type":"tuple"
					},
					{"internalType":"uint120","name":"numerator","type":"uint120"},
					{"internalType":"uint120","name":"denominator","type":"uint120"},
					{"internalType":"bytes","name":"signature","type":"bytes"},
					{"internalType":"bytes","name":"extraData","type":"bytes"}
				],
				"internalType":"struct AdvancedOrder",
				"name":"advancedOrder",
				"type":"tuple"
			},
			{
				"components": [
					{"internalType":"uint256","name":"orderIndex","type":"uint256"},
					{"internalType":"enum Side","name":"side","type":"uint8"},
					{"internalType":"uint256","name":"index","type":"uint256"},
					{"internalType":"uint256","name":"identifier","type":"uint256"},
					{"internalType":"bytes32[]","name":"criteriaProof","type":"bytes32[]"}
				],
				"internalType":"struct CriteriaResolver[]",
				"name":"criteriaResolvers",
				"type":"tuple[]"
			},
			{"internalType":"bytes32","name":"fulfillerConduitKey","type":"bytes32"},
			{"internalType":"address","name":"recipient","type":"address"}
		],
		"name":"fulfillAdvancedOrder",
		"outputs": [],
		"stateMutability":"payable",
		"type":"function"
	}
]`

const fulfillBasicOrderABI = `[
  {
    "type": "function",
    "name": "fulfillBasicOrder_efficient_6GL6yc",
    "stateMutability": "payable",
    "inputs": [
      {
        "name": "parameters",
        "type": "tuple",
        "components": [
          { "name": "considerationToken", "type": "address" },
          { "name": "considerationIdentifier", "type": "uint256" },
          { "name": "considerationAmount", "type": "uint256" },
          { "name": "offerer", "type": "address" },
          { "name": "zone", "type": "address" },
          { "name": "offerToken", "type": "address" },
          { "name": "offerIdentifier", "type": "uint256" },
          { "name": "offerAmount", "type": "uint256" },
          { "name": "basicOrderType", "type": "uint8" },
          { "name": "startTime", "type": "uint256" },
          { "name": "endTime", "type": "uint256" },
          { "name": "zoneHash", "type": "bytes32" },
          { "name": "salt", "type": "uint256" },
          { "name": "offererConduitKey", "type": "bytes32" },
          { "name": "fulfillerConduitKey", "type": "bytes32" },
          { "name": "totalOriginalAdditionalRecipients", "type": "uint256" },
          {
            "name": "additionalRecipients",
            "type": "tuple[]",
            "components": [
              { "name": "amount", "type": "uint256" },
              { "name": "recipient", "type": "address" }
            ]
          },
          { "name": "signature", "type": "bytes" }
        ]
      }
    ],
    "outputs": [
      { "name": " fulfilled", "type": "bool" }
    ]
  }
]`

type abiOfferItem struct {
	ItemType             uint8
	Token                common.Address
	IdentifierOrCriteria *big.Int
	StartAmount          *big.Int
	EndAmount            *big.Int
}

type abiConsiderationItem struct {
	ItemType             uint8
	Token                common.Address
	IdentifierOrCriteria *big.Int
	StartAmount          *big.Int
	EndAmount            *big.Int
	Recipient            common.Address
}

type abiOrderParameters struct {
	Offerer                         common.Address
	Zone                            common.Address
	Offer                           []abiOfferItem
	Consideration                   []abiConsiderationItem
	OrderType                       uint8
	StartTime                       *big.Int
	EndTime                         *big.Int
	ZoneHash                        [32]byte
	Salt                            *big.Int
	ConduitKey                      [32]byte
	TotalOriginalConsiderationItems *big.Int
}

type abiAdvancedOrder struct {
	Parameters  abiOrderParameters
	Numerator   *big.Int
	Denominator *big.Int
	Signature   []byte
	ExtraData   []byte
}

type abiCriteriaResolver struct {
	OrderIndex    *big.Int
	Side          uint8
	Index         *big.Int
	Identifier    *big.Int
	CriteriaProof [][32]byte
}

type AdditionalRecipient struct {
	Amount    *big.Int
	Recipient common.Address
}

type BasicOrderParameters struct {
	ConsiderationToken                common.Address
	ConsiderationIdentifier           *big.Int
	ConsiderationAmount               *big.Int
	Offerer                           common.Address
	Zone                              common.Address
	OfferToken                        common.Address
	OfferIdentifier                   *big.Int
	OfferAmount                       *big.Int
	BasicOrderType                    uint8
	StartTime                         *big.Int
	EndTime                           *big.Int
	ZoneHash                          [32]byte
	Salt                              *big.Int
	OffererConduitKey                 [32]byte
	FulfillerConduitKey               [32]byte
	TotalOriginalAdditionalRecipients *big.Int
	AdditionalRecipients              []AdditionalRecipient
	Signature                         []byte
}

func parseAddress(name, value string) (common.Address, error) {
	if !common.IsHexAddress(value) {
		return common.Address{}, fmt.Errorf("invalid %s address %q", name, value)
	}

	return common.HexToAddress(value), nil
}

func parseInt(name string, value json_pkg.FlexString) (*big.Int, error) {
	n, err := parse.ParseBigErr(string(value))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	return n, nil
}

func buildFulfillOrderCalldata(ctx context.Context, tx TransactionJSON) ([]byte, *big.Int, error) {
	_, span := tracer.Start(ctx, "opensea buildFulfillOrderCalldata")
	defer span.End()

	var (
		data []byte
		err  error
	)

	switch {
	case strings.Contains(tx.Function, "fulfillAdvancedOrder"):
		json_pkg.PrintJson(tx)

		data, err = buildFulfillAdvancedOrderCalldata(tx.InputData, tx.InputData.AdvancedOrder)
		if err != nil {
			return nil, nil, fmt.Errorf("build fulfillAdvancedOrder calldata: %w", err)
		}

	case strings.Contains(tx.Function, "matchAdvancedOrders") || len(tx.InputData.Orders) > 0:
		json_pkg.PrintJson(tx)

		data, err = buildFulfillAdvancedOrderCalldata(tx.InputData, tx.InputData.Orders[0])
		if err != nil {
			return nil, nil, fmt.Errorf("build fulfillAdvancedOrder calldata: %w", err)
		}

	case strings.Contains(tx.Function, "fulfillBasicOrder_efficient_6GL6yc"):
		data, err = buildFulfillBasicdOrderCalldata(tx.InputData)
		if err != nil {
			return nil, nil, fmt.Errorf("build fulfillAdvancedOrder calldata: %w", err)
		}
	default:
		errText := `unsupported fulfillment function %q; 
		            only fulfillAdvancedOrder, matchAdvancedOrders and fulfillBasicOrder_efficient_6GL6yc are supported`

		return nil, nil, fmt.Errorf(errText, tx.Function)
	}

	value, err := getValue(tx.Value)
	if err != nil {
		return nil, nil, fmt.Errorf("parse sell value: %w", err)
	}

	return data, value, nil
}

func buildFulfillBasicdOrderCalldata(input InputData) ([]byte, error) {
	parsedABI, err := abi.JSON(strings.NewReader(fulfillBasicOrderABI))
	if err != nil {
		return nil, fmt.Errorf("parse fulfillAdvancedOrder ABI: %w", err)
	}

	params, err := convertBasicOrderParameters(input.Parameters)
	if err != nil {
		return nil, fmt.Errorf("convert basic order parameters: %w", err)
	}

	return parsedABI.Pack("fulfillBasicOrder_efficient_6GL6yc", params)
}

func buildFulfillAdvancedOrderCalldata(input InputData, order AdvancedOrderJSON) ([]byte, error) {
	parsedABI, err := abi.JSON(strings.NewReader(fulfillAdvancedOrderABI))
	if err != nil {
		return nil, fmt.Errorf("parse fulfillAdvancedOrder ABI: %w", err)
	}

	advancedOrder, err := convertAdvancedOrder(order)
	if err != nil {
		return nil, fmt.Errorf("convert advanced order: %w", err)
	}

	criteriaResolvers, err := convertCriteriaResolvers(input.CriteriaResolvers)
	if err != nil {
		return nil, fmt.Errorf("convert criteria resolvers: %w", err)
	}

	fulfillerConduitKey, err := parse.ParseBytes32(string(input.FulfillerConduitKey))
	if err != nil && !errors.Is(err, parse.ErrByte32IsEmpty) {
		return nil, fmt.Errorf("parse fulfiller conduit key: %w", err)
	}

	if !common.IsHexAddress(input.Recipient) {
		return nil, fmt.Errorf("invalid recipient address %q", input.Recipient)
	}

	recipient := common.HexToAddress(input.Recipient)

	data, err := parsedABI.Pack(
		"fulfillAdvancedOrder",
		advancedOrder,
		criteriaResolvers,
		fulfillerConduitKey,
		recipient,
	)
	if err != nil {
		return nil, fmt.Errorf("ABI pack: %w", err)
	}

	return data, nil
}

func convertBasicOrderParameters(p BasicOrderParametersJSON) (BasicOrderParameters, error) {
	considerationToken, err := parseAddress("considerationToken", p.ConsiderationToken)
	if err != nil {
		return BasicOrderParameters{}, err
	}

	offerer, err := parseAddress("offerer", p.Offerer)
	if err != nil {
		return BasicOrderParameters{}, err
	}

	zone, err := parseAddress("zone", p.Zone)
	if err != nil {
		return BasicOrderParameters{}, err
	}

	offerToken, err := parseAddress("offerToken", p.OfferToken)
	if err != nil {
		return BasicOrderParameters{}, err
	}

	considerationIdentifier, err := parseInt(
		"considerationIdentifier", p.ConsiderationIdentifier,
	)
	if err != nil {
		return BasicOrderParameters{}, err
	}

	considerationAmount, err := parseInt(
		"considerationAmount", p.ConsiderationAmount,
	)
	if err != nil {
		return BasicOrderParameters{}, err
	}

	offerIdentifier, err := parseInt("offerIdentifier", p.OfferIdentifier)
	if err != nil {
		return BasicOrderParameters{}, err
	}

	offerAmount, err := parseInt("offerAmount", p.OfferAmount)
	if err != nil {
		return BasicOrderParameters{}, err
	}

	startTime, err := parseInt("startTime", p.StartTime)
	if err != nil {
		return BasicOrderParameters{}, err
	}

	endTime, err := parseInt("endTime", p.EndTime)
	if err != nil {
		return BasicOrderParameters{}, err
	}

	salt, err := parseInt("salt", p.Salt)
	if err != nil {
		return BasicOrderParameters{}, err
	}

	totalRecipients, err := parseInt(
		"totalOriginalAdditionalRecipients",
		p.TotalOriginalAdditionalRecipients,
	)
	if err != nil {
		return BasicOrderParameters{}, err
	}

	zoneHash, err := parse.ParseBytes32(string(p.ZoneHash))
	if err != nil {
		return BasicOrderParameters{}, fmt.Errorf("zoneHash: %w", err)
	}

	offererConduitKey, err := parse.ParseBytes32(string(p.OffererConduitKey))
	if err != nil {
		return BasicOrderParameters{}, fmt.Errorf("offererConduitKey: %w", err)
	}

	fulfillerConduitKey, err := parse.ParseBytes32(string(p.FulfillerConduitKey))
	if err != nil {
		return BasicOrderParameters{}, fmt.Errorf("fulfillerConduitKey: %w", err)
	}

	recipients := make([]AdditionalRecipient, len(p.AdditionalRecipients))

	for i, r := range p.AdditionalRecipients {
		amount, err := parseInt(fmt.Sprintf("additionalRecipients[%d].amount", i), r.Amount)
		if err != nil {
			return BasicOrderParameters{}, err
		}

		recipient, err := parseAddress(fmt.Sprintf("additionalRecipients[%d].recipient", i), r.Recipient)
		if err != nil {
			return BasicOrderParameters{}, err
		}

		recipients[i] = AdditionalRecipient{
			Amount:    amount,
			Recipient: recipient,
		}
	}

	signature, err := parse.DecodeHex(p.Signature)
	if err != nil {
		return BasicOrderParameters{}, fmt.Errorf("signature: %w", err)
	}

	return BasicOrderParameters{
		ConsiderationToken:                considerationToken,
		ConsiderationIdentifier:           considerationIdentifier,
		ConsiderationAmount:               considerationAmount,
		Offerer:                           offerer,
		Zone:                              zone,
		OfferToken:                        offerToken,
		OfferIdentifier:                   offerIdentifier,
		OfferAmount:                       offerAmount,
		BasicOrderType:                    p.BasicOrderType,
		StartTime:                         startTime,
		EndTime:                           endTime,
		ZoneHash:                          zoneHash,
		Salt:                              salt,
		OffererConduitKey:                 offererConduitKey,
		FulfillerConduitKey:               fulfillerConduitKey,
		TotalOriginalAdditionalRecipients: totalRecipients,
		AdditionalRecipients:              recipients,
		Signature:                         signature,
	}, nil
}

func convertAdvancedOrder(advancedOrder AdvancedOrderJSON) (abiAdvancedOrder, error) {
	p := advancedOrder.Parameters

	parameters, err := convertOrderParameters(p)
	if err != nil {
		return abiAdvancedOrder{}, err
	}

	signature, err := hexutil.Decode(advancedOrder.Signature)
	if err != nil {
		return abiAdvancedOrder{}, fmt.Errorf("decode signature: %w", err)
	}

	extraData := []byte{}
	if strings.TrimSpace(advancedOrder.ExtraData) != "" {
		extraData, err = hexutil.Decode(advancedOrder.ExtraData)
		if err != nil {
			return abiAdvancedOrder{}, fmt.Errorf("decode extraData: %w", err)
		}
	}

	num, err := parseInt("numerator", advancedOrder.Numerator)
	if err != nil {
		return abiAdvancedOrder{}, err
	}

	den, err := parseInt("denominator", advancedOrder.Denominator)
	if err != nil {
		return abiAdvancedOrder{}, err
	}

	return abiAdvancedOrder{
		Parameters:  parameters,
		Numerator:   num,
		Denominator: den,
		Signature:   signature,
		ExtraData:   extraData,
	}, nil
}

func convertOrderParameters(p OrderParametersJSON) (abiOrderParameters, error) {
	offerer, err := parseAddress("offerer", p.Offerer)
	if err != nil {
		return abiOrderParameters{}, err
	}

	zone, err := parseAddress("zone", p.Zone)
	if err != nil {
		return abiOrderParameters{}, err
	}

	offer := make([]abiOfferItem, len(p.Offer))

	for i, item := range p.Offer {
		token, err := parseAddress(fmt.Sprintf("offer[%d].token", i), item.Token)
		if err != nil {
			return abiOrderParameters{}, err
		}

		identifier, err := parseInt(fmt.Sprintf("offer[%d].identifierOrCriteria", i), item.IdentifierOrCriteria)
		if err != nil {
			return abiOrderParameters{}, err
		}

		startAmount, err := parseInt(fmt.Sprintf("offer[%d].startAmount", i), item.StartAmount)
		if err != nil {
			return abiOrderParameters{}, err
		}

		endAmount, err := parseInt(fmt.Sprintf("offer[%d].endAmount", i), item.EndAmount)
		if err != nil {
			return abiOrderParameters{}, err
		}

		offer[i] = abiOfferItem{
			ItemType:             item.ItemType,
			Token:                token,
			IdentifierOrCriteria: identifier,
			StartAmount:          startAmount,
			EndAmount:            endAmount,
		}
	}

	consideration := make([]abiConsiderationItem, len(p.Consideration))

	for i, item := range p.Consideration {
		token, err := parseAddress(fmt.Sprintf("consideration[%d].token", i), item.Token)
		if err != nil {
			return abiOrderParameters{}, err
		}

		recipient, err := parseAddress(fmt.Sprintf("consideration[%d].recipient", i), item.Recipient)
		if err != nil {
			return abiOrderParameters{}, err
		}

		identifier, err := parseInt(fmt.Sprintf("consideration[%d].identifierOrCriteria", i), item.IdentifierOrCriteria)
		if err != nil {
			return abiOrderParameters{}, err
		}

		startAmount, err := parseInt(fmt.Sprintf("consideration[%d].startAmount", i), item.StartAmount)
		if err != nil {
			return abiOrderParameters{}, err
		}

		endAmount, err := parseInt(fmt.Sprintf("consideration[%d].endAmount", i), item.EndAmount)
		if err != nil {
			return abiOrderParameters{}, err
		}

		consideration[i] = abiConsiderationItem{
			ItemType:             item.ItemType,
			Token:                token,
			IdentifierOrCriteria: identifier,
			StartAmount:          startAmount,
			EndAmount:            endAmount,
			Recipient:            recipient,
		}
	}

	startTime, err := parseInt("startTime", p.StartTime)
	if err != nil {
		return abiOrderParameters{}, err
	}

	endTime, err := parseInt("endTime", p.EndTime)
	if err != nil {
		return abiOrderParameters{}, err
	}

	salt, err := parseInt("salt", json_pkg.FlexString(strings.TrimPrefix(p.Salt, "0x")))
	if err != nil {
		return abiOrderParameters{}, err
	}

	totalOriginal, err := parseInt("totalOriginalConsiderationItems", p.TotalOriginalConsiderationItems)
	if err != nil {
		return abiOrderParameters{}, err
	}

	zoneHash, err := parse.ParseBytes32(string(p.ZoneHash))
	if err != nil {
		return abiOrderParameters{}, fmt.Errorf("zoneHash: %w", err)
	}

	conduitKey, err := parse.ParseBytes32(string(p.ConduitKey))
	if err != nil {
		return abiOrderParameters{}, fmt.Errorf("conduitKey: %w", err)
	}

	return abiOrderParameters{
		Offerer:                         offerer,
		Zone:                            zone,
		Offer:                           offer,
		Consideration:                   consideration,
		OrderType:                       p.OrderType,
		StartTime:                       startTime,
		EndTime:                         endTime,
		ZoneHash:                        zoneHash,
		Salt:                            salt,
		ConduitKey:                      conduitKey,
		TotalOriginalConsiderationItems: totalOriginal,
	}, nil
}

func convertCriteriaResolvers(input []CriteriaResolverJSON) ([]abiCriteriaResolver, error) {
	out := make([]abiCriteriaResolver, len(input))

	for i, resolver := range input {
		orderIndex, err := parseInt(fmt.Sprintf("resolver[%d].orderIndex", i), resolver.OrderIndex)
		if err != nil {
			return nil, err
		}

		index, err := parseInt(fmt.Sprintf("resolver[%d].index", i), resolver.Index)
		if err != nil {
			return nil, err
		}

		identifier, err := parseInt(fmt.Sprintf("resolver[%d].identifier", i), resolver.Identifier)
		if err != nil {
			return nil, err
		}

		proof := make([][32]byte, len(resolver.CriteriaProof))

		for j, item := range resolver.CriteriaProof {
			hash, err := parse.ParseBytes32(item)
			if err != nil {
				return nil, fmt.Errorf("resolver[%d] criteriaProof[%d]: %w", i, j, err)
			}

			proof[j] = hash
		}

		out[i] = abiCriteriaResolver{
			OrderIndex:    orderIndex,
			Side:          resolver.Side,
			Index:         index,
			Identifier:    identifier,
			CriteriaProof: proof,
		}
	}

	return out, nil
}

func getValue(value string) (*big.Int, error) {
	if value == "" {
		return nil, errors.New("tx value is empty")
	}

	val := new(big.Int)
	if strings.HasPrefix(value, "0x") {
		val.SetBytes(common.FromHex(value))
	} else {
		var ok bool

		val, ok = new(big.Int).SetString(value, 10)
		if !ok {
			return nil, fmt.Errorf("invalid tx value %q", value)
		}
	}

	return val, nil
}
