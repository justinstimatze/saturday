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

	if _, err := rotate(path, opts{quiet: minQuiet, home: t.TempDir()}); err != nil {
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

	if _, err := rotate(path, opts{quiet: minQuiet, home: home}); err == nil || !strings.Contains(err.Error(), "live") {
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
	if _, err := rotate(path, opts{quiet: minQuiet, home: t.TempDir()}); err == nil {
		t.Fatal("a transcript written seconds ago was rotated")
	}
}

func TestATranscriptUnderTheThresholdOrNeverCompactedIsLeftAlone(t *testing.T) {
	dir := t.TempDir()
	path := transcript(t, dir)
	before, _ := os.ReadFile(path)
	if msg, err := rotate(path, opts{minBytes: 1 << 40, quiet: minQuiet, home: t.TempDir()}); err != nil || msg != "" {
		t.Fatalf("under the threshold: want a silent no-op, got %q %v", msg, err)
	}

	plain := filepath.Join(dir, "plain.jsonl")
	os.WriteFile(plain, []byte(strings.ReplaceAll(string(before), "compact_boundary", "other")), 0o600)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(plain, old, old)
	if msg, err := rotate(plain, opts{quiet: minQuiet, home: t.TempDir()}); err != nil || msg != "" {
		t.Fatalf("never compacted: want a silent no-op, got %q %v", msg, err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatal("a no-op changed the file")
	}
	if _, err := os.Stat(filepath.Join(dir, "archive")); err == nil {
		t.Fatal("a no-op wrote an archive")
	}
}

func TestASessionsRecordFormatNobodyCanReadStopsEveryRotation(t *testing.T) {
	dir := t.TempDir()
	path := transcript(t, dir)
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".claude", "sessions"), 0o700)
	os.WriteFile(filepath.Join(home, ".claude", "sessions", "4242.json"), []byte(`{"pid":4242,"session":"renamed-field"}`), 0o600)
	before, _ := os.ReadFile(path)

	if _, err := rotate(path, opts{quiet: minQuiet, home: home}); err == nil || !strings.Contains(err.Error(), "format changed") {
		t.Fatalf("want a refusal naming the unreadable records, got %v", err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatal("a transcript was cut while no session's liveness could be read")
	}
}

func TestASweepRotatesOnlyLargeIdleTranscriptsAndSkipsBusyOnes(t *testing.T) {
	needZstd(t)
	projects := t.TempDir()
	idleDir, busyDir, smallDir := filepath.Join(projects, "a"), filepath.Join(projects, "b"), filepath.Join(projects, "c")
	for _, d := range []string{idleDir, busyDir, smallDir} {
		os.MkdirAll(d, 0o700)
	}
	idle := transcript(t, idleDir)
	busy := transcript(t, busyDir)
	recent := time.Now().Add(-time.Hour) // inside a 24h idle window
	os.Chtimes(busy, recent, recent)
	old := time.Now().Add(-48 * time.Hour)
	os.Chtimes(idle, old, old)
	small := filepath.Join(smallDir, "tiny.jsonl")
	os.WriteFile(small, []byte(`{"parentUuid":null,"subtype":"compact_boundary"}`+"\n"), 0o600)
	os.Chtimes(small, old, old)
	busyBefore, _ := os.ReadFile(busy)
	idleBefore, _ := os.Stat(idle)

	var out strings.Builder
	failed := sweep(projects, opts{minBytes: 100 << 10, quiet: 24 * time.Hour, home: t.TempDir()}, &out)
	if failed != 0 {
		t.Fatalf("sweep reported %d failures:\n%s", failed, out.String())
	}
	if st, _ := os.Stat(idle); st.Size() >= idleBefore.Size() {
		t.Fatalf("the large idle transcript was not rotated:\n%s", out.String())
	}
	if after, _ := os.ReadFile(busy); string(after) != string(busyBefore) {
		t.Fatal("a transcript written inside the idle window was rotated")
	}
	if _, err := os.Stat(filepath.Join(smallDir, "archive")); err == nil {
		t.Fatal("a transcript under the size floor was archived")
	}
	if !strings.Contains(out.String(), "1 rotated, 1 skipped as in use, 0 failed") {
		t.Fatalf("unexpected summary:\n%s", out.String())
	}
}
