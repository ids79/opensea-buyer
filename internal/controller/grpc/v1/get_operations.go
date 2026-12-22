package v1

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "opensea-buyer/gen/grpc/buyer_grpc_v1"
	"opensea-buyer/internal/dto"
	"opensea-buyer/pkg/render"
)

func (h Handlers) GetOperations(ctx context.Context, i *pb.GetOperationsInput) (*pb.GetOperationsOutput, error) {
	input := dto.GetOperationsInput{
		Sort: i.GetSort(),
	}

	if i.GetDate() != nil {
		input.Date = i.GetDate().AsTime()
	}

	if i.Limit != nil {
		input.Limit = int(i.GetLimit())
	}

	if i.Offset != nil {
		input.Offset = int(i.GetOffset())
	}

	o, err := h.usecase.GetOperations(ctx, input)
	if err != nil {
		err = render.Error(ctx, err, "request failed")

		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	operations := make([]*pb.GetOperationsOutput_Operation, 0, len(o.Candidates))

	for _, operation := range o.Candidates {
		item := &pb.GetOperationsOutput_Operation{
			Id:         operation.ID.String(),
			CreatedAt:  timeToDateTime(operation.CreatedAt),
			Slug:       operation.Slug,
			Nft:        operation.NFT,
			Hash:       operation.Hash,
			Address:    operation.Address,
			PriceL:     operation.Price_l,
			PriceO:     operation.Price_o,
			BuilderTip: operation.BuilderTip,
			GasTotal:   operation.GasTotal,
			Profit:     operation.Profit,
		}

		operations = append(operations, item)
	}

	return &pb.GetOperationsOutput{
		Operations: operations,
	}, nil
}
