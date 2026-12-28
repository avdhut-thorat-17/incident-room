package media

import (
	"testing"

	"github.com/google/uuid"
	"github.com/livekit/protocol/auth"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
)

func verifyTestToken(t *testing.T, jwt, apiSecret string) *auth.ClaimGrants {
	t.Helper()
	tv, err := auth.ParseAPIToken(jwt)
	if err != nil {
		t.Fatalf("ParseAPIToken: %v", err)
	}
	_, grants, err := tv.Verify(apiSecret)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	return grants
}

func TestMintParticipantTokenGrants(t *testing.T) {
	const apiKey = "devkey"
	const apiSecret = "secret_key_for_testing_at_least_32_chars"
	lk := NewLiveKit(LiveKitOptions{
		APIKey:    apiKey,
		APISecret: apiSecret,
	})
	incID := uuid.New()
	pid := uuid.New()

	t.Run("responder can subscribe and publish camera/mic only, never data", func(t *testing.T) {
		jwt, _, err := lk.MintParticipantToken(incID, pid, "F1", access.RoleResponder)
		if err != nil {
			t.Fatalf("MintParticipantToken: %v", err)
		}
		vClaims := verifyTestToken(t, jwt, apiSecret)
		g := vClaims.Video
		if g.Room != RoomName(incID) || !g.RoomJoin {
			t.Fatalf("unexpected room grant: %+v", g)
		}
		if g.CanSubscribe == nil || !*g.CanSubscribe {
			t.Fatal("expected CanSubscribe=true")
		}
		if g.CanPublish == nil || !*g.CanPublish {
			t.Fatal("expected CanPublish=true for responder")
		}
		if g.CanPublishData == nil || *g.CanPublishData {
			t.Fatal("expected CanPublishData=false")
		}
		if len(g.CanPublishSources) != 2 {
			t.Fatalf("expected 2 publish sources (camera, mic), got %v", g.CanPublishSources)
		}
	})

	t.Run("observer can subscribe only", func(t *testing.T) {
		jwt, _, err := lk.MintParticipantToken(incID, pid, "O2", access.RoleObserver)
		if err != nil {
			t.Fatalf("MintParticipantToken: %v", err)
		}
		vClaims := verifyTestToken(t, jwt, apiSecret)
		if vClaims.Video.CanPublish != nil && *vClaims.Video.CanPublish {
			t.Fatal("observer must not have CanPublish=true")
		}
		if vClaims.Video.CanPublishData == nil || *vClaims.Video.CanPublishData {
			t.Fatal("observer must have CanPublishData=false")
		}
	})

	t.Run("drone token is publish-only", func(t *testing.T) {
		jwt, err := lk.MintDronePublishToken(incID, "sim-a")
		if err != nil {
			t.Fatalf("MintDronePublishToken: %v", err)
		}
		vClaims := verifyTestToken(t, jwt, apiSecret)
		if vClaims.Video.CanSubscribe == nil || *vClaims.Video.CanSubscribe {
			t.Fatal("drone token must be publish-only (CanSubscribe=false)")
		}
	})
}
