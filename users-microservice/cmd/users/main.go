package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	authv1 "2026_2_Na_Vse_200/auth-microservice/api/auth/v1"
	"2026_2_Na_Vse_200/users-microservice/repository"
	"2026_2_Na_Vse_200/pkg/storage"
	"2026_2_Na_Vse_200/users-microservice/profile"
	"2026_2_Na_Vse_200/pkg/env"
	"2026_2_Na_Vse_200/pkg/logger"
	db "2026_2_Na_Vse_200/pkg/postgres"
	"2026_2_Na_Vse_200/pkg/rpcmetrics"
	usersv1 "2026_2_Na_Vse_200/users-microservice/api/users/v1"
	"2026_2_Na_Vse_200/users-microservice/usersrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 2 && args[0] == "-check" {
		return checkHealth(ctx, args[1])
	}
	if len(args) != 0 {
		return fmt.Errorf("usage: users [-check host:port]")
	}
	timeout, err := env.Duration("APP_SHUTDOWN_TIMEOUT", 10*time.Second)
	if err != nil {
		return err
	}
	log, err := logger.NewForService(os.Stdout, env.String("LOG_LEVEL", "info"), env.String("LOG_FORMAT", "json"), "music-users")
	if err != nil {
		return err
	}
	ctx = log.WithContext(ctx)
	pool, err := db.Connect(ctx, env.String("POSTGRES_DSN", ""))
	if err != nil {
		return err
	}
	defer pool.Close()
	blobs, err := storage.NewLocal(env.String("MEDIA_ROOT", "data/media"))
	if err != nil {
		return err
	}
	metrics := rpcmetrics.New("music-users")
	authConn, err := authv1.Dial(env.String("AUTH_GRPC_TARGET", "127.0.0.1:50051"),
		grpc.WithDisableRetry(), grpc.WithUnaryInterceptor(metrics.Client))
	if err != nil {
		return err
	}
	defer authConn.Close()

	listener, err := net.Listen("tcp", env.String("USERS_GRPC_ADDR", "127.0.0.1:50053"))
	if err != nil {
		return err
	}
	defer listener.Close()
	repository := postgres.NewUserRepo(pool)
	profiles := profile.NewProfileUsecase(repository.GetProfile, repository, blobs).WithEvents(logger.RecordEvent)
	server := grpc.NewServer(grpc.UnaryInterceptor(metrics.Server(log)), grpc.MaxRecvMsgSize(profile.MaxAvatarBytes+4096))
	defer server.Stop()
	usersv1.RegisterUsersServiceServer(server, usersrpc.NewServer(profiles, authv1.NewAuthServiceClient(authConn)))
	healthServer := health.NewServer()
	healthv1.RegisterHealthServer(server, healthServer)
	healthServer.SetServingStatus(usersv1.UsersService_ServiceDesc.ServiceName, healthv1.HealthCheckResponse_SERVING)

	return metrics.RunWithServer(ctx, env.String("USERS_METRICS_ADDR", "127.0.0.1:9094"), timeout, log, func(ctx context.Context) error {
		log.Info().Str("addr", listener.Addr().String()).Msg("запуск gRPC-сервера Users")
		return serve(ctx, server, healthServer, listener, timeout)
	})
}

func serve(ctx context.Context, server *grpc.Server, healthServer *health.Server, listener net.Listener, timeout time.Duration) error {
	finished := make(chan error, 1)
	go func() { finished <- server.Serve(listener) }()
	select {
	case err := <-finished:
		return err
	case <-ctx.Done():
	}
	healthServer.Shutdown()
	deadline := time.AfterFunc(timeout, server.Stop)
	defer deadline.Stop()
	server.GracefulStop()
	<-finished
	return nil
}

func checkHealth(ctx context.Context, addr string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	conn, err := usersv1.Dial(addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	response, err := healthv1.NewHealthClient(conn).Check(ctx, &healthv1.HealthCheckRequest{
		Service: usersv1.UsersService_ServiceDesc.ServiceName,
	})
	if err != nil {
		return err
	}
	if response.GetStatus() != healthv1.HealthCheckResponse_SERVING {
		return fmt.Errorf("Users не готов: %s", response.GetStatus())
	}
	return nil
}
