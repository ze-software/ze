// Design: docs/architecture/api/process-protocol.md — a stopped plugin's registrations leave as one step against another plugin's Stage 1
// Related: restart.go — releasePluginRegistrations, withdrawPluginCommands

package server

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// releaseOverlapWait is how long the test gives a release that ignores the
// Stage 1 lock to finish. It bounds how the test detects a broken release, and
// never how it accepts a correct one: a correct release cannot finish while
// the test holds the lock, however slow the machine is.
const releaseOverlapWait = 250 * time.Millisecond

// TestReleaseWaitsForAStage1InProgress holds the lock a Stage 1 registers
// under, releases a stopped plugin, and requires the plugin's registry row and
// its command's declared shape to stand until the lock is free, then to be gone
// together.
//
// VALIDATES: spec-show-rib-3-sysrib AC-21, releasePluginRegistrations takes a
// stopped plugin's command row and its command declarations back under
// startupRegistrationMu.
// PREVENTS: another plugin's Stage 1 taking a command name whose row has left
// while the declarations of the plugin that held it have not.
func TestReleaseWaitsForAStage1InProgress(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	const (
		owner = "release-overlap"
		path  = "show release overlap"
	)
	t.Cleanup(func() { command.UnregisterPluginShapes(owner) })

	s, _ := newLifecycleStartupServer(t)
	proc := process.NewProcess(plugin.PluginConfig{Name: owner, Internal: true})
	require.NoError(t, (&engineStartupSink{s: s, proc: proc}).onRegistration(&rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Commands:        []rpc.CommandDecl{{Name: path, Shape: rpc.AnswerTypeTable}},
	}))
	shape, declared := command.ShapeForCommand(path)
	require.True(t, declared)
	require.Equal(t, command.ShapeTab, shape)

	startupRegistrationMu.Lock()
	stage1Ends := sync.OnceFunc(startupRegistrationMu.Unlock)
	released := make(chan struct{})
	go func() {
		defer close(released)
		s.releasePluginRegistrations(proc)
	}()
	// The release ends before the server's own cleanup reads its state.
	t.Cleanup(func() {
		stage1Ends()
		<-released
	})

	select {
	case <-released:
		t.Fatal("the release finished while another plugin's Stage 1 held the registration lock")
	case <-time.After(releaseOverlapWait):
	}
	assert.Equal(t, owner, s.registry.LookupCommand(path), "the command row left during another plugin's Stage 1")
	_, declared = command.ShapeForCommand(path)
	assert.True(t, declared, "the declared shape left during another plugin's Stage 1")

	stage1Ends()
	<-released
	assert.Empty(t, s.registry.LookupCommand(path), "the command row outlived its plugin")
	_, declared = command.ShapeForCommand(path)
	assert.False(t, declared, "the declared shape outlived its plugin")
}
