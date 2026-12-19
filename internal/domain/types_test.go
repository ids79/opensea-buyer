package domain_test

import (
	"opensea-buyer/internal/domain"
	"opensea-buyer/pkg/otel"
	"strconv"
	"testing"

	"github.com/cockroachdb/crlib/testutils/require"
)

func Test_getOfferValue(t *testing.T) {
	otel.SilentModeInit()
	offer := domain.StreamEvent{
		Payload: domain.Payload{
			ProtocolData: struct {
				Parameters domain.Parameters `json:"parameters"`
			}{
				Parameters: domain.Parameters{
					Offer: []domain.Item{
						{
							ItemType:             1,
							Token:                "0xc02aaa39b223fe8d0a0e5c4f27ead9083c756cc2",
							IdentifierOrCriteria: "0",
						}}, Consideration: []domain.Item{
						{
							ItemType:             4,
							Token:                "0xc274a97f1691ef390f662067e95a6eff1f99b504",
							IdentifierOrCriteria: "0",
						},
						{
							ItemType:             1,
							Token:                "0xc02aaa39b223fe8d0a0e5c4f27ead9083c756cc2",
							IdentifierOrCriteria: "0",
							StartAmount:          "600000000000000",
							EndAmount:            "600000000000000",
						}},
				},
			},
		},
	}

	// Данные для поведения
	cases := []struct {
		eventType  string
		startOffer string
		endOffer   string
		startCons  string
		endCons    string
		expected   string
		badAmount  bool
	}{
		{"item_sold", "60000000000000000", "60000000000000000", "1", "1", "60000000000000000", false},
		{"item_received_bid", "60000000000000000", "50000000000000000", "1", "1", "", true},
		{"item_received_bid", "60000000000000000", "60000000000000000", "1", "2", "", true},
		{"item_received_bid", "60000000000000000", "60000000000000000", "6", "6", "10000000000000000", false},
		{"collection_offer", "60000000000000000", "60000000000000000", "6", "7", "", true},
		{"collection_offer", "60000000000000000", "50000000000000000", "3", "4", "", true},
		{"item_listed", "1", "5", "60000000000000000", "60000000000000000", "", true},
		{"item_listed", "1", "1", "60000000000000000", "80000000000000000", "", true},
		{"item_listed", "1", "1", "60000000000000000", "60000000000000000", "60000000000000000", false},
		{"item_listed", "6", "6", "60000000000000000", "60000000000000000", "10000000000000000", false},
	}

	for _, c := range cases {
		offer.EventType = c.eventType
		offer.Payload.ProtocolData.Parameters.Offer[0].StartAmount = domain.FlexString(c.startOffer)
		offer.Payload.ProtocolData.Parameters.Offer[0].EndAmount = domain.FlexString(c.endOffer)
		offer.Payload.ProtocolData.Parameters.Consideration[0].StartAmount = domain.FlexString(c.startCons)
		offer.Payload.ProtocolData.Parameters.Consideration[0].EndAmount = domain.FlexString(c.endCons)
		offer.Payload.BasePrice = c.startCons
		quantity, err := strconv.Atoi(c.startOffer)
		require.Equal(t, nil, err)
		offer.Payload.Quantity = uint64(quantity)

		value, badAmount := domain.GetOfferValue(offer)
		require.Equal(t, c.expected, value)
		require.Equal(t, c.badAmount, badAmount)
	}
}
