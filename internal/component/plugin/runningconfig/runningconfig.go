// Design: docs/architecture/plugin/plugin-system.md -- whether the configuration asks for a component
// Related: ../coordinator.go -- Coordinator.GetConfigTree, the tree this package reads

// Package runningconfig answers whether the configuration of this daemon asks
// for a component. A health row needs that answer, and it MUST NOT take it from
// the component itself: a component that stopped, or never started, would then
// lose the row that reports it.
package runningconfig

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// omission is what the start of this daemon left out of its configuration.
type omission struct {
	// written is the configuration as the operator wrote it, before the start
	// left something out. Nil when it could not be read again.
	written map[string]any
}

// startOmission is nil while the running configuration holds everything the
// operator wrote. The hub writes it, and every health request reads it.
var startOmission atomic.Pointer[omission]

// RecordStartOmission keeps the configuration as it was written, for a start
// that left a block or a feature out of the running one. The component that
// owned it is configured and down, and the running configuration alone no
// longer says so. A nil written means the text could not be read again.
// The caller MUST NOT change written afterwards.
func RecordStartOmission(written map[string]any) {
	startOmission.Store(&omission{written: written})
}

// ClearStartOmission forgets the omission. The hub MUST call it when a start
// begins, and when it accepts a reload: a reload refuses a configuration that
// it cannot serve whole, so an accepted one leaves nothing out.
func ClearStartOmission() {
	startOmission.Store(nil)
}

// Asks reports whether the configuration asks for a component. wanted judges
// one configuration, without its inactive parts, and MUST NOT change it.
//
// It judges the running configuration, and after a start that left something
// out it judges the written one too. When there is no configuration to read,
// the answer is true: a caller hides a row on false, and a failure that nobody
// could rule out must stay visible.
//
// Safe for concurrent use when wanted is.
func Asks(wanted func(active map[string]any) bool) bool {
	running := runningTree()
	if running == nil {
		return true
	}
	if wanted(config.ActiveConfigMap(running)) {
		return true
	}
	left := startOmission.Load()
	if left == nil {
		return false
	}
	if left.written == nil {
		return true
	}
	return wanted(config.ActiveConfigMap(left.written))
}

// runningTree answers the configuration in force, or nil when this process has
// none: no daemon runs here, or it has not published its server yet.
func runningTree() map[string]any {
	server := registry.GetPluginServer()
	// refuse-by-default: guards Asks -- nil makes Asks keep the row
	if server == nil {
		return nil
	}
	holder, ok := server.ReactorAny().(interface{ GetConfigTree() map[string]any })
	// refuse-by-default: guards Asks -- nil makes Asks keep the row
	if !ok {
		return nil
	}
	return holder.GetConfigTree()
}
