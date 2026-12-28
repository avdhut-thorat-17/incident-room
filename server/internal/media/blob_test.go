package media

import (
	"bytes"
	"context"
	"io"
	"testing"
)

func TestLocalBlobStoreAndTraversalGuard(t *testing.T) {
	store, err := NewLocalBlobStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalBlobStore: %v", err)
	}
	ctx := context.Background()

	if _, err := store.Put(ctx, "../evil", bytes.NewBufferString("x")); err != ErrInvalidKey {
		t.Fatalf("expected ErrInvalidKey for traversal, got %v", err)
	}
	if _, err := store.Put(ctx, "a/b", bytes.NewBufferString("x")); err != ErrInvalidKey {
		t.Fatalf("expected ErrInvalidKey for slash, got %v", err)
	}

	n, err := store.Put(ctx, "key-1", bytes.NewBufferString("hello"))
	if err != nil || n != 5 {
		t.Fatalf("Put = %d, %v", n, err)
	}
	rc, err := store.Open(ctx, "key-1")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(got) != "hello" {
		t.Fatalf("got %q, want hello", string(got))
	}
	if err := store.Delete(ctx, "key-1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := store.Open(ctx, "key-1"); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestIsAllowedMIME(t *testing.T) {
	for _, ok := range []string{"image/jpeg", "image/png", "image/webp", "video/webm", "audio/ogg; codecs=opus"} {
		if !IsAllowedMIME(ok) {
			t.Errorf("expected %q to be allowed", ok)
		}
	}
	for _, bad := range []string{"image/svg+xml", "text/html", "text/html; charset=utf-8", "application/javascript"} {
		if IsAllowedMIME(bad) {
			t.Errorf("expected %q to be rejected", bad)
		}
	}
}
