// Design: docs/architecture/hub-architecture.md -- what a start leaves out of the configuration
// Related: main.go -- runYANGConfig records the omission
// Related: main_reload.go -- runReloadContext clears it when it accepts a reload
// Related: service_not_started.go -- the operator's report of the same blocks

package hub

import (
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/runningconfig"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// recordStartOmission keeps the written configuration when this start left a
// service block or a data-plane feature out of loaded.Tree. The daemon runs
// without that block, so its tree no longer says that the operator configured
// the service, and `show health` would drop the row of a service that is down.
// written MUST be the text that loaded was read from.
func recordStartOmission(written []byte, loaded *zeconfig.LoadConfigResult) {
	leftOut := len(loaded.ExcludedBlocks) + len(loaded.ExcludedDataPlane)
	if leftOut == 0 {
		return
	}
	tree, err := zeconfig.ParseTreeForValidation(string(written))
	if err != nil {
		// The loader parsed the same bytes with the same parser, so this is a
		// defect of Ze. Ze still starts: the nil record keeps every row that
		// could be hidden wrongly.
		slogutil.Logger("config").Warn("the configuration could not be read again after the start left part of it out, "+
			"so `show health` also lists components that are not configured", "error", err, "code", diagnostic.CodeDoctorInternalDefect)
		runningconfig.RecordStartOmission(nil)
		return
	}
	runningconfig.RecordStartOmission(tree.ToRunningMap())
}
