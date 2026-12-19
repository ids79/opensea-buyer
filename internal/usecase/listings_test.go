package usecase_test

import (
	"context"
	"testing"

	"github.com/cockroachdb/crlib/testutils/require"
	"github.com/joho/godotenv"
	"github.com/kelseyhightower/envconfig"
	"github.com/stretchr/testify/mock"

	"opensea-buyer/internal/domain"
	"opensea-buyer/internal/usecase"
	"opensea-buyer/internal/usecase/mocks"
	"opensea-buyer/pkg/otel"
)

const Any = mock.Anything

func Test_Listings_OfferPriceIsMore(t *testing.T) {
	otel.SilentModeInit()

	var config domain.Config
	err := godotenv.Load("../../.env")
	require.Equal(t, nil, err)
	err = envconfig.Process("", &config)
	require.Equal(t, nil, err)

	filter := domain.NewFilter(config)

	// Данные для поведения
	cases := []struct {
		keys    []string
		prices  map[string]string
		listing string
		expect  bool
	}{
		{[]string{"0x01/1", "slug1"}, map[string]string{"slug1": "7000000000000000:0x01"}, "1000000000000000", true},
		{[]string{"0x01/2", "slug2"}, map[string]string{"0x01/2": "7000000000000000:"}, "1000000000000000", true},
		{[]string{"0x01/3", "slug3"}, map[string]string{"slug3": "7000000000000000:0x03", "0x01/3": "7000000000000000"}, "1000000000000000", true},
		{[]string{"0x01/4", "slug4"}, map[string]string{"slug4": "1100000000000000:0x04"}, "1200000000000000", false},
		{[]string{"0x01/5", "slug5"}, map[string]string{"0x01/5": "1100000000000000:100000000000000"}, "1200000000000000", false},
		{[]string{"0x01/6", "slug6"}, map[string]string{"slug6": "1100000000000000:0x06", "0x01/6": "1100000000000000"}, "1000000000000000", false},
		{[]string{"0x01/7", "slug7"}, map[string]string{"slug7": "8000000000000000:100000000000000"}, "1000000000000000", true},
		{[]string{"0x01/8", "slug8"}, map[string]string{"0x01/6": ":100000000000000"}, "1354028400000000", false},
		{[]string{"0x01/8", "slug8"}, map[string]string{}, "1354028400000000", false},
	}

	// Настраиваем Redis
	redis := new(mocks.Redis)
	u := usecase.NewListings(redis, nil, filter)

	// Сам тест
	for _, c := range cases {
		redis.On("GetValues", Any, c.keys).Return(c.prices)
		defer redis.AssertCalled(t, "GetValues", Any, c.keys)

		actual := u.OfferPriceIsMore(context.Background(), c.listing, c.keys)
		require.Equal(t, c.expect, actual)
	}
}
