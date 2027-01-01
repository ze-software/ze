package fixture

import (
	"net"
	"path/filepath"
	"testing"
	"time"
)

// TestAwaitOutput proves that the bound of the wait decides the verdict.
//
// VALIDATES: a text that is there answers at once, one that never comes fails at
// the bound, and a failing command never counts as the state.
// PREVENTS: a .ci that reads a late rollback, or a broken command, as in time.
func TestAwaitOutput(t *testing.T) {
	if err := awaitOutput(t.Context(), []string{"5", "192.0.2.2", "echo", "via", "192.0.2.2"}); err != nil {
		t.Errorf("a text that is there: %v", err)
	}
	for name, args := range map[string][]string{
		"absent text":     {"1", "192.0.2.2", "echo", "via 192.0.2.99"},
		"failing command": {"1", "192.0.2.2", "sh", "-c", "echo 192.0.2.2; exit 1"},
		"empty text":      {"1", "", "echo"},
		"no wait":         {"0", "a", "echo", "a"},
		"no command":      {"1", "a"},
	} {
		if err := awaitOutput(t.Context(), args); err == nil {
			t.Errorf("%s: succeeded, want an error", name)
		}
	}
}

// TestHoldOutput proves that every run of a hold has to show the text.
//
// VALIDATES: a text that stays passes after the whole duration, and a text that
// leaves, a text that is never there and a failing command each fail.
// PREVENTS: a .ci that reads a rollback during an outage as a change that stayed.
func TestHoldOutput(t *testing.T) {
	start := time.Now()
	if err := holdOutput(t.Context(), []string{"1", "trial", "echo", "trial"}); err != nil {
		t.Errorf("a text that stays: %v", err)
	}
	if held := time.Since(start); held < time.Second {
		t.Errorf("the hold ended after %s, before its second", held)
	}
	mark := filepath.Join(t.TempDir(), "mark")
	for name, args := range map[string][]string{
		"a text that leaves": {"5", "trial", "sh", "-c", "test -e " + mark + " || echo trial; : > " + mark},
		"absent text":        {"1", "trial", "echo", "earlier"},
		"failing command":    {"1", "trial", "sh", "-c", "echo trial; exit 1"},
		"empty text":         {"1", "", "echo"},
		"no hold":            {"0", "a", "echo", "a"},
		"no command":         {"1", "a"},
	} {
		if err := holdOutput(t.Context(), args); err == nil {
			t.Errorf("%s: succeeded, want an error", name)
		}
	}
}

// TestTCPSilentRefusesAnAnswer proves that only silence passes.
//
// VALIDATES: a host that accepts, and one that refuses, both fail the check.
// PREVENTS: a .ci that reads a closed port as a broken route.
func TestTCPSilentRefusesAnAnswer(t *testing.T) {
	var config net.ListenConfig
	listener, err := config.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	host, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if err := tcpSilent(t.Context(), []string{host, port}); err == nil {
		t.Error("an accepted connection passed as silence")
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if err := tcpSilent(t.Context(), []string{host, port}); err == nil {
		t.Error("a refused connection passed as silence")
	}
}
