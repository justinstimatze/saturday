package harness

import (
	"fmt"
	"io"
	"strings"
)

// Printer renders events as readable lines for a terminal pane or a log.
type Printer struct {
	W        io.Writer
	Thoughts bool // also print reasoning chunks
	midLine  bool
}

func (p *Printer) nl() {
	if p.midLine {
		fmt.Fprintln(p.W)
		p.midLine = false
	}
}

// Print writes one event.
func (p *Printer) Print(e Event) {
	ts := e.Time.Format("15:04:05")
	switch e.Kind {
	case KindPrompt:
		p.nl()
		fmt.Fprintf(p.W, "\n%s ── turn %d ── prompt\n> %s\n", ts, e.Turn, strings.ReplaceAll(strings.TrimSpace(e.Text), "\n", "\n> "))
	case KindText:
		fmt.Fprint(p.W, e.Text)
		p.midLine = !strings.HasSuffix(e.Text, "\n")
	case KindThought:
		if p.Thoughts {
			fmt.Fprint(p.W, e.Text)
			p.midLine = !strings.HasSuffix(e.Text, "\n")
		}
	case KindTool:
		if e.Tool == nil {
			return
		}
		// Updates without a status or title add nothing readable.
		if e.Tool.Title == "" && e.Tool.Status == "" {
			return
		}
		p.nl()
		fmt.Fprintf(p.W, "%s [tool %s] %s %s\n", ts, e.Tool.Kind, e.Tool.Title, e.Tool.Status)
	case KindPermission:
		p.nl()
		pe := e.Permission
		verdict := "DENIED"
		if pe.Allowed {
			verdict = "allowed"
		}
		fmt.Fprintf(p.W, "%s [permission %s] %s %v: %s (%s)\n", ts, pe.Kind, pe.Title, pe.Paths, verdict, pe.Reason)
	case KindUsage:
		// Context updates arrive often; only print the end-of-turn summary.
		if e.Text == UsageTurnEnd && e.Usage != nil {
			p.nl()
			fmt.Fprintf(p.W, "%s [usage] %s\n", ts, e.Usage.String())
		}
	case KindStop:
		p.nl()
		fmt.Fprintf(p.W, "%s ── turn %d stopped: %s\n", ts, e.Turn, e.StopReason)
	case KindState:
		p.nl()
		fmt.Fprintf(p.W, "%s [state] %s\n", ts, e.State)
	case KindNotice, KindError:
		p.nl()
		fmt.Fprintf(p.W, "%s [%s] %s\n", ts, e.Kind, e.Text)
	}
}

// String summarizes usage on one line.
func (u Usage) String() string {
	s := fmt.Sprintf("turns=%d in=%d out=%d total=%d", u.Turns, u.InputTokens, u.OutputTokens, u.TotalTokens)
	if u.CachedRead > 0 {
		s += fmt.Sprintf(" cached_read=%d", u.CachedRead)
	}
	if u.ThoughtTokens > 0 {
		s += fmt.Sprintf(" thought=%d", u.ThoughtTokens)
	}
	if u.ContextSize > 0 {
		s += fmt.Sprintf(" context=%d/%d", u.ContextUsed, u.ContextSize)
	}
	if u.Cost > 0 {
		s += fmt.Sprintf(" cost=%.4f%s", u.Cost, u.CostCurrency)
	}
	return s
}
