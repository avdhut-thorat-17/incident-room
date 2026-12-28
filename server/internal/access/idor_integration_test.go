package access_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
)

func joinWithRole(t *testing.T, env *testEnv, incID uuid.UUID, ownerCookie *http.Cookie, role, name, org string) (*http.Cookie, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"role": role})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incID.String()+"/invites", bytes.NewReader(body))
	req.AddCookie(ownerCookie)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create %s invite status = %d, body = %s", role, rec.Code, rec.Body.String())
	}
	var inv struct {
		Link string `json:"link"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &inv); err != nil {
		t.Fatalf("decode invite: %v", err)
	}
	token := strings.TrimPrefix(inv.Link, "https://room.example/j#")

	joinBody, _ := json.Marshal(map[string]string{"token": token, "name": name, "org": org})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/join", bytes.NewReader(joinBody))
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("join %s status = %d, body = %s", role, rec.Code, rec.Body.String())
	}
	var joined struct {
		Participant struct {
			ID string `json:"id"`
		} `json:"participant"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &joined); err != nil {
		t.Fatalf("decode join: %v", err)
	}
	return rec.Result().Cookies()[0], joined.Participant.ID
}

func TestTwoIncidentIDORAndRoleEnforcement(t *testing.T) {
	env := setupTestEnv(t)
	incA, ownerA := createIncidentAsOperator(t, env, "Incident A")
	incB, ownerB := createIncidentAsOperator(t, env, "Incident B")

	// Outsider isolation: no GET /api/v1/incidents endpoint exists.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/incidents", nil)
	req.AddCookie(ownerA)
	env.router.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("GET /api/v1/incidents must not exist for outsiders, got 200")
	}

	// Owner A cookie presented as-is to Incident B route -> 401.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/incidents/"+incB.String()+"/invites", nil)
	req.AddCookie(ownerA)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("cross-incident cookie status = %d, want 401", rec.Code)
	}

	// Owner A's token stuffed inside Incident B's cookie name -> 401 (defence in depth).
	spoofed := &http.Cookie{
		Name:  access.CookieName(incB),
		Value: ownerA.Value,
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/incidents/"+incB.String()+"/invites", nil)
	req.AddCookie(spoofed)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("spoofed cookie name status = %d, want 401", rec.Code)
	}

	// Non-owner roles on Incident A cannot manage invites -> 403.
	for _, role := range []string{"operator", "responder", "observer"} {
		cookie, _ := joinWithRole(t, env, incA, ownerA, role, "User "+role, "Fire")
		for _, tc := range []struct {
			method string
			path   string
			body   string
		}{
			{http.MethodGet, "/api/v1/incidents/" + incA.String() + "/invites", ""},
			{http.MethodPost, "/api/v1/incidents/" + incA.String() + "/invites", `{"role":"observer"}`},
			{http.MethodDelete, "/api/v1/incidents/" + incA.String() + "/invites/" + uuid.New().String(), ""},
		} {
			rec = httptest.NewRecorder()
			req = httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
			req.AddCookie(cookie)
			env.router.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("role %s %s %s status = %d, want 403", role, tc.method, tc.path, rec.Code)
			}
		}
	}

	// Closed incident blocks owner session access immediately -> 403.
	ctx := context.Background()
	if _, err := env.pool.Exec(ctx, `UPDATE incidents SET status = 'closed', ended_at = $2 WHERE id = $1`, incB, time.Now().UTC()); err != nil {
		t.Fatalf("close incident B: %v", err)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/incidents/"+incB.String()+"/invites", nil)
	req.AddCookie(ownerB)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("closed incident status = %d, want 403", rec.Code)
	}
}
