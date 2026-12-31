//go:build ze_ssh && ze_web

// Design: docs/architecture/api/commands.md -- daemon command discovery across operator surfaces
// Related: surface_parity_test.go -- surfaceArms reads each surface's own command catalog

package hub

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// TestFleetRegistryCommandsOnEverySurface checks that each daemon surface
// offers both registry commands, then dispatches their operator spelling.
// With no managed server the refusal from each handler names the command line
// exactly as the operator typed it, `| limit name <name>` included
// (handleFleetDevice, registryReadRefusal).
//
// VALIDATES: fleet-1 AC-34, including the device name the detail command
// takes through `| limit name`.
// PREVENTS: a command listed in the schema that never reaches its handler.
func TestFleetRegistryCommandsOnEverySurface(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Stop)
	arms := surfaceArms(t, server)
	for _, path := range []string{"show fleet devices", "show fleet device"} {
		for _, surface := range []command.Surface{
			command.SurfaceCLI, command.SurfaceSSH, command.SurfaceMCP, command.SurfaceREST,
			command.SurfaceGRPC, command.SurfaceWebAdmin, command.SurfaceWebCompletion,
		} {
			arm := arms[surface]
			if !arm.listed(path) {
				t.Errorf("%s does not list %q", surface, path)
			}
			if !arm.served(path) {
				t.Errorf("%s cannot serve %q", surface, path)
			}
		}
	}
	for _, line := range []string{"show fleet devices", "show fleet device | limit name edge-01"} {
		response, err := server.Dispatcher().Dispatch(&plugindispatch.CommandContext{Server: server}, line)
		if err != nil {
			t.Fatalf("dispatch %q: %v", line, err)
		}
		if response == nil {
			t.Fatalf("dispatch %q returned no answer", line)
		}
		if response.Status != plugin.StatusError || !strings.Contains(response.Error, line+": unable to read the device registry") {
			t.Errorf("dispatch %q without a serving hub: got %+v", line, response)
		}
	}
}

// VALIDATES: spec-fleet-ui-9 AC-8 -- every command surface lists, serves, and
// routes show fleet task and request fleet task id cancel/retry through one handler.
func TestFleetTaskCommandsOnEverySurface(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Stop)
	arms := surfaceArms(t, server)

	for _, path := range []string{"show fleet task", "request fleet task id cancel", "request fleet task id retry", "request fleet tool id run"} {
		for _, surface := range []command.Surface{
			command.SurfaceCLI, command.SurfaceSSH, command.SurfaceMCP, command.SurfaceREST,
			command.SurfaceGRPC, command.SurfaceWebAdmin, command.SurfaceWebCompletion,
		} {
			arm := arms[surface]
			if !arm.listed(path) {
				t.Errorf("%s does not list %q", surface, path)
			}
			if !arm.served(path) {
				t.Errorf("%s cannot serve %q", surface, path)
			}
		}
	}

	for _, tc := range []struct {
		line string
		want string
	}{
		{"show fleet task", "show fleet task: unable to read fleet tasks"},
		{"show fleet task | limit id task-1", "show fleet task: unable to read fleet tasks"},
		{"request fleet task id task-1 cancel", "request fleet task id cancel: unable to read fleet tasks"},
		{"request fleet task id task-1 retry", "request fleet task id retry: unable to read fleet tasks"},
		{"request fleet tool id system-version run edge-01", "request fleet tool id run: unable to read fleet tasks"},
	} {
		resp, dispatchErr := server.Dispatcher().Dispatch(&plugindispatch.CommandContext{Server: server}, tc.line)
		if dispatchErr != nil {
			t.Fatalf("dispatch %q: %v", tc.line, dispatchErr)
		}
		if resp.Status != plugin.StatusError || !strings.Contains(resp.Error, tc.want) {
			t.Errorf("dispatch %q without a serving hub: got %+v", tc.line, resp)
		}
	}
}
