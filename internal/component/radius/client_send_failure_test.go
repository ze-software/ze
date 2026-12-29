// Design: docs/architecture/aaa-tacacs.md -- server order while a server is silent
// Related: client_write.go -- Client.sendRequest and local UDP send failures.

package radius

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
)

// Socket tests exercise the native send without waiting for a reply.
func (c *Client) writeRequest(ctx context.Context, sock *clientSocket, data []byte, address *net.UDPAddr, observe func(RequestWrite)) error {
	return c.sendRequest(ctx, sock, data, address, observe, nil)
}

// Reader tests start with an outstanding request and inject its answers.
func (c *Client) registerWaiter(key responseKey, auth [AuthenticatorLen]byte, secret []byte,
	requireMessageAuthenticator bool, configPath string,
) (*responseWaiter, error) {
	w := newResponseWaiter(key, auth, secret, requireMessageAuthenticator, configPath)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, errors.New("radius: client closed")
	}
	c.publishWaiterLocked(w)
	return w, nil
}

type sendAttempt struct {
	server string
	data   []byte
	at     time.Time
}

// scriptWrites fails selected sends on the client's own socket. A nil entry
// or the end of the script lets the real UDP socket deliver the datagram.
// Background server checks always use the socket and stay out of the trace.
func scriptWrites(t *testing.T, client *Client, failures ...error) *[]sendAttempt {
	t.Helper()
	sock := testSingleSocket(t, client)
	var attempts []sendAttempt
	sock.writeToUDP = func(data []byte, addr *net.UDPAddr) (int, error) {
		if userOf(data) == aaa.ServerCheckUser {
			return sock.conn.WriteToUDP(data, addr)
		}
		i := len(attempts)
		attempts = append(attempts, sendAttempt{addr.String(), bytes.Clone(data), time.Now()})
		if i < len(failures) {
			if err := failures[i]; err != nil {
				return 0, &net.OpError{Op: "write", Net: "udp4", Addr: addr, Err: os.NewSyscallError("sendto", err)}
			}
		}
		return sock.conn.WriteToUDP(data, addr)
	}
	return &attempts
}

func requireNoWaiters(t *testing.T, client *Client) {
	t.Helper()
	client.mu.Lock()
	defer client.mu.Unlock()
	require.Empty(t, client.wait)
}

// VALIDATES: the same server authenticates a login after a route comes back.
// PREVENTS: losing the login or changing the request on a failed first send.
func TestSendFailureLogin(t *testing.T) {
	server := newScriptedServer(t, answerWith(CodeAccessAccept, downTestSecret))
	client, _ := downTestClient(t, 2, server.addr)
	attempts := scriptWrites(t, client, syscall.ENETUNREACH)
	login := newRadiusAuthenticator(client, ExtractedConfig{
		AuthMethod: AuthMethodPAP, DefaultProfiles: []string{"operator"},
	}, "ze-test", nil)
	result, err := login.Authenticate(aaa.AuthRequest{Username: "alice", Password: "Hello"})
	require.NoError(t, err)
	require.True(t, result.Authenticated)
	require.Equal(t, []string{"operator"}, result.Profiles)
	require.Len(t, *attempts, 2)
	require.Equal(t, (*attempts)[0].data, (*attempts)[1].data)
	require.Equal(t, [][]byte{(*attempts)[0].data}, server.received())
	requireNoWaiters(t, client)
}

// VALIDATES: one record reaches the server and the observer keeps the first
// failed write, even after a verified response.
// PREVENTS: stale accounting delay or a retry that adds an omitted attribute.
func TestSendFailureAccounting(t *testing.T) {
	for _, tc := range []struct {
		name    string
		omit    bool
		timeout time.Duration
	}{
		{"stamped", false, time.Second},
		{"omitted", true, downTestTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := newScriptedServer(t, func(req []byte) [][]byte {
				return [][]byte{acctResponse(req, downTestSecret)}
			})
			client, _ := downTestClient(t, 2, server.addr)
			client.config.Timeout = tc.timeout
			attempts := scriptWrites(t, client, syscall.ENOBUFS)
			record := acctRecord()
			record.OmitAcctDelayTime = tc.omit
			var receipts []RequestWrite
			response, err := client.SendToServersObserved(t.Context(), record, func(write RequestWrite) {
				receipts = append(receipts, write)
			})
			require.NoError(t, err)
			require.Equal(t, uint8(CodeAccountingResp), response.Code)
			require.Len(t, receipts, 1)
			require.Equal(t, server.addr, receipts[0].Server())
			require.Zero(t, receipts[0].Bytes())
			require.ErrorIs(t, receipts[0].Err(), syscall.ENOBUFS)
			requireNoWaiters(t, client)
			require.Len(t, *attempts, 2)
			first, second := (*attempts)[0].data, (*attempts)[1].data
			require.Equal(t, [][]byte{second}, server.received())
			require.Equal(t, acctSection3Auth(second, downTestSecret), second[4:HeaderLen])
			if tc.omit {
				_, present := wireAttrValue(t, second, AttrAcctDelayTime)
				require.False(t, present)
				require.Equal(t, first, second)
				return
			}
			require.Zero(t, wireAcctDelayTime(t, first))
			require.Positive(t, wireAcctDelayTime(t, second))
			require.NotEqual(t, first[1], second[1])
			require.NotEqual(t, first[4:HeaderLen], second[4:HeaderLen])
		})
	}
}

// VALIDATES: each server gets the configured schedule, and the final causes
// remain associated with the right servers in order.
// PREVENTS: a tight retry loop, a final extra wait, or marking either server down.
func TestSendFailureExhaustion(t *testing.T) {
	first := newScriptedServer(t, noAnswer)
	second := newScriptedServer(t, noAnswer)
	client, _ := downTestClient(t, 3, first.addr, second.addr)
	attempts := scriptWrites(t, client,
		syscall.ENETDOWN, syscall.EHOSTDOWN, syscall.EHOSTUNREACH,
		syscall.EAGAIN, syscall.EINTR, syscall.ECONNREFUSED)
	// Three sends cost 1+2 timeout intervals per server. Waiting after
	// both final failures would cost 14 intervals across the two servers.
	ctx, cancel := context.WithTimeout(t.Context(), 10*downTestTimeout)
	defer cancel()
	var receipts []RequestWrite
	_, err := client.SendToServersObserved(ctx, accessRequest(t, 0), func(write RequestWrite) {
		receipts = append(receipts, write)
	})
	require.Len(t, *attempts, 6)
	var failed serverFailures
	require.ErrorAs(t, err, &failed)
	require.Len(t, failed, 2)
	for i, addr := range []string{first.addr, second.addr} {
		tries := (*attempts)[i*3 : i*3+3]
		for _, attempt := range tries {
			require.Equal(t, addr, attempt.server)
		}
		require.GreaterOrEqual(t, tries[1].at.Sub(tries[0].at), downTestTimeout)
		require.GreaterOrEqual(t, tries[2].at.Sub(tries[1].at), 2*downTestTimeout)
		require.ErrorContains(t, failed[i], addr)
	}
	require.ErrorIs(t, failed[0], syscall.EHOSTUNREACH)
	require.ErrorIs(t, failed[1], syscall.ECONNREFUSED)
	require.Len(t, receipts, 1)
	require.ErrorIs(t, receipts[0].Err(), syscall.ENETDOWN)
	require.Equal(t, []string{first.addr, second.addr}, addressesOf(t, client, aaa.UpServers))
	requireNoWaiters(t, client)
}

// VALIDATES: refusal and uncertain delivery go directly to the next server.
// PREVENTS: spending a login budget on a bad socket or a partial send.
func TestSendFailurePermanent(t *testing.T) {
	for _, cause := range []error{syscall.EACCES, syscall.EINVAL, net.ErrClosed, io.ErrShortWrite, errors.New("unknown")} {
		t.Run(cause.Error(), func(t *testing.T) {
			first := newScriptedServer(t, noAnswer)
			second := newScriptedServer(t, answerWith(CodeAccessAccept, downTestSecret))
			client, _ := downTestClient(t, 3, first.addr, second.addr)
			client.config.Timeout = 2 * time.Second
			attempts := scriptWrites(t, client, cause)
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			var receipt RequestWrite
			_, err := client.SendToServersObserved(ctx, accessRequest(t, 0), func(write RequestWrite) {
				receipt = write
			})
			require.NoError(t, err)
			require.ErrorIs(t, receipt.Err(), cause)
			require.Len(t, *attempts, 2)
			require.Equal(t, first.addr, (*attempts)[0].server)
			require.Equal(t, second.addr, (*attempts)[1].server)
			require.Len(t, second.received(), 1)
			requireNoWaiters(t, client)
		})
	}
}

// VALIDATES: a deadline during local backoff stops the whole server walk.
// PREVENTS: marking the server down for a timeout it never saw.
func TestSendFailureDeadline(t *testing.T) {
	first := newScriptedServer(t, noAnswer)
	second := newScriptedServer(t, noAnswer)
	client, _ := downTestClient(t, 3, first.addr, second.addr)
	attempts := scriptWrites(t, client, syscall.ETIMEDOUT, syscall.ETIMEDOUT)
	ctx, cancel := context.WithTimeout(t.Context(), 2*downTestTimeout)
	defer cancel()
	_, err := client.SendToServers(ctx, accessRequest(t, 0))
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.NotErrorIs(t, err, errServerSilent)
	require.Len(t, *attempts, 2)
	require.Equal(t, first.addr, (*attempts)[1].server)
	require.Equal(t, []string{first.addr, second.addr}, addressesOf(t, client, aaa.UpServers))
	requireNoWaiters(t, client)
}

// VALIDATES: client shutdown and cancellation interrupt a pending retry.
// PREVENTS: waiting through the timer or sending again after shutdown.
func TestSendFailureInterrupted(t *testing.T) {
	for _, end := range []string{"cancel", "close"} {
		t.Run(end, func(t *testing.T) {
			server := newScriptedServer(t, noAnswer)
			client, _ := downTestClient(t, 2, server.addr)
			client.config.Timeout = 5 * time.Second
			attempts := scriptWrites(t, client, syscall.ENOBUFS)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			started := time.Now()
			_, err := client.SendToServersObserved(ctx, accessRequest(t, 0), func(RequestWrite) {
				if end == "close" {
					require.NoError(t, client.Close())
					return
				}
				cancel()
			})
			require.Less(t, time.Since(started), time.Second)
			if end == "close" {
				require.ErrorContains(t, err, "client closed")
			} else {
				require.ErrorIs(t, err, context.Canceled)
			}
			require.Len(t, *attempts, 1)
			requireNoWaiters(t, client)
		})
	}
}

// VALIDATES: after recovery only an unanswered login marks a server down.
// PREVENTS: hiding a real outage or changing login health for accounting.
func TestSendFailureThenSilence(t *testing.T) {
	for _, pkt := range []*Packet{accessRequest(t, 0), acctRecord()} {
		server := newScriptedServer(t, noAnswer)
		client, _ := downTestClient(t, 2, server.addr)
		attempts := scriptWrites(t, client, syscall.ENOBUFS)
		_, err := client.SendToServers(t.Context(), pkt)
		require.ErrorIs(t, err, errServerSilent)
		require.Len(t, *attempts, 2)
		require.Len(t, logins(server), 1)
		if pkt.Code == CodeAccessRequest {
			require.Empty(t, addressesOf(t, client, aaa.UpServers))
		} else {
			require.Equal(t, []string{server.addr}, addressesOf(t, client, aaa.UpServers))
		}
	}
}

// VALIDATES: a login that waited for a real answer still marks the server
// down when the final send fails locally.
// PREVENTS: losing either the last send error or the earlier silence.
func TestSendFailureAfterSilence(t *testing.T) {
	server := newScriptedServer(t, noAnswer)
	client, _ := downTestClient(t, 2, server.addr)
	attempts := scriptWrites(t, client, nil, syscall.ENETUNREACH)
	_, err := client.SendToServers(t.Context(), accessRequest(t, 0))
	require.ErrorIs(t, err, syscall.ENETUNREACH)
	require.ErrorContains(t, err, server.addr)
	require.ErrorIs(t, err, errServerSilent)
	require.Len(t, *attempts, 2)
	require.Len(t, logins(server), 1)
	require.Empty(t, addressesOf(t, client, aaa.UpServers))
	client.StopServerChecks()
	requireNoWaiters(t, client)
}

// VALIDATES: an answer recorded during local send-failure backoff does not
// hide a server's silence once a later send actually leaves the socket.
// PREVENTS: using the pre-backoff timestamp instead of the first successful
// send time, which hides a dead server after an earlier reply.
func TestSendFailureBackoffAnswerDoesNotHideLaterSilence(t *testing.T) {
	server := newScriptedServer(t, noAnswer)
	client, clock := downTestClient(t, 2, server.addr)
	attempts := scriptWrites(t, client, syscall.ENETUNREACH)
	_, err := client.SendToServersObserved(t.Context(), accessRequest(t, 0), func(RequestWrite) {
		clock.Add(time.Second)
		client.servers.NoteAnswered(server.addr)
		clock.Add(time.Second)
	})
	require.ErrorIs(t, err, errServerSilent)
	require.Len(t, *attempts, 2)
	require.Len(t, logins(server), 1)
	require.Empty(t, addressesOf(t, client, aaa.UpServers))
	client.StopServerChecks()
	requireNoWaiters(t, client)
}

// VALIDATES: an Accounting-Request whose retransmission fails locally or hits
// the context deadline during retry backoff still preserves the earlier silence.
// PREVENTS: losing the first-send timestamp when Accounting-Request retries
// replace the response waiter.
func TestSendFailureAccountingAfterSilence(t *testing.T) {
	t.Run("final-send-error", func(t *testing.T) {
		server := newScriptedServer(t, noAnswer)
		client, _ := downTestClient(t, 2, server.addr)
		attempts := scriptWrites(t, client, nil, syscall.ENETUNREACH)
		_, err := client.SendToServers(t.Context(), acctRecord())
		require.ErrorIs(t, err, syscall.ENETUNREACH)
		require.ErrorIs(t, err, errServerSilent)
		require.Len(t, *attempts, 2)
		require.Equal(t, []string{server.addr}, addressesOf(t, client, aaa.UpServers))
		requireNoWaiters(t, client)
	})

	t.Run("deadline-during-retry-backoff", func(t *testing.T) {
		server := newScriptedServer(t, noAnswer)
		client, _ := downTestClient(t, 3, server.addr)
		attempts := scriptWrites(t, client, nil, syscall.ENETUNREACH)
		ctx, cancel := context.WithTimeout(t.Context(), 2*downTestTimeout)
		defer cancel()
		_, err := client.SendToServers(ctx, acctRecord())
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.ErrorIs(t, err, errServerSilent)
		require.Len(t, *attempts, 2)
		requireNoWaiters(t, client)
	})
}

// VALIDATES: only an answer to the request the server actually received counts.
// PREVENTS: keeping a queued answer from a failed send across local backoff.
func TestSendFailureNoAnswerBeforeSend(t *testing.T) {
	server := newScriptedServer(t, answerWith(CodeAccessReject, downTestSecret))
	client, _ := downTestClient(t, 2, server.addr)
	sock := testSingleSocket(t, client)
	attempts := scriptWrites(t, client, syscall.EHOSTUNREACH)
	response, err := client.SendToServersObserved(t.Context(), accessRequest(t, 0), func(RequestWrite) {
		first := (*attempts)[0].data
		client.dispatchResponse(responseKey{socket: sock, server: server.addr, id: first[1]},
			buildResponse(CodeAccessAccept, first, downTestSecret))
	})
	require.NoError(t, err)
	require.Equal(t, uint8(CodeAccessReject), response.Code)
	require.Len(t, server.received(), 1)
	requireNoWaiters(t, client)
}

// VALIDATES: a datagram for an unsent login cannot report a server fault.
// PREVENTS: false warnings about unsigned answers during local backoff.
func TestSendFailureNoDiscardBeforeSend(t *testing.T) {
	server := newScriptedServer(t, answerWith(CodeAccessAccept, downTestSecret))
	client, _ := downTestClient(t, 2, server.addr)
	sock := testSingleSocket(t, client)
	attempts := scriptWrites(t, client, syscall.ENETDOWN)
	response, err := client.SendToServersObserved(t.Context(), accessRequest(t, 0), func(RequestWrite) {
		first := (*attempts)[0].data
		client.dispatchResponse(responseKey{socket: sock, server: server.addr, id: first[1]},
			unsignedAnswer(CodeAccessAccept, first, downTestSecret))
	})
	require.NoError(t, err)
	require.Equal(t, uint8(CodeAccessAccept), response.Code)
	require.Len(t, server.received(), 1)
	client.mu.Lock()
	defer client.mu.Unlock()
	require.Empty(t, client.unsignedLog)
}

// VALIDATES: a delayed answer to the first send still completes the exchange.
// PREVENTS: a failed retransmission invalidating a live Access-Request.
func TestSendFailureLateAnswer(t *testing.T) {
	server := newScriptedServer(t, noAnswer)
	client, _ := downTestClient(t, 3, server.addr)
	sock := testSingleSocket(t, client)
	local, ok := sock.conn.LocalAddr().(*net.UDPAddr)
	require.True(t, ok)
	destination := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: local.Port}
	writes := 0
	sock.writeToUDP = func(data []byte, addr *net.UDPAddr) (int, error) {
		if userOf(data) == aaa.ServerCheckUser {
			return sock.conn.WriteToUDP(data, addr)
		}
		writes++
		if writes == 1 {
			return sock.conn.WriteToUDP(data, addr)
		}
		// Release the server's reply as the second send fails. The reader
		// dispatches it once sendRequest releases the socket lock.
		received := server.received()
		if len(received) != 1 {
			return 0, errors.New("server expected one Access-Request")
		}
		reply := buildResponse(CodeAccessAccept, received[0], downTestSecret)
		if _, err := server.conn.WriteToUDP(reply, destination); err != nil {
			return 0, err
		}
		return 0, &net.OpError{Op: "write", Net: "udp4", Addr: addr, Err: os.NewSyscallError("sendto", syscall.EINTR)}
	}
	response, err := client.SendToServers(t.Context(), accessRequest(t, 0))
	require.NoError(t, err)
	require.Equal(t, uint8(CodeAccessAccept), response.Code)
	require.Equal(t, 2, writes)
	require.Len(t, server.received(), 1)
	requireNoWaiters(t, client)
}

// VALIDATES: a transient cause alone does not authorize a retry.
// PREVENTS: replaying a partial write or losing the deadline cleanup error.
func TestSendFailureUncertain(t *testing.T) {
	for _, fault := range []string{"partial", "deadline cleanup"} {
		t.Run(fault, func(t *testing.T) {
			server := newScriptedServer(t, noAnswer)
			client, _ := downTestClient(t, 2, server.addr)
			sock := testSingleSocket(t, client)
			writes := 0
			sock.writeToUDP = func(_ []byte, addr *net.UDPAddr) (int, error) {
				writes++
				failure := &net.OpError{Op: "write", Net: "udp4", Addr: addr, Err: os.NewSyscallError("sendto", syscall.ENOBUFS)}
				if fault == "partial" {
					return 1, failure
				}
				if err := sock.conn.Close(); err != nil {
					return 0, err
				}
				return 0, failure
			}
			_, err := client.SendToServers(t.Context(), acctRecord())
			require.ErrorIs(t, err, syscall.ENOBUFS)
			if fault == "deadline cleanup" {
				require.ErrorIs(t, err, net.ErrClosed)
			}
			require.Equal(t, 1, writes)
			requireNoWaiters(t, client)
		})
	}
}
