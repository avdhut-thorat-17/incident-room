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
	ID           string `json:"id"`
	IncidentID   string `json:"incidentId"`
	IngestURL    string `json:"ingestUrl"`
	IngestToken  string `json:"ingestToken"`
	LiveKitURL   string `json:"livekitUrl"`
	LiveKitToken string `json:"livekitToken"`
	VideoPath    string `json:"videoPath"`
	Profile      string `json:"profile"`
}

type simSession struct {
	id         string
	profile    scenario.DroneProfile
	cancel     context.CancelFunc
	mu         sync.Mutex
	stopTelem   bool
	freezeVideo bool
	lagMs       int64
	lowBattery  bool
	conn        *websocket.Conn
	yawTarget   *scenario.LatLon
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
	mux.HandleFunc("GET /", s.handleConsole)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "scenario": s.scenario.Name})
	})
	mux.HandleFunc("GET /sessions", s.requireSecret(s.handleListSessions))
	mux.HandleFunc("POST /sessions", s.requireSecret(s.handleCreateSession))
	mux.HandleFunc("POST /sessions/{id}/fault", s.requireSecret(s.handleFault))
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
	if req.LiveKitURL != "" && req.LiveKitToken != "" {
		vp := req.VideoPath
		if vp == "" {
			vp = "media/" + profile.ExternalID + ".h264"
		}
		go s.publishVideo(ctx, sess, req.LiveKitURL, req.LiveKitToken, vp)
	}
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

func (s *simServer) handleListSessions(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	out := make([]map[string]any, 0, len(s.sessions))
	for _, sess := range s.sessions {
		sess.mu.Lock()
		out = append(out, map[string]any{
			"id":          sess.id,
			"profile":     sess.profile.ExternalID,
			"stopTelem":   sess.stopTelem,
			"freezeVideo": sess.freezeVideo,
			"lagMs":       sess.lagMs,
			"lowBattery":  sess.lowBattery,
		})
		sess.mu.Unlock()
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"sessions": out})
}

type faultRequest struct {
	Fault string   `json:"fault"`
	LagMs int64    `json:"lagMs"`
	Lat   *float64 `json:"lat"`
	Lon   *float64 `json:"lon"`
}

func (s *simServer) handleFault(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	sess, ok := s.sessions[id]
	s.mu.Unlock()
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "session not found"})
		return
	}

	var req faultRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}

	sess.mu.Lock()
	conn := sess.conn
	switch req.Fault {
	case "freeze_video":
		sess.freezeVideo = !sess.freezeVideo
	case "stop_telemetry":
		sess.stopTelem = true
	case "resume_telemetry":
		sess.stopTelem = false
		sess.lagMs = 0
	case "lag_telemetry":
		if req.LagMs <= 0 {
			req.LagMs = 12_000
		}
		sess.lagMs = req.LagMs
	case "low_battery":
		sess.lowBattery = true
	case "disconnect":
		sess.mu.Unlock()
		sess.cancel()
		writeJSON(w, http.StatusOK, map[string]string{"status": "disconnected"})
		return
	case "point_camera":
		if req.Lat != nil && req.Lon != nil {
			sess.yawTarget = &scenario.LatLon{Lat: *req.Lat, Lon: *req.Lon}
		}
	case "spot_person":
		sess.mu.Unlock()
		if conn != nil {
			_ = writeWS(r.Context(), conn, map[string]any{
				"t":    "event",
				"kind": "person_detected",
				"data": map[string]any{"lat": 18.52070, "lon": 73.85665, "locationLabel": "Warehouse A Roof", "confidence": 0.88},
			})
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "emitted"})
		return
	case "tank_failure":
		sess.mu.Unlock()
		if conn != nil {
			_ = writeWS(r.Context(), conn, map[string]any{
				"t":    "event",
				"kind": "tank_failure",
				"data": map[string]any{"lat": 18.52122, "lon": 73.85628, "locationLabel": "Tank 3", "severity": "critical"},
			})
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "emitted"})
		return
	default:
		sess.mu.Unlock()
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown fault"})
		return
	}
	sess.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"status": "applied", "fault": req.Fault})
}

func (s *simServer) handleConsole(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Incident Room Sim Console</title></head>
<body style="font-family:system-ui;background:#0a0a0a;color:#f5f5f5;padding:24px;max-width:640px">
<h1>Drone Simulator Console (stands in for Cockpit)</h1>
<p style="color:#a3a3a3">Not part of the product. Use Bearer token with <code>POST /sessions/{id}/fault</code>.</p>
<p>Available faults: <code>freeze_video</code>, <code>stop_telemetry</code>, <code>resume_telemetry</code>, <code>lag_telemetry</code>, <code>low_battery</code>, <code>disconnect</code>, <code>spot_person</code>, <code>tank_failure</code>, <code>point_camera</code>.</p>
</body></html>`))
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
