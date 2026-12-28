package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/coder/websocket"
)

type botSpec struct {
	name       string
	org        string
	startLat   float64
	startLon   float64
	stationary bool
	goSilent   bool
}

var defaultBots = []botSpec{
	{name: "Crew Alpha", org: "Fire", startLat: 18.52105, startLon: 73.85650},
	{name: "Unit Bravo", org: "Police", startLat: 18.51975, startLon: 73.85515},
	{name: "Search Charlie", org: "Medical", startLat: 18.52040, startLon: 73.85760, stationary: true},
	{name: "Utility Delta", org: "Gas", startLat: 18.52120, startLon: 73.85620, goSilent: true},
}

func main() {
	link := flag.String("invite", os.Getenv("INVITE_LINK"), "Invite fragment link (https://host/j#<token>)")
	flag.Parse()

	if *link == "" {
		fmt.Fprintln(os.Stderr, "Usage: bots -invite https://localhost:5173/j#<token>")
		os.Exit(1)
	}
	parsed, err := url.Parse(*link)
	if err != nil || parsed.Fragment == "" {
		fmt.Fprintln(os.Stderr, "Invite link must include #<token> fragment")
		os.Exit(1)
	}
	baseURL := parsed.Scheme + "://" + parsed.Host
	token := parsed.Fragment

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var wg sync.WaitGroup
	for i, spec := range defaultBots {
		wg.Add(1)
		go func(idx int, b botSpec) {
			defer wg.Done()
			runBot(ctx, logger, baseURL, token, idx, b)
		}(i, spec)
	}
	wg.Wait()
}

func runBot(ctx context.Context, logger *slog.Logger, baseURL, token string, idx int, b botSpec) {
	jar, _ := cookiejar.New(nil)
	httpClient := &http.Client{Jar: jar, Timeout: 10 * time.Second}

	body, _ := json.Marshal(map[string]string{"token": token, "name": b.name, "org": b.org})
	resp, err := httpClient.Post(baseURL+"/api/v1/join", "application/json", bytes.NewReader(body))
	if err != nil {
		logger.Error("bot join failed", "bot", b.name, "err", err)
		return
	}
	defer resp.Body.Close()

	var joined struct {
		Incident struct {
			ID string `json:"id"`
		} `json:"incident"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&joined); err != nil || joined.Incident.ID == "" {
		logger.Error("bot join decode failed", "bot", b.name, "status", resp.StatusCode)
		return
	}

	wsScheme := "ws"
	if strings.HasPrefix(baseURL, "https://") {
		wsScheme = "wss"
	}
	wsURL := wsScheme + "://" + strings.TrimPrefix(strings.TrimPrefix(baseURL, "https://"), "http://") + "/api/v1/incidents/" + joined.Incident.ID + "/ws"

	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPClient: httpClient})
	if err != nil {
		logger.Error("bot ws dial failed", "bot", b.name, "err", err)
		return
	}
	defer conn.CloseNow()

	hello, _ := json.Marshal(map[string]any{"t": "hello", "v": 1, "lastSeq": 0})
	_ = conn.Write(ctx, websocket.MessageText, hello)
	logger.Info("bot connected", "bot", b.name, "stationary", b.stationary, "goSilent", b.goSilent)

	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	start := time.Now()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			elapsed := now.Sub(start).Seconds()
			if b.goSilent && elapsed >= 20 {
				// Stay connected briefly or drop silently to trigger the Silent alert.
				return
			}
			lat, lon := b.startLat, b.startLon
			if b.stationary {
				lat += 0.00001 * math.Sin(elapsed/10)
				lon += 0.00001 * math.Cos(elapsed/10)
			} else {
				lat += 0.00025 * math.Sin(elapsed/15+float64(idx))
				lon += 0.00025 * math.Cos(elapsed/15+float64(idx))
			}

			frame, _ := json.Marshal(map[string]any{
				"t":         "position",
				"lat":       lat,
				"lon":       lon,
				"accuracyM": 6,
				"fixAgeMs":  150,
				"source":    "gps",
			})
			_ = conn.Write(ctx, websocket.MessageText, frame)
		}
	}
}
