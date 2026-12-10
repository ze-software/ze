// Design: docs/architecture/diagnostics/procfs-diagnostics.md -- goroutine dump via runtime.Stack
// Related: system.go -- existing system-cpu handler reports goroutine count

package show

import (
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

// enumeration: gated by TestGoroutineModesMatchTheModel
const (
	goroutineFullBufSize = 16 << 20 // 16 MB
	goroutineModeSummary = "summary"
	goroutineModeBlocked = "blocked"
	goroutineModeFull    = "full"
)

// goroutineFullGuard deduplicates concurrent full goroutine dumps so only
// one 16 MB allocation happens at a time. Waiters share the result.
var goroutineFullGuard struct {
	mu      sync.Mutex
	running bool
	result  string
	done    chan struct{}
}

func init() {
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-cmd:show-system-goroutines", Handler: handleShowSystemGoroutines},
	)
	// One document: the total, the count per state, and the blocked or full
	// stacks the mode asks for.
	command.RegisterShape([]string{"show system goroutines"}, command.ShapeDoc)
	command.RegisterPipeFilters([]string{"show system goroutines"},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Select the goroutine view by mode (summary, blocked, full), or inspect a running plugin process by endpoint name",
			Argument:    command.ArgText,
			Keys:        []string{limitKeyPlugin, limitKeyMode},
		},
		command.PipeFilter{
			Name:        pipeOpSummary,
			Description: "Show the goroutine total and the count per state (the default)",
			Argument:    command.ArgNone,
		},
		command.PipeFilter{
			Name:        pipeOpRecursive,
			Description: "Dump every goroutine stack, up to 16 MB (same as | limit mode full)",
			Argument:    command.ArgNone,
		},
	)
}

func handleShowSystemGoroutines(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	mode, refusal := goroutineMode(validated)
	if refusal != nil {
		return refusal, nil
	}

	pluginName, hasPlugin, refusal := extractPluginPipeTarget(validated, "ze show system goroutines | limit plugin <name>")
	if refusal != nil {
		return refusal, nil
	}
	if hasPlugin {
		return inspectPluginGoroutines(ctx, pluginName, mode)
	}

	switch mode {
	case goroutineModeFull:
		return goroutinesFull()
	case goroutineModeBlocked:
		return goroutinesFiltered(true)
	default:
		return goroutinesFiltered(false)
	}
}

func goroutinesFull() (*plugin.Response, error) {
	g := &goroutineFullGuard
	g.mu.Lock()
	if g.running {
		ch := g.done
		g.mu.Unlock()
		<-ch
		g.mu.Lock()
		res := g.result
		g.mu.Unlock()
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{keyMode: goroutineModeFull, keyStacks: res},
		}, nil
	}
	g.running = true
	g.done = make(chan struct{})
	g.mu.Unlock()

	buf := make([]byte, goroutineFullBufSize)
	n := runtime.Stack(buf, true)
	stacks := string(buf[:n])

	g.mu.Lock()
	g.result = stacks
	g.running = false
	close(g.done)
	g.mu.Unlock()

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{keyMode: goroutineModeFull, keyStacks: stacks},
	}, nil
}

var blockedStates = map[string]bool{
	"chan receive":   true,
	"select":         true,
	"semacquire":     true,
	"IO wait":        true,
	"chan send":      true,
	"sync.Cond.Wait": true,
}

type goroutineInfo struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Stack string `json:"stack"`
}

func goroutinesFiltered(onlyBlocked bool) (*plugin.Response, error) {
	buf := make([]byte, 1<<20) // 1 MB initial; grows if needed
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		if len(buf) >= goroutineFullBufSize {
			buf = buf[:n]
			break
		}
		buf = make([]byte, min(len(buf)*2, goroutineFullBufSize))
	}
	mode := goroutineModeSummary
	if onlyBlocked {
		mode = goroutineModeBlocked
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(buildGoroutinesMap(mode, string(buf)))}, nil
}

func buildGoroutinesMap(mode, stacks string) map[string]any {
	if mode == goroutineModeFull {
		return map[string]any{keyMode: goroutineModeFull, keyStacks: stacks}
	}

	onlyBlocked := mode == goroutineModeBlocked
	goroutines := parseGoroutineStacks(stacks)

	counts := map[string]int{}
	var filtered []goroutineInfo
	for _, g := range goroutines {
		counts[g.State]++
		if onlyBlocked && !blockedStates[g.State] {
			continue
		}
		filtered = append(filtered, g)
	}

	result := map[string]any{
		triageKeyTotal: len(goroutines),
		"by-state":     counts,
	}
	if onlyBlocked {
		result[keyMode] = goroutineModeBlocked
		result["blocked"] = filtered
		result["blocked-count"] = len(filtered)
	} else {
		result[keyMode] = goroutineModeSummary
	}
	return result
}

func parseGoroutineStacks(stacks string) []goroutineInfo {
	var result []goroutineInfo
	for block := range strings.SplitSeq(stacks, "\n\n") {
		block = strings.TrimSpace(block)
		if block == "" {
			continue
		}
		header, stack, _ := strings.Cut(block, "\n")
		id, state := parseGoroutineHeader(header)
		if id == "" {
			continue
		}
		result = append(result, goroutineInfo{
			ID:    id,
			State: state,
			Stack: stack,
		})
	}
	return result
}

func parseGoroutineHeader(header string) (id, state string) {
	if !strings.HasPrefix(header, "goroutine ") {
		return "", ""
	}
	rest := header[len("goroutine "):]
	id, rest, ok := strings.Cut(rest, " ")
	if !ok {
		return "", ""
	}
	bracketStart := strings.IndexByte(rest, '[')
	bracketEnd := strings.IndexByte(rest, ']')
	if bracketStart < 0 || bracketEnd < 0 || bracketEnd <= bracketStart {
		return id, "unknown"
	}
	state = rest[bracketStart+1 : bracketEnd]
	if s, _, found := strings.Cut(state, ","); found {
		state = s
	}
	return id, state
}

// keyStacks is the answer key that holds the goroutine stack dump.
const keyStacks = "stacks"

// goroutineModes is the closed set of words `| limit mode` accepts on
// `show system goroutines`, each one an arm of handleShowSystemGoroutines.
var goroutineModes = []string{goroutineModeBlocked, goroutineModeFull, goroutineModeSummary}

// goroutineMode reads the view `show system goroutines` answers: `| limit mode
// <word>`, `| recursive` (the full dump) or `| summary`, and the summary when
// none is given. A word outside goroutineModes, a typed argument, or two
// views that disagree are refused rather than answered as the summary.
func goroutineMode(validated command.ValidatedArgs) (string, *plugin.Response) {
	const example = "ze show system goroutines | limit mode blocked"
	if args := validated.Tokens(); len(args) > 0 {
		return "", plugin.OperatorErrorResponse(opererr.New(
			"show system goroutines: unknown option "+strconv.Quote(args[0]),
			"the goroutine view is chosen by | limit mode, | summary or | recursive",
			example,
		))
	}
	ops := validated.PipeOperations()
	mode, present, refusal := extractLimitKeyValue(ops, limitKeyMode, example)
	if refusal != nil {
		return "", refusal
	}
	if present {
		if !slices.Contains(goroutineModes, mode) {
			return "", plugin.OperatorErrorResponse(opererr.New(
				"show system goroutines: unknown mode "+strconv.Quote(mode),
				"| limit mode accepts "+strings.Join(goroutineModes, ", "),
				example,
			))
		}
	}
	recursive := command.HasPipeOperation(ops, pipeOpRecursive)
	if command.HasPipeOperation(ops, pipeOpSummary) {
		if recursive {
			return "", plugin.OperatorErrorResponse(opererr.New(
				"show system goroutines: | summary conflicts with | recursive",
				"| summary answers the counts alone and | recursive the full stack dump; give one",
				"ze show system goroutines | summary",
			))
		}
		if present && mode != goroutineModeSummary {
			return "", plugin.OperatorErrorResponse(opererr.New(
				"show system goroutines: | summary conflicts with | limit mode "+mode,
				"| summary is the counts view, the same view as | limit mode summary",
				"ze show system goroutines | limit mode "+mode,
			))
		}
		return goroutineModeSummary, nil
	}
	if recursive {
		if present && mode != goroutineModeFull {
			return "", plugin.OperatorErrorResponse(opererr.New(
				"show system goroutines: | recursive conflicts with | limit mode "+mode,
				"| recursive is the full stack dump, the same view as | limit mode full",
				example,
			))
		}
		mode = goroutineModeFull
	}
	if !present {
		if mode == "" {
			mode = goroutineModeSummary
		}
	}
	return mode, nil
}
