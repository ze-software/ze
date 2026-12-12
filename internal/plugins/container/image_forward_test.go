// Design: docs/architecture/container/image-store.md -- the image commands
// Related: image_cmd.go -- forwardLeaves, forwardedArgs and the handlers under test
// Related: register.go -- the restart's proxy

package container

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestLeafCommandLinesPassTheForwardJudgment drives each line an operator
// types for a container command whose YANG node declares leaves through the
// daemon dispatcher, with the plugin's commands registered and its process
// not running.
//
// VALIDATES: the line reaches the node's proxy, the proxy forwards to the
// plugin command, and the words it forwards pass the judgment the daemon
// runs against the leaves the model declares for that plugin command
// (routeToProcess). routeToProcess answers ErrPluginProcessNotRunning only
// after that judgment, so that answer is the proof.
// PREVENTS: a plugin command named short of its node's keyword (`delete
// container volume`, `request container restart`): the model declares no
// leaf there, so the daemon refused every forwarded word before it asked the
// process, and no volume delete, fetch, update, rollback, image delete,
// layer clear or restart ever ran.
func TestLeafCommandLinesPassTheForwardJudgment(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	decls := commandDecls()
	defs := make([]pluginserver.CommandDef, 0, len(decls))
	for i := range decls {
		defs = append(defs, pluginserver.CommandDef{Name: decls[i].Name})
	}
	proc := process.NewProcess(plugin.PluginConfig{Name: pluginName})
	for _, result := range server.Dispatcher().Registry().Register(proc, defs) {
		if !result.OK {
			t.Fatalf("register %s: %s", result.Name, result.Error)
		}
	}
	for _, line := range []string{
		"request container restart name web",
		"create container image reference redis",
		"update container image name web",
		"update container image rollback name web",
		"delete container image digest 0123456789ab",
		"delete container volume name data instance web",
		"delete container volume name instance web data",
		"clear container layer name web",
	} {
		_, err := server.Dispatcher().Dispatch(&pluginserver.CommandContext{Server: server}, line)
		if !errors.Is(err, pluginserver.ErrPluginProcessNotRunning) {
			t.Errorf("%q: want the forward to pass the daemon's judgment and find no running process, got %v", line, err)
		}
	}
}

// TestLeafCommandsReachTheStoreThroughTheForward drives the words an operator
// types after each image command node through the steps between the
// dispatcher and the store.
//
// VALIDATES: `delete container volume name data instance web`, typed with its
// leaves in either order, deletes volume data of container web, and each
// one-leaf command reaches its operation with the value typed.
// PREVENTS: the plugin's process reading the words as typed for a keyword
// the dispatcher had already consumed as part of the node's path: the proxy
// forwarded [data instance web], handleDeleteVolume looked for `name` among
// them, found none, and refused every volume delete as naming no volume.
// METHOD: command.ValidateModelArgs at the node's path (the dispatcher's
// judgment of the line), forwardedArgs (what the proxy forwards),
// command.ValidateModelArgs at the plugin command (the judgment routeToProcess
// runs on the forwarded words), then handleCommand with those words over a
// store that records each call.
func TestLeafCommandsReachTheStoreThroughTheForward(t *testing.T) {
	store := &fakeImageStore{}
	sup := newSupervisor(slogutil.DiscardLogger(), nil, storeFactoryOf(store), nil)
	for _, c := range []struct {
		command string
		typed   []string
		want    string
	}{
		{cmdCreateImage, []string{"redis"}, "fetch redis"},
		{cmdUpdateImage, []string{"web"}, "update web"},
		{cmdUpdateImageRollback, []string{"web"}, "rollback web"},
		{cmdDeleteImage, []string{"0123456789ab"}, "delete 0123456789ab"},
		{cmdDeleteVolume, []string{"data", instanceKeyword, "web"}, "delete volume data of web"},
		{cmdDeleteVolume, []string{instanceKeyword, "web", "data"}, "delete volume data of web"},
		{cmdClearLayer, []string{"web"}, "clear web"},
	} {
		store.calls = nil
		forwarded := forwardThroughDaemon(t, c.command, c.typed)
		status, _, err := handleCommand(context.Background(), sup, c.command, forwarded)
		if err != nil {
			t.Errorf("%s %v: forwarded %v, refused: %v", c.command, c.typed, forwarded, err)
			continue
		}
		if status != rpc.StatusDone {
			t.Errorf("%s %v answered status %s, want %s", c.command, c.typed, status, rpc.StatusDone)
		}
		if !slices.Equal(store.calls, []string{c.want}) {
			t.Errorf("%s %v: store calls %v, want [%s]", c.command, c.typed, store.calls, c.want)
		}
	}
}

// TestRestartForwardsTheBoundName proves the restart's proxy forwards the
// one name bound to its leaf, and that the daemon's judgment of the
// forwarded word against the plugin command accepts it.
//
// METHOD: as TestLeafCommandsReachTheStoreThroughTheForward, up to the
// forwarded words; the restart itself needs a running container.
func TestRestartForwardsTheBoundName(t *testing.T) {
	forwarded := forwardThroughDaemon(t, cmdRequestRestart, []string{"web"})
	if !slices.Equal(forwarded, []string{"web"}) {
		t.Errorf("the restart forwards %v, want [web]", forwarded)
	}
}

// forwardThroughDaemon answers the words the proxy of pluginCommand forwards
// for typed, the words after the node's path, after the two judgments the
// daemon runs: the line's, then the forwarded words' against the plugin
// command. A refusal by either fails the test.
func forwardThroughDaemon(t *testing.T, pluginCommand string, typed []string) []string {
	t.Helper()
	validated, err := command.ValidateModelArgs(pluginCommand, typed, nil)
	if err != nil {
		t.Fatalf("%s %v: the dispatcher refused the line: %v", pluginCommand, typed, err)
	}
	forwarded, refusal := forwardedArgs(pluginCommand, validated)
	if refusal != nil {
		t.Fatalf("%s %v: the proxy refused: %v", pluginCommand, typed, refusal)
	}
	if _, err := command.ValidateModelArgs(pluginCommand, forwarded, nil); err != nil {
		t.Fatalf("%s %v: the daemon refused the forwarded words %v: %v", pluginCommand, typed, forwarded, err)
	}
	return forwarded
}
