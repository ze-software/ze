// Design: docs/architecture/system-architecture.md -- defer crashlog.Init past early privilege drop for root ze start
// Related: ze_core_start_drop.go -- shouldDeferCrashlogForRootStart predicate
// Related: dispatch.go -- dispatchMain checks crashlog.ShouldSkipInit

//go:build ze_core

package main

import (
	"os"

	"github.com/ze-software/ze/internal/core/crashlog"
)

func init() {
	crashlog.RegisterSkipInit(func(binary string, args []string) bool {
		return shouldDeferCrashlogForRootStart(binary, args, os.Getuid())
	})
}
