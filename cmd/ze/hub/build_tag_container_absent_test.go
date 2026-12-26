// Design: ai/rules/plugins.md -- ze_container absent (compile-out) validation
//
//go:build !ze_container

package hub

// VALIDATES: without the ze_container build tag the container plugin is not
// registered and its config root is unknown, with a refusal that names the
// build tag, while the rest of the plugin registry is still populated. The
// binary symbol-drop proof (the plugin, the vendored runtime library and the
// control group module) is in build_tag_gate12_absent_test.go, which builds
// one bare binary for every gate.
// PREVENTS: a regression where the container runtime leaks into a hardened
// build through an always-on import, such as the early-role leaf importing
// the plugin in place of the plugin registering its role.

import (
	"strings"
	"testing"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginreg "github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

func TestBuildTag_Container_Absent(t *testing.T) {
	if len(pluginreg.Names()) == 0 {
		t.Fatal("plugin registry empty; cannot validate container absence (all.go not linked)")
	}
	if pluginreg.Has("container") {
		t.Fatal("non-ze_container build: container plugin unexpectedly registered (not compiled out)")
	}
}

// TestBuildTag_Container_AbsentRejectsContainerConfig proves the container
// schema is gone with the plugin, and that the refusal tells the operator
// which build carries it: the keyword is unknown, and the hint names the tag.
func TestBuildTag_Container_AbsentRejectsContainerConfig(t *testing.T) {
	const cfg = `container {
	instance web {
		enabled false;
	}
}
`
	_, err := zeconfig.ParseTreeWithYANG(cfg, nil)
	if err == nil {
		t.Fatal("non-ze_container build unexpectedly accepted a container config")
	}
	if !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("container config rejection = %v, want a clean unknown-keyword rejection", err)
	}
	if !strings.Contains(err.Error(), "ze_container") {
		t.Fatalf("container config rejection = %v, want it to name the build tag ze_container", err)
	}
}

// TestContainerRootRefusedWithoutTheGate proves AC-7 of
// spec-container-4-operator-surface: in a build without ze_container, the
// container config root is refused with the missing-plugin hint naming
// ze_container, show container list is refused as an unknown command on a
// populated dispatcher, and no doctor-container-* diagnostic code is
// registered.
func TestContainerRootRefusedWithoutTheGate(t *testing.T) {
	const cfg = `container {
	instance web {
		enabled false;
	}
}
`
	if _, err := zeconfig.ParseTreeWithYANG(cfg, nil); err == nil {
		t.Fatal("non-ze_container build unexpectedly accepted a container config")
	} else {
		msg := err.Error()
		if !strings.Contains(msg, "unknown") {
			t.Fatalf("container config rejection = %q, want it to report an unknown keyword", msg)
		}
		if !strings.Contains(msg, "ze_container") {
			t.Fatalf("container config rejection = %q, want it to name build tag ze_container", msg)
		}
	}

	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	if err != nil {
		t.Fatalf("create plugin server: %v", err)
	}
	t.Cleanup(srv.Stop)

	d := srv.Dispatcher()
	for _, r := range pluginreg.All() {
		if len(r.Commands) == 0 {
			continue
		}
		defs := make([]plugindispatch.CommandDef, 0, len(r.Commands))
		for i := range r.Commands {
			defs = append(defs, plugindispatch.CommandDef{Name: r.Commands[i].Name})
		}
		d.Registry().Register(process.NewProcess(plugin.PluginConfig{Name: r.Name}), defs)
	}
	if len(d.Registry().All()) == 0 {
		t.Fatal("dispatcher registry is empty; cannot validate absence of show container list")
	}
	if d.RecognizesCommand("show container list") {
		t.Fatal("non-ze_container build unexpectedly recognizes show container list")
	}
	if _, err := d.Dispatch(&plugindispatch.CommandContext{}, "show container list"); err == nil {
		t.Fatal("non-ze_container build unexpectedly dispatched show container list")
	} else if !strings.Contains(strings.ToLower(err.Error()), "unknown") {
		t.Fatalf("show container list error = %q, want unknown command refusal", err.Error())
	}

	for _, code := range diagnostic.AllCodes() {
		if strings.HasPrefix(code, "doctor-container-") {
			t.Fatalf("non-ze_container build unexpectedly registered diagnostic code %q", code)
		}
	}
}

// TestShellAbsentWithoutContainerGate proves AC-20 of spec-container-5-shell:
// in a build without ze_container, none of the container shell commands are
// recognized or dispatched and the interactive command registry holds no
// container prefix.
func TestShellAbsentWithoutContainerGate(t *testing.T) {
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	if err != nil {
		t.Fatalf("create plugin server: %v", err)
	}
	t.Cleanup(srv.Stop)

	d := srv.Dispatcher()
	for _, r := range pluginreg.All() {
		if len(r.Commands) == 0 {
			continue
		}
		defs := make([]plugindispatch.CommandDef, 0, len(r.Commands))
		for i := range r.Commands {
			defs = append(defs, plugindispatch.CommandDef{Name: r.Commands[i].Name})
		}
		d.Registry().Register(process.NewProcess(plugin.PluginConfig{Name: r.Name}), defs)
	}

	shellCommands := []string{
		"request container shell name web",
		"show container session list",
		"delete container session id 1",
	}
	for _, cmd := range shellCommands {
		if d.RecognizesCommand(cmd) {
			t.Fatalf("non-ze_container build unexpectedly recognizes %q", cmd)
		}
		if plugindispatch.IsInteractiveCommand(cmd) {
			t.Fatalf("non-ze_container build unexpectedly marks %q as interactive", cmd)
		}
		if _, err := d.Dispatch(&plugindispatch.CommandContext{}, cmd); err == nil {
			t.Fatalf("non-ze_container build unexpectedly dispatched %q", cmd)
		} else if !strings.Contains(strings.ToLower(err.Error()), "unknown") {
			t.Fatalf("%q error = %q, want unknown command refusal", cmd, err.Error())
		}
	}
	for _, prefix := range plugindispatch.InteractivePrefixes() {
		if strings.Contains(strings.ToLower(prefix), "container") {
			t.Fatalf("non-ze_container build unexpectedly registered interactive prefix %q", prefix)
		}
	}
}
