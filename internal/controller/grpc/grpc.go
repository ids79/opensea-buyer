package grpc

import (
	"context"
	"fmt"
	"net"

	"github.com/rs/zerolog/log"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/reflection"

	pb "opensea-buyer/gen/grpc/buyer_grpc_v1"
	v1 "opensea-buyer/internal/controller/grpc/v1"
	"opensea-buyer/internal/usecase"
	"opensea-buyer/pkg/logger"
	"opensea-buyer/pkg/otel"
)

type Config struct {
	Port string `default:"5051" envconfig:"GRPC_PORT"`
}

type Server struct {
	server *grpc.Server
}

func New(ctx context.Context, c Config, uc *usecase.Manager) (*Server, error) {
	s := grpc.NewServer(
		grpc.Creds(insecure.NewCredentials()),
		grpc.ChainUnaryInterceptor(otel.Interceptor, logger.Interceptor),
		// grpc.ChainUnaryInterceptor(logger.First, logger.Second),
	)

	reflection.Register(s)

	pb.RegisterCandidatesServer(s, v1.New(uc))

	err := start(ctx, s, c.Port)
	if err != nil {
		return nil, fmt.Errorf("start: %w", err)
	}

	return &Server{server: s}, nil
}

func start(ctx context.Context, server *grpc.Server, port string) error {
	conn, err := new(net.ListenConfig).Listen(ctx, "tcp", net.JoinHostPort("", port))
	if err != nil {
		return fmt.Errorf("net.Listen: %w", err)
	}

	go func() {
		err = server.Serve(conn)
		if err != nil {
			log.Error().Err(err).Msg("grpc server: Serve")
		}
	}()

	log.Info().Msg("grpc server: started on port: " + port)

	return nil
}

func (s *Server) Close() {
	s.server.GracefulStop()

	log.Info().Msg("grpc server: closed")
}
