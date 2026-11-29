package app

import (
	"errors"
	"net"
	"strings"
	"testing"

	artistv1 "2026_2_Na_Vse_200/artist-microservice/api/artist/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/health"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
)

func TestArtistReadiness(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	healthServer := health.NewServer()
	healthv1.RegisterHealthServer(server, healthServer)
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	t.Cleanup(func() {
		server.Stop()
		if err := <-served; err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			t.Errorf("serve artist RPC: %v", err)
		}
	})

	addr := listener.Addr().String()
	service := artistv1.ArtistService_ServiceDesc.ServiceName
	if err := Check(t.Context(), addr); status.Code(err) != codes.NotFound {
		t.Fatalf("unregistered health status: %v", err)
	}
	healthServer.SetServingStatus(service, healthv1.HealthCheckResponse_NOT_SERVING)
	if err := Check(t.Context(), addr); err == nil || !strings.Contains(err.Error(), "NOT_SERVING") {
		t.Fatalf("unhealthy service returned %v", err)
	}
	healthServer.SetServingStatus(service, healthv1.HealthCheckResponse_SERVING)
	if err := Check(t.Context(), addr); err != nil {
		t.Fatalf("ready service returned %v", err)
	}
}
