package usecase

import (
	"opensea-buyer/internal/domain"
	"opensea-buyer/pkg/otel"
	"opensea-buyer/pkg/parse"
	"testing"

	"github.com/cockroachdb/crlib/testutils/require"
	"github.com/joho/godotenv"
	"github.com/kelseyhightower/envconfig"
	"github.com/stretchr/testify/mock"
)

const Any = mock.Anything

func Test_formingKeyVals(t *testing.T) {
	otel.SilentModeInit()

	var config domain.Config
	err := godotenv.Load("../../.env")
	require.Equal(t, nil, err)
	err = envconfig.Process("", &config)
	require.Equal(t, nil, err)

	filter := domain.NewFilter(config)

	valueBig, err := parse.ParseBigErr("200000000000000")
	require.Equal(t, nil, err)
	require.Equal(t, false, filter.CheckMinWei(valueBig, domain.OfferValue))

	u := &Streamer{
		redis:     nil,
		filter:    filter,
		sorceData: make([]SourceData, 0, 10),
		keyVals:   make([]string, 0, 10),
	}
	u.sorceData = []SourceData{
		{key: "slug1", value: "400000000000000", operType: domain.OfferValue},
		{key: "slug2", value: "6000000000000000", operType: domain.OfferValue},
		{key: "slug3", value: "6000000000000000", operType: domain.OfferValue},
		{key: "slug4", value: "9000000000000000", operType: domain.OfferValue},
		{key: "slug5", value: "8000000000000000:0x01", operType: domain.SlugValue},
		{key: "slug6", value: "5000000000000000", operType: domain.ListingValue},
		{key: "slug7", value: "6000000000000000", operType: domain.ListingValue},
		{key: "slug8", value: "3000000000000000", operType: domain.ListingValue},
	}

	prices := make(map[string]string)
	prices["slug3"] = "7000000000000000:"
	prices["slug4"] = "7000000000000000:1000000000000000"
	prices["slug5"] = "7000000000000000:0x06"
	prices["slug6"] = ":4000000000000000"
	prices["slug8"] = "1000000000000000:4000000000000000"

	expect := []string{
		"slug2:6000000000000000:",
		"slug4:9000000000000000:1000000000000000",
		"slug5:8000000000000000:0x01",
		"slug7::6000000000000000",
		"slug8:1000000000000000:3000000000000000",
	}

	u.formingKeyVals(prices)
	require.Equal(t, expect, u.keyVals)
}
