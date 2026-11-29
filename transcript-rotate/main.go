// saturday-transcript-rotate archives a Claude Code session transcript whole, then cuts the live copy down to
// what a resume reads: the conversation from the last compact_boundary on, plus the last copy of each small
// per-session metadata record from before it. A long-lived session's transcript keeps every pre-compaction
// turn and every raw API request, so it grows into gigabytes, and `claude --resume` reads all of it before
// drawing anything. Rotating it turns a resume that runs the host out of memory into one that takes seconds.
//
// The transcript format is Claude Code's own and undocumented. The archive (zstd, checked before the live file
// is touched) is what makes a rotation safe to get wrong: unpack it over the live file to undo one.
//
// Usage:
//
//	saturday-transcript-rotate [-min-mb N] [-dry-run] <session.jsonl>
//	saturday-transcript-rotate -sweep [-min-mb N] [-idle D] [-dry-run]
//
// The first form rotates one transcript, as the cockpit does before a resume. Exit 0: rotated, or nothing to do
// (under -min-mb, no boundary, or too little before it). Exit 1: refused or failed, with the live file untouched.
//
// -sweep walks every project under ~/.claude/projects and rotates each top-level transcript of -min-mb (default
// 200) or more that no process holds and nobody has written for -idle (default 24h), so a session resumed with
// a plain `claude --resume`, outside the cockpit, is small too. A live or recently written session is skipped,
// not an error. Exit 1 only when a rotation failed.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var version = "dev"

// keepLast are per-session records Claude Code rewrites every turn; only the newest copy before the cut means
// anything, and the resume reads them for the session's title, name and modes.
var keepLast = map[string]bool{
	"custom-title": true, "ai-title": true, "agent-name": true, "permission-mode": true, "mode": true,
	"last-prompt": true, "session-owner": true, "cost-state": true, "derived-from": true, "atis-latch": true,
	"bridge-session": true, "pr-link": true, "frame-link": true, "tools-used": true,
}

var boundaryMarker = []byte(`"subtype":"compact_boundary"`)

// minQuiet is the shortest the transcript must have gone unwritten. A live session can sit idle far longer, so
// this only backs up the process check in liveSession; a sweep, which nobody is waiting on, asks for far more.
const minQuiet = 2 * time.Minute

// errBusy marks a refusal because the session is, or may be, in use: a sweep skips it rather than failing.
var errBusy = errors.New("in use")

// opts are one rotation's settings.
type opts struct {
	minBytes int64
	quiet    time.Duration
	dry      bool
	home     string
}

func main() {
	minMB := flag.Int("min-mb", -1, "do nothing unless the transcript is at least this many MB (default 0, or 200 with -sweep)")
	idle := flag.Duration("idle", 24*time.Hour, "with -sweep: skip a transcript written more recently than this")
	sweepAll := flag.Bool("sweep", false, "rotate every large, idle transcript under ~/.claude/projects")
	dry := flag.Bool("dry-run", false, "report what would be kept, change nothing")
	showVersion := flag.Bool("version", false, "print the version")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	o := opts{quiet: minQuiet, dry: *dry, home: os.Getenv("HOME")}
	if *sweepAll {
		if flag.NArg() != 0 {
			fmt.Fprintln(os.Stderr, "usage: saturday-transcript-rotate -sweep [-min-mb N] [-idle D] [-dry-run]")
			os.Exit(2)
		}
		o.minBytes = 200 << 20
		if *minMB >= 0 {
			o.minBytes = int64(*minMB) << 20
		}
		o.quiet = max(*idle, minQuiet)
		if failed := sweep(filepath.Join(o.home, ".claude", "projects"), o, os.Stdout); failed > 0 {
			os.Exit(1)
		}
		return
	}
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: saturday-transcript-rotate [-min-mb N] [-dry-run] <session.jsonl>")
		os.Exit(2)
	}
	o.minBytes = int64(max(*minMB, 0)) << 20
	msg, err := rotate(flag.Arg(0), o)
	if msg != "" {
		fmt.Println(msg)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "saturday-transcript-rotate:", err)
		os.Exit(1)
	}
}

// plan is what a rotation keeps: the metadata lines, and the byte offset the kept tail starts at.
type plan struct {
	size     int64
	boundary int64 // offset of the last compact_boundary line, -1 when there is none
	head     [][]byte
}

func rotate(path string, o opts) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if st.Size() < o.minBytes {
		return "", nil
	}
	sid := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	if age := time.Since(st.ModTime()); age < o.quiet {
		return "", fmt.Errorf("%w: %s was written %s ago", errBusy, filepath.Base(path), age.Round(time.Second))
	}
	pid, live, err := liveSession(o.home, sid)
	if err != nil {
		return "", err
	}
	if live {
		return "", fmt.Errorf("%w: session %s is live in process %d", errBusy, sid, pid)
	}

	p, err := scan(path)
	if err != nil {
		return "", err
	}
	if p.boundary < 0 {
		return "", nil // never compacted: everything in it is the live conversation
	}
	var headBytes int64
	for _, l := range p.head {
		headBytes += int64(len(l))
	}
	keep := headBytes + p.size - p.boundary
	if keep*2 > p.size {
		return "", nil // it would not even halve the file
	}
	summary := fmt.Sprintf("%s: %.1f MB, keeping %.1f MB", filepath.Base(path), mb(p.size), mb(keep))
	if o.dry {
		return summary + " (dry run)", nil
	}
	if _, err := exec.LookPath("zstd"); err != nil {
		return "", errors.New("zstd is not installed, and a transcript is never cut without an archive")
	}

	archiveDir := filepath.Join(filepath.Dir(path), "archive")
	if err := os.MkdirAll(archiveDir, 0o700); err != nil {
		return "", err
	}
	archive := filepath.Join(archiveDir, fmt.Sprintf("%s.%s.zst", filepath.Base(path), time.Now().Format("20060102T150405")))
	if out, err := exec.Command("zstd", "-q", "-T0", "-6", path, "-o", archive).CombinedOutput(); err != nil {
		os.Remove(archive)
		return "", fmt.Errorf("archiving: %v: %s", err, out)
	}
	if out, err := exec.Command("zstd", "-q", "-t", archive).CombinedOutput(); err != nil {
		return "", fmt.Errorf("archive %s failed its check, live file untouched: %v: %s", archive, err, out)
	}

	// The archive was read from the file as it stood; refuse if anything wrote to it meanwhile.
	if now, err := os.Stat(path); err != nil || now.Size() != st.Size() || !now.ModTime().Equal(st.ModTime()) {
		return "", fmt.Errorf("%s changed while it was being archived; live file untouched, archive kept at %s", path, archive)
	}
	if err := writeTrimmed(path, p, st); err != nil {
		return "", err
	}
	ast, _ := os.Stat(archive)
	var amb float64
	if ast != nil {
		amb = mb(ast.Size())
	}
	return fmt.Sprintf("%s; archived whole to %s (%.0f MB)", summary, archive, amb), nil
}

// scan finds the last compact_boundary line and, before it, the newest line of each keepLast type and the
// newest file-history-snapshot.
func scan(path string) (plan, error) {
	f, err := os.Open(path)
	if err != nil {
		return plan{}, err
	}
	defer f.Close()
	st, _ := f.Stat()
	p := plan{size: st.Size(), boundary: -1}

	// latest is the newest line of each kept type so far; atBoundary is latest as it stood at the most recent
	// boundary, which is what the head keeps.
	latest := map[string][]byte{}
	var atBoundary map[string][]byte
	r := bufio.NewReaderSize(f, 1<<20)
	var off int64
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			if isBoundary(line) {
				p.boundary = off
				atBoundary = make(map[string][]byte, len(latest))
				for k, v := range latest {
					atBoundary[k] = v
				}
			} else if t := lineType(line); keepLast[t] || t == "file-history-snapshot" {
				latest[t] = line
			}
			off += int64(len(line))
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return plan{}, err
		}
	}
	for _, l := range atBoundary {
		p.head = append(p.head, l)
	}
	return p, nil
}

func isBoundary(line []byte) bool {
	n := len(line)
	if n > 4096 {
		n = 4096
	}
	return bytes.HasPrefix(line, []byte(`{"parentUuid":null`)) && bytes.Contains(line[:n], boundaryMarker)
}

// lineType reads a record's type when it is the record's first key, as Claude Code writes its metadata.
func lineType(line []byte) string {
	const prefix = `{"type":"`
	if !bytes.HasPrefix(line, []byte(prefix)) {
		return ""
	}
	rest := line[len(prefix):]
	if i := bytes.IndexByte(rest, '"'); i > 0 && i < 64 {
		return string(rest[:i])
	}
	return ""
}

func writeTrimmed(path string, p plan, st os.FileInfo) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	tmp := path + ".rotate"
	dst, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, st.Mode().Perm())
	if err != nil {
		return err
	}
	fail := func(err error) error { dst.Close(); os.Remove(tmp); return err }
	for _, l := range p.head {
		if _, err := dst.Write(l); err != nil {
			return fail(err)
		}
	}
	if _, err := src.Seek(p.boundary, io.SeekStart); err != nil {
		return fail(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		return fail(err)
	}
	if err := dst.Sync(); err != nil {
		return fail(err)
	}
	if err := dst.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	// Keep the mtime: the cockpit picks "the newest session in a dir" by it.
	if err := os.Chtimes(tmp, st.ModTime(), st.ModTime()); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// liveSession reports a running Claude Code process holding the session. It reads Claude Code's per-process
// records (~/.claude/sessions/<pid>.json), which are undocumented and deleted when the process exits. If records
// exist but none of them names a session any more, the format has moved on and every session's liveness is
// unknown, so that is an error rather than "not live".
func liveSession(home, sid string) (int, bool, error) {
	files, _ := filepath.Glob(filepath.Join(home, ".claude", "sessions", "*.json"))
	readable := 0
	for _, f := range files {
		pid, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(f), ".json"))
		if err != nil {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var rec struct {
			SessionID string `json:"sessionId"`
		}
		if json.Unmarshal(b, &rec) != nil || rec.SessionID == "" {
			continue
		}
		readable++
		if rec.SessionID == sid && alive(pid) {
			return pid, true, nil
		}
	}
	if len(files) > 0 && readable == 0 {
		return 0, false, fmt.Errorf("none of the %d records in ~/.claude/sessions names a sessionId; Claude Code's format changed, so no session's liveness can be read and nothing is rotated", len(files))
	}
	return 0, false, nil
}

func alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// sweep rotates every top-level transcript under projects that rotate accepts, printing one line per transcript
// it rotated, skipped as busy, or failed on. It returns the number of failures.
func sweep(projects string, o opts, w io.Writer) int {
	files, _ := filepath.Glob(filepath.Join(projects, "*", "*.jsonl"))
	var rotated, busy, failed int
	for _, f := range files {
		st, err := os.Stat(f)
		if err != nil || !st.Mode().IsRegular() || st.Size() < o.minBytes {
			continue
		}
		msg, err := rotate(f, o)
		switch {
		case errors.Is(err, errBusy):
			busy++
			fmt.Fprintf(w, "skip %s/%s: %v\n", filepath.Base(filepath.Dir(f)), filepath.Base(f), err)
		case err != nil:
			failed++
			fmt.Fprintf(w, "FAIL %s/%s: %v\n", filepath.Base(filepath.Dir(f)), filepath.Base(f), err)
		case msg != "":
			rotated++
			fmt.Fprintf(w, "rotated %s\n", msg)
		}
	}
	fmt.Fprintf(w, "sweep: %d rotated, %d skipped as in use, %d failed\n", rotated, busy, failed)
	return failed
}

func mb(n int64) float64 { return float64(n) / (1 << 20) }
