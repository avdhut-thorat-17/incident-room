package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds runtime configuration loaded from environment variables.
type Config struct {
	Addr            string
	LogLevel        slog.Level
	DatabaseURL     string
	ShutdownTimeout time.Duration
	AllowedOrigins  []string
}

// Load reads configuration from environment variables with safe defaults for local development.
func Load() (Config, error) {
	port := envOrDefault("PORT", "8080")
	addr := envOrDefault("ADDR", ":"+port)

	level, err := parseLogLevel(envOrDefault("LOG_LEVEL", "info"))
	if err != nil {
		return Config{}, fmt.Errorf("invalid LOG_LEVEL: %w", err)
	}

	shutdownSecs, err := strconv.Atoi(envOrDefault("SHUTDOWN_TIMEOUT_SECONDS", "10"))
	if err != nil || shutdownSecs <= 0 {
		return Config{}, fmt.Errorf("invalid SHUTDOWN_TIMEOUT_SECONDS: must be a positive integer")
	}

	var origins []string
	if raw := strings.TrimSpace(os.Getenv("ALLOWED_ORIGINS")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if o := strings.TrimSpace(part); o != "" {
				origins = append(origins, o)
			}
		}
	}

	return Config{
		Addr:            addr,
		LogLevel:        level,
		DatabaseURL:     os.Getenv("DATABASE_URL"),
		ShutdownTimeout: time.Duration(shutdownSecs) * time.Second,
		AllowedOrigins:  origins,
	}, nil
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func parseLogLevel(s string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("unknown level %q", s)
	}
}
