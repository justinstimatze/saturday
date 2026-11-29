package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sync"
	"time"

	"saturday/moshiclient"
)

// ackPhrases are the fixed candidate acks — short, content-free (nothing
// here could read as answering a question the user didn't ask), spoken
// the instant STT's turn-taking model considers a pause likely, before
// the real reply's routing/expansion has even run. Modeled on retired
// saturday-audio's V0.2.2 STOCK_PHRASES list, not ported literally.
var ackPhrases = []string{
	"On it.",
	"Got it.",
	"Right away.",
	"Sure thing.",
	"One sec.",
}

// ackPool holds ackPhrases pre-synthesized once, via a one-shot
// moshiclient TTS call each, at process startup — see newAckPool. Playing
// one back later is just sendAudio: no synthesis, no network call, no
// orchestrator/session dependency. Nil-safe: a nil *ackPool (synthesis
// failed at startup) makes random() always return nil, and callers treat
// that as "acks disabled" — never a required feature. One *ackPool is
// shared across every connected session (see main.go), so random() guards
// the *rand.Rand with a mutex — rand.Rand from rand.New is not itself
// safe for concurrent use.
type ackPool struct {
	mu    sync.Mutex
	clips [][]float64
	rng   *rand.Rand
}

// ackCFG is the TTS cfg coefficient every ack is synthesized at. It is part
// of the disk cache key, so changing it re-synthesizes.
const ackCFG = 1.5

// newAckPool synthesizes every ackPhrases entry via a standalone
// Dial->SendText->SendEOS->drain Recv()->Close round trip (moshiclient's
// TTS protocol has no session/streaming coupling — confirmed against
// moshiclient/tts.go). Returns an error if any phrase fails; callers
// should log and pass a nil *ackPool through rather than block server
// startup on it — acks are a latency nicety, not load-bearing.
//
// With a non-empty cacheDir, each clip is first looked up on disk and only
// synthesized on a miss, then written back. The TTS container scales to
// zero when idle, so without this every restart paid a cold synthesis of
// all five phrases. A cache write failure is logged by the caller's
// contract (it returns no error): the clip is still used from memory.
func newAckPool(ttsURL, apiKey string, voice moshiclient.TTSVoice, dialTimeout time.Duration, cacheDir string) (*ackPool, int, error) {
	p := &ackPool{rng: rand.New(rand.NewSource(time.Now().UnixNano()))}
	synthesized := 0
	for _, phrase := range ackPhrases {
		path := ""
		if cacheDir != "" {
			path = ackCachePath(cacheDir, ttsURL, voice, phrase)
			if pcm, err := readAckClip(path); err == nil {
				p.clips = append(p.clips, pcm)
				continue
			}
		}
		pcm, err := synthOnce(ttsURL, apiKey, voice, phrase, dialTimeout)
		if err != nil {
			return nil, synthesized, fmt.Errorf("synthesize ack %q: %w", phrase, err)
		}
		synthesized++
		if path != "" && len(pcm) > 0 {
			_ = writeAckClip(path, pcm)
		}
		p.clips = append(p.clips, pcm)
	}
	return p, synthesized, nil
}

// ackCachePath names a clip's cache file by a hash of everything that
// changes the audio: the TTS endpoint, voice, cfg and phrase text.
func ackCachePath(cacheDir, ttsURL string, voice moshiclient.TTSVoice, phrase string) string {
	h := sha256.New()
	for _, part := range []string{"ack-v1", ttsURL, string(voice), fmt.Sprint(ackCFG), phrase} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return filepath.Join(cacheDir, hex.EncodeToString(h.Sum(nil))[:32]+".f32")
}

// Clips are stored as raw little-endian float32 samples at
// moshiclient.SampleRate. sendAudio narrows every sample to float32 for the
// client (float64PCMToBytes), so storing float32 loses nothing that plays.
func readAckClip(path string) ([]float64, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) == 0 || len(b)%4 != 0 {
		return nil, fmt.Errorf("ack cache %s: bad size %d", path, len(b))
	}
	pcm := make([]float64, len(b)/4)
	for i := range pcm {
		pcm[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:])))
	}
	return pcm, nil
}

// writeAckClip writes through a temp file and rename, so a crash or a
// second process never leaves a truncated clip that would load as audio.
func writeAckClip(path string, pcm []float64) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	b := make([]byte, 4*len(pcm))
	for i, v := range pcm {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(float32(v)))
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".ack-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func synthOnce(ttsURL, apiKey string, voice moshiclient.TTSVoice, phrase string, dialTimeout time.Duration) ([]float64, error) {
	tts, err := moshiclient.DialTTS(ttsURL, apiKey, voice, ackCFG, dialTimeout)
	if err != nil {
		return nil, err
	}
	defer tts.Close()
	if err := tts.SendText(phrase); err != nil {
		return nil, err
	}
	if err := tts.SendEOS(); err != nil {
		return nil, err
	}
	var pcm []float64
	for {
		msg, err := tts.Recv()
		if err != nil {
			// Server closed the stream — same "not an error" contract as
			// drainTTSAudio: a closed connection after EOS is the normal
			// end of a synthesis turn.
			return pcm, nil
		}
		switch m := msg.(type) {
		case moshiclient.TTSAudioMessage:
			pcm = append(pcm, m.PCM...)
		case moshiclient.TTSErrorMessage:
			return nil, fmt.Errorf("tts error: %s", m.Message)
		}
	}
}

// random returns one cached ack clip, or nil if the pool is nil/empty.
func (p *ackPool) random() []float64 {
	if p == nil || len(p.clips) == 0 {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.clips[p.rng.Intn(len(p.clips))]
}
