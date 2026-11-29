package main

import (
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAckPoolRandomNilSafe(t *testing.T) {
	var p *ackPool
	if got := p.random(); got != nil {
		t.Errorf("nil *ackPool.random() = %v, want nil", got)
	}
}

func TestAckPoolRandomEmptySafe(t *testing.T) {
	p := &ackPool{}
	if got := p.random(); got != nil {
		t.Errorf("empty ackPool.random() = %v, want nil", got)
	}
}

func TestAckPoolRandomReturnsAClip(t *testing.T) {
	want := [][]float64{{1, 2, 3}, {4, 5, 6}}
	p := &ackPool{clips: want, rng: rand.New(rand.NewSource(1))}
	got := p.random()
	if got == nil {
		t.Fatal("random() = nil, want a clip")
	}
	found := false
	for _, w := range want {
		if len(got) == len(w) {
			found = true
		}
	}
	if !found {
		t.Errorf("random() = %v, not one of %v", got, want)
	}
}

func TestAckClipRoundTrip(t *testing.T) {
	path := ackCachePath(t.TempDir(), "wss://tts.example", "voice-a", "On it.")
	want := []float64{0, 0.5, -0.25, 1}
	if err := writeAckClip(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := readAckClip(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("got %d samples, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("sample %d: got %v, want %v", i, got[i], want[i])
		}
	}
}

func TestAckCachePathKeysOnVoiceAndPhrase(t *testing.T) {
	a := ackCachePath("c", "u", "v1", "On it.")
	if a == ackCachePath("c", "u", "v2", "On it.") || a == ackCachePath("c", "u", "v1", "Got it.") || a == ackCachePath("c", "u2", "v1", "On it.") {
		t.Error("different voice, phrase or endpoint share a cache file")
	}
}

// TestNewAckPoolAllCachedSkipsTTS: with every clip on disk, newAckPool
// never dials (the URL is unreachable) and reports zero synthesized.
func TestNewAckPoolAllCachedSkipsTTS(t *testing.T) {
	dir := t.TempDir()
	url := "ws://127.0.0.1:1/unreachable"
	for _, ph := range ackPhrases {
		if err := writeAckClip(ackCachePath(dir, url, "v", ph), []float64{0.1}); err != nil {
			t.Fatal(err)
		}
	}
	p, n, err := newAckPool(url, "", "v", 50*time.Millisecond, dir)
	if err != nil || n != 0 || len(p.clips) != len(ackPhrases) {
		t.Fatalf("pool=%v synthesized=%d err=%v", p, n, err)
	}
}

func TestReadAckClipRejectsTruncated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.f32")
	if err := os.WriteFile(path, []byte{1, 2, 3}, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readAckClip(path); err == nil {
		t.Error("3-byte clip loaded")
	}
}
