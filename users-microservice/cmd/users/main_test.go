package main

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	usersv1 "2026_2_Na_Vse_200/users-microservice/api/users/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/health"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
)

func TestUsersReadinessAndShutdown(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	healthServer := health.NewServer()
	healthv1.RegisterHealthServer(server, healthServer)

	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	var serveErr error
	go func() {
		defer close(stopped)
		serveErr = serve(ctx, server, healthServer, listener, time.Second)
	}()
	t.Cleanup(func() {
		cancel()
		server.Stop()
		<-stopped
	})

	addr := listener.Addr().String()
	service := usersv1.UsersService_ServiceDesc.ServiceName
	t.Run("unknown service status", func(t *testing.T) {
		if err := checkHealth(t.Context(), addr); status.Code(err) != codes.NotFound {
			t.Fatalf("unregistered status: %v", err)
		}
	})
	t.Run("service not ready", func(t *testing.T) {
		healthServer.SetServingStatus(service, healthv1.HealthCheckResponse_NOT_SERVING)
		err := checkHealth(t.Context(), addr)
		if err == nil || !strings.Contains(err.Error(), "NOT_SERVING") {
			t.Fatalf("unhealthy service returned %v", err)
		}
	})
	t.Run("service ready", func(t *testing.T) {
		healthServer.SetServingStatus(service, healthv1.HealthCheckResponse_SERVING)
		if err := run(t.Context(), []string{"-check", addr}); err != nil {
			t.Fatalf("users -check: %v", err)
		}
	})

	cancel()
	select {
	case <-stopped:
		if serveErr != nil {
			t.Fatalf("Users graceful shutdown failed: %v", serveErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Users server did not stop after cancellation")
	}
}

func TestUsersRejectsInvalidArguments(t *testing.T) {
	err := run(t.Context(), []string{"-check"})
	if err == nil || !strings.Contains(err.Error(), "usage: users") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestUsersRejectsInvalidConfiguration(t *testing.T) {
	tests := []struct {
		giveVariable string
		giveValue    string
		wantMessage  string
	}{
		{
			giveVariable: "APP_SHUTDOWN_TIMEOUT",
			giveValue:    "invalid",
			wantMessage:  "APP_SHUTDOWN_TIMEOUT",
		},
		{
			giveVariable: "LOG_FORMAT",
			giveValue:    "invalid",
			wantMessage:  "неизвестный формат логирования",
		},
		{
			giveVariable: "POSTGRES_DSN",
			giveValue:    "",
			wantMessage:  "POSTGRES_DSN",
		},
	}
	for _, tt := range tests {
		t.Run(tt.giveVariable, func(t *testing.T) {
			t.Setenv("APP_SHUTDOWN_TIMEOUT", "1s")
			t.Setenv("LOG_LEVEL", "info")
			t.Setenv("LOG_FORMAT", "json")
			t.Setenv("POSTGRES_DSN", "")
			t.Setenv(tt.giveVariable, tt.giveValue)
			if err := run(t.Context(), nil); err == nil ||
				!strings.Contains(err.Error(), tt.wantMessage) {
				t.Fatalf("error = %v, want message containing %q", err, tt.wantMessage)
			}
		})
	}
}
