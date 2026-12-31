// Design: docs/architecture/appliance/device-config.md -- pushed config loading tests

//go:build ze_core

package main

import (
	"crypto/sha256"
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/test/yangtest"
	"github.com/ze-software/ze/pkg/zefs"
)

func setupPushedConfigTest(t *testing.T) storage.Storage {
	t.Helper()
	dir := t.TempDir()
	store, err := storage.Create(dir)
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	t.Cleanup(func() { store.Close() }) //nolint:errcheck // test

	seedConfig := []byte("set system log level info\n")
	if err := store.WriteFile(zefs.KeyFileActive.Key("ze.conf"), seedConfig, 0); err != nil {
		t.Fatalf("write seed config: %v", err)
	}
	return store
}

func TestLastKnownGoodHashVerification(t *testing.T) {
	store := setupPushedConfigTest(t)

	seedConfig := "set system log level info\n"
	h := sha256.Sum256([]byte(seedConfig))
	lkgHash := fmt.Sprintf("sha256:%x", h)
	if err := store.WriteFile(zefs.KeyConfigLastKnownGood.Pattern, []byte(lkgHash), 0); err != nil {
		t.Fatalf("write LKG: %v", err)
	}

	got, err := store.ReadFile(zefs.KeyConfigLastKnownGood.Pattern)
	if err != nil {
		t.Fatalf("read LKG: %v", err)
	}

	activeData, _ := store.ReadFile(zefs.KeyFileActive.Key("ze.conf"))
	activeH := sha256.Sum256(activeData)
	activeHash := fmt.Sprintf("sha256:%x", activeH)

	if string(got) != activeHash {
		t.Errorf("LKG hash %q does not match active config hash %q", got, activeHash)
	}
}

const pushedOptionalYANG = `module ze-pushed-optional-conf {
    namespace "urn:ze:pushed-optional:conf";
    prefix pushed-optional;

    container pushed-optional {
        presence "Enable the test-only optional plugin for pushed config.";
        description "Configuration root of a test-only optional plugin.";
    }
}`

// TestJudgeConfigBeforeBootHandsLoadConfigThePlugins proves judgeConfigBeforeBoot
// forwards its command-line plugins parameter to config.ReadConfig instead of
// passing nil.
//
// VALIDATES: AC-18: (1) a candidate using a generated plugin's YANG root parses
// before boot, with and without a command-line selection; (2) a
// candidate whose command-line plugin has an unresolvable hard dependency is
// refused before boot by ReadConfig's dependency expansion (which FirstPass
// does not run), and accepted when plugins is nil.
// PREVENTS: judgeConfigBeforeBoot passing nil to ReadConfig, which dropped
// command-line plugins from pre-boot dependency expansion.
func TestJudgeConfigBeforeBootHandsLoadConfigThePlugins(t *testing.T) {
	savedPlugins := config.CommandLinePlugins()
	config.RecordCommandLinePlugins(nil)
	t.Cleanup(func() { config.RecordCommandLinePlugins(savedPlugins) })

	snap := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snap) })

	compiled, restoreSchema := yangtest.UsePluginModule(t, "ze-pushed-optional-conf.yang", pushedOptionalYANG)
	t.Cleanup(restoreSchema)
	if err := registry.Register(registry.Registration{
		Name:        "pushed-optional",
		Description: "test-only optional plugin with YANG schema",
		YANG:        compiled,
		ConfigRoots: []string{"pushed-optional"},
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
	}); err != nil {
		t.Fatalf("register pushed-optional: %v", err)
	}
	if err := registry.Register(registry.Registration{
		Name:         "pushed-needs-missing",
		Description:  "test-only plugin with an absent hard dependency",
		Dependencies: []string{"pushed-absent-dependency"},
		RunEngine:    func(net.Conn) int { return 0 },
		CLIHandler:   func([]string) int { return 0 },
	}); err != nil {
		t.Fatalf("register pushed-needs-missing: %v", err)
	}

	optionalCandidate := []byte("pushed-optional { }\n")
	if judgedAtBoot, err := judgeConfigBeforeBoot(optionalCandidate, nil, nil, config.ReadConfig); err != nil || judgedAtBoot {
		t.Fatalf("candidate with compiled plugin root and no selector = (%v, %v)", judgedAtBoot, err)
	}
	judgedAtBoot, err := judgeConfigBeforeBoot(optionalCandidate, nil, []string{"ze.pushed-optional"}, config.ReadConfig)
	if err != nil {
		t.Fatalf("judgeConfigBeforeBoot with optional plugin failed: %v", err)
	}
	if judgedAtBoot {
		t.Error("judgedAtBoot = true, want false for internal command-line plugin")
	}

	minimalCandidate := []byte("set system log level info\n")
	if judgedAtBoot, err := judgeConfigBeforeBoot(minimalCandidate, nil, nil, config.ReadConfig); err != nil || judgedAtBoot {
		t.Fatalf("minimal candidate without plugins = (judgedAtBoot=%v, err=%v), want (false, nil)", judgedAtBoot, err)
	}
	judgedAtBoot, err = judgeConfigBeforeBoot(minimalCandidate, nil, []string{"ze.pushed-needs-missing"}, config.ReadConfig)
	if err == nil {
		t.Fatal("judgeConfigBeforeBoot must refuse a command-line plugin with a missing dependency")
	}
	if judgedAtBoot {
		t.Error("judgedAtBoot = true, want false for internal plugin refusal")
	}
	if !strings.Contains(err.Error(), "pushed-absent-dependency") {
		t.Errorf("refusal %q does not name missing dependency pushed-absent-dependency", err.Error())
	}
}
