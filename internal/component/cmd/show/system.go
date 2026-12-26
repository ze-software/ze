// Design: docs/guide/command-catalogue.md -- system/* operational commands
// Related: show.go -- sibling show handlers (uptime, warnings, errors, interface)
// Related: internal/component/host -- inventory library (DetectCPU/DetectPlatform)
//   used for the `hardware` enrichment below

package show

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"runtime"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// handleShowSystemMemory reports the current Go runtime memory statistics
// for the daemon process. Output is a flat JSON map with kebab-case keys
// matching MemStats field intent (alloc, total-alloc, sys, heap-in-use,
// heap-objects, num-gc). The `hardware` nested object surfaces the
// physical memory sizes and ECC counters from host inventory (Linux only;
// omitted entirely on platforms where inventory returns ErrUnsupported).
func handleShowSystemMemory(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	pluginName, hasPlugin, refusal := extractPluginPipeTarget(validated, "ze show runtime memory | limit plugin <name>")
	if refusal != nil {
		return refusal, nil
	}
	if hasPlugin {
		return inspectPluginRuntimeMemory(ctx, pluginName)
	}

	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	data := map[string]any{
		keyAlloc:       m.Alloc,
		keyTotalAlloc:  m.TotalAlloc,
		keySys:         m.Sys,
		keyHeapAlloc:   m.HeapAlloc,
		"heap-sys":     m.HeapSys,
		keyHeapInUse:   m.HeapInuse,
		keyHeapObjects: m.HeapObjects,
		keyStackInUse:  m.StackInuse,
		keyNumGC:       m.NumGC,
		keyGCCPUPct:    m.GCCPUFraction * 100,
	}
	if hw, err := host.DetectMemory(); err == nil && hw != nil {
		data["hardware"] = hw
	} else if err != nil && !errors.Is(err, host.ErrUnsupported) {
		data["hardware-error"] = err.Error()
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(data)}, nil
}

// handleShowSystemCPU reports goroutine count, logical CPU count, and
// GOMAXPROCS for the daemon process. The `hardware` nested object
// surfaces the physical CPU inventory (model, cores, hybrid layout,
// frequencies) on Linux; omitted on platforms where inventory returns
// ErrUnsupported so operators still get the runtime fields.
func handleShowSystemCPU(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	data := map[string]any{
		keyNumCPU:        runtime.NumCPU(),
		keyNumGoroutines: runtime.NumGoroutine(),
		keyMaxProcs:      runtime.GOMAXPROCS(0),
		keyGoVersion:     runtime.Version(),
	}
	if hw, err := host.DetectCPU(); err == nil && hw != nil {
		data["hardware"] = hw
	} else if err != nil && !errors.Is(err, host.ErrUnsupported) {
		data["hardware-error"] = err.Error()
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(data)}, nil
}

// handleShowSystemSubsystemList returns available subsystems with their state.
func handleShowSystemSubsystemList(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return pluginserver.SystemSubsystemListResponse(ctx), nil
}

// handleShowSystemDate reports the daemon's current wall-clock view in
// RFC3339, Unix seconds, and the configured timezone name. An absent NTP state
// provider refuses the command; a registered inactive provider adds no metadata.
func handleShowSystemDate(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	now := time.Now()
	zone, offset := now.Zone()
	data := map[string]any{
		"time":            now.Format(time.RFC3339),
		"unix":            now.Unix(),
		"unix-nano":       now.UnixNano(),
		"timezone":        zone,
		"utc-offset-secs": offset,
	}
	ntp, refusal := registry.GetNTPSyncInfo(func(name string) (map[string]any, error) {
		return querySystemMap(ctx, name)
	})
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}
	maps.Copy(data, ntp)
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map(data),
	}, nil
}

// querySystemMap reads a nested show document with the original request's
// cancellation and authorization. Runtime plugin replies are raw JSON; daemon
// replies can already be maps. Neither absence nor a failed reply is a document.
func querySystemMap(ctx *plugindispatch.CommandContext, name string) (map[string]any, error) {
	if ctx == nil {
		return nil, errors.New("the command has no daemon request context")
	}
	dispatcher := ctx.Dispatcher()
	if dispatcher == nil {
		return nil, errors.New("the daemon command dispatcher is unavailable")
	}
	response, err := dispatcher.Dispatch(ctx, name)
	if err != nil {
		return nil, err
	}
	if response == nil {
		return nil, fmt.Errorf("command %q returned no response", name)
	}
	if response.Status != plugin.StatusDone {
		if response.Error != "" {
			return nil, errors.New(response.Error)
		}
		return nil, fmt.Errorf("command %q returned status %q", name, response.Status)
	}
	switch data := response.Data.(type) {
	case plugin.Map:
		if data == nil {
			return nil, fmt.Errorf("command %q returned no data", name)
		}
		return map[string]any(data), nil
	case plugin.RawJSON:
		var document map[string]any
		if err := json.Unmarshal([]byte(data), &document); err != nil {
			return nil, fmt.Errorf("decode command %q document: %w", name, err)
		}
		if document == nil {
			return nil, fmt.Errorf("command %q returned a null document", name)
		}
		return document, nil
	default:
		return nil, fmt.Errorf("command %q returned %T, expected a document", name, response.Data)
	}
}
