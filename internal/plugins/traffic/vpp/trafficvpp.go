// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- VPP traffic control backend
// Related: logger_linux.go -- package-level loggerPtr initialized there

// Package trafficvpp implements the ze traffic-control Backend interface on
// top of VPP's binary API via GoVPP. It is registered under the name "vpp"
// alongside the kernel backend.
//
// Each class of an HTB or TBF qdisc becomes one VPP policer. A single class
// with no filter is bound to the interface output. Classes with protocol or
// dscp filters are reached through classify tables on the packets the interface
// receives. Every other qdisc type and the mark filter are refused at
// OnConfigVerify (Verify).
package trafficvpp

import (
	"log/slog"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/slogutil"
)

// loggerPtr is the package-level logger. Defaults to the "traffic.vpp"
// slog subsystem so reconciliation warnings and other diagnostics reach
// the operator through ze's normal logging surface. Stored atomically
// so a future consumer can swap handlers without races.
//
// Kept in the cross-platform package doc file so the init stays tied to
// package bootstrap; `logger()` lives in logger_linux.go next to its only
// caller (backend_linux.go) so the unused-symbol check stays clean on
// non-Linux builds.
var loggerPtr atomic.Pointer[slog.Logger]

func init() { //nolint:gochecknoinits // logger bootstrap only
	loggerPtr.Store(slogutil.LoggerWithDesc("traffic.vpp", "VPP traffic-control policer and classify backend"))
}
