package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/coder/websocket"

	"github.com/avdhut-thorat-17/incident-room/sim/scenario"
)

type sessionRequest struct {
	ID          string `json:"id"`
	IncidentID  string `json:"incidentId"`
	IngestURL   string `json:"ingestUrl"`
	IngestToken string `json:"ingestToken"`
	Profile     string `json:"profile"`
}

type simSession struct {
	id         string
	profile    scenario.DroneProfile
	cancel     context.CancelFunc
	mu         sync.Mutex
	stopTelem  bool
	lagMs      int64
	lowBattery bool
	conn       *websocket.Conn
	yawTarget  *scenario.LatLon
}

type simServer struct {
	logger   *slog.Logger
	secret   string
	scenario scenario.Scenario
	mu       sync.Mutex
	sessions map[string]*simSession
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	scenPath := os.Getenv("SCENARIO_PATH")
	if scenPath == "" {
		scenPath = "scenario/fire.yaml"
	}
	scen, err := scenario.Load(scenPath)
	if err != nil {
		logger.Error("failed to load scenario", "path", scenPath, "err", err)
		os.Exit(1)
	}
	addr := os.Getenv("SIM_ADDR")
	if addr == "" {
		addr = ":8090"
	}
	secret := os.Getenv("SIM_SHARED_SECRET")

	s := &simServer{
		logger:   logger,
		secret:   secret,
		scenario: scen,
		sessions: make(map[string]*simSession),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "scenario": s.scenario.Name})
	})
	mux.HandleFunc("POST /sessions", s.requireSecret(s.handleCreateSession))
	mux.HandleFunc("DELETE /sessions/{id}", s.requireSecret(s.handleDeleteSession))

	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Info("simulator listening", "addr", addr, "scenario", scen.Name, "drones", len(scen.Drones))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("sim server failed", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	s.mu.Lock()
	for _, sess := range s.sessions {
		sess.cancel()
	}
	s.mu.Unlock()
	_ = srv.Shutdown(context.Background())
}

func (s *simServer) requireSecret(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.secret == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "SIM_SHARED_SECRET not configured"})
			return
		}
		scheme, tok, ok := strings.Cut(strings.TrimSpace(r.Header.Get("Authorization")), " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") || len(tok) != len(s.secret) ||
			subtle.ConstantTimeCompare([]byte(tok), []byte(s.secret)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next(w, r)
	}
}

func (s *simServer) findProfile(id string) (scenario.DroneProfile, bool) {
	for _, p := range s.scenario.Drones {
		if p.ExternalID == id {
			return p, true
		}
	}
	return scenario.DroneProfile{}, false
}

func (s *simServer) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	var req sessionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	profile, ok := s.findProfile(req.Profile)
	if !ok {
		profile = s.scenario.Drones[0]
	}
	if req.ID == "" {
		req.ID = profile.ExternalID
	}

	ctx, cancel := context.WithCancel(context.Background())
	sess := &simSession{
		id:      req.ID,
		profile: profile,
		cancel:  cancel,
	}

	s.mu.Lock()
	if prev, exists := s.sessions[req.ID]; exists {
		prev.cancel()
	}
	s.sessions[req.ID] = sess
	s.mu.Unlock()

	go s.runSession(ctx, sess, req.IngestURL, req.IngestToken)
	writeJSON(w, http.StatusCreated, map[string]any{"id": sess.id, "profile": profile.ExternalID})
}

func (s *simServer) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	sess, ok := s.sessions[id]
	if ok {
		delete(s.sessions, id)
	}
	s.mu.Unlock()
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "session not found"})
		return
	}
	sess.cancel()
	writeJSON(w, http.StatusOK, map[string]string{"status": "stopped"})
}

func (s *simServer) runSession(ctx context.Context, sess *simSession, ingestURL, token string) {
	defer func() {
		s.mu.Lock()
		if s.sessions[sess.id] == sess {
			delete(s.sessions, sess.id)
		}
		s.mu.Unlock()
	}()

	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.Dial(ctx, ingestURL, &websocket.DialOptions{HTTPHeader: headers})
	if err != nil {
		s.logger.Error("dial ingest failed", "session", sess.id, "err", err)
		return
	}
	defer conn.CloseNow()

	sess.mu.Lock()
	sess.conn = conn
	sess.mu.Unlock()

	hello := map[string]any{
		"t":        "hello",
		"protocol": "drone-sim/1",
		"drone": map[string]string{
			"externalId": sess.profile.ExternalID,
			"name":       sess.profile.Name,
		},
		"fields": sess.profile.Descriptors,
		"video":  map[string]bool{"available": true},
	}
	if err := writeWS(ctx, conn, hello); err != nil {
		return
	}

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	start := time.Now()
	fired := make(map[int]bool)
	var lowBattSent bool
	const metersPerDegLat = 111_320.0
	center := s.scenario.SiteCenter
	cosLat := math.Cos(center.Lat * math.Pi / 180)

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			elapsed := now.Sub(start)

			// Fire scripted scenario events assigned to this drone.
			for i, ev := range s.scenario.Events {
				if fired[i] || ev.DroneID != sess.profile.ExternalID {
					continue
				}
				if int(elapsed.Seconds()) >= ev.AtSeconds {
					fired[i] = true
					_ = writeWS(ctx, conn, map[string]any{
						"t":    "event",
						"kind": ev.Kind,
						"data": ev.Data,
					})
				}
			}

			sess.mu.Lock()
			stopTelem := sess.stopTelem
			lagMs := sess.lagMs
			forceLow := sess.lowBattery
			target := sess.yawTarget
			sess.mu.Unlock()
			if stopTelem {
				continue
			}

			angleDeg := elapsed.Seconds() * sess.profile.SpeedDegPerSec
			angleRad := angleDeg * math.Pi / 180
			dNorth := sess.profile.OrbitRadiusM * math.Cos(angleRad)
			dEast := sess.profile.OrbitRadiusM * math.Sin(angleRad)
			lat := center.Lat + dNorth/metersPerDegLat
			lon := center.Lon + dEast/(metersPerDegLat*cosLat)

			yawDeg := math.Mod(math.Atan2(center.Lon-lon, center.Lat-lat)*180/math.Pi+360, 360)
			if target != nil {
				yawDeg = math.Mod(math.Atan2(target.Lon-lon, target.Lat-lat)*180/math.Pi+360, 360)
			}

			batt := sess.profile.BatteryStartPct - elapsed.Minutes()*sess.profile.BatteryDrainPerMin
			if forceLow {
				batt = 14
			}
			if batt < 0 {
				batt = 0
			}
			if batt <= 20 && !lowBattSent {
				lowBattSent = true
				eta := 90
				_ = writeWS(ctx, conn, map[string]any{
					"t":          "warning",
					"code":       "LOW_BATTERY",
					"severity":   "critical",
					"active":     true,
					"etaSeconds": eta,
					"message":    "Returning to dock soon",
				})
			}

			// Copy dynamic fields so YAML changes propagate with zero code changes (FR-3.3).
			fields := make(map[string]any, len(sess.profile.Fields))
			for k, v := range sess.profile.Fields {
				fields[k] = v
			}

			frame := map[string]any{
				"t":     "telemetry",
				"ageMs": 40 + lagMs,
				"core": map[string]any{
					"position":    map[string]float64{"lat": lat, "lon": lon, "altAglM": sess.profile.AltAglM},
					"attitude":    map[string]float64{"headingDeg": math.Mod(angleDeg+90, 360)},
					"camera":      map[string]any{"pitchDeg": sess.profile.PitchDeg, "yawDeg": yawDeg, "hfovDeg": sess.profile.HfovDeg, "vfovDeg": sess.profile.VfovDeg, "mode": sess.profile.CameraMode},
					"battery":     map[string]float64{"pct": math.Round(batt*10) / 10},
					"flightState": "orbiting",
				},
				"fields": fields,
			}
			if err := writeWS(ctx, conn, frame); err != nil {
				return
			}
		}
	}
}

func writeWS(ctx context.Context, conn *websocket.Conn, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	wCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return conn.Write(wCtx, websocket.MessageText, raw)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
