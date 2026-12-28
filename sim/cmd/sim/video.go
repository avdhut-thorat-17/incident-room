package main

import (
	"context"
	"os"
	"time"

	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/pion/webrtc/v4"
)

type loopingFreezeReader struct {
	ctx    context.Context
	data   []byte
	pos    int
	frozen func() bool
}

func (r *loopingFreezeReader) Read(p []byte) (int, error) {
	for r.frozen() {
		select {
		case <-r.ctx.Done():
			return 0, r.ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	if len(r.data) == 0 {
		return 0, context.Canceled
	}
	if r.pos >= len(r.data) {
		r.pos = 0
	}
	n := copy(p, r.data[r.pos:])
	r.pos += n
	return n, nil
}

func (r *loopingFreezeReader) Close() error {
	return nil
}

func (s *simServer) publishVideo(ctx context.Context, sess *simSession, lkURL, lkToken, videoPath string) {
	if lkURL == "" || lkToken == "" || videoPath == "" {
		return
	}
	data, err := os.ReadFile(videoPath)
	if err != nil {
		s.logger.Warn("video file unavailable; continuing telemetry-only", "path", videoPath, "err", err)
		return
	}

	room, err := lksdk.ConnectToRoomWithToken(lkURL, lkToken, &lksdk.RoomCallback{})
	if err != nil {
		s.logger.Warn("livekit connect failed; continuing telemetry-only", "session", sess.id, "err", err)
		return
	}
	defer room.Disconnect()

	reader := &loopingFreezeReader{
		ctx:  ctx,
		data: data,
		frozen: func() bool {
			sess.mu.Lock()
			defer sess.mu.Unlock()
			return sess.freezeVideo
		},
	}

	track, err := lksdk.NewLocalReaderTrack(
		reader,
		webrtc.MimeTypeH264,
		lksdk.ReaderTrackWithFrameDuration(time.Second/30),
	)
	if err != nil {
		s.logger.Error("create local video track failed", "session", sess.id, "err", err)
		return
	}

	if _, err := room.LocalParticipant.PublishTrack(track, &lksdk.TrackPublicationOptions{
		Name:   sess.profile.ExternalID + "-video",
		Source: 1, // CAMERA
	}); err != nil {
		s.logger.Error("publish video track failed", "session", sess.id, "err", err)
		return
	}

	s.logger.Info("publishing drone video", "session", sess.id, "path", videoPath)
	<-ctx.Done()
}
