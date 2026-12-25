// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/bgp/format.

package format

import (
	"log/slog"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/slogutil"
)

const (
	// CodeDoctorBGPTextNLRIUnsplittable is the doctor diagnostic code logged when
	// the native text UPDATE formatter encounters an NLRI field that failed to
	// split into individual routes and emits an `nlri-error` section instead.
	CodeDoctorBGPTextNLRIUnsplittable = "doctor-bgp-text-nlri-unsplittable"

	fixTextNLRIUnsplittable = "ze show errors"
)

var formatLoggerFunc atomic.Pointer[func() *slog.Logger]

func init() {
	base := slogutil.LazyLoggerWithDesc("bgp.format", "BGP wire message JSON and text formatting")
	formatLoggerFunc.Store(&base)

	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  CodeDoctorBGPTextNLRIUnsplittable,
		Title: "BGP text event NLRI field could not be split",
		Description: "The BGP native text event formatter encountered an announced or withdrawn NLRI field whose wire bytes could not be split into individual routes. " +
			"The formatter emitted a top-level `nlri-error` section carrying the reason token and raw bytes rather than silently omitting the family. " +
			"Remedy: inspect recent errors with ze show errors and check the sending peer's session and negotiated address families with ze show bgp.",
		Examples: []string{
			"ze show doctor",
			fixTextNLRIUnsplittable,
			"ze show diagnostic " + CodeDoctorBGPTextNLRIUnsplittable,
		},
	}); err != nil {
		panic("BUG: bgp format: doctor code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeDoctorBGPTextNLRIUnsplittable}); err != nil {
		panic("BUG: bgp format: event code registration refused: " + err.Error())
	}
}

func formatLogger() *slog.Logger {
	if fn := formatLoggerFunc.Load(); fn != nil && *fn != nil {
		return (*fn)()
	}
	return slog.Default()
}
