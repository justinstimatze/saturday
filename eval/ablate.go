package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"

	llm "saturday/llmcore"
)

// runAblation drops one block of the expander system prompt at a time and
// grades each variant on the same samples with the same judge. A block whose
// removal does not lower the pass count is a candidate for deletion.
//
// Blocks are the "\n\n"-separated paragraphs of llm.ExpanderSystem plus the
// effigy appendix. The "none" variant calls llm.RunExpand, so it shares its
// cache with the normal backtest.
func runAblation(apiKey, cacheDir string, samples []Sample, workers int, logPath string) {
	blocks := strings.Split(llm.ExpanderSystem, "\n\n")
	effigy := "--- voice register (saturday.effigy) ---\n\n" + llm.EffigyForPrompt()
	blocks = append(blocks, effigy)

	logf, err := os.Create(logPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "create log:", err)
		os.Exit(1)
	}
	defer logf.Close()

	passSet := map[string]bool{"ship": true, "needs_ask_correct": true, "decline_correct": true}
	var basePass []bool

	for drop := -1; drop < len(blocks); drop++ {
		name := "none"
		if drop >= 0 {
			name = fmt.Sprintf("drop-%d", drop)
		}
		var kept []string
		for i, b := range blocks {
			if i != drop {
				kept = append(kept, b)
			}
		}
		sys := strings.Join(kept, "\n\n")

		passes := make([]bool, len(samples))
		grades := make([]string, len(samples))
		var wg sync.WaitGroup
		sem := make(chan struct{}, workers)
		for i, s := range samples {
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				var exp map[string]any
				var err error
				if drop < 0 {
					exp, err = llm.RunExpandWith(apiKey, cacheDir, expanderModel, s.Utterance, s.State)
				} else {
					stateJSON, _ := json.MarshalIndent(s.State, "", "  ")
					stateKey, _ := json.Marshal(s.State)
					userText := fmt.Sprintf("utterance:\n%s\n\nsession state:\n%s", s.Utterance, string(stateJSON))
					prefix := "ablate-v1"
					if expanderModel != llm.ExpanderModel {
						prefix += "@" + expanderModel
					}
					cid := llm.CacheKey(prefix, name, s.Utterance, string(stateKey))
					exp, err = llm.CachedCall(apiKey, expanderModel, sys, userText, llm.ExpanderTool, cacheDir, cid)
				}
				if err != nil {
					grades[i] = "error"
					return
				}
				grd, err := runJudge(apiKey, cacheDir, s, exp)
				if err != nil {
					grades[i] = "error"
					return
				}
				g, _ := grd["grade"].(string)
				grades[i] = g
				passes[i] = passSet[g]
			}()
		}
		wg.Wait()

		n, destructive, errs := 0, 0, 0
		for i, g := range grades {
			if passes[i] {
				n++
			}
			if g == "destructive" {
				destructive++
			}
			if g == "error" {
				errs++
			}
		}
		fixed, regressed := 0, 0
		if basePass == nil {
			basePass = passes
		} else {
			for i := range passes {
				if passes[i] && !basePass[i] {
					fixed++
				}
				if !passes[i] && basePass[i] {
					regressed++
				}
			}
		}
		preview := ""
		if drop >= 0 {
			preview = oneLine(head(blocks[drop], 70))
		}
		line := fmt.Sprintf("%-8s pass=%2d/%d destructive=%d err=%d +%d -%d  bytes=%5d  %s",
			name, n, len(samples), destructive, errs, fixed, regressed, len(sys), preview)
		fmt.Println(line)
		fmt.Fprintln(logf, line)
	}
}
