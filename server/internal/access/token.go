package access

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	// CookiePrefix prefixes per-incident session cookies (ir_s_<incidentId>).
	CookiePrefix = "ir_s_"
	// CookiePath ensures /api/v1/join receives an existing session cookie for rejoin.
	CookiePath = "/api/v1"
)

// NewUUIDv7 generates a time-ordered UUIDv7 identifier.
func NewUUIDv7() (uuid.UUID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("generate uuidv7: %w", err)
	}
	return id, nil
}

// ToPGUUID converts a uuid.UUID to pgtype.UUID.
func ToPGUUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

// GenerateToken returns a 256-bit cryptographically random base64url token and its SHA-256 hash.
// Only the hash is stored in the database; tokens are never logged.
func GenerateToken() (raw string, hash []byte, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", nil, fmt.Errorf("read random bytes: %w", err)
	}
	raw = base64.RawURLEncoding.EncodeToString(buf)
	hash = HashToken(raw)
	return raw, hash, nil
}

// HashToken computes SHA-256 over a raw token string.
func HashToken(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

// CookieName returns the scoped session cookie name for an incident.
func CookieName(incidentID uuid.UUID) string {
	return CookiePrefix + incidentID.String()
}

// SetSessionCookie writes the opaque session cookie scoped to /api/v1.
func SetSessionCookie(w http.ResponseWriter, incidentID uuid.UUID, token string, expiresAt time.Time, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName(incidentID),
		Value:    token,
		Path:     CookiePath,
		Expires:  expiresAt.UTC(),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearSessionCookie expires the scoped session cookie immediately.
func ClearSessionCookie(w http.ResponseWriter, incidentID uuid.UUID, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName(incidentID),
		Value:    "",
		Path:     CookiePath,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// ExtractBearerToken reads a Bearer token from the Authorization header.
func ExtractBearerToken(r *http.Request) (string, bool) {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if auth == "" {
		return "", false
	}
	scheme, token, ok := strings.Cut(auth, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return "", false
	}
	return token, true
}

// OperatorKeyValid performs a constant-time check against the configured operator key.
func OperatorKeyValid(provided, expected string) bool {
	if expected == "" || provided == "" {
		return false
	}
	if len(provided) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1
}
