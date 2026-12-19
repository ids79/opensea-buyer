package v1

import (
	"context"
	"time"

	"google.golang.org/genproto/googleapis/type/datetime"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "opensea-buyer/gen/grpc/buyer_grpc_v1"
	"opensea-buyer/internal/dto"
	"opensea-buyer/pkg/render"
)

func (h Handlers) GetCandidates(ctx context.Context, i *pb.GetCandidatesInput) (*pb.GetCandidatesOutput, error) {
	input := dto.GetCandidatesInput{
		Sort: i.GetSort(),
	}

	input.Date = i.GetDate().AsTime()

	if i.Limit != nil {
		input.Limit = int(i.GetLimit())
	}

	if i.Offset != nil {
		input.Offset = int(i.GetOffset())
	}

	o, err := h.usecase.GetCandidates(ctx, input)
	if err != nil {
		err = render.Error(ctx, err, "request failed")

		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	candidates := make([]*pb.GetCandidatesOutput_Candidate, 0, len(o.Candidates))

	for _, candidate := range o.Candidates {
		c := &pb.GetCandidatesOutput_Candidate{
			Id:        candidate.ID.String(),
			CreatedAt: TimeToDateTime(candidate.CreatedAt),
			Slug:      candidate.Slug,
			Nft:       candidate.NFT,
			HashL:     candidate.Hash_l,
			HashO:     candidate.Hash_o,
			PriceL:    candidate.Price_l,
			PriceO:    candidate.Price_o,
		}

		candidates = append(candidates, c)
	}

	return &pb.GetCandidatesOutput{
		Candidates: candidates,
	}, nil
}

//nolint:gosec
func TimeToDateTime(t time.Time) *datetime.DateTime {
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
