package media

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/livekit/protocol/auth"
	"github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
)

const (
	// TokenTTL is strictly 10 minutes per §6.10.
	TokenTTL = 10 * time.Minute
)

// RoomName returns the deterministic LiveKit room name for an incident.
func RoomName(incidentID uuid.UUID) string {
	return "incident-" + incidentID.String()
}

// LiveKitOptions configures LiveKit room administration and token minting.
type LiveKitOptions struct {
	URL       string // internal URL for RoomServiceClient (e.g. http://localhost:7880)
	PublicURL string // client-facing WS URL (e.g. ws://localhost:7880 or wss://host/livekit)
	APIKey    string
	APISecret string
	Logger    *slog.Logger
}

// LiveKit manages per-incident rooms and mints least-privilege access tokens (§6.10).
type LiveKit struct {
	url       string
	publicURL string
	apiKey    string
	apiSecret string
	logger    *slog.Logger
	rooms     *lksdk.RoomServiceClient
}

// NewLiveKit constructs a LiveKit service wrapper.
func NewLiveKit(opts LiveKitOptions) *LiveKit {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	pub := opts.PublicURL
	if pub == "" {
		pub = opts.URL
	}
	var rooms *lksdk.RoomServiceClient
	if opts.URL != "" && opts.APIKey != "" && opts.APISecret != "" {
		rooms = lksdk.NewRoomServiceClient(opts.URL, opts.APIKey, opts.APISecret)
	}
	return &LiveKit{
		url:       opts.URL,
		publicURL: pub,
		apiKey:    opts.APIKey,
		apiSecret: opts.APISecret,
		logger:    logger,
		rooms:     rooms,
	}
}

// Configured reports whether LiveKit credentials are present.
func (lk *LiveKit) Configured() bool {
	return lk != nil && lk.apiKey != "" && lk.apiSecret != ""
}

// EnsureRoom explicitly creates the incident's LiveKit room (required because auto_create: false).
func (lk *LiveKit) EnsureRoom(ctx context.Context, incidentID uuid.UUID) error {
	if lk.rooms == nil {
		return nil
	}
	_, err := lk.rooms.CreateRoom(ctx, &livekit.CreateRoomRequest{
		Name:         RoomName(incidentID),
		EmptyTimeout: 300,
	})
	return err
}

// DeleteRoom deletes the incident's LiveKit room during close (§6.14).
func (lk *LiveKit) DeleteRoom(ctx context.Context, incidentID uuid.UUID) error {
	if lk.rooms == nil {
		return nil
	}
	_, err := lk.rooms.DeleteRoom(ctx, &livekit.DeleteRoomRequest{
		Room: RoomName(incidentID),
	})
	return err
}

// MintParticipantToken builds a 10-minute JWT scoped strictly to one incident room (§6.10).
// Subscribe for all; publish camera/mic only for owner, operator, responder; NO data publishing.
func (lk *LiveKit) MintParticipantToken(incidentID, participantID uuid.UUID, callsign string, role access.Role) (string, time.Time, error) {
	if !lk.Configured() {
		return "", time.Time{}, fmt.Errorf("livekit credentials not configured")
	}
	canPublish := role == access.RoleOwner || role == access.RoleOperator || role == access.RoleResponder
	canSub := true
	canData := false

	grant := &auth.VideoGrant{
		RoomJoin:       true,
		Room:           RoomName(incidentID),
		CanSubscribe:   &canSub,
		CanPublish:     &canPublish,
		CanPublishData: &canData,
	}
	if canPublish {
		grant.CanPublishSources = []string{
			livekit.TrackSource_CAMERA.String(),
			livekit.TrackSource_MICROPHONE.String(),
		}
	}

	expiresAt := time.Now().UTC().Add(TokenTTL)
	at := auth.NewAccessToken(lk.apiKey, lk.apiSecret)
	at.SetVideoGrant(grant).
		SetIdentity("p:" + participantID.String()).
		SetName(callsign).
		SetValidFor(TokenTTL)

	jwt, err := at.ToJWT()
	if err != nil {
		return "", time.Time{}, err
	}
	return jwt, expiresAt, nil
}

// MintDronePublishToken builds a publish-only token for one simulated drone in one room (§6.9).
func (lk *LiveKit) MintDronePublishToken(incidentID uuid.UUID, externalID string) (string, error) {
	if !lk.Configured() {
		return "", fmt.Errorf("livekit credentials not configured")
	}
	canPub := true
	canSub := false
	canData := false
	grant := &auth.VideoGrant{
		RoomJoin:          true,
		Room:              RoomName(incidentID),
		CanPublish:        &canPub,
		CanSubscribe:      &canSub,
		CanPublishData:    &canData,
		CanPublishSources: []string{livekit.TrackSource_CAMERA.String()},
	}
	at := auth.NewAccessToken(lk.apiKey, lk.apiSecret)
	at.SetVideoGrant(grant).
		SetIdentity("drone:" + externalID).
		SetName(externalID).
		SetValidFor(2 * time.Hour)
	return at.ToJWT()
}

// ServeMediaToken handles POST /api/v1/incidents/{incidentId}/media-token (active member only).
func (lk *LiveKit) ServeMediaToken(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"error": map[string]string{"code": "unauthorized", "message": "Valid session required."},
		})
		return
	}
	if !lk.Configured() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": map[string]string{"code": "video_unavailable", "message": "LiveKit is not configured."},
		})
		return
	}

	if err := lk.EnsureRoom(r.Context(), sess.IncidentID); err != nil {
		lk.logger.Warn("ensure livekit room failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": map[string]string{"code": "video_unavailable", "message": "Video service temporarily unavailable."},
		})
		return
	}

	token, expiresAt, err := lk.MintParticipantToken(sess.IncidentID, sess.ParticipantID, sess.Callsign, sess.Role)
	if err != nil {
		lk.logger.Error("mint media token failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{
			"error": map[string]string{"code": "internal_error", "message": "Could not issue video token."},
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"url":       lk.publicURL,
		"room":      RoomName(sess.IncidentID),
		"token":     token,
		"expiresAt": expiresAt,
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
