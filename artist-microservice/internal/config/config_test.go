package config

import (
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("APP_SHUTDOWN_TIMEOUT", "")
	t.Setenv("ARTIST_GRPC_ADDR", "")
	t.Setenv("ARTIST_METRICS_ADDR", "")
	t.Setenv("POSTGRES_DSN", "")
	t.Setenv("LOG_LEVEL", "")
	t.Setenv("LOG_FORMAT", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ListenAddr != "127.0.0.1:50052" || cfg.MetricsAddr != "127.0.0.1:9093" ||
		cfg.LogLevel != "info" || cfg.LogFormat != "json" || cfg.ShutdownTimeout != 10*time.Second {
		t.Errorf("неверные настройки по умолчанию: %+v", cfg)
	}
}

func TestLoadInvalidShutdownTimeout(t *testing.T) {
	t.Setenv("APP_SHUTDOWN_TIMEOUT", "later")
	if _, err := Load(); err == nil {
		t.Error("Load не вернул ошибку для некорректного таймаута")
	}
}
