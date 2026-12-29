package review

import (
	"bytes"
	"encoding/hex"
	"html/template"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
	"github.com/avdhut-thorat-17/incident-room/server/internal/config"
	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
)

// IncidentReport is the self-contained post-incident export payload (§6.15).
type IncidentReport struct {
	IncidentID   string            `json:"incidentId"`
	Title        string            `json:"title"`
	Kind         string            `json:"kind"`
	SiteID       string            `json:"siteId"`
	Status       string            `json:"status"`
	StartedAt    time.Time         `json:"startedAt"`
	EndedAt      *time.Time        `json:"endedAt,omitempty"`
	ChainValid   bool              `json:"chainValid"`
	ChainCount   int               `json:"chainCount"`
	LastSeq      int64             `json:"lastSeq"`
	LastHashHex  string            `json:"lastHashHex"`
	ChainError   string            `json:"chainError,omitempty"`
	Participants []ReportMember    `json:"participants"`
	Events       []TimelineEvent   `json:"events"`
	SimEvents    []TimelineEvent   `json:"simEvents"`
	GeneratedAt  time.Time         `json:"generatedAt"`
}

// ReportMember summarises one participant's involvement in the report.
type ReportMember struct {
	ID          string     `json:"id"`
	Callsign    string     `json:"callsign"`
	DisplayName string     `json:"displayName"`
	Org         string     `json:"org"`
	Role        string     `json:"role"`
	JoinedAt    time.Time  `json:"joinedAt"`
	LeftAt      *time.Time `json:"leftAt,omitempty"`
	RemovedAt   *time.Time `json:"removedAt,omitempty"`
}

var reportHTMLTemplate = template.Must(template.New("report").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<title>Incident Report — {{.Title}}</title>
<style>
  body { font-family: system-ui, -apple-system, sans-serif; color: #111; max-width: 960px; margin: 24px auto; padding: 0 16px; line-height: 1.45; }
  h1, h2 { margin-bottom: 6px; }
  .meta { background: #f4f4f5; padding: 12px 16px; border-radius: 8px; margin-bottom: 20px; font-size: 13px; }
  .hash { font-family: ui-monospace, monospace; word-break: break-all; font-size: 12px; }
  .valid { color: #047857; font-weight: 700; }
  .invalid { color: #b91c1c; font-weight: 700; }
  table { width: 100%; border-collapse: collapse; margin-bottom: 24px; font-size: 12px; }
  th, td { border: 1px solid #d4d4d8; padding: 6px 8px; text-align: left; vertical-align: top; }
  th { background: #e4e4e7; }
  .mono { font-family: ui-monospace, monospace; }
  @media print { body { margin: 0; max-width: none; } }
</style>
</head>
<body>
<h1>{{.Title}}</h1>
<div class="meta">
  <div><strong>Incident ID:</strong> <span class="mono">{{.IncidentID}}</span> · <strong>Kind:</strong> {{.Kind}} · <strong>Site:</strong> {{.SiteID}} · <strong>Status:</strong> {{.Status}}</div>
  <div><strong>Started:</strong> <span class="mono">{{.StartedAt.Format "2006-01-02T15:04:05Z"}}</span>{{if .EndedAt}} · <strong>Ended:</strong> <span class="mono">{{.EndedAt.Format "2006-01-02T15:04:05Z"}}</span>{{end}}</div>
  <div><strong>Hash Chain:</strong> {{if .ChainValid}}<span class="valid">VERIFIED</span>{{else}}<span class="invalid">FAILED ({{.ChainError}})</span>{{end}} ({{.ChainCount}} events, last seq {{.LastSeq}})</div>
  <div class="hash"><strong>Final Hash (SHA-256):</strong> {{.LastHashHex}}</div>
</div>

<h2>Participants ({{len .Participants}})</h2>
<table>
  <thead><tr><th>Callsign</th><th>Name</th><th>Org</th><th>Role</th><th>Joined</th><th>Left / Removed</th></tr></thead>
  <tbody>
  {{range .Participants}}
    <tr>
      <td class="mono">{{.Callsign}}</td>
      <td>{{.DisplayName}}</td>
      <td>{{.Org}}</td>
      <td>{{.Role}}</td>
      <td class="mono">{{.JoinedAt.Format "2006-01-02T15:04:05Z"}}</td>
      <td class="mono">{{if .RemovedAt}}Removed {{.RemovedAt.Format "15:04:05Z"}}{{else if .LeftAt}}Left {{.LeftAt.Format "15:04:05Z"}}{{else}}Active at close{{end}}</td>
    </tr>
  {{end}}
  </tbody>
</table>

<h2>Event Timeline ({{len .Events}})</h2>
<table>
  <thead><tr><th>Seq</th><th>Type</th><th>Actor</th><th>Time (UTC)</th><th>Body</th></tr></thead>
  <tbody>
  {{range .Events}}
    <tr>
      <td class="mono">{{.Seq}}</td>
      <td class="mono">{{.Type}}</td>
      <td class="mono">{{.ActorCallsign}}</td>
      <td class="mono">{{if .DualTimestamp}}sent {{.OccurredAt.Format "15:04:05Z"}} / rec {{.RecordedAt.Format "15:04:05Z"}}{{else}}{{.RecordedAt.Format "15:04:05Z"}}{{end}}</td>
      <td class="mono">{{.Body}}</td>
    </tr>
  {{end}}
  </tbody>
</table>

<p style="font-size:11px;color:#52525b;">Generated {{.GeneratedAt.Format "2006-01-02T15:04:05Z"}}. All user and simulator text is HTML-escaped.</p>
</body>
</html>`))

// RenderReportHTML renders a printable self-contained HTML report with all strings escaped.
func RenderReportHTML(rep IncidentReport) ([]byte, error) {
	var buf bytes.Buffer
	if err := reportHTMLTemplate.Execute(&buf, rep); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Verify handles GET /api/v1/incidents/{incidentId}/review/verify (operator key, closed only).
func (h *Handler) Verify(w http.ResponseWriter, r *http.Request) {
	_, incID, ok := h.loadClosedIncident(r.Context(), w, r)
	if !ok {
		return
	}
	res, err := eventlog.Verify(r.Context(), db.New(h.pool), incID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to verify hash chain.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"incidentId":  incID.String(),
		"valid":       res.Valid,
		"count":       res.Count,
		"lastSeq":     res.LastSeq,
		"lastHashHex": hex.EncodeToString(res.LastHash),
		"error":       res.Error,
	})
}

// Report handles GET /api/v1/incidents/{incidentId}/review/report?format=html|json (operator key, closed only).
func (h *Handler) Report(w http.ResponseWriter, r *http.Request) {
	inc, incID, ok := h.loadClosedIncident(r.Context(), w, r)
	if !ok {
		return
	}
	q := db.New(h.pool)
	incPG := access.ToPGUUID(incID)

	vr, err := eventlog.Verify(r.Context(), q, incID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to verify hash chain.")
		return
	}
	evs, err := eventlog.ListAfterSeq(r.Context(), q, incID, 0, 10000)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to load events.")
		return
	}
	pRows, err := q.ListParticipantsByIncident(r.Context(), incPG)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to load participants.")
		return
	}

	pMap := make(map[uuid.UUID]db.Participant, len(pRows))
	members := make([]ReportMember, 0, len(pRows))
	for _, p := range pRows {
		pid := uuid.UUID(p.ID.Bytes)
		pMap[pid] = p
		m := ReportMember{
			ID:          pid.String(),
			Callsign:    p.Callsign,
			DisplayName: p.DisplayName,
			Org:         p.Org,
			Role:        p.Role,
			JoinedAt:    p.JoinedAt.Time.UTC(),
		}
		if p.LeftAt.Valid {
			t := p.LeftAt.Time.UTC()
			m.LeftAt = &t
		}
		if p.RemovedAt.Valid {
			t := p.RemovedAt.Time.UTC()
			m.RemovedAt = &t
		}
		members = append(members, m)
	}

	timeline := FilterTimeline(evs, pMap, TimelineFilter{})
	if config.BugActive("b08") && len(members) > 0 {
		wrongCallsign := members[0].Callsign
		for i := range timeline {
			if timeline[i].Type == "message.sent" {
				timeline[i].ActorCallsign = wrongCallsign
			}
		}
	}
	simEvents := make([]TimelineEvent, 0)
	for _, te := range timeline {
		if te.Type == "sim.event" {
			simEvents = append(simEvents, te)
		}
	}

	var ended *time.Time
	if inc.EndedAt.Valid {
		t := inc.EndedAt.Time.UTC()
		ended = &t
	}
	rep := IncidentReport{
		IncidentID:   incID.String(),
		Title:        inc.Title,
		Kind:         inc.Kind,
		SiteID:       inc.SiteID,
		Status:       inc.Status,
		StartedAt:    inc.StartedAt.Time.UTC(),
		EndedAt:      ended,
		ChainValid:   vr.Valid,
		ChainCount:   vr.Count,
		LastSeq:      vr.LastSeq,
		LastHashHex:  hex.EncodeToString(vr.LastHash),
		ChainError:   vr.Error,
		Participants: members,
		Events:       timeline,
		SimEvents:    simEvents,
		GeneratedAt:  time.Now().UTC(),
	}

	if r.URL.Query().Get("format") == "html" {
		htmlBytes, err := RenderReportHTML(rep)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "Failed to render HTML report.")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(htmlBytes)
		return
	}

	writeJSON(w, http.StatusOK, rep)
}
