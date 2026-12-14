// Design: docs/contributing/spec-workflow.md -- the independent design judge
// Related: judge.go -- the coverage required before recording a verdict
package specdesign

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/ze-software/ze/internal/le/doc/readrecord"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	codexThreadEnv = "CODEX_THREAD_ID"
	codexPrefix    = "codex+"
)

func codexTranscriptPath(thread string) (string, error) {
	if !lepath.ValidSessionID(thread) {
		return "", errors.New("invalid Codex thread id: " + lepath.IDRule())
	}
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("locate Codex home: %w", err)
		}
		home = filepath.Join(user, ".codex")
	}
	sessions, err := os.OpenRoot(filepath.Join(home, "sessions"))
	if err != nil {
		return "", fmt.Errorf("open Codex sessions: %w", err)
	}
	defer sessions.Close() //nolint:errcheck // read-only
	matches, err := fs.Glob(sessions.FS(), "*/*/*/rollout-*-"+thread+".jsonl")
	if err != nil {
		return "", fmt.Errorf("find Codex rollout: %w", err)
	}
	if len(matches) != 1 {
		return "", fmt.Errorf("expected one Codex rollout for thread %s, found %d", thread, len(matches))
	}
	return filepath.Join(home, "sessions", matches[0]), nil
}

type codexRecord struct {
	Kind    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

type codexEvent struct {
	Type   string `json:"type"`
	Thread string `json:"thread_id"`
	Item   struct {
		Type    string                     `json:"type"`
		Command []string                   `json:"command"`
		CWD     string                     `json:"cwd"`
		Status  string                     `json:"status"`
		Exit    *int                       `json:"exit_code"`
		Body    string                     `json:"aggregated_output"`
		Changes map[string]json.RawMessage `json:"changes"`
	} `json:"item"`
	Name   string          `json:"name"`
	Input  string          `json:"input"`
	Output json.RawMessage `json:"output"`
}

// A fork copies its parent's session metadata and calls after the child's
// header. Only the first header identifies the owner of the rollout.
func codexReviewer(dec *json.Decoder, thread, root string) error {
	var header struct {
		Kind    string `json:"type"`
		Payload struct {
			ID     string `json:"id"`
			CWD    string `json:"cwd"`
			Source struct {
				Subagent struct {
					Spawn struct {
						Parent string `json:"parent_thread_id"`
					} `json:"thread_spawn"`
				} `json:"subagent"`
			} `json:"source"`
		} `json:"payload"`
	}
	if err := dec.Decode(&header); err != nil {
		return fmt.Errorf("read Codex subagent identity: %w", err)
	}
	meta := header.Payload
	if header.Kind != "session_meta" {
		return errors.New("the Codex rollout does not identify this thread")
	}
	if meta.ID != thread {
		return errors.New("the Codex rollout does not identify this thread")
	}
	parent := meta.Source.Subagent.Spawn.Parent
	if !lepath.ValidSessionID(parent) {
		return errors.New("the Codex judge must be a spawned subagent")
	}
	if parent == thread {
		return errors.New("the Codex judge cannot be its own parent")
	}
	if !filepath.IsAbs(meta.CWD) {
		return errors.New("the Codex reviewer started in a different checkout")
	}
	if canonicalCheckoutPath(meta.CWD) != root {
		return errors.New("the Codex reviewer started in a different checkout")
	}
	return nil
}

// Only credit a completed command when its output also reached the model.
// The shell event alone can include output discarded or truncated by code mode.
func loadCodexReads(root string, caller judgeCaller, spec string) (readCoverage, error) {
	file, err := os.Open(caller.transcriptPath) //nolint:gosec // selected by validated thread id
	if err != nil {
		return nil, fmt.Errorf("open Codex rollout: %w", err)
	}
	defer file.Close() //nolint:errcheck // read-only
	dec := json.NewDecoder(file)
	thread := strings.TrimPrefix(caller.fingerprint, codexPrefix)
	root = canonicalCheckoutPath(root)
	if err := codexReviewer(dec, thread, root); err != nil {
		return nil, err
	}
	reads := codexReads{root: root, files: make(map[string][]codexRead)}
	active := false
	var pending *codexRead
	for {
		var record codexRecord
		err := dec.Decode(&record)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse Codex rollout: %w", err)
		}
		if record.Kind != "event_msg" && record.Kind != "response_item" {
			continue
		}
		var event codexEvent
		if err := json.Unmarshal(record.Payload, &event); err != nil {
			return nil, fmt.Errorf("parse Codex event: %w", err)
		}
		if record.Kind == "event_msg" {
			if event.Thread != thread {
				continue
			}
			if event.Type == "thread_settings_applied" {
				active = true
			}
			if !active {
				continue
			}
			if event.Type != "item_completed" {
				continue
			}
			for path := range event.Item.Changes {
				if rel, ok := relativeToCheckout(root, root, path); ok && rel == spec {
					return nil, fmt.Errorf("this Codex thread edited %s", spec)
				}
			}
			if event.Item.Type == "CommandExecution" {
				pending = event.read(root)
				if pending == nil && event.edited(spec) {
					return nil, fmt.Errorf("this Codex thread edited %s", spec)
				}
			}
			continue
		}
		if !active {
			continue
		}
		switch event.Type {
		case "custom_tool_call":
			patch := event.Name == "apply_patch" || strings.Contains(event.Input, "tools.apply_patch(")
			if patch && strings.Contains(event.Input, filepath.Base(spec)) {
				return nil, fmt.Errorf("this Codex thread edited %s", spec)
			}
		case "custom_tool_call_output", "function_call_output":
			if pending == nil {
				continue
			}
			if strings.HasPrefix(string(event.Output), `"Script running with cell ID `) {
				continue
			}
			if codexVisible(event.Output, pending.body) {
				reads.files[pending.path] = append(reads.files[pending.path], *pending)
			}
			pending = nil
		}
	}
	if !active {
		return nil, errors.New("no activity for this Codex subagent in its rollout")
	}
	return reads, nil
}

// Shell writes have no patch event. Inspect redirects and command arguments
// separately so redirecting diagnostics while reading a spec stays harmless.
func (e *codexEvent) edited(spec string) bool {
	if len(e.Item.Command) == 0 {
		return false
	}
	command := e.Item.Command[len(e.Item.Command)-1]
	name := filepath.Base(spec)
	if !strings.Contains(command, name) {
		return false
	}
	file, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil {
		return true
	}
	target := func(word *syntax.Word) bool {
		raw := command[word.Pos().Offset():word.End().Offset()]
		return filepath.Base(strings.Trim(raw, "\"'")) == name
	}
	edited := false
	syntax.Walk(file, func(node syntax.Node) bool {
		if edited {
			return false
		}
		switch n := node.(type) {
		case *syntax.Redirect:
			// Input redirections never write the spec.
			//exhaustive:ignore
			switch n.Op {
			case syntax.RdrOut, syntax.AppOut, syntax.RdrAll, syntax.AppAll, syntax.RdrClob, syntax.AppClob, syntax.RdrAllClob, syntax.AppAllClob, syntax.RdrInOut:
				edited = target(n.Word)
			}
		case *syntax.CallExpr:
			if len(n.Args) == 0 {
				return true
			}
			args := n.Args[1:]
			switch filepath.Base(n.Args[0].Lit()) {
			case "cp", "mv", "install":
				if len(args) > 0 {
					edited = target(args[len(args)-1])
				}
			case "tee", "rm", "truncate", "touch":
				edited = slices.ContainsFunc(args, target)
			case "sed", "perl":
				edited = slices.ContainsFunc(args, target) && slices.ContainsFunc(args, func(w *syntax.Word) bool { return strings.HasPrefix(w.Lit(), "-i") })
			case "python", "python3", "apply_patch":
				edited = strings.Contains(command, "write_text(") || strings.Contains(command, "write_bytes(") || strings.Contains(command, "apply_patch")
			}
		}
		return !edited
	})
	return edited
}

func codexVisible(output json.RawMessage, body string) bool {
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(output, &blocks) != nil {
		return false
	}
	for _, block := range blocks {
		if block.Type == "input_text" && block.Text == body {
			return true
		}
	}
	return false
}

type codexReads struct {
	root  string
	files map[string][]codexRead
}

type codexRead struct {
	path, body  string
	first, last int
}

// Accept only a single literal read. Pipelines and shell expansion can change
// both the source of the bytes and their line numbers.
var codexCommand = regexp.MustCompile(`^(cat|sed -n '(\d+),(\d+)p') ([a-zA-Z0-9_./-]+)$`)

func (e *codexEvent) read(root string) *codexRead {
	item := &e.Item
	if item.Status != "completed" {
		return nil
	}
	if item.Exit == nil {
		return nil
	}
	if *item.Exit != 0 {
		return nil
	}
	if len(item.Command) != 3 {
		return nil
	}
	if item.Command[1] != "-lc" {
		return nil
	}
	match := codexCommand.FindStringSubmatch(item.Command[2])
	if match == nil {
		return nil
	}
	cwd, err := url.Parse(item.CWD)
	if err != nil {
		return nil
	}
	if !filepath.IsAbs(cwd.Path) {
		return nil
	}
	if cwd.Scheme != "file" {
		return nil
	}
	if cwd.Host != "" {
		return nil
	}
	if canonicalCheckoutPath(cwd.Path) != root {
		return nil
	}
	path, ok := relativeToCheckout(root, root, match[4])
	// refuse-by-default: guards loadCodexReads -- an unverified range earns no credit
	if !ok {
		return nil
	}
	read := &codexRead{path: path, body: item.Body}
	if match[1] == "cat" {
		return read
	}
	read.first, ok = parseIntAtLeast(match[2], 1)
	// refuse-by-default: guards loadCodexReads -- an unverified range earns no credit
	if !ok {
		return nil
	}
	read.last, ok = parseIntAtLeast(match[3], read.first)
	// refuse-by-default: guards loadCodexReads -- an unverified range earns no credit
	if !ok {
		return nil
	}
	return read
}

func (r codexReads) doorRead(door string) (bool, error) {
	return r.covered(door, 0, 0)
}

func (r codexReads) sectionRead(page string, section readrecord.Section) (bool, error) {
	return r.covered(page, section.Start, section.Through)
}

// A door or whole-file read accepts one whole cat or stitched sed -n ranges
// covering lines 1..totalLines. For a section, combine exact ranges including
// its closing heading at their current line numbers.
func (r codexReads) covered(path string, first, last int) (bool, error) {
	body, err := os.ReadFile(filepath.Join(r.root, path)) //nolint:gosec // checkout document
	if err != nil {
		return false, fmt.Errorf("check Codex read of %s: %w", path, err)
	}
	current := string(body)
	lines := strings.SplitAfter(current, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	covered := make([]bool, len(lines))
	for _, read := range r.files[path] {
		if read.first == 0 {
			if read.body == current {
				return true, nil
			}
			continue
		}
		if read.first > len(lines) {
			continue
		}
		start, end := read.first-1, min(read.last, len(lines))
		if read.body != strings.Join(lines[start:end], "") {
			continue
		}
		for i := start; i < end; i++ {
			covered[i] = true
		}
	}
	if first == 0 {
		if len(lines) == 0 {
			return false, nil
		}
		return !slices.Contains(covered, false), nil
	}
	if first < 1 {
		return false, nil
	}
	if last < first {
		return false, nil
	}
	if last > len(lines) {
		return false, nil
	}
	return !slices.Contains(covered[first-1:last], false), nil
}
