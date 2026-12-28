// Design: docs/architecture/system-architecture.md -- early privilege drop and root startup guards
// Related: ze_core_start.go -- cmdStart entry point
// Related: register_crashlog_drop.go -- registers crashlog.Init skip predicate for root ze start
// Related: dispatch.go -- dispatchMain crashlog initialization

//go:build ze_core

package main

import (
	"errors"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
)

// earlyDropConfigFromBytes resolves the target user and group before the store
// opens for explicit-file and stdin starts. OS environment `ze.user` takes
// precedence over config `environment { daemon { user ...; } }`. Config
// extraction uses FirstPass without mutating the daemon environment so
// PublishEnvironment remains the sole writer after full config selection
// (docs/architecture/hub-architecture.md).
func earlyDropConfigFromBytes(data []byte, configPath string) privilege.DropConfig {
	cfg := privilege.DropConfigFromEnv()
	if cfg.User != "" {
		return cfg
	}
	if len(data) == 0 {
		return cfg
	}
	fp, err := config.FirstPass(string(data), configPath, nil)
	// refuse-by-default: guards cmdStart -- a malformed config falls through to ReadConfigForStart's normal parse error reporting without guessing a target user
	if err != nil {
		return cfg
	}
	if daemon := fp.Environment["daemon"]; daemon != nil {
		if user := daemon["user"]; user != "" {
			cfg.User = user
		}
	}
	return cfg
}

// shouldDeferCrashlogForRootStart reports whether dispatchMain must defer
// crashlog.Init until after early privilege drop. Deferral applies only when
// uid 0 launches `ze start` (or `ze -f <file>`, which dispatches directly to
// cmdStart), preventing root from creating `<crashDir>/.pending` as 0700 root
// before privilege.Drop runs.
func shouldDeferCrashlogForRootStart(binary string, args []string, uid int) bool {
	if uid != 0 {
		return false
	}
	if binary != "ze" {
		return false
	}
	table := buildCLIEnvFlagTable()
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return i+1 < len(args) && args[i+1] == "start"
		}
		if arg == "-f" {
			// `-f <file>` dispatches straight to cmdStart in zeDispatch.
			return i+1 < len(args)
		}
		switch arg {
		case "-d", "--debug", flagStartInsecureWeb, flagStartWebOnly:
			continue
		}
		if strings.HasPrefix(arg, "--") {
			name, _, hasEq := strings.Cut(arg, "=")
			switch name {
			case flagPlugin, flagStartMCP, flagStartWeb:
				if !hasEq {
					i++
				}
				continue
			}
			spec, answer := lookupCLIEnvOrConfigFlag(table, name)
			if answer == config.CLIOptionUnknown {
				return false
			}
			// A refused option is stepped over too: root must not create the
			// crash directory for a start that is about to refuse it.
			if spec.takesNextWord(hasEq) {
				i++
			}
			continue
		}
		if strings.HasPrefix(arg, "-") {
			return false
		}
		return arg == "start"
	}
	return false
}

// bareStartStorePermissionError wraps storage.ErrPermissions on a root bare
// `ze start` into an *opererr.Error naming storeDir and guiding the operator
// to pass ZE_USER or run as the store owner. Non-root callers and non-permission
// errors pass through unchanged.
func bareStartStorePermissionError(uid int, storeDir string, err error) error {
	if uid != 0 {
		return err
	}
	if err == nil {
		return nil
	}
	if !errors.Is(err, storage.ErrPermissions) {
		return err
	}
	return opererr.Wrap(err,
		"cannot open configuration store at "+storeDir+" as root",
		"strict store ownership requires the process effective UID to match the database owner",
		"set ZE_USER=<store-owner> ze start or start ze as the store owner (for example via systemctl start ze)",
	)
}

// privilegeDropOperatorError preserves an existing *opererr.Error from
// privilege.Drop or wraps another drop failure with operator guidance.
func privilegeDropOperatorError(err error) *opererr.Error {
	if refusal, ok := errors.AsType[*opererr.Error](err); ok {
		return refusal
	}
	return opererr.Wrap(err,
		"cannot drop daemon privileges to configured ze.user",
		"ze must drop root privileges before opening storage or forking plugins",
		"verify the ze.user and ze.group accounts exist and restart ze",
	)
}
