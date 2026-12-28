package managed

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/pkg/fleet"
)

// TestReconnectBackoff verifies exponential backoff doubling.
//
// VALIDATES: Backoff doubles: 1s, 2s, 4s, 8s (AC-12).
// PREVENTS: Fixed delay or linear backoff.
func TestReconnectBackoff(t *testing.T) {
	t.Parallel()

	b := newBackoff(1*time.Second, 60*time.Second, 0) // no jitter for deterministic test

	assert.Equal(t, 1*time.Second, b.Next())
	assert.Equal(t, 2*time.Second, b.Next())
	assert.Equal(t, 4*time.Second, b.Next())
	assert.Equal(t, 8*time.Second, b.Next())
	assert.Equal(t, 16*time.Second, b.Next())
	assert.Equal(t, 32*time.Second, b.Next())
}

// TestReconnectBackoffCap verifies the maximum delay is capped.
//
// VALIDATES: Never exceeds 60s (AC-12).
// PREVENTS: Unbounded delay growth.
func TestReconnectBackoffCap(t *testing.T) {
	t.Parallel()

	b := newBackoff(1*time.Second, 60*time.Second, 0)

	// Advance past cap.
	for range 10 {
		b.Next()
	}

	// Should be capped at 60s.
	delay := b.Next()
	assert.Equal(t, 60*time.Second, delay)
}

// TestReconnectBackoffJitter verifies jitter stays within 10%.
//
// VALIDATES: Jitter within 10% (AC-12).
// PREVENTS: Jitter exceeding bounds causing thundering herd.
func TestReconnectBackoffJitter(t *testing.T) {
	t.Parallel()

	b := newBackoff(1*time.Second, 60*time.Second, 0.1)

	for range 20 {
		delay := b.Next()
		// With jitter, delay should be between base*0.9 and base*1.1.
		// We can't predict exact base after doubling, but delay must never exceed cap*1.1.
		assert.LessOrEqual(t, delay, 66*time.Second, "delay with jitter should not exceed cap*1.1")
		assert.Greater(t, delay, time.Duration(0), "delay must be positive")
	}
}

// TestReconnectBackoffReset verifies reset returns to initial delay.
//
// VALIDATES: Reset restores initial backoff state.
// PREVENTS: Stale delay after successful reconnect.
func TestReconnectBackoffReset(t *testing.T) {
	t.Parallel()

	b := newBackoff(1*time.Second, 60*time.Second, 0)

	b.Next() // 1s
	b.Next() // 2s
	b.Next() // 4s
	b.Reset()

	assert.Equal(t, 1*time.Second, b.Next(), "should restart from initial delay after reset")
}

// backoffSession runs one connection of cfg with b. ended answers what the
// connection returned. stop cancels the connection and joins it. A test MUST
// call it before it reads b, which the connection writes, and its cleanup
// calls it again.
func backoffSession(t *testing.T, cfg *ClientConfig, b *Backoff) (ended <-chan error, stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	returned := make(chan error, 1)
	done := make(chan struct{})
	go func() { // The device's connection, until it returns or stop cancels it.
		defer close(done)
		returned <- runConnection(ctx, cfg, b)
	}()
	stop = func() {
		t.Helper()
		cancel()
		select {
		case <-done:
		case <-time.After(holdWait):
			t.Error("the client's connection did not return after the test canceled it")
		}
	}
	t.Cleanup(stop)
	return returned, stop
}

// sessionEnd answers the error a connection ended with on its own.
func sessionEnd(t *testing.T, ended <-chan error) error {
	t.Helper()
	select {
	case err := <-ended:
		return err
	case <-time.After(holdWait):
		t.Fatal("the client kept a connection it had to end")
		return nil
	}
}

// acceptNext takes the device's next request, which MUST be method, and
// answers ok.
func acceptNext(t *testing.T, hub fetchSession, method string) {
	t.Helper()
	req := hubRequest(t, hub)
	require.Equal(t, method, req.Method)
	require.NoError(t, hub.SendOK(t.Context(), req.ID))
}

// TestBackoffResetsOnAnsweredFetch runs one session for each way the first
// fetch of a session can end, with a reconnect delay that has already grown to
// 4 seconds.
//
// VALIDATES: spec-fleet-2 AC-29. The delay starts again from 1 second once the
// hub answered the first fetch, whatever the device then does with the answer,
// and keeps its place after a session with no answered fetch.
// PREVENTS: a hub that admits a device and then fails each fetch dialed about
// once a second for ever, and a device that waits a minute after a session
// that worked.
//
// MUTATION: reset at the login in runConnection: the rows with no answered
// fetch turn red. Drop the fetchAnswered call: every other row does. Reset on
// outcome.hasHubReply: the row with two local commits does.
func TestBackoffResetsOnAnsweredFetch(t *testing.T) {
	// Not parallel: its sessions raise warnings on the shared report bus.
	serveHubConfig := func(t *testing.T, hub fetchSession) {
		t.Helper()
		answerNextFetch(t, hub, hubServing())
	}
	tests := []struct {
		name    string
		active  string                                                  // What the device runs. Empty means its baseline.
		prepare func(cfg *ClientConfig)                                 // Changes the client. nil changes nothing.
		serve   func(t *testing.T, hub fetchSession, s storage.Storage) // Plays the hub up to the end of the first fetch.
		ends    bool                                                    // The client ends the session itself.
		endsAs  error                                                   // What it then answers. nil checks nothing.
		resets  bool
	}{
		{name: "a configuration", resets: true, serve: func(t *testing.T, hub fetchSession, _ storage.Storage) {
			serveHubConfig(t, hub)
			acceptNext(t, hub, fleet.VerbConfigAck)
		}},
		{name: "current", resets: true, serve: func(t *testing.T, hub fetchSession, _ storage.Storage) {
			answerFetchCurrent(t, hub)
		}},
		{name: "no configuration", resets: true, serve: func(t *testing.T, hub fetchSession, _ storage.Storage) {
			answerNextFetch(t, hub, noConfig(t, fleet.NoConfigNothingAssigned, ""))
		}},
		{name: "the device holds its edit", active: holdDeviceConfig, resets: true, serve: func(t *testing.T, hub fetchSession, _ storage.Storage) {
			serveHubConfig(t, hub)
			acceptNext(t, hub, fleet.VerbConfigHeld)
			acceptNext(t, hub, fleet.VerbConfigAck)
		}},
		{
			name: "the device refuses the configuration", resets: true,
			prepare: func(cfg *ClientConfig) {
				cfg.Handler = &Handler{Validate: func([]byte) error { return errors.New("unknown keyword") }}
			},
			serve: func(t *testing.T, hub fetchSession, _ storage.Storage) {
				serveHubConfig(t, hub)
				acceptNext(t, hub, fleet.VerbConfigAck)
			},
		},
		{
			name: "two local commits race the fetch", ends: true, endsAs: errActiveChangedTwice, resets: true,
			serve: func(t *testing.T, hub fetchSession, s storage.Storage) {
				for edit := range 2 {
					fetch := hubRequest(t, hub)
					require.Equal(t, fleet.VerbConfigFetch, fetch.Method)
					require.NoError(t, s.WriteFile(fleetStatusConfigName, fmt.Appendf(nil, "device { racing edit %d; }\n", edit), 0))
					if edit == 0 {
						// With this edit as its baseline the device does not hold
						// at its second fetch, so the second edit races that one.
						require.NoError(t, StoreBaseline(s, versionOf([]byte("device { racing edit 0; }\n"))))
					}
					require.NoError(t, hub.SendResult(t.Context(), fetch.ID, hubServing()))
				}
			},
		},
		{
			name: "the hub address changes", ends: true, endsAs: errEndpointChanged, resets: true,
			prepare: func(cfg *ClientConfig) { cfg.Endpoint = endpointAt },
			serve: func(t *testing.T, hub fetchSession, _ storage.Storage) {
				serveHubConfig(t, hub)
				acceptNext(t, hub, fleet.VerbConfigAck)
			},
		},
		{name: "the hub answers with an error", ends: true, serve: func(t *testing.T, hub fetchSession, _ storage.Storage) {
			fetch := hubRequest(t, hub)
			require.Equal(t, fleet.VerbConfigFetch, fetch.Method)
			require.NoError(t, hub.SendError(t.Context(), fetch.ID, "config not found"))
		}},
		{
			name: "the fetch passes its bound", ends: true, endsAs: context.DeadlineExceeded,
			prepare: func(cfg *ClientConfig) { cfg.fetchTimeout = fetchBoundShort },
			serve: func(t *testing.T, hub fetchSession, _ storage.Storage) {
				require.Equal(t, fleet.VerbConfigFetch, hubRequest(t, hub).Method)
			},
		},
		{name: "the connection is lost before the answer", ends: true, serve: func(t *testing.T, hub fetchSession, _ storage.Storage) {
			require.Equal(t, fleet.VerbConfigFetch, hubRequest(t, hub).Method)
			hub.drop()
		}},
		{
			name: "no fetch, because the baseline cannot be read",
			prepare: func(cfg *ClientConfig) {
				cfg.Baseline.baseline = func() (ConfigVersion, error) {
					return ConfigVersion{}, errors.New("the key did not decode")
				}
			},
			serve: func(t *testing.T, hub fetchSession, _ storage.Storage) {
				acceptNext(t, hub, fleet.VerbConfigAck)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resetReportBus(t)
			addr, admitted := fetchHub(t)
			active := tt.active
			if active == "" {
				active = holdEarlierConfig
			}
			store := holdDevice(t, active, holdEarlierConfig)
			cfg, _, _ := holdClient(addr, NewBaselineAccess(store))
			cfg.fetchTimeout = holdWait
			cfg.reportProducersFn = func() []fleet.ReportProducer { return nil }
			if tt.prepare != nil {
				tt.prepare(&cfg)
			}
			b := newBackoff(time.Second, time.Minute, 0)
			b.Next()
			b.Next()

			ended, stop := backoffSession(t, &cfg, b)
			hub := nextSession(t, admitted)
			tt.serve(t, hub, store)
			if tt.ends {
				err := sessionEnd(t, ended)
				require.Error(t, err)
				if tt.endsAs != nil {
					require.ErrorIs(t, err, tt.endsAs)
				}
			} else {
				// Only the loop that settled the first fetch answers this.
				require.NoError(t, pushChanged(t, hub))
				requireStillConnected(t, ended)
			}
			stop()

			want := 4 * time.Second
			if tt.resets {
				want = time.Second
			}
			assert.Equal(t, want, b.Next())
		})
	}
}

// TestBackoffKeepsGrowingWhenHubRefusesName proves that a hub which refuses
// the device's name, as it does for a second device of one name, leaves the
// reconnect delay where it was.
//
// VALIDATES: AC-29, the row of a duplicate name.
// PREVENTS: two devices of one name dialing their hub about once a second.
//
// MUTATION: call cfg.fetchAnswered in runConnection before the login's answer
// is read.
func TestBackoffKeepsGrowingWhenHubRefusesName(t *testing.T) {
	root := testRoot(t)
	installCA(t, root)
	leaf, err := root.IssueLeaf("ze-managed-hub", []string{"127.0.0.1"})
	require.NoError(t, err)
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{leaf}})
	require.NoError(t, err)
	hubDone := make(chan error, 1)
	go func() { // The hub: one refused login. It ends with the listener at the latest.
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			hubDone <- acceptErr
			return
		}
		defer conn.Close() //nolint:errcheck // test cleanup
		if _, readErr := readLine(conn, fetchAuthLineMax); readErr != nil {
			hubDone <- readErr
			return
		}
		_, writeErr := conn.Write([]byte("#0 error {\"message\":\"name already connected\"}\n"))
		hubDone <- writeErr
	}()
	t.Cleanup(func() { _ = listener.Close() })

	cfg, _, _ := holdClient(listener.Addr().String(), appliedDevice(t))
	b := newBackoff(time.Second, time.Minute, 0)
	b.Next()
	b.Next()
	ended, stop := backoffSession(t, &cfg, b)
	require.ErrorIs(t, sessionEnd(t, ended), errAuthRejected)
	stop()
	require.NoError(t, <-hubDone)
	assert.Equal(t, 4*time.Second, b.Next())
}

// TestBackoffDoublesOverUnansweredSessions ends three sessions before their
// first fetch is answered, then one after it.
//
// VALIDATES: AC-29. The delays are 1, 2 and 4 seconds, and 1 second again
// after the session whose first fetch was answered.
// PREVENTS: a delay that a login starts again.
//
// MUTATION: reset at the login in runConnection: every delay is 1 second.
func TestBackoffDoublesOverUnansweredSessions(t *testing.T) {
	addr, admitted := fetchHub(t)
	cfg, _, _ := fetchClient(t, addr)
	cfg.fetchTimeout = holdWait
	cfg.reportProducersFn = func() []fleet.ReportProducer { return nil }
	b := newBackoff(time.Second, time.Minute, 0)

	for _, want := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second} {
		ended, stop := backoffSession(t, &cfg, b)
		hub := nextSession(t, admitted)
		require.Equal(t, fleet.VerbConfigFetch, hubRequest(t, hub).Method)
		hub.drop()
		require.Error(t, sessionEnd(t, ended))
		stop()
		assert.Equal(t, want, b.Next())
	}

	ended, stop := backoffSession(t, &cfg, b)
	hub := nextSession(t, admitted)
	answerFetchCurrent(t, hub)
	require.NoError(t, pushChanged(t, hub))
	hub.drop()
	require.Error(t, sessionEnd(t, ended))
	stop()
	assert.Equal(t, time.Second, b.Next())
}
