package app

import (
	"context"
	"fmt"
	"net"
	"time"

	artistv1 "2026_2_Na_Vse_200/artist-microservice/api/artist/v1"
	"2026_2_Na_Vse_200/artist-microservice/artistrpc"
	"2026_2_Na_Vse_200/artist-microservice/internal/config"
	"2026_2_Na_Vse_200/artist-microservice/repository"
	"2026_2_Na_Vse_200/artist-microservice/artist"
	applog "2026_2_Na_Vse_200/pkg/logger"
	pgpool "2026_2_Na_Vse_200/pkg/postgres"
	"2026_2_Na_Vse_200/pkg/rpcmetrics"
	"github.com/rs/zerolog"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
)

func Run(ctx context.Context, cfg config.Config, logger zerolog.Logger) error {
	ctx = logger.WithContext(ctx)
	pool, err := pgpool.Connect(ctx, cfg.PostgreSQLDSN)
	if err != nil {
		return err
	}
	defer pool.Close()

	listener, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("запуск gRPC-сервера исполнителей: %w", err)
	}
	defer listener.Close()

	metrics := rpcmetrics.New("music-artist")
	server := grpc.NewServer(grpc.UnaryInterceptor(metrics.Server(logger)))
	defer server.Stop()
	artists := artist.NewArtistUsecase(postgres.NewArtistRepo(pool)).WithEvents(applog.RecordEvent)
	artistv1.RegisterArtistServiceServer(server, artistrpc.NewServer(artists))
	healthServer := health.NewServer()
	healthv1.RegisterHealthServer(server, healthServer)
	healthServer.SetServingStatus(artistv1.ArtistService_ServiceDesc.ServiceName, healthv1.HealthCheckResponse_SERVING)

	return metrics.RunWithServer(ctx, cfg.MetricsAddr, cfg.ShutdownTimeout, logger, func(ctx context.Context) error {
		logger.Info().Str("addr", listener.Addr().String()).Msg("запуск gRPC-сервера исполнителей")
		serveErr := make(chan error, 1)
		go func() { serveErr <- server.Serve(listener) }()
		select {
		case err := <-serveErr:
			return fmt.Errorf("gRPC-сервер исполнителей: %w", err)
		case <-ctx.Done():
		}

		healthServer.Shutdown()
		done := make(chan struct{})
		go func() {
			defer close(done)
			server.GracefulStop()
		}()
		timer := time.NewTimer(cfg.ShutdownTimeout)
		defer timer.Stop()
		select {
		case <-done:
		case <-timer.C:
			server.Stop()
			<-done
		}
		return nil
	})
}

func Check(ctx context.Context, addr string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	conn, err := artistv1.Dial(addr)
	if err != nil {
		return err
	}
	defer conn.Close()

	reply, err := healthv1.NewHealthClient(conn).Check(ctx, &healthv1.HealthCheckRequest{
		Service: artistv1.ArtistService_ServiceDesc.ServiceName,
	})
	if err != nil {
		return err
	}
	if reply.GetStatus() != healthv1.HealthCheckResponse_SERVING {
		return fmt.Errorf("сервис исполнителей не готов: %s", reply.GetStatus())
	}
	return nil
}
