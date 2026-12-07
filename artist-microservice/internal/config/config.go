package config

import (
	"time"

	"2026_2_Na_Vse_200/pkg/env"
)

type Config struct {
	ListenAddr      string
	MetricsAddr     string
	PostgreSQLDSN   string
	LogLevel        string
	LogFormat       string
	ShutdownTimeout time.Duration
}

func Load() (Config, error) {
	timeout, err := env.Duration("APP_SHUTDOWN_TIMEOUT", 10*time.Second)
	if err != nil {
		return Config{}, err
	}
	return Config{
		ListenAddr:      env.String("ARTIST_GRPC_ADDR", "127.0.0.1:50052"),
		MetricsAddr:     env.String("ARTIST_METRICS_ADDR", "127.0.0.1:9093"),
		PostgreSQLDSN:   env.String("POSTGRES_DSN", ""),
		LogLevel:        env.String("LOG_LEVEL", "info"),
		LogFormat:       env.String("LOG_FORMAT", "json"),
		ShutdownTimeout: timeout,
	}, nil
}
