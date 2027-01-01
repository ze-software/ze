package network

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// serveUnreadTest starts srv on loopback and returns its address.
func serveUnreadTest(t *testing.T, srv *http.Server) string {
	t.Helper()
	var config net.ListenConfig
	listener, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	served := make(chan error, 1)
	go func() { served <- srv.Serve(listener) }()
	t.Cleanup(func() {
		_ = srv.Close()
		require.ErrorIs(t, <-served, http.ErrServerClosed)
	})
	return listener.Addr().String()
}

// VALIDATES: a stop closes a connection that sent no request at once.
// PREVENTS: one silent client holding a stop past its deadline, so that ze
// reports an unclean stop. net/http alone waits more than five seconds.
func TestShutdownDoesNotWaitForAConnectionWithNoRequest(t *testing.T) {
	srv := &http.Server{
		ReadHeaderTimeout: time.Minute,
		Handler:           http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }),
	}
	CloseUnreadOnShutdown(srv)
	address := serveUnreadTest(t, srv)

	var dialer net.Dialer
	silent, err := dialer.DialContext(t.Context(), "tcp", address)
	require.NoError(t, err)
	t.Cleanup(func() { _ = silent.Close() })

	// The listener accepts in order, so an answer on a later connection proves
	// that the server tracks the silent one.
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+address, http.NoBody)
	require.NoError(t, err)
	response, err := client.Do(request)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	require.NoError(t, srv.Shutdown(ctx))
	require.NoError(t, silent.SetReadDeadline(time.Now().Add(3*time.Second)))
	_, err = silent.Read(make([]byte, 1))
	require.ErrorIs(t, err, io.EOF)
}

// VALIDATES: a stop still waits for a request that a handler is answering.
// PREVENTS: the close of unread connections cutting an answer short.
func TestShutdownStillWaitsForARequestInHand(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	srv := &http.Server{
		ReadHeaderTimeout: time.Minute,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			close(entered)
			<-release
			_, _ = io.WriteString(w, "whole answer")
		}),
	}
	CloseUnreadOnShutdown(srv)
	stopping := make(chan struct{})
	srv.RegisterOnShutdown(func() { close(stopping) })
	address := serveUnreadTest(t, srv)

	type answer struct {
		body string
		err  error
	}
	answered := make(chan answer, 1)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+address, http.NoBody)
	require.NoError(t, err)
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	go func() {
		response, doErr := client.Do(request)
		if doErr != nil {
			answered <- answer{err: doErr}
			return
		}
		body, readErr := io.ReadAll(response.Body)
		_ = response.Body.Close()
		answered <- answer{body: string(body), err: readErr}
	}()
	<-entered
	stopped := make(chan error, 1)
	go func() { stopped <- srv.Shutdown(context.WithoutCancel(t.Context())) }()
	<-stopping
	select {
	case stopErr := <-stopped:
		t.Fatalf("the stop did not wait for the request: %v", stopErr)
	default:
	}
	close(release)
	got := <-answered
	require.NoError(t, got.err)
	require.Equal(t, "whole answer", got.body)
	require.NoError(t, <-stopped)
}
