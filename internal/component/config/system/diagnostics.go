// Design: docs/architecture/diagnostics/production-diagnostics.md -- the configured interval of background drift checks
// Related: system.go -- ExtractSystemConfig, which calls extractDriftInterval

package system

import (
	"strconv"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/slogutil"
)

const (
	// driftIntervalDefault is the default of system/diagnostics/drift-interval in
	// ze-system-conf.yang, in seconds. A parsed config holds no YANG default, so
	// an absent leaf takes this one. The test of this file checks that the two
	// are equal.
	driftIntervalDefault = 300
	// driftIntervalMax is the upper end of the range of the same leaf.
	driftIntervalMax = 86400
)

// extractDriftInterval answers the seconds between two background drift checks.
// Zero is what an operator wrote to turn them off, so an absent leaf is never
// zero.
func extractDriftInterval(sys *config.Tree) uint32 {
	diagnostics := sys.GetContainer("diagnostics")
	if diagnostics == nil {
		return driftIntervalDefault
	}
	written, ok := diagnostics.Get("drift-interval")
	if !ok {
		return driftIntervalDefault
	}
	seconds, err := strconv.ParseUint(written, 10, 32)
	if err == nil && seconds <= driftIntervalMax {
		return uint32(seconds)
	}
	// Every load path refuses such a value first, so a Ze defect put it here.
	slogutil.Logger("config.system").Warn("system diagnostics drift-interval is not a number from 0 to 86400, so background drift checks use the default interval",
		"code", diagnostic.CodeDoctorInternalDefect, "configured", written, "used", driftIntervalDefault)
	return driftIntervalDefault
}
