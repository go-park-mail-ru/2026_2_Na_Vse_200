package config

import (
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {

	t.Setenv("APP_ADDR", "")
	t.Setenv("APP_ALLOWED_ORIGIN", "")
	t.Setenv("APP_COOKIE_SECURE", "")
	t.Setenv("APP_SESSION_TTL", "")
	t.Setenv("APP_SHUTDOWN_TIMEOUT", "")
	t.Setenv("MUSIC_API_POOL_ACQUIRE_TIMEOUT", "")
	t.Setenv("POSTGRES_DSN", "")
	t.Setenv("MEDIA_ROOT", "")
	t.Setenv("LOG_LEVEL", "")
	t.Setenv("LOG_FORMAT", " ")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: неожиданная ошибка: %v", err)
	}

	if cfg.Addr != ":8080" {
		t.Errorf("Addr = %q, ожидался %q", cfg.Addr, ":8080")
	}
	if cfg.LogLevel != "info" || cfg.LogFormat != "json" {
		t.Errorf("настройки логирования = %q/%q, ожидалось info/json", cfg.LogLevel, cfg.LogFormat)
	}

	if cfg.MediaRoot != "data/media" {
		t.Errorf("MediaRoot = %q, ожидался %q", cfg.MediaRoot, "data/media")
	}

	if cfg.SessionTTL != 24*time.Hour {
		t.Errorf("SessionTTL = %v, ожидалось %v", cfg.SessionTTL, 24*time.Hour)
	}

	if cfg.ShutdownTimeout != 10*time.Second {
		t.Errorf("ShutdownTimeout = %v, ожидалось %v", cfg.ShutdownTimeout, 10*time.Second)
	}
	if cfg.PoolAcquireTimeout != 250*time.Millisecond {
		t.Errorf("PoolAcquireTimeout = %v, ожидалось 250ms", cfg.PoolAcquireTimeout)
	}

	if cfg.CookieSecure {
		t.Error("CookieSecure = true, локально по http:// браузер такую cookie не примет")
	}

	if cfg.AllowedOrigin != "" {
		t.Errorf("AllowedOrigin = %q, ожидалась пустая строка (CORS выключен)", cfg.AllowedOrigin)
	}
}

func TestLoadFromEnv(t *testing.T) {
	t.Setenv("LOG_LEVEL", " debug ")
	t.Setenv("LOG_FORMAT", "console")
	t.Setenv("APP_ADDR", ":9000")
	t.Setenv("APP_ALLOWED_ORIGIN", "http://localhost:3000")
	t.Setenv("APP_COOKIE_SECURE", "true")
	t.Setenv("APP_SESSION_TTL", "1h30m")
	t.Setenv("APP_SHUTDOWN_TIMEOUT", "5s")
	t.Setenv("MUSIC_API_POOL_ACQUIRE_TIMEOUT", "400ms")
	t.Setenv("POSTGRES_DSN", "postgres://user:pass@localhost:5432/navse200")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: неожиданная ошибка: %v", err)
	}

	if cfg.Addr != ":9000" {
		t.Errorf("Addr = %q, ожидался %q", cfg.Addr, ":9000")
	}
	if cfg.LogLevel != "debug" || cfg.LogFormat != "console" {
		t.Errorf("настройки логирования = %q/%q, ожидалось debug/console", cfg.LogLevel, cfg.LogFormat)
	}

	if !cfg.CookieSecure {
		t.Error("CookieSecure = false, ожидалось true")
	}

	if cfg.SessionTTL != 90*time.Minute {
		t.Errorf("SessionTTL = %v, ожидалось %v", cfg.SessionTTL, 90*time.Minute)
	}

	if cfg.ShutdownTimeout != 5*time.Second {
		t.Errorf("ShutdownTimeout = %v, ожидалось %v", cfg.ShutdownTimeout, 5*time.Second)
	}
	if cfg.PoolAcquireTimeout != 400*time.Millisecond {
		t.Errorf("PoolAcquireTimeout = %v, ожидалось 400ms", cfg.PoolAcquireTimeout)
	}

	if cfg.PostgreSQLDSN == "" {
		t.Error("PostgreSQLDSN пуст, ожидалась строка подключения из окружения")
	}

	if cfg.AllowedOrigin != "http://localhost:3000" {
		t.Errorf("AllowedOrigin = %q, ожидался %q", cfg.AllowedOrigin, "http://localhost:3000")
	}
}

func TestLoadInvalidValues(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
	}{
		{name: "срок сессии не разбирается", key: "APP_SESSION_TTL", value: "сутки"},
		{name: "срок сессии отрицательный", key: "APP_SESSION_TTL", value: "-1h"},
		{name: "таймаут остановки не разбирается", key: "APP_SHUTDOWN_TIMEOUT", value: "быстро"},
		{name: "нулевой таймаут пула", key: "MUSIC_API_POOL_ACQUIRE_TIMEOUT", value: "0s"},
		{name: "флаг cookie не разбирается", key: "APP_COOKIE_SECURE", value: "ага"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(tt.key, tt.value)

			if _, err := Load(); err == nil {
				t.Errorf("Load с %s=%q: ошибки нет, а ожидалась", tt.key, tt.value)
			}
		})
	}
}

func TestLoadCrossOriginAllowsInsecureHTTP(t *testing.T) {
	t.Setenv("APP_ALLOWED_ORIGIN", "http://localhost:3000")
	t.Setenv("APP_COOKIE_SECURE", "false")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.AllowedOrigin != "http://localhost:3000" {
		t.Errorf("AllowedOrigin = %q", cfg.AllowedOrigin)
	}
	if cfg.CookieSecure {
		t.Error("CookieSecure = true, для HTTP-стенда ожидался false")
	}
}
