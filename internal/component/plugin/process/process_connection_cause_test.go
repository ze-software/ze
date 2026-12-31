// Design: docs/architecture/api/process-protocol.md -- the report of a plugin that lost its connection.
// Related: process.go -- attachTransportLocked, connectionCloseCause
// Related: manager.go -- RecordCrash

package process

import (
	"context"
	"net"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// unreadConn fails every write with the transport's own timeout, as a socket does
// whose peer reads nothing.
type unreadConn struct{ net.Conn }

func (unreadConn) Write([]byte) (int, error) { return 0, os.ErrDeadlineExceeded }

// TestCrashReportNamesTheWriteTimeout lets a write of ze to a plugin time out and
// then records the exit of that plugin, which took the lost connection for a stop.
//
// VALIDATES: the doctor-plugin-crashed event starts with what ze did and why, for each
// way the process can have ended, also once the process has given its connection up.
// PREVENTS: a report that says "exit status 0" and no cause, or that the plugin closed
// a connection that ze closed.
//
// MUTATION: set closedByZe to false in RecordCrash, or drop the Store of
// attachTransportLocked: every case reddens.
func TestCrashReportNamesTheWriteTimeout(t *testing.T) {
	const closed = "ze closed the connection of plugin unread, because the plugin did not read a message in time"
	for _, tc := range []struct {
		name string
		exit ProcessExit
		want string
	}{
		{"recorded", ExitedWith("exit status 0"), closed + "; its process then ended with exit status 0, and ze applies its failure policy ignore"},
		{"unrecorded", ProcessExit{kind: exitUnrecorded}, closed + ", and its process had not ended 2s later, and ze applies its failure policy ignore"},
		{"none", ProcessExit{}, closed + ", and ze applies its failure policy ignore"},
	} {
		t.Run(tc.name, func(t *testing.T) { requireUnreadCrashReport(t, tc.exit, tc.want) })
	}
}

// requireUnreadCrashReport lets a write to the plugin "unread" time out, records exit
// for it, and requires the message of the one event.
func requireUnreadCrashReport(t *testing.T, exit ProcessExit, want string) {
	t.Helper()
	report.ResetForTest()
	defer report.ResetForTest()
	const name = "unread"
	pluginEnd, engineEnd := net.Pipe()
	defer pluginEnd.Close() //nolint:errcheck // test cleanup

	pm := NewProcessManager([]plugin.PluginConfig{{Name: name}})
	proc := NewProcess(plugin.PluginConfig{Name: name})
	proc.mu.Lock()
	proc.attachTransportLocked(unreadConn{engineEnd})
	proc.mu.Unlock()
	pm.mu.Lock()
	pm.processes[name] = proc
	pm.mu.Unlock()
	require.NoError(t, proc.InitConns())
	require.ErrorIs(t, proc.Conn().SendOK(context.Background(), 1), os.ErrDeadlineExceeded)
	proc.closeConns()

	require.NoError(t, pm.RecordCrash(name, exit, "ignore"))
	events := report.Errors(0)
	require.Len(t, events, 1)
	require.Equal(t, diagnostic.CodeDoctorPluginCrashed, events[0].Code)
	require.Equal(t, want, events[0].Message)
}
