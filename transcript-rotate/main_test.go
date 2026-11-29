package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sid = "11111111-2222-3333-4444-555555555555"

// transcript writes a session with two compactions: old turns, a boundary, more turns, a second boundary and the
// live tail. Each metadata type appears in every stretch, as Claude Code rewrites it each turn.
func transcript(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	turn := func(tag string) {
		fmt.Fprintf(&b, `{"parentUuid":"p-%s","type":"user","uuid":"u-%s","message":"%s"}`+"\n", tag, tag, strings.Repeat("x", 4000))
		fmt.Fprintf(&b, `{"type":"api-request-blob","body":"%s"}`+"\n", strings.Repeat("y", 8000))
		fmt.Fprintf(&b, `{"type":"custom-title","customTitle":"title-%s"}`+"\n", tag)
		fmt.Fprintf(&b, `{"type":"file-history-snapshot","messageId":"m-%s"}`+"\n", tag)
	}
	boundary := func(tag string) {
		fmt.Fprintf(&b, `{"parentUuid":null,"logicalParentUuid":"u-%s","type":"system","subtype":"compact_boundary","uuid":"b-%s"}`+"\n", tag, tag)
		fmt.Fprintf(&b, `{"parentUuid":"b-%s","type":"user","isCompactSummary":true,"uuid":"s-%s"}`+"\n", tag, tag)
	}
	for i := 0; i < 20; i++ {
		turn(fmt.Sprintf("old%d", i))
	}
	boundary("one")
	for i := 0; i < 20; i++ {
		turn(fmt.Sprintf("mid%d", i))
	}
	boundary("two")
	turn("live")
	path := filepath.Join(dir, sid+".jsonl")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	os.Chtimes(path, old, old)
	return path
}

func needZstd(t *testing.T) {
	if _, err := exec.LookPath("zstd"); err != nil {
		t.Skip("zstd not installed")
	}
}

func TestRotationKeepsTheLastBoundaryOnAndTheNewestMetadataBeforeIt(t *testing.T) {
	needZstd(t)
	dir := t.TempDir()
	path := transcript(t, dir)
	before, _ := os.ReadFile(path)
	st, _ := os.Stat(path)

	if _, err := rotate(path, 0, false, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	got := string(after)
	tail := string(before[strings.LastIndex(string(before), `{"parentUuid":null`):])
	if !strings.HasSuffix(got, tail) {
		t.Fatal("the transcript from the last boundary on was not kept byte for byte")
	}
	if !strings.Contains(got, `"title-mid19"`) || strings.Contains(got, `"title-mid18"`) {
		t.Fatalf("want only the newest pre-boundary title, got %q", got[:len(got)-len(tail)])
	}
	if !strings.Contains(got, `"m-mid19"`) {
		t.Fatal("the newest file-history snapshot before the boundary was dropped")
	}
	if strings.Contains(got, "u-old") || strings.Contains(got, `"b-one"`) {
		t.Fatal("turns from before the last boundary survived")
	}
	if now, _ := os.Stat(path); !now.ModTime().Equal(st.ModTime()) {
		t.Fatal("rotation moved the mtime, which reorders the cockpit's newest-session pick")
	}

	archives, _ := filepath.Glob(filepath.Join(dir, "archive", sid+".jsonl.*.zst"))
	if len(archives) != 1 {
		t.Fatalf("want one archive, got %v", archives)
	}
	whole, err := exec.Command("zstd", "-q", "-d", "-c", archives[0]).Output()
	if err != nil || string(whole) != string(before) {
		t.Fatal("the archive does not hold the original transcript byte for byte")
	}
}

func TestALiveSessionIsNeverRotated(t *testing.T) {
	dir := t.TempDir()
	path := transcript(t, dir)
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".claude", "sessions"), 0o700)
	rec := fmt.Sprintf(`{"pid":%d,"sessionId":"%s"}`, os.Getpid(), sid)
	os.WriteFile(filepath.Join(home, ".claude", "sessions", fmt.Sprintf("%d.json", os.Getpid())), []byte(rec), 0o600)
	before, _ := os.ReadFile(path)

	if _, err := rotate(path, 0, false, home); err == nil || !strings.Contains(err.Error(), "live") {
		t.Fatalf("want a refusal naming the live process, got %v", err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatal("a live session's transcript was changed")
	}
}

func TestARecentlyWrittenTranscriptIsNeverRotated(t *testing.T) {
	dir := t.TempDir()
	path := transcript(t, dir)
	now := time.Now()
	os.Chtimes(path, now, now)
	if _, err := rotate(path, 0, false, t.TempDir()); err == nil {
		t.Fatal("a transcript written seconds ago was rotated")
	}
}

func TestATranscriptUnderTheThresholdOrNeverCompactedIsLeftAlone(t *testing.T) {
	dir := t.TempDir()
	path := transcript(t, dir)
	before, _ := os.ReadFile(path)
	if msg, err := rotate(path, 1<<40, false, t.TempDir()); err != nil || msg != "" {
		t.Fatalf("under the threshold: want a silent no-op, got %q %v", msg, err)
	}

	plain := filepath.Join(dir, "plain.jsonl")
	os.WriteFile(plain, []byte(strings.ReplaceAll(string(before), "compact_boundary", "other")), 0o600)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(plain, old, old)
	if msg, err := rotate(plain, 0, false, t.TempDir()); err != nil || msg != "" {
		t.Fatalf("never compacted: want a silent no-op, got %q %v", msg, err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatal("a no-op changed the file")
	}
	if _, err := os.Stat(filepath.Join(dir, "archive")); err == nil {
		t.Fatal("a no-op wrote an archive")
	}
}
