package fixture

import (
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: every port statement of the config moves to its reserved port, one
// used in several places included, and a config without one of them is refused.
// PREVENTS: a daemon that listens on a literal port, which a concurrent copy of
// the same test holds.
func TestReplaceStartupExclusionsPorts(t *testing.T) {
	const config = "ssh { port 12222; } lg { port 18443; } a { port 11790; } b { port 11790; }"
	got, err := replaceStartupExclusionsPorts(config, []int{12222, 18443, 11790}, 24000)
	require.NoError(t, err)
	assert.Equal(t, "ssh { port 24000; } lg { port 24001; } a { port 24002; } b { port 24002; }", got)

	_, err = replaceStartupExclusionsPorts("ssh { port 12222; }", []int{12222, 18443}, 24000)
	require.ErrorContains(t, err, "port 18443;")
}

// VALIDATES: the peer check accepts one row naming the peer, its group and its
// address, and refuses any other list.
// PREVENTS: a start that kept a refused peer beside the healthy one, or that
// lost the healthy one, passing.
func TestJudgeStartupExclusionsPeers(t *testing.T) {
	const (
		good = `{"name":"good-sub","group":"mixed-group","address":"198.51.100.2","state":"connect"}`
		bad  = `{"name":"bad-sub","group":"mixed-group","address":"198.51.100.3","state":"connect"}`
	)
	want := *startupExclusionsCases["peers"].survivor
	require.NoError(t, judgeStartupExclusionsPeers("["+good+"]", want))
	for name, answer := range map[string]string{
		"no peer":         `[]`,
		"a second peer":   "[" + good + "," + bad + "]",
		"another peer":    "[" + bad + "]",
		"no group":        `[{"name":"good-sub","address":"198.51.100.2"}]`,
		"another address": `[{"name":"good-sub","group":"mixed-group","address":"198.51.100.3"}]`,
		"not a list":      good,
		"no document":     `no peer`,
	} {
		require.Error(t, judgeStartupExclusionsPeers(answer, want), name)
	}
}

// VALIDATES: the wait ends on the serving line, and fails at once on a daemon
// that ended, which the stop then refuses to take for a clean stop.
// PREVENTS: a daemon that crashed passing for one that was asked to stop.
func TestStartupExclusionsDaemonWait(t *testing.T) {
	serving := &observation{done: make(chan struct{})}
	_, err := serving.stdout.Write([]byte("Ze running. Press Ctrl+C to stop.\n"))
	require.NoError(t, err)
	require.NoError(t, awaitStartupExclusionsDaemon(t.Context(), serving))

	// This test binary, told to run no test, is a process that ends by itself.
	ended, err := nativeFixture{}.Observe(t.Context(), []string{os.Args[0], "-test.run=^$"}, os.Environ())
	require.NoError(t, err)
	<-ended.done
	require.ErrorContains(t, awaitStartupExclusionsDaemon(t.Context(), ended), "ended with exit status 0")
	require.ErrorIs(t, stopStartupExclusionsDaemon(t.Context(), ended), os.ErrProcessDone)
}

// VALIDATES: a daemon that still runs when the driver returns gets SIGTERM, and
// the driver waits for its end.
// PREVENTS: a ze killed at once, which leaves the processes it forked to notice
// by themselves.
func TestStartupExclusionsDaemonCleanup(t *testing.T) {
	running, err := nativeFixture{}.Observe(t.Context(), []string{"sleep", "60"}, os.Environ())
	require.NoError(t, err)
	killStartupExclusionsDaemon(running, startupExclusionsKillTimeout)
	select {
	case <-running.done:
	default:
		t.Fatal("the daemon still runs after the cleanup")
	}
	status, readable := running.cmd.ProcessState.Sys().(syscall.WaitStatus)
	require.True(t, readable)
	assert.Equal(t, syscall.SIGTERM, status.Signal())
}

// VALIDATES: a daemon that ignores SIGTERM is killed once the wait after it ended.
// PREVENTS: a hung ze that keeps its listeners after the driver gave the ports
// back.
func TestStartupExclusionsDaemonCleanupKills(t *testing.T) {
	// exec keeps the ignored signal, and leaves one process to kill.
	ignoring, err := nativeFixture{}.Observe(t.Context(), []string{"sh", "-c", `trap "" TERM; echo ready; exec sleep 60`}, os.Environ())
	require.NoError(t, err)
	require.True(t, Poll(t.Context(), 200, 50*time.Millisecond, func() bool {
		return strings.Contains(ignoring.stdout.String(), "ready")
	}), "the process never said that it ignores SIGTERM")

	killStartupExclusionsDaemon(ignoring, 200*time.Millisecond)
	select {
	case <-ignoring.done:
	case <-time.After(10 * time.Second):
		t.Fatal("the daemon still runs after the cleanup")
	}
	status, readable := ignoring.cmd.ProcessState.Sys().(syscall.WaitStatus)
	require.True(t, readable)
	assert.Equal(t, syscall.SIGKILL, status.Signal())
}

// VALIDATES: the report carries the labels both .ci files assert, the peer line
// only for the subject that has a peer, and each stream under its own heading.
// PREVENTS: a label that says a check passed which the subject never ran.
func TestStartupExclusionsReportText(t *testing.T) {
	report := startupExclusionsReport{doctor: "doctor answer"}
	assert.Equal(t, "LG_UP_OK\n"+
		"SURVIVING_PEER_OK: good-sub in mixed-group (198.51.100.2)\n"+
		"--- DAEMON STDERR ---\ndaemon log\n"+
		"--- DOCTOR STDOUT ---\ndoctor answer\n"+
		"NARROW_STARTUP_OK\n", report.text(startupExclusionsCases["peers"], "daemon log"))
	assert.Equal(t, "LG_HTTP_200_OK\n"+
		"--- DAEMON STDERR ---\ndaemon log\n"+
		"--- DOCTOR STDOUT ---\ndoctor answer\n", report.text(startupExclusionsCases["looking-glass"], "daemon log"))
}

// VALIDATES: a wrong argument is refused with the usage line, before a port is
// reserved or ze starts.
// PREVENTS: a .ci typo that starts a daemon on a config it does not name.
func TestStartupExclusionsRefusesWrongArguments(t *testing.T) {
	for _, args := range [][]string{nil, {"a.conf"}, {"a.conf", "peers", "more"}, {"a.conf", "group"}} {
		require.ErrorContains(t, startupExclusions(t.Context(), args), startupExclusionsUsage)
	}
}
