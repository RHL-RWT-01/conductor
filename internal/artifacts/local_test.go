package artifacts

import (
	"bytes"
	"context"
	"testing"
)

func TestLocalStoreRoundTrip(t *testing.T) {
	store, err := NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}

	ctx := context.Background()
	payload := []byte("unit-tests passed\n")

	uri, err := store.Put(ctx, "wfr_1/verify-unit-tests.log", payload, "text/plain")
	if err != nil {
		t.Fatalf("Put: %v", err)
	}

	got, err := store.Get(ctx, uri)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("Get = %q, want %q", got, payload)
	}

	if err := store.Delete(ctx, uri); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := store.Get(ctx, uri); err == nil {
		t.Fatal("expected error reading deleted artifact")
	}
}

func TestLocalStoreRejectsTraversal(t *testing.T) {
	store, err := NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}

	ctx := context.Background()
	if _, err := store.Put(ctx, "../escape.log", []byte("bad"), "text/plain"); err == nil {
		t.Fatal("expected traversal key to fail")
	}
	if _, err := store.Get(ctx, "file:///etc/passwd"); err == nil {
		t.Fatal("expected out-of-root URI to fail")
	}
}
