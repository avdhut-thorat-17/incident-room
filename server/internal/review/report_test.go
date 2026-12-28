package review

import (
	"strings"
	"testing"
	"time"
)

func TestRenderReportHTMLEscapesUntrustedTextAndPrintsHash(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	rep := IncidentReport{
		IncidentID:  "inc-123",
		Title:       `Tank <script>alert("xss")</script>`,
		Kind:        "fire",
		SiteID:      "site-a",
		Status:      "closed",
		StartedAt:   now,
		EndedAt:     &now,
		ChainValid:  true,
		ChainCount:  1,
		LastSeq:     1,
		LastHashHex: "deadbeef0123",
		Participants: []ReportMember{
			{ID: "p1", Callsign: "F1", DisplayName: `<img src=x onerror=alert(1)>`, Org: "Fire", Role: "owner", JoinedAt: now},
		},
		Events: []TimelineEvent{
			{Seq: 1, ID: "e1", Type: "message.sent", ActorCallsign: "F1", OccurredAt: now, RecordedAt: now, Body: `{"text":"<b>hi</b>"}`},
		},
		GeneratedAt: now,
	}

	raw, err := RenderReportHTML(rep)
	if err != nil {
		t.Fatalf("render html: %v", err)
	}
	html := string(raw)

	if strings.Contains(html, "<script>") || strings.Contains(html, "<img src=x") {
		t.Fatalf("unescaped HTML detected in report output")
	}
	if !strings.Contains(html, "deadbeef0123") {
		t.Fatalf("expected final hash in report output")
	}
	if !strings.Contains(html, "VERIFIED") {
		t.Fatalf("expected VERIFIED chain status in report output")
	}
}
