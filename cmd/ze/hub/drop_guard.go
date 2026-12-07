// Design: docs/architecture/hub-architecture.md -- refusal guard for late privilege drop after disk store open
// Related: main.go -- run and runYANGConfig invoke early stdin drop and pre-plugin drop guard

package hub

import (
	"errors"
	"path/filepath"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
	internalresolve "github.com/ze-software/ze/internal/core/resolve"
)

// stageDropPrivileges is the startup stage name logged on privilege-drop
// failures across stdin startup, pre-plugin drop checks, and post-environment
// checks.
const stageDropPrivileges = "drop privileges"

// guardLatePrivilegeDrop refuses switching away from uid 0 when a disk store is
// already open (bare `ze start` against a root-owned database whose stored
// config sets `daemon { user }`), and runs dropFn when no disk store is open
// (nil or in-memory store). Non-root callers and empty target users are no-ops.
func guardLatePrivilegeDrop(uid int, cfg privilege.DropConfig, hasDiskStore bool, storeDir string, dropFn func(privilege.DropConfig) error) error {
	if uid != 0 {
		return nil
	}
	if cfg.User == "" {
		return nil
	}
	if hasDiskStore {
		return opererr.New(
			"cannot switch to user "+cfg.User+" after opening root-owned configuration store at "+storeDir,
			"post-drop database writes would fail strict ownership checks and ordinary opens never transfer store ownership",
			"transfer store ownership to "+cfg.User+" (for example via ze install systemd or chown), then start with ZE_USER="+cfg.User+" ze start or run as "+cfg.User,
		)
	}
	return dropFn(cfg)
}

// earlyDropConfigFromBytes resolves the target user and group from OS env first
// and then from `environment { daemon { user ...; } }` via FirstPass without
// writing to the process environment. Used for root `ze start -` before
// crashlog.Init and StorageFor("-").
func earlyDropConfigFromBytes(data []byte, configPath string) privilege.DropConfig {
	cfg := privilege.DropConfigFromEnv()
	if cfg.User != "" {
		return cfg
	}
	if len(data) == 0 {
		return cfg
	}
	fp, err := zeconfig.FirstPass(string(data), configPath, nil)
	// refuse-by-default: guards run -- malformed stdin falls through to ReadConfigForStart's normal parse error reporting
	if err != nil {
		return cfg
	}
	return earlyDropConfigFromFirstPass(fp, nil)
}

// earlyDropConfigFromFirstPass combines OS privilege-drop env vars with a
// parsed FirstPassResult's `environment { daemon { user ...; } }` without
// mutating the daemon environment.
func earlyDropConfigFromFirstPass(fp *zeconfig.FirstPassResult, fpErr error) privilege.DropConfig {
	cfg := privilege.DropConfigFromEnv()
	if cfg.User != "" {
		return cfg
	}
	if fpErr != nil {
		return cfg
	}
	if fp == nil {
		return cfg
	}
	if daemon := fp.Environment["daemon"]; daemon != nil {
		if user := daemon["user"]; user != "" {
			cfg.User = user
		}
	}
	return cfg
}

// diskStoreInfo reports whether store backs a real on-disk tree and returns its
// containing directory for refusal diagnostics. Nil and in-memory stores report
// false so they can still drop privileges before joinDeclaredPlugins.
func diskStoreInfo(store storage.Storage, configPath string) (hasDiskStore bool, storeDir string) {
	if store == nil {
		return false, ""
	}
	var dir string
	err := storage.HoldWrites(store, func(treePath string) error {
		dir = filepath.Dir(treePath)
		return nil
	})
	if err == nil {
		return true, dir
	}
	if errors.Is(err, errors.ErrUnsupported) {
		return false, ""
	}
	if configPath != "" && configPath != "-" {
		return true, internalresolve.StoreDir(configPath)
	}
	return true, internalresolve.StoreDir("")
}

// privilegeDropOperatorError preserves an existing *opererr.Error from
// privilege.Drop or guardLatePrivilegeDrop, or wraps another failure with
// operator guidance.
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

// readConfigOperatorError preserves an existing *opererr.Error or wraps a
// configuration read failure with operator guidance.
func readConfigOperatorError(configPath string, err error) *opererr.Error {
	if refusal, ok := errors.AsType[*opererr.Error](err); ok {
		return refusal
	}
	return opererr.Wrap(err,
		"cannot read configuration from "+configPath,
		"ze cannot start without reading its startup configuration",
		"check that "+configPath+" exists and is readable by the daemon user, then restart ze",
	)
}
