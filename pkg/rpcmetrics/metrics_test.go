package rpcmetrics

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"2026_2_Na_Vse_200/pkg/logger"
	"github.com/rs/zerolog"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestClientRecordsCallAndPassesRequestID(t *testing.T) {
	metrics := New("artist")
	ctx := logger.WithRequestID(context.Background(), "aaaaaaaa-0000-4000-8000-000000000001")

	err := metrics.Client(ctx, "/artist.v1.ArtistService/GetArtistPage", nil, nil, nil,
		func(ctx context.Context, _ string, _, _ any, _ *grpc.ClientConn, _ ...grpc.CallOption) error {
			values, ok := metadata.FromOutgoingContext(ctx)
			ids := values.Get(requestIDKey)
			if !ok {
				t.Fatal("metadata не переданы")
			}
			if len(ids) != 1 || ids[0] != "aaaaaaaa-0000-4000-8000-000000000001" {
				t.Fatalf("request ID не передан в metadata: %v", ids)
			}
			return status.Error(codes.NotFound, "artist not found")
		},
	)
	if status.Code(err) != codes.NotFound {
		t.Fatalf("код ошибки = %s, ожидался %s", status.Code(err), codes.NotFound)
	}

	body := metricsText(t, metrics)
	if !strings.Contains(body, `grpc_requests_total{code="NotFound",method="/artist.v1.ArtistService/GetArtistPage",service="artist"} 1`) {
		t.Errorf("счётчик вызова не найден:\n%s", body)
	}
}

func TestServerRecordsCallAndReceivesRequestID(t *testing.T) {
	metrics := New("auth")
	requestID := "bbbbbbbb-0000-4000-8000-000000000002"
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(requestIDKey, requestID))

	_, err := metrics.Server(zerolog.Nop())(ctx, nil, &grpc.UnaryServerInfo{FullMethod: "/auth.v1.AuthService/SessionByID"},
		func(ctx context.Context, _ any) (any, error) {
			if got := logger.RequestID(ctx); got != requestID {
				t.Errorf("request ID = %q, ожидался %q", got, requestID)
			}
			return nil, nil
		},
	)
	if err != nil {
		t.Fatalf("Server: %v", err)
	}

	request := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	response := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("HTTP %d: %s", response.Code, response.Body)
	}
	if !strings.Contains(response.Body.String(), `grpc_requests_total{code="OK",method="/auth.v1.AuthService/SessionByID",service="auth"} 1`) {
		t.Errorf("счётчик серверного вызова не найден:\n%s", response.Body)
	}
}

func metricsText(t *testing.T, metrics *Metrics) string {
	t.Helper()
	response := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("HTTP %d: %s", response.Code, response.Body)
	}
	body, err := io.ReadAll(response.Result().Body)
	if err != nil {
		t.Fatalf("прочитать метрики: %v", err)
	}
	return string(body)
}
