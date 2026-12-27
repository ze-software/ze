// Design: docs/architecture/config/yang-config-design.md -- explicit outbound source-address

package bmp

import (
	"bytes"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/network"
)

type syncLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// TestBMPSourceAutoBeforeConversion verifies BMP sender rejects empty,
// unspecified, and unresolved listener source addresses without dialing and
// accepts "auto" and concrete addresses.
//
// VALIDATES: Phase 3 / Section 9.1 / AC-19, AC-27, AC-28 -- BMP never dials
// from OS default when source-address is absent or invalid.
// PREVENTS: absent or invalid source-address silently falling back to an OS-selected source.
func TestBMPSourceAutoBeforeConversion(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
		want error
	}{
		{name: "empty", raw: "", want: network.ErrUnstatedSource},
		{name: "unspecified", raw: "0.0.0.0", want: network.ErrUnspecifiedSource},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := network.ParseSourceAddress(tc.raw); !errors.Is(err, tc.want) {
				t.Fatalf("ParseSourceAddress(%q) err = %v, want %v", tc.raw, err, tc.want)
			}
		})
	}
	t.Run("listener", func(t *testing.T) {
		parsed, err := network.ParseSourceAddress("listener")
		if err != nil {
			t.Fatalf("ParseSourceAddress(listener): %v", err)
		}
		var dialer network.RealDialer
		if err := dialer.SetSourceAddress(parsed); !errors.Is(err, network.ErrListenerSourceUnresolved) {
			t.Fatalf("SetSourceAddress(listener) err = %v, want %v", err, network.ErrListenerSourceUnresolved)
		}
	})
	src, err := network.ParseSourceAddress("auto")
	if err != nil {
		t.Fatalf("ParseSourceAddress(auto): %v", err)
	}
	if !src.IsAuto() {
		t.Fatalf("auto resolved to %+v, want auto", src)
	}

	// AC-19: a non-local source address keeps the collector down and logs both
	// collector name and source-address without dialing another address.
	prev := logger()
	var buf syncLogBuffer
	setLogger(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { setLogger(prev) })

	ss := newSenderSession("noc", collectorConfig{
		Address:       "192.0.2.10",
		Port:          "11019",
		SourceAddress: "192.0.2.99",
	})
	ss.retryWait = time.Hour
	done := make(chan struct{})
	go func() {
		defer close(done)
		ss.run()
	}()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snap := buf.String()
		if bytes.Contains([]byte(snap), []byte("collector=noc")) && bytes.Contains([]byte(snap), []byte("source-address=192.0.2.99")) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	ss.stop()
	<-done

	logged := buf.String()
	if !bytes.Contains([]byte(logged), []byte("collector=noc")) {
		t.Errorf("log = %q, want collector=noc", logged)
	}
	if !bytes.Contains([]byte(logged), []byte("source-address=192.0.2.99")) {
		t.Errorf("log = %q, want source-address=192.0.2.99", logged)
	}
}
