package app

import (
	"context"
	"fmt"
	"sync"
	"time"

	artistv1 "2026_2_Na_Vse_200/artist-microservice/api/artist/v1"
	authv1 "2026_2_Na_Vse_200/auth-microservice/api/auth/v1"
	"2026_2_Na_Vse_200/internal/config"
	"2026_2_Na_Vse_200/internal/delivery/middleware"
	roomrepo "2026_2_Na_Vse_200/internal/repository/postgres"
	"2026_2_Na_Vse_200/pkg/httpserver"
	"2026_2_Na_Vse_200/pkg/postgres"
	"2026_2_Na_Vse_200/pkg/rpcmetrics"
	usersv1 "2026_2_Na_Vse_200/users-microservice/api/users/v1"
	"github.com/rs/zerolog"
	"google.golang.org/grpc"
)

func Run(ctx context.Context, cfg config.Config, logger zerolog.Logger) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	ctx = logger.WithContext(ctx)
	pool, err := postgres.ConnectWithAcquireTimeout(ctx, cfg.PostgreSQLDSN, cfg.PoolAcquireTimeout)
	if err != nil {
		return err
	}
	defer pool.Close()

	metrics := rpcmetrics.New("music-api")
	rpcOptions := []grpc.DialOption{
		grpc.WithDisableRetry(),
		grpc.WithChainUnaryInterceptor(withRPCTimeout, metrics.Client),
	}
	authConn, err := authv1.Dial(cfg.AuthTarget, rpcOptions...)
	if err != nil {
		return fmt.Errorf("подключение gRPC-клиента Auth: %w", err)
	}
	defer authConn.Close()

	artistConn, err := artistv1.Dial(cfg.ArtistTarget, rpcOptions...)
	if err != nil {
		return fmt.Errorf("подключение gRPC-клиента исполнителей: %w", err)
	}
	defer artistConn.Close()

	usersConn, err := usersv1.Dial(cfg.UsersTarget,
		grpc.WithDisableRetry(),
		grpc.WithChainUnaryInterceptor(withUsersTimeout, metrics.Client),
	)
	if err != nil {
		return fmt.Errorf("подключение gRPC-клиента Users: %w", err)
	}
	defer usersConn.Close()

	roomCtx, stopRooms := context.WithCancel(ctx)
	var roomWorkers sync.WaitGroup
	defer func() {
		stopRooms()
		roomWorkers.Wait()
	}()
	roomChanges := roomrepo.NewPartyRoomChanges(pool)
	httpMetrics := middleware.NewHTTPMetrics("monolith")
	handler, err := newHandler(
		roomCtx, cfg, pool, newAuthClient(authConn), newArtistClient(artistConn), newUsersClient(usersConn),
		roomChanges, logger, httpMetrics,
	)
	if err != nil {
		return err
	}
	server := httpserver.New(cfg.Addr, handler)
	if cfg.MetricsAddr != "" {
		stopMetrics, err := startMetrics(cfg.MetricsAddr, combinedMetrics(httpMetrics, metrics), logger)
		if err != nil {
			return err
		}
		defer stopMetrics()
	}
	roomWorkers.Go(func() { roomChanges.Watch(roomCtx) })
	return httpserver.Serve(ctx, server, cfg.ShutdownTimeout, logger)
}

func withRPCTimeout(
	ctx context.Context,
	method string,
	req, reply any,
	conn *grpc.ClientConn,
	invoke grpc.UnaryInvoker,
	opts ...grpc.CallOption,
) error {
	const rpcTimeout = 3 * time.Second
	ctx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()
	return invoke(ctx, method, req, reply, conn, opts...)
}

func withUsersTimeout(ctx context.Context, method string, req, reply any, conn *grpc.ClientConn, invoke grpc.UnaryInvoker, opts ...grpc.CallOption) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	return invoke(ctx, method, req, reply, conn, opts...)
}
