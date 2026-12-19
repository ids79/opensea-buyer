package v1

import (
	pb "opensea-buyer/gen/grpc/buyer_grpc_v1"
	"opensea-buyer/internal/usecase"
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
