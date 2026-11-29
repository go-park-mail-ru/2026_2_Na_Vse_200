package app

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	authv1 "2026_2_Na_Vse_200/auth-microservice/api/auth/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/health"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
)

func TestAuthReadinessAndShutdown(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	healthServer := health.NewServer()
	healthv1.RegisterHealthServer(server, healthServer)
	service := authv1.AuthService_ServiceDesc.ServiceName

	ctx, cancel := context.WithCancel(t.Context())
	var serveErr error
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		serveErr = serveAuth(ctx, server, healthServer, listener, time.Second)
	}()
	t.Cleanup(func() {
		cancel()
		server.Stop()
		<-stopped
	})

	addr := listener.Addr().String()
	if err := CheckAuth(t.Context(), addr); status.Code(err) != codes.NotFound {
		t.Fatalf("unregistered health status: %v", err)
	}
	healthServer.SetServingStatus(service, healthv1.HealthCheckResponse_NOT_SERVING)
	err = CheckAuth(t.Context(), addr)
	if err == nil || !strings.Contains(err.Error(), "NOT_SERVING") {
		t.Fatalf("unhealthy service returned %v", err)
	}
	healthServer.SetServingStatus(service, healthv1.HealthCheckResponse_SERVING)
	if err := CheckAuth(t.Context(), addr); err != nil {
		t.Fatalf("ready service returned %v", err)
	}

	cancel()
	select {
	case <-stopped:
		if serveErr != nil {
			t.Fatalf("graceful shutdown: %v", serveErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Auth server did not stop after cancellation")
	}
}
