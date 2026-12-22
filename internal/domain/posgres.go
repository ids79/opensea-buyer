package domain

import (
	"time"

	"github.com/google/uuid"
)

type PostgresCandidate struct {
	ID        uuid.UUID `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Slug      string    `json:"slug"`
	NFT       string    `json:"nft"`
	Hash_l    string    `json:"hash_l"`
	Hash_o    string    `json:"hash_o"`
	Price_l   string    `json:"price_l"`
	Price_o   string    `json:"price_o"`
	Profit    string    `json:"profit"`
}

func NewPostgresCandidate(slug, nft, hash_l, hash_o, price_l, price_o, profit string) PostgresCandidate {
	p := PostgresCandidate{
		ID:      uuid.New(),
		Slug:    slug,
		NFT:     nft,
		Hash_l:  hash_l,
		Hash_o:  hash_o,
		Price_l: price_l,
		Price_o: price_o,
		Profit:  profit,
	}

	return p
}

type PostgresOperation struct {
	ID         uuid.UUID `json:"id"`
	CreatedAt  time.Time `json:"created_at"`
	Slug       string    `json:"slug"`
	NFT        string    `json:"nft"`
	Hash       string    `json:"hash"`
	Address    string    `json:"address"`
	Price_l    string    `json:"price_l"`
	Price_o    string    `json:"price_o"`
	BuilderTip string    `json:"builder_tip"`
	GasTotal   string    `json:"gas_total"`
	Profit     string    `json:"profit"`
}

func NewPostgresOperation(
	slug, nft, hash, address, price_l, price_o, builderTip, gasTotal, profit string,
) PostgresOperation {
	p := PostgresOperation{
		ID:         uuid.New(),
		Slug:       slug,
		NFT:        nft,
		Hash:       hash,
		Address:    address,
		Price_l:    price_l,
		Price_o:    price_o,
		BuilderTip: builderTip,
		GasTotal:   gasTotal,
		Profit:     profit,
	}

	return p
}
