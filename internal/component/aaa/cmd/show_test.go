package cmd

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/test/sim"
)

// VALIDATES: AC-12 -- show aaa accounting exposes TACACS+ accounting drop count.
// PREVENTS: Accounting queue drops being invisible to operators.
func TestHandleShowAAAAccounting(t *testing.T) {
	aaa.RegisterAAAAccountingProvider(func() map[string]any {
		return map[string]any{"dropped-records": uint64(7)}
	})
	t.Cleanup(func() { aaa.RegisterAAAAccountingProvider(nil) })

	resp, err := handleShowAAAAccounting(nil, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, uint64(7), data["dropped-records"])
}

// VALIDATES: show aaa servers lists each server in the configured order with its
// state and the time of the change, a server that is down with its cause and its
// next check, and one that is up with a null in both places. The servers of
// subscriber logins have rows of their own.
// PREVENTS: an outage that shows only as slow logins, one the operator cannot
// tell from a wrong shared secret, and a zero time shown as a check that is due.
func TestHandleShowAAAServers(t *testing.T) {
	servers := func() []byte {
		t.Helper()
		resp, err := handleShowAAAServers(nil, commandtest.Args())
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status)
		document, err := json.Marshal(resp.Data)
		require.NoError(t, err)
		return document
	}
	assert.JSONEq(t, `{"servers":[]}`, string(servers()))

	fakeClock := sim.NewFakeClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	monitor := func(purpose string, addresses ...string) *aaa.ServerMonitor {
		m := aaa.NewServerMonitor(aaa.ServerMonitorConfig{
			Protocol: "radius",
			Purpose:  purpose,
			Servers:  addresses,
			Clock:    fakeClock,
			// The check runs until Close, so no result changes a row.
			Check: func(ctx context.Context, _ string) error {
				<-ctx.Done()
				return ctx.Err()
			},
		})
		t.Cleanup(m.Close)
		return m
	}
	monitor(aaa.PurposeSubscriber, "192.0.2.9:1812")
	login := monitor(aaa.PurposeLogin, "192.0.2.1:1812", "192.0.2.2:1812")
	login.NoteUnanswered("192.0.2.2:1812", login.Now(), aaa.CauseRefused)

	document := servers()
	assert.JSONEq(t, `{"servers":[
		{"protocol":"radius","purpose":"login","server":"192.0.2.1:1812","state":"up","cause":null,"since":"2026-01-01T00:00:00Z","next-check":null},
		{"protocol":"radius","purpose":"login","server":"192.0.2.2:1812","state":"down","cause":"it refused the connection","since":"2026-01-01T00:00:00Z","next-check":"2026-01-01T00:00:30Z"},
		{"protocol":"radius","purpose":"subscriber","server":"192.0.2.9:1812","state":"up","cause":null,"since":"2026-01-01T00:00:00Z","next-check":null}
	]}`, string(document))
	commandtest.AssertCommandPayloadContract(t, cmdShowAAAServers, document)
}
