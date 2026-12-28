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
	OperatorKey     string
	PublicBaseURL   string
	IngestWSURL     string
	SimURL           string
	SimSecret        string
	LiveKitURL       string
	LiveKitPublicURL string
	LiveKitAPIKey    string
	LiveKitAPISecret string
	MediaDir         string
	CookieSecure     bool
	SessionTTL      time.Duration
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

	sessionHours, err := strconv.Atoi(envOrDefault("SESSION_TTL_HOURS", "24"))
	if err != nil || sessionHours <= 0 {
		return Config{}, fmt.Errorf("invalid SESSION_TTL_HOURS: must be a positive integer")
	}

	cookieSecure := true
	if raw := strings.TrimSpace(os.Getenv("COOKIE_SECURE")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("invalid COOKIE_SECURE: %w", err)
		}
		cookieSecure = parsed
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
		DatabaseURL:     strings.TrimSpace(os.Getenv("DATABASE_URL")),
		OperatorKey:     strings.TrimSpace(os.Getenv("OPERATOR_KEY")),
		PublicBaseURL:   strings.TrimRight(envOrDefault("PUBLIC_BASE_URL", "http://localhost:5173"), "/"),
		IngestWSURL:     strings.TrimRight(envOrDefault("INGEST_WS_URL", "ws://localhost:8080/api/v1/ingest"), "/"),
		SimURL:           strings.TrimRight(strings.TrimSpace(os.Getenv("SIM_URL")), "/"),
		SimSecret:        strings.TrimSpace(os.Getenv("SIM_SHARED_SECRET")),
		LiveKitURL:       strings.TrimRight(strings.TrimSpace(os.Getenv("LIVEKIT_URL")), "/"),
		LiveKitPublicURL: strings.TrimRight(envOrDefault("LIVEKIT_PUBLIC_URL", os.Getenv("LIVEKIT_URL")), "/"),
		LiveKitAPIKey:    strings.TrimSpace(os.Getenv("LIVEKIT_API_KEY")),
		LiveKitAPISecret: strings.TrimSpace(os.Getenv("LIVEKIT_API_SECRET")),
		MediaDir:         envOrDefault("MEDIA_DIR", "./data/media"),
		CookieSecure:     cookieSecure,
		SessionTTL:      time.Duration(sessionHours) * time.Hour,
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
