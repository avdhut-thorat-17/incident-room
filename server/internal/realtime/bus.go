package realtime

import (
	"context"

	"github.com/google/uuid"
)

// Bus decouples event notifications from the in-process hub so a Valkey/Redis
// implementation can be swapped in later for multi-instance scale (§9.4).
type Bus interface {
	Notify(ctx context.Context, incidentID uuid.UUID) error
}

// LocalBus notifies an in-process Hub directly.
type LocalBus struct {
	hub *Hub
}

// NewLocalBus wraps hub as a single-instance Bus.
func NewLocalBus(hub *Hub) *LocalBus {
	return &LocalBus{hub: hub}
}

// Notify triggers the incident dispatcher to read and fan out new durable events.
func (b *LocalBus) Notify(_ context.Context, incidentID uuid.UUID) error {
	b.hub.Notify(incidentID)
	return nil
}
