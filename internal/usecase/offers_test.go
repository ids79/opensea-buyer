package usecase_test

import (
	"context"
	"testing"

	"github.com/cockroachdb/crlib/testutils/require"
	"github.com/joho/godotenv"
	"github.com/kelseyhightower/envconfig"

	"opensea-buyer/internal/domain"
	"opensea-buyer/internal/usecase"
	"opensea-buyer/internal/usecase/mocks"
	"opensea-buyer/pkg/otel"
)

func Test_Offers_OfferPriceIsMore(t *testing.T) {
	otel.SilentModeInit()
	var config domain.Config
	err := godotenv.Load("../../.env")
	require.Equal(t, nil, err)
	err = envconfig.Process("", &config)
	require.Equal(t, nil, err)

	filter := domain.NewFilter(config)

	// Данные для поведения
	cases := []struct {
		keys   []string
		prices map[string]string
		offer  string
		expect bool
	}{
		{[]string{"0x01/1", "slug1"}, map[string]string{"slug1": "1000000000000000:0x01"}, "1100000000000000", false},
		{[]string{"0x01/2", "slug2"}, map[string]string{"slug2": "1000000000000000:0x01", "0x01/2": "100000000000000:1000000000000000"}, "7000000000000000", true},
		{[]string{"0x01/3", "slug3"}, map[string]string{"0x01/3": ":100000000000000"}, "1100000000000000", false},
		{[]string{"0x01/4", "slug4"}, map[string]string{"slug4": "1000000000000000:0x01", "0x01/4": "100000000000000:1000000000000000"}, "1100000000000000", false},
		{[]string{"0x01/5", "slug5"}, map[string]string{"slug5": "1200000000000000:0x01", "0x01/5": "100000000000000:1000000000000000"}, "1100000000000000", false},
		{[]string{"0x01/6", "slug6"}, map[string]string{"slug6": "1000000000000000:0x01", "0x01/6": ":1000000000000000"}, "7000000000000000", true},
		{[]string{"0x01/7", "slug7"}, map[string]string{"slug7": "1000000000000000:0x01", "0x01/7": "100000000000000:"}, "1100000000000000", false},
		{[]string{"0x01/8", "slug8"}, map[string]string{}, "1354028400000000", false},
	}

	// Настраиваем Redis
	redis := new(mocks.Redis)
	u := usecase.NewOffers(redis, nil, filter)

	// Сам тест
	for _, c := range cases {
		redis.On("GetValues", Any, c.keys).Return(c.prices)
		defer redis.AssertCalled(t, "GetValues", Any, c.keys)

		actual := u.OfferPriceIsMore(context.Background(), c.offer, c.keys)
		require.Equal(t, c.expect, actual)
	}
}
