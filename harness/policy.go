package harness

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

// PermissionRequest is what a policy sees for one session/request_permission.
type PermissionRequest struct {
	Session  SessionID
	Cwd      string
	Kind     string // ACP tool kind: read, edit, delete, move, search, execute, think, fetch, switch_mode, other, or empty
	Title    string
	Paths    []string // file paths from the tool call's locations and raw input
	RawInput json.RawMessage
}

// Decision is a policy's answer.
type Decision struct {
	Allow  bool
	Reason string
}

// PermissionPolicy decides a permission request. It runs on the connection's
// read loop, so it must not block.
type PermissionPolicy func(PermissionRequest) Decision

// PolicyDeny rejects everything.
func PolicyDeny(PermissionRequest) Decision {
	return Decision{Reason: "policy deny: everything is rejected"}
}

// PolicyAllow approves everything. Only for a throwaway directory.
func PolicyAllow(PermissionRequest) Decision {
	return Decision{Allow: true, Reason: "policy allow: everything is approved"}
}

// PolicyCwd is the conservative default. Reads, searches, fetches and
// thinking are approved. Edits, deletes and moves are approved only when
// every path they touch lies inside the session directory or one of
// extraWrite; a write with no path the client can see is rejected. Execution
// is approved unless denyExec, since a command line cannot be path-checked
// (run the agent with its own sandbox for that). Anything else, including
// mode switches, is rejected.
func PolicyCwd(denyExec bool, extraWrite ...string) PermissionPolicy {
	return func(r PermissionRequest) Decision {
		switch r.Kind {
		case "read", "search", "think", "fetch":
			return Decision{Allow: true, Reason: "read-only kind"}
		case "execute":
			if denyExec {
				return Decision{Reason: "execution is denied by flag"}
			}
			return Decision{Allow: true, Reason: "execute allowed; the agent's own sandbox bounds it"}
		case "edit", "delete", "move":
			return writeDecision(r, extraWrite)
		case "", "other":
			// Unlabelled calls: treat one that names paths as a write and
			// one that names none as read-only.
			if len(r.Paths) > 0 {
				return writeDecision(r, extraWrite)
			}
			return Decision{Allow: true, Reason: "no paths named"}
		default:
			return Decision{Reason: "kind " + r.Kind + " is not allowed"}
		}
	}
}

func writeDecision(r PermissionRequest, extra []string) Decision {
	if len(r.Paths) == 0 {
		return Decision{Reason: "write names no path to check"}
	}
	roots := append([]string{r.Cwd}, extra...)
	for _, p := range r.Paths {
		ok := false
		for _, root := range roots {
			if within(root, r.Cwd, p) {
				ok = true
				break
			}
		}
		if !ok {
			return Decision{Reason: fmt.Sprintf("write outside %s: %s", r.Cwd, p)}
		}
	}
	return Decision{Allow: true, Reason: "all paths inside the session directory"}
}

// within reports whether path p (relative paths are taken against cwd) lies
// inside root, after resolving symlinks on the longest existing prefix.
func within(root, cwd, p string) bool {
	if strings.HasPrefix(p, "~") {
		return false
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	rp, rr := resolve(p), resolve(root)
	rel, err := filepath.Rel(rr, rp)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// resolve cleans p and follows symlinks for as much of it as exists.
func resolve(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for cur := p; ; {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

// pathsFromRaw collects string values stored under keys that look like paths.
func pathsFromRaw(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	var out []string
	var walk func(key string, v any)
	walk = func(key string, v any) {
		switch t := v.(type) {
		case map[string]any:
			for k, x := range t {
				walk(strings.ToLower(k), x)
			}
		case []any:
			for _, x := range t {
				walk(key, x)
			}
		case string:
			for _, hint := range []string{"path", "file", "target", "dir", "uri"} {
				if strings.Contains(key, hint) && t != "" {
					out = append(out, strings.TrimPrefix(t, "file://"))
					return
				}
			}
		}
	}
	walk("", v)
	return out
}
