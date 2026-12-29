package access_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParticipantManagement(t *testing.T) {
	env := setupTestEnv(t)
	incA, ownerA := createIncidentAsOperator(t, env, "Incident A")
	incB, ownerB := createIncidentAsOperator(t, env, "Incident B")

	respCookie, respID := joinWithRole(t, env, incA, ownerA, "responder", "Priya", "Fire")
	obsCookie, obsID := joinWithRole(t, env, incA, ownerA, "observer", "Sam", "Press")

	// Any member can list participants, scoped strictly to their own incident.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/incidents/"+incA.String()+"/participants", nil)
	req.AddCookie(obsCookie)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list participants status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var listed struct {
		Participants []struct {
			ID     string `json:"id"`
			Online *bool  `json:"online"`
		} `json:"participants"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode participants: %v", err)
	}
	if len(listed.Participants) != 3 {
		t.Fatalf("expected 3 participants on A, got %d", len(listed.Participants))
	}
	for _, p := range listed.Participants {
		if p.Online == nil {
			t.Fatalf("participant %s missing required \"online\" field in GET /participants", p.ID)
		}
	}

	// Non-owner cannot remove or change roles -> 403.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/incidents/"+incA.String()+"/participants/"+obsID, nil)
	req.AddCookie(respCookie)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("responder remove status = %d, want 403", rec.Code)
	}

	// Owner of B cannot remove participant of A -> 404.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/incidents/"+incB.String()+"/participants/"+obsID, nil)
	req.AddCookie(ownerB)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-incident remove status = %d, want 404", rec.Code)
	}

	// Owner removes observer -> observer's session is revoked immediately.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/incidents/"+incA.String()+"/participants/"+obsID, nil)
	req.AddCookie(ownerA)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("owner remove status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/incidents/"+incA.String()+"/participants", nil)
	req.AddCookie(obsCookie)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("removed participant session status = %d, want 401", rec.Code)
	}

	// Owner shares command (promotes responder -> owner).
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/incidents/"+incA.String()+"/participants/"+respID+"/role", bytes.NewBufferString(`{"role":"owner"}`))
	req.AddCookie(ownerA)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("share command status = %d, body = %s", rec.Code, rec.Body.String())
	}
	// Promoted user can now create invites.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incA.String()+"/invites", bytes.NewBufferString(`{"role":"observer"}`))
	req.AddCookie(respCookie)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("promoted owner create invite status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Leave revokes session immediately and clears cookie.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incA.String()+"/leave", nil)
	req.AddCookie(respCookie)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("leave status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if cookies := rec.Result().Cookies(); len(cookies) == 0 || cookies[0].MaxAge >= 0 {
		t.Fatalf("expected cleared cookie on leave, got %+v", cookies)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/incidents/"+incA.String()+"/participants", nil)
	req.AddCookie(respCookie)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("left participant session status = %d, want 401", rec.Code)
	}
}
