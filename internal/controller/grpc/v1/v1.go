package v1

import (
	pb "opensea-buyer/gen/grpc/buyer_grpc_v1"
	"opensea-buyer/internal/usecase"
	"time"

	"google.golang.org/genproto/googleapis/type/datetime"
)

type Handlers struct {
	pb.UnimplementedCandidatesServer

	usecase *usecase.Manager
}

func New(uc *usecase.Manager) *Handlers {
	return &Handlers{
		usecase: uc,
	}
}

//nolint:gosec
func timeToDateTime(t time.Time) *datetime.DateTime {
	return &datetime.DateTime{
		Year:    int32(t.Year()),
		Month:   int32(t.Month()),
		Day:     int32(t.Day()),
		Hours:   int32(t.Hour()),
		Minutes: int32(t.Minute()),
		Seconds: int32(t.Second()),
		Nanos:   int32(t.Nanosecond()),
		TimeOffset: &datetime.DateTime_TimeZone{
			TimeZone: &datetime.TimeZone{
				Id: t.Location().String(),
			},
		},
	}
}
