package domain

import "math/big"

type CandanateEVM struct {
	NFTID            string   `json:"nft_id"`
	Slug             string   `json:"slug"`
	Contract         string   `json:"contract"`
	Identifier       string   `json:"identifier"`
	ValueListing     string   `json:"value_listing"`
	ValueOffer       string   `json:"value_offer"`
	Profit           *big.Int `json:"profit"`
	BuilderTip       *big.Int `json:"builder_tip"`
	OrderHashListing string   `json:"order_hash_listing"`
	OrderHashOffer   string   `json:"order_hash_offer"`
	MakerAddress     string   `json:"maker_address"`
	Chain            string   `json:"chain"`
	EventTimestamL   string   `json:"event_timestamp"`
}

func CandidateFromListing(l *StreamEvent, o *OfferList) *CandanateEVM {
	candidate := CandanateEVM{
		NFTID:            l.Payload.Item.NFTID,
		Slug:             l.Payload.Collection.Slug,
		Contract:         o.Asset.Contract,
		Identifier:       o.Asset.Identifier,
		ValueListing:     l.Payload.BasePrice,
		ValueOffer:       o.Price.Value,
		OrderHashListing: l.Payload.OrderHash,
		OrderHashOffer:   o.OrderHash,
		MakerAddress:     l.Payload.Maker.Address,
		Chain:            l.Payload.Chain,
		EventTimestamL:   l.Payload.EventTimestam,
	}

	return &candidate
}

func CandidateFromOffer(o *StreamEvent, l *OfferList) *CandanateEVM {
	candidate := CandanateEVM{
		NFTID:            o.Payload.Item.NFTID,
		Slug:             o.Payload.Collection.Slug,
		Contract:         l.Asset.Contract,
		Identifier:       l.Asset.Identifier,
		ValueListing:     l.Price.Value,
		OrderHashListing: l.OrderHash,
		OrderHashOffer:   o.Payload.OrderHash,
		MakerAddress:     l.ProtocolData.Parameters.Offerer,
		Chain:            l.Chain,
	}

	return &candidate
}
