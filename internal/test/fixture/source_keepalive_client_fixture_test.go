package fixture

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// metricsServer serves /metrics through answer, which gets the number of the
// request, and answers the server with the count of connections it took.
func metricsServer(t *testing.T, answer func(http.ResponseWriter, int32)) (string, *atomic.Int32) {
	t.Helper()
	var requests, connections atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/metrics" {
			http.NotFound(w, r)
			return
		}
		answer(w, requests.Add(1))
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	server.Start()
	t.Cleanup(server.Close)
	return server.Listener.Addr().String(), &connections
}

// VALIDATES: the client gets /metrics twice on one connection and writes OK; it
// writes the reason when the second request fails.
// PREVENTS: a connection that the daemon dropped with the access list change
// read as one it kept.
func TestSourceKeepalive(t *testing.T) {
	serve := func(w http.ResponseWriter) {
		w.Write([]byte("up 1\n")) //nolint:errcheck // the client's read is the assertion
	}
	cases := []struct {
		name   string
		answer func(http.ResponseWriter, int32)
		holds  bool
		result string
	}{
		{"kept", func(w http.ResponseWriter, _ int32) { serve(w) }, true, "OK: 127.0.0.1 kept its connection\n"},
		{"dropped after the change", func(w http.ResponseWriter, number int32) {
			if number == 2 {
				panic(http.ErrAbortHandler)
			}
			serve(w)
		}, true, "FAIL: the second request on the held connection: read the answer"},
		{"refused after the change", func(w http.ResponseWriter, number int32) {
			if number == 2 {
				w.WriteHeader(http.StatusForbidden)
			}
			serve(w)
		}, true, "FAIL: the second request on the held connection: the status is 403"},
		{"not kept", func(w http.ResponseWriter, _ int32) {
			w.Header().Set("Connection", "close")
			serve(w)
		}, false, ""},
		{"empty", func(w http.ResponseWriter, _ int32) { w.WriteHeader(http.StatusOK) }, false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			address, connections := metricsServer(t, c.answer)
			dir := t.TempDir()
			goFile, resultFile := filepath.Join(dir, "go"), filepath.Join(dir, "result")
			if err := os.WriteFile(goFile, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			printed, err := sourceDriverStdout(t, sourceKeepalive, []string{"127.0.0.1", address, goFile, resultFile})
			if passed := err == nil; passed != strings.HasPrefix(c.result, "OK: ") {
				t.Errorf("error %v beside %q", err, c.result)
			}
			if holds := printed == sourceKeepaliveHolding; holds != c.holds {
				t.Errorf("printed %q", printed)
			}
			if got := connections.Load(); got != 1 {
				t.Errorf("the client opened %d connections, want 1", got)
			}
			wantKeepaliveResult(t, resultFile, c.result)
		})
	}
}

// wantKeepaliveResult fails unless path starts with want, or is absent when
// want is empty.
func wantKeepaliveResult(t *testing.T, path, want string) {
	t.Helper()
	result, err := os.ReadFile(path)
	if want == "" {
		if !os.IsNotExist(err) {
			t.Errorf("a result %q beside a first request that failed (error: %v)", result, err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(result), want) {
		t.Errorf("the result is %q, want %q", result, want)
	}
}

// VALIDATES: the second request waits for the go file, and a wait that ends
// without it is written as the reason.
// PREVENTS: both requests sent before the config change, which proves nothing
// about it.
func TestSourceKeepaliveWaitsForTheGoFile(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var asked atomic.Int32
	address, _ := metricsServer(t, func(w http.ResponseWriter, number int32) {
		asked.Store(number)
		w.Write([]byte("up 1\n")) //nolint:errcheck // the client's read is the assertion
		// The connect is done, and no read looks at the context, so this ends
		// the wait for the file alone.
		cancel()
	})
	dir := t.TempDir()
	resultFile := filepath.Join(dir, "result")
	err := sourceKeepalive(ctx, []string{"127.0.0.1", address, filepath.Join(dir, "go"), resultFile})
	wantSourceError(t, err, "never appeared")
	if got := asked.Load(); got != 1 {
		t.Errorf("the server got %d requests, want 1", got)
	}
	wantKeepaliveResult(t, resultFile, "FAIL: a file to wait for never appeared")
}

// VALIDATES: the client refuses a command line it cannot run and prints its
// usage.
// PREVENTS: a client that holds a connection nobody will ever release.
func TestSourceKeepaliveRefusesItsArguments(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"three words", []string{"127.0.0.1", "127.0.0.1:1", "go"}, "3 arguments"},
		{"source by name", []string{"localhost", "127.0.0.1:1", "go", "result"}, "source: "},
		{"server without a port", []string{"127.0.0.1", "127.0.0.1", "go", "result"}, "server: "},
		{"no go file", []string{"127.0.0.1", "127.0.0.1:1", "", "result"}, "the go file has no name"},
		{"no result file", []string{"127.0.0.1", "127.0.0.1:1", "go", ""}, "the result file has no name"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := sourceKeepalive(t.Context(), c.args)
			wantSourceError(t, err, c.want)
			wantSourceError(t, err, "usage: client/")
		})
	}
}
