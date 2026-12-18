package harness

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
)

// The control socket lets other local tools inject into a running session.
// It speaks one JSON object per line. Requests:
//
//	{"op":"inject","text":"..."}  -> {"ok":true,"turn":N}
//	{"op":"state"}                -> {"ok":true,"state":"idle","usage":{...}}
//	{"op":"cancel"}               -> {"ok":true}
//	{"op":"observe"}              -> a stream of Event lines until either side closes
//
// The socket is mode 0600 inside a 0700 directory, so only the same user can
// reach it.

// ControlRequest is a request line.
type ControlRequest struct {
	Op   string `json:"op"`
	Text string `json:"text,omitempty"`
}

// ControlReply is a reply line.
type ControlReply struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	Turn  int    `json:"turn,omitempty"`
	State State  `json:"state,omitempty"`
	Usage *Usage `json:"usage,omitempty"`
}

// Serve listens on path and serves one session until ctx ends.
func Serve(ctx context.Context, h Harness, id SessionID, path string) error {
	if len(path) > 100 {
		return fmt.Errorf("harness: socket path is %d bytes, over the ~108 a unix socket allows; pass a shorter --sock", len(path))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// A live socket means another run owns this name; a stale file is replaced.
	if c, err := net.Dial("unix", path); err == nil {
		c.Close()
		return fmt.Errorf("harness: %s is already served by a running session", path)
	}
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	_ = os.Chmod(path, 0o600)
	go func() {
		<-ctx.Done()
		ln.Close()
		os.Remove(path)
	}()
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer c.Close()
			serveConn(ctx, h, id, c)
		}()
	}
}

func serveConn(ctx context.Context, h Harness, id SessionID, c net.Conn) {
	enc := json.NewEncoder(c)
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var req ControlRequest
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			_ = enc.Encode(ControlReply{Error: "bad request: " + err.Error()})
			continue
		}
		switch req.Op {
		case "inject":
			turn, err := h.Inject(id, req.Text)
			_ = enc.Encode(reply(err, ControlReply{OK: true, Turn: turn}))
		case "state":
			st, err := h.State(id)
			u, _ := h.Usage(id)
			_ = enc.Encode(reply(err, ControlReply{OK: true, State: st, Usage: &u}))
		case "cancel":
			_ = enc.Encode(reply(h.Cancel(id), ControlReply{OK: true}))
		case "observe":
			events, cancel, err := h.Observe(id)
			if err != nil {
				_ = enc.Encode(ControlReply{Error: err.Error()})
				return
			}
			defer cancel()
			_ = enc.Encode(ControlReply{OK: true})
			go func() { // a client that hangs up ends the stream
				for sc.Scan() {
				}
				cancel()
			}()
			for e := range events {
				if enc.Encode(e) != nil {
					return
				}
			}
			return
		default:
			_ = enc.Encode(ControlReply{Error: "unknown op " + req.Op})
		}
	}
}

func reply(err error, ok ControlReply) ControlReply {
	if err != nil {
		return ControlReply{Error: err.Error()}
	}
	return ok
}

// Client talks to a Serve socket.
type Client struct{ Path string }

func (c Client) call(req ControlRequest) (ControlReply, error) {
	conn, err := net.Dial("unix", c.Path)
	if err != nil {
		return ControlReply{}, err
	}
	defer conn.Close()
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return ControlReply{}, err
	}
	var r ControlReply
	if err := json.NewDecoder(conn).Decode(&r); err != nil {
		return ControlReply{}, err
	}
	if !r.OK {
		return r, errors.New(r.Error)
	}
	return r, nil
}

// Inject queues text and returns its turn number.
func (c Client) Inject(text string) (int, error) {
	r, err := c.call(ControlRequest{Op: "inject", Text: text})
	return r.Turn, err
}

// Status returns the session's state and usage.
func (c Client) Status() (ControlReply, error) { return c.call(ControlRequest{Op: "state"}) }

// Cancel stops the running turn and drops the queue.
func (c Client) Cancel() error { _, err := c.call(ControlRequest{Op: "cancel"}); return err }

// Observe streams events to fn until fn returns false or the stream ends.
func (c Client) Observe(fn func(Event) bool) error { return c.observe(fn, nil) }

// observe is Observe with a hook that runs once the server has registered
// the subscription, so a caller can act knowing no later event is missed.
func (c Client) observe(fn func(Event) bool, ready func()) error {
	conn, err := net.Dial("unix", c.Path)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := json.NewEncoder(conn).Encode(ControlRequest{Op: "observe"}); err != nil {
		return err
	}
	dec := json.NewDecoder(conn)
	var ack ControlReply
	if err := dec.Decode(&ack); err != nil {
		return err
	}
	if !ack.OK {
		return errors.New(ack.Error)
	}
	if ready != nil {
		ready()
	}
	for {
		var e Event
		if err := dec.Decode(&e); err != nil {
			return nil
		}
		if !fn(e) {
			return nil
		}
	}
}

// SendAndWait injects text and calls fn for every event of that turn until
// it stops. It returns the stop reason, or "dead" if the agent went away.
func (c Client) SendAndWait(text string, fn func(Event)) (string, error) {
	evs := make(chan Event, 4096)
	ready := make(chan struct{})
	obsErr := make(chan error, 1)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		defer close(evs)
		obsErr <- c.observe(func(e Event) bool {
			select {
			case evs <- e:
				return true
			case <-stop:
				return false
			}
		}, func() { close(ready) })
	}()
	select {
	case <-ready:
	case err := <-obsErr:
		return "", err
	}
	turn, err := c.Inject(text)
	if err != nil {
		return "", err
	}
	for e := range evs {
		if e.Kind == KindState && e.State == StateDead {
			fn(e)
			return "dead", nil
		}
		if e.Turn != turn {
			continue
		}
		fn(e)
		if e.Kind == KindStop {
			return e.StopReason, nil
		}
	}
	return "", errors.New("stream ended before the turn stopped")
}
