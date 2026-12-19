package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"opensea-buyer/pkg/parse"
)

type StreamEvent struct {
	EventType string  `json:"event_type"`
	Payload   Payload `json:"payload"`
}

type Payload struct {
	BasePrice      string `json:"base_price"`
	Chain          string `json:"chain"`
	EventTimestam  string `json:"event_timestamp"`
	ExpirationDate string `json:"expiration_date"`
	IsPrivate      bool   `json:"is_private"`
	OrderHash      string `json:"order_hash"`
	Quantity       uint64 `json:"quantity"`
	Item           struct {
		NFTID string `json:"nft_id"`
	} `json:"item"`
	Collection struct {
		Slug string `json:"slug"`
	} `json:"collection"`
	ProtocolData struct {
		Parameters Parameters `json:"parameters"`
	} `json:"protocol_data"`
	Maker struct {
		Address string `json:"address"`
	} `json:"maker"`
	PaymentToken struct {
		Address string `json:"address"`
	} `json:"payment_token"`
	ContractCriteria struct {
		Address string `json:"address"`
	} `json:"asset_contract_criteria"`
	CollectionCriteria struct {
		Slug string `json:"slug"`
	} `json:"collection_criteria"`
}

type Parameters struct {
	Offerer       string `json:"offerer"`
	Offer         []Item `json:"offer"`
	Consideration []Item `json:"consideration"`
}

type Item struct {
	ItemType             uint8      `json:"itemType"`
	Token                string     `json:"token"`
	IdentifierOrCriteria FlexString `json:"identifierOrCriteria"`
	StartAmount          FlexString `json:"startAmount"`
	EndAmount            FlexString `json:"endAmount"`
}

type OfferList struct {
	Asset struct {
		Contract   string `json:"contract"`
		Identifier string `json:"identifier"`
	} `json:"asset"`
	Chain     string `json:"chain"`
	OrderHash string `json:"order_hash"`
	Price     struct {
		Currency string `json:"currency"`
		Decimals int    `json:"decimals"`
		Value    string `json:"value"`
	} `json:"price"`
	Protocol          string `json:"protocol"`
	ProtocolAddress   string `json:"protocol_address"`
	RemainingQuantity int64  `json:"remaining_quantity"`
	ProtocolData      struct {
		Parameters Parameters `json:"parameters"`
	} `json:"protocol_data"`
	Status string `json:"status"`
}

func ParseEventFrame(b []byte) (StreamEvent, error) {
	var l StreamEvent

	err := json.Unmarshal(b, &l)
	if err != nil {
		return l, err
	}

	if l.EventType != "item_sold" && l.Payload.OrderHash == "" {
		return l, errors.New("missing order_hash " + l.EventType)
	}

	return l, nil
}

func ParseNFTID(s string) (construct, nftID string, err error) {
	p := strings.Split(s, "/")
	if len(p) != 3 {
		err = fmt.Errorf("invalid nft_id %q", s)

		return construct, nftID, err
	}

	construct = p[1]
	nftID = p[2]

	return construct, nftID, err
}

func GetFullOfferValue(value string, items []Item) (*big.Int, bool) {
	valueBig, err := parse.ParseBigErr(value)
	if err != nil {
		return nil, true
	}

	var startAmount, endAmount int

	for _, consideration := range items {
		if consideration.ItemType > 1 {
			startAmount = parse.ParseInt(string(consideration.StartAmount), 0)
			endAmount = parse.ParseInt(string(consideration.EndAmount), 0)
		}

		if consideration.ItemType <= 1 {
			commiss, err := parse.ParseBigErr(string(consideration.StartAmount))
			if err != nil {
				continue
			}

			valueBig.Sub(valueBig, commiss)
		}
	}

	if startAmount == 0 || startAmount != endAmount {
		return nil, true
	}

	valueBig.Div(valueBig, big.NewInt(int64(startAmount)))

	return valueBig, false
}

func GetOfferValue(offer StreamEvent) (string, bool) {
	value, badAmountOffer := checkAmount(offer.Payload.ProtocolData.Parameters.Offer)
	count, badAmount := checkAmount(offer.Payload.ProtocolData.Parameters.Consideration)

	if badAmount || badAmountOffer {
		return "", true
	}

	if offer.EventType == "item_listed" {
		value = offer.Payload.BasePrice
		if offer.Payload.Quantity > 1 {
			quantity := int64(offer.Payload.Quantity) //nolint:gosec
			value = new(big.Int).Div(parse.ParseBig(offer.Payload.BasePrice), big.NewInt(quantity)).String()
		}

		return value, false
	}

	countInt := parse.ParseInt(count, 0)
	if countInt > 1 {
		value = new(big.Int).Div(parse.ParseBig(value), big.NewInt(int64(countInt))).String()
	}

	return value, false
}

func checkAmount(items []Item) (string, bool) {
	var (
		badAmount bool
		value     string
	)

	if len(items) > 0 {
		i := items[0]

		value = string(i.StartAmount)
		if i.StartAmount != i.EndAmount {
			badAmount = true
		}
	}

	return value, badAmount
}
