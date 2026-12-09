// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- plugin registration and engine entry point
// Related: register.go -- ConfigureEngineLogger, the hook under test
//
// VALIDATES: the VRRP registration's ConfigureEngineLogger hook, the one the
// in-process runner calls when it starts the plugin, gives the plugin and its
// transport one logger, so `request log level vrrp info` (slogutil.SetLevel)
// reaches the plugin's logger.
// PREVENTS: one slogutil.Logger call per package: each call registers a new
// level for the subsystem, which left the plugin's logger on a level the
// runtime command no longer reaches.
package vrrp

import (
	"context"
	"log/slog"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/plugins/vrrp/transport"
)

func TestVRRPRegistrationLoggerFollowsLevel(t *testing.T) {
	hooks, ok := registry.InternalRunnerHooks(pluginName)
	if !ok {
		t.Fatalf("%s is not registered", pluginName)
	}
	if hooks.ConfigureEngineLogger == nil {
		t.Fatalf("the %s registration has no ConfigureEngineLogger hook", pluginName)
	}
	previous := logger()
	t.Cleanup(func() {
		setLogger(previous)
		transport.SetLogger(slogutil.DiscardLogger())
		slogutil.RestoreLevel(pluginName)
	})

	// The in-process runner passes CanonicalSubsystemName(name), which is the
	// name itself for a name with no hyphen.
	hooks.ConfigureEngineLogger(pluginName)

	ctx := context.Background()
	if err := slogutil.SetLevel(pluginName, "info"); err != nil {
		t.Fatalf("set level: %v", err)
	}
	if !logger().Enabled(ctx, slog.LevelInfo) {
		t.Fatal("request log level vrrp info did not reach the plugin's logger: the hook made more than one logger for the subsystem")
	}
	if err := slogutil.SetLevel(pluginName, "error"); err != nil {
		t.Fatalf("set level: %v", err)
	}
	if logger().Enabled(ctx, slog.LevelWarn) {
		t.Fatal("request log level vrrp error did not reach the plugin's logger")
	}
}
