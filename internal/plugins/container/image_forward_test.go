// Design: docs/architecture/container/image-store.md -- the image commands
// Related: image_cmd.go -- forwardLeaves, forwardedArgs and the handlers under test
// Related: register.go -- the restart's proxy

package container

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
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
	defs := make([]plugindispatch.CommandDef, 0, len(decls))
	for i := range decls {
		defs = append(defs, plugindispatch.CommandDef{Name: decls[i].Name})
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
		_, err := server.Dispatcher().Dispatch(&plugindispatch.CommandContext{Server: server}, line)
		if !errors.Is(err, plugindispatch.ErrPluginProcessNotRunning) {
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
		leaf    string
		typed   []string
		want    string
	}{
		{cmdCreateImage, leafReference, []string{"redis"}, "fetch redis"},
		{cmdCreateImage, leafReference, []string{"reference"}, "fetch reference"},
		{cmdUpdateImage, leafName, []string{"web"}, "update web"},
		{cmdUpdateImage, leafName, []string{"name"}, "update name"},
		{cmdUpdateImageRollback, leafName, []string{"web"}, "rollback web"},
		{cmdDeleteImage, leafDigest, []string{"0123456789ab"}, "delete 0123456789ab"},
		{cmdDeleteVolume, leafName, []string{"data", instanceKeyword, "web"}, "delete volume data of web"},
		{cmdDeleteVolume, leafName, []string{instanceKeyword, "web", "data"}, "delete volume data of web"},
		{cmdDeleteVolume, leafName, []string{"name", instanceKeyword, "web"}, "delete volume name of web"},
		{cmdDeleteVolume, leafName, []string{instanceKeyword, "web", "name"}, "delete volume name of web"},
		// A volume spelled like the keyword of the keyword-only instance
		// leaf, in either position docs/architecture/api/commands.md names.
		{cmdDeleteVolume, leafName, []string{instanceKeyword, instanceKeyword, "web"}, "delete volume instance of web"},
		{cmdDeleteVolume, leafName, []string{instanceKeyword, "web", instanceKeyword}, "delete volume instance of web"},
		{cmdClearLayer, leafName, []string{"web"}, "clear web"},
	} {
		store.calls = nil
		forwarded := forwardThroughDaemon(t, c.command, c.leaf, c.typed)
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
	forwarded := forwardThroughDaemon(t, cmdRequestRestart, leafName, []string{"web"})
	if !slices.Equal(forwarded, []string{"web"}) {
		t.Errorf("the restart forwards %v, want [web]", forwarded)
	}
}

// TestVolumeDeleteTakesTheContainerOnlyAfterItsKeyword proves the instance
// leaf of the volume delete is bound only after its keyword, as the usage line
// derived from the node writes it.
//
// VALIDATES: `delete container volume name data web`, with no instance
// keyword, is refused by the daemon's judgment of the line, and never reaches
// the proxy.
// PREVENTS: the line passing the daemon's judgment with both words spare and
// open to either leaf, then refused by the proxy as a Ze defect (no value
// bound to its leaf) instead of as a missing instance keyword the operator
// can type.
func TestVolumeDeleteTakesTheContainerOnlyAfterItsKeyword(t *testing.T) {
	if _, err := command.ValidateModelArgs(cmdDeleteVolume, []string{"data", "web"}, nil); err == nil {
		t.Fatalf("%s [data web]: accepted with no instance keyword, want a refusal", cmdDeleteVolume)
	}
}

// TestImageCommandUsageFollowsItsKeyword proves the usage line every help
// surface derives from a container command's node (command.Usage) writes each
// value after the keyword an operator types it after.
//
// VALIDATES: the first leaf repeats the command's last keyword. The volume
// delete also requires the instance keyword before the container name.
// PREVENTS: help printing a generic <value> or omitting the instance keyword.
func TestImageCommandUsageFollowsItsKeyword(t *testing.T) {
	resolved, err := configyang.DefaultLoader()
	if err != nil {
		t.Fatalf("DefaultLoader: %v", err)
	}
	tree := configyang.BuildCommandTree(resolved)
	for _, c := range []struct {
		path string
		want string
	}{
		{cmdRequestRestart, "request container restart name <name>"},
		{cmdShowList, "show container list"},
		{cmdShowImageList, "show container image list"},
		{cmdShowStore, "show container store"},
		{cmdShowVolumeList, "show container volume list"},
		{cmdCreateImage, "create container image reference <reference>"},
		{cmdUpdateImage, "update container image name <name>"},
		{cmdUpdateImageRollback, "update container image rollback name <name>"},
		{cmdDeleteImage, "delete container image digest <digest>"},
		{cmdDeleteImageAll, "delete container image all"},
		{cmdDeleteVolume, "delete container volume name <name> instance <instance>"},
		{cmdClearLayer, "clear container layer name <name>"},
	} {
		path := strings.Fields(c.path)
		node := command.FindNode(tree, path)
		if node == nil {
			t.Errorf("the command tree holds no node at %q", c.path)
			continue
		}
		if got := command.UsageLine(command.Usage(path, node)); got != c.want {
			t.Errorf("usage of %q = %q, want %q", c.path, got, c.want)
		}
	}
}

// forwardThroughDaemon answers the words the proxy of pluginCommand forwards
// for typed, the words after the node's path, after the two judgments the
// daemon runs: the line's, then the forwarded words' against the plugin
// command. leaf is the node's leaf for the word after its keyword. A refusal
// by either judgment fails the test.
func forwardThroughDaemon(t *testing.T, pluginCommand, leaf string, typed []string) []string {
	t.Helper()
	validated, err := command.ValidateModelArgs(pluginCommand, typed, nil)
	if err != nil {
		t.Fatalf("%s %v: the dispatcher refused the line: %v", pluginCommand, typed, err)
	}
	forwarded, refusal := forwardedArgs(pluginCommand, leaf, validated)
	if refusal != nil {
		t.Fatalf("%s %v: the proxy refused: %v", pluginCommand, typed, refusal)
	}
	if _, err := command.ValidateModelArgs(pluginCommand, forwarded, nil); err != nil {
		t.Fatalf("%s %v: the daemon refused the forwarded words %v: %v", pluginCommand, typed, forwarded, err)
	}
	return forwarded
}
