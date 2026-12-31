// Design: docs/architecture/aaa-tacacs.md -- whose commands reach the TACACS+ server
// Related: authorizer.go -- tacacsAuthorizer.authorize
// Related: accounting.go -- TacacsAccountant.commandStart, TacacsAccountant.commandStop

package tacacs

import (
	"bytes"
	"log/slog"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
)

const (
	internalCallerPlugin = aaa.ReservedInternalPluginPrefix + "relay-plugin"
	fleetRelayCaller     = aaa.ReservedInternalPrefix + "fleet-relay"
	internalCallerRemote = "192.0.2.1:22"
)

// internalCallerProfile lets relay-plugin send `show testreport` and nothing else.
func internalCallerProfile(t *testing.T) {
	t.Helper()
	aaa.SetPluginCommandProfileLookup(func(endpoint string) (aaa.PluginCommandProfile, bool) {
		if endpoint != "relay-plugin" {
			return aaa.PluginCommandProfile{}, false
		}
		return aaa.PluginCommandProfile{
			Endpoint:        endpoint,
			AllowedPrefixes: []string{"show testreport"},
		}, true
	})
	t.Cleanup(func() { aaa.SetPluginCommandProfileLookup(nil) })
}

// countingAuthorServer answers status to every request and counts the requests.
func countingAuthorServer(t *testing.T, status uint8) (string, *atomic.Int64) {
	t.Helper()
	asked := &atomic.Int64{}
	srv := &testTacacsServer{
		listener: listenTCP(t),
		key:      sessionKey,
		replyFn: func(hdr PacketHeader, body []byte) []byte {
			asked.Add(1)
			return authorReply(status)(hdr, body)
		},
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			srv.serve()
			select {
			case <-stop:
				return
			default:
			}
		}
	}()
	t.Cleanup(func() {
		close(stop)
		srv.close()
		<-done
	})
	return srv.addr(), asked
}

// closedServerAddress answers an address that refuses connections.
func closedServerAddress(t *testing.T) string {
	t.Helper()
	listener := listenTCP(t)
	address := listener.Addr().String()
	closeIgnore(listener)
	return address
}

func internalCallerClient(t *testing.T, address string, logger *slog.Logger) *TacacsClient {
	t.Helper()
	client := NewTacacsClient(TacacsClientConfig{
		Servers: []TacacsServer{{Address: address, Key: sessionKey, SourceAddress: "auto"}},
		Timeout: time.Second,
		Logger:  logger,
	})
	t.Cleanup(client.Close)
	return client
}

// authorizeEachWay asks authorizer about `show <word>` through its three entry
// points: a line, typed arguments, and a command that needs an explicit grant.
func authorizeEachWay(authorizer *tacacsAuthorizer, username, word string) map[string]bool {
	line := "show " + word
	return map[string]bool{
		"line":     authorizer.Authorize(username, internalCallerRemote, line, true),
		"typed":    authorizer.AuthorizeCommandArgs(username, internalCallerRemote, "show", []string{word}, "", true),
		"explicit": authorizer.AuthorizeExplicit(username, internalCallerRemote, line, []string{"show", word}, true),
	}
}

// VALIDATES: plan/records/ruling-internal-commands-stay-off-tacacs.md: the local
// policy alone judges a command that no operator gave, through each entry point,
// with a server that denies everything, one that permits everything and none that
// answers, and with strict fallback on and off.
// PREVENTS: a server without rules for Ze's own plugins that refuses their
// commands, so that a client of a route server waits for its routes; a plugin that
// a permissive server lets out of its bus rules; a warning about a server that
// nobody had to ask.
//
// MUTATION: remove the aaa.IsInternalCaller branch from tacacsAuthorizer.authorize.
func TestInternalCallerIsJudgedLocallyAlone(t *testing.T) {
	internalCallerProfile(t)

	everyWay := map[string]bool{"line": true, "typed": true, "explicit": true}
	noWay := map[string]bool{"line": false, "typed": false, "explicit": false}
	callers := []struct {
		name     string
		username string
		word     string
		want     map[string]bool
	}{
		{"plugin inside its bus rules", internalCallerPlugin, "testreport", everyWay},
		{"plugin outside its bus rules", internalCallerPlugin, "testsecret", noWay},
		{"plugin without bus rules", aaa.ReservedInternalPluginPrefix + "unknown", "testreport", noWay},
		{"empty endpoint", aaa.ReservedInternalPluginPrefix, "testreport", noWay},
		// No policy gives the internal RPC caller a command that needs an
		// explicit grant, with or without a TACACS+ server.
		{"internal RPC", aaa.ReservedInternalRPCIdentity, "testreport", map[string]bool{"line": true, "typed": true, "explicit": false}},
	}
	servers := map[string]func(t *testing.T) (string, *atomic.Int64){
		"denies":  func(t *testing.T) (string, *atomic.Int64) { return countingAuthorServer(t, AuthorStatusFail) },
		"permits": func(t *testing.T) (string, *atomic.Int64) { return countingAuthorServer(t, AuthorStatusPassAdd) },
		"down":    func(t *testing.T) (string, *atomic.Int64) { return closedServerAddress(t), &atomic.Int64{} },
	}
	stores := map[string]*authz.Store{"operator policy": authz.NewStore(), "no operator policy": nil}

	for serverName, start := range servers {
		for storeName, store := range stores {
			for _, strict := range []bool{false, true} {
				t.Run(serverName+"/"+storeName+"/strict="+strconv.FormatBool(strict), func(t *testing.T) {
					address, asked := start(t)
					var log bytes.Buffer
					logger := slog.New(slog.NewTextHandler(&log, nil))
					client := internalCallerClient(t, address, logger)
					authorizer := newTacacsAuthorizerWithFallback(client, authz.StoreAuthorizer{Store: store}, logger, strict)

					for _, caller := range callers {
						assert.Equal(t, caller.want, authorizeEachWay(authorizer, caller.username, caller.word), caller.name)
					}
					assert.Zero(t, asked.Load(), "requests that reached the server")
					assert.Empty(t, log.String(), "nothing to say about a server that nobody had to ask")
				})
			}
		}
	}
}

// VALIDATES: the callers that carry the command of an operator are still judged by
// the server, once for each entry point, and its refusal stands over a local
// policy that allows.
// PREVENTS: aaa.IsInternalCaller growing to a reserved name that a person or an AI
// uses, which would take their commands away from the server.
//
// MUTATION: answer IsReservedName(username) from aaa.IsInternalCaller.
func TestOperatorCallersAreStillJudgedByTheServer(t *testing.T) {
	for name, username := range map[string]string{
		"operator":    "alice",
		"shared API":  aaa.ReservedSharedAPIUsername,
		"fleet relay": fleetRelayCaller,
	} {
		t.Run(name, func(t *testing.T) {
			address, asked := countingAuthorServer(t, AuthorStatusFail)
			local := &fakeLocalAuthz{allow: true}
			authorizer := newTacacsAuthorizer(internalCallerClient(t, address, nil), local)

			want := map[string]bool{"line": false, "typed": false, "explicit": false}
			assert.Equal(t, want, authorizeEachWay(authorizer, username, "testreport"))
			assert.Equal(t, int64(3), asked.Load(), "requests that reached the server")
			assert.Zero(t, local.calls, "the local policy is not asked while a server answers")
		})
	}
}

// VALIDATES: a command that no operator gave leaves neither a START nor a STOP, in
// the line form and in the typed form, and counts as no drop, while the server runs
// and after the accountant stopped. The callers that carry the command of an
// operator leave both.
// PREVENTS: records of commands that nobody entered, and a dropped-records counter
// that grows with them.
//
// METHOD: one worker sends the records in the order they were queued, so a record of
// an internal caller would arrive before those of the operator behind it.
//
// MUTATION: remove the aaa.IsInternalCaller branch from commandStart, or from
// commandStop.
func TestInternalCallerLeavesNoAccountingRecord(t *testing.T) {
	address, records := dispatchWireServer(t)
	accountant := NewTacacsAccountant(dispatchWireClient(t, address), nil)
	accountant.Start()
	t.Cleanup(accountant.Stop)
	enter := func(username string) {
		id := accountant.CommandStart(username, internalCallerRemote, "show testreport")
		accountant.CommandStop(id, username, internalCallerRemote, "show testreport")
		id = accountant.CommandStartArgs(username, internalCallerRemote, []string{"show", "testreport"})
		accountant.CommandStopArgs(id, username, internalCallerRemote, []string{"show", "testreport"})
	}
	internalCallers := []string{
		internalCallerPlugin, aaa.ReservedInternalPluginPrefix, aaa.ReservedInternalRPCIdentity,
	}

	for _, operator := range []string{"alice", aaa.ReservedSharedAPIUsername, fleetRelayCaller} {
		for _, internal := range internalCallers {
			enter(internal)
		}
		enter(operator)

		want, err := prepareWireUsername(operator, true)
		require.NoError(t, err)
		flags := make([]uint8, 0, 4)
		for _, record := range receiveDispatchWire(t, records, 4) {
			assert.Equal(t, want, record.user)
			flags = append(flags, record.flags)
		}
		assert.Equal(t, []uint8{AcctFlagStart, AcctFlagStop, AcctFlagStart, AcctFlagStop}, flags)
	}

	accountant.Stop()
	for _, internal := range internalCallers {
		enter(internal)
	}
	assert.Zero(t, accountant.DropCount(), "a record that is not owed is not dropped")
	assert.Empty(t, records, "records after the last one of an operator")
}
