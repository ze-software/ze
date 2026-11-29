package bmp

import (
	"os"
	"strconv"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
)

// setTxQueueLimitEnv sets the test-infrastructure bound for one test and makes
// the env cache forget it afterwards; unset when value is empty.
func setTxQueueLimitEnv(t *testing.T, value string) {
	t.Helper()
	if value != "" {
		t.Setenv(envKeyTxQueueLimit, value)
	}
	env.ResetCache()
	t.Cleanup(func() {
		os.Unsetenv(envKeyTxQueueLimit) //nolint:errcheck // t.Setenv restores; the cache must forget too
		env.ResetCache()
	})
}

func TestTxQueueLimitOnlyLowersTheBound(t *testing.T) {
	// VALIDATES: ze.test.bgp.bmp.transmit-queue-bytes lowers the per-collector
	// byte bound to any value from one page to the production bound, and every
	// value outside that range (too small, too large, not a number) leaves the
	// production bound in place.
	// PREVENTS: a test knob that raises the production bound, or one below a
	// single maximum-size BMP message, which would reset every session on its
	// first large Route Monitoring however fast the collector reads.
	tests := []struct {
		name  string
		value string
		want  int
	}{
		{"unset", "", txQueueLimitBytes},
		{"one page", strconv.Itoa(txPageSize), txPageSize},
		{"lowered", "1048576", 1048576},
		{"the production bound", strconv.Itoa(txQueueLimitBytes), txQueueLimitBytes},
		{"below one page", strconv.Itoa(txPageSize - 1), txQueueLimitBytes},
		{"zero", "0", txQueueLimitBytes},
		{"above the production bound", strconv.Itoa(txQueueLimitBytes + 1), txQueueLimitBytes},
		{"not a number", "lots", txQueueLimitBytes},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setTxQueueLimitEnv(t, tt.value)
			if got := txQueueLimit(); got != tt.want {
				t.Fatalf("txQueueLimit() with %q = %d, want %d", tt.value, got, tt.want)
			}
		})
	}
}

func TestNewSenderSessionTakesTheLoweredBound(t *testing.T) {
	// VALIDATES: a session newSenderSession builds, which is what the plugin's
	// config apply builds, carries the lowered bound into the transmit queue it
	// creates on first use, so the queue refuses a message past that bound.
	// PREVENTS: the knob being read but never reaching the queue, which would
	// leave test/plugin/bmp-slow-collector-reset.ci waiting on 256 MiB.
	setTxQueueLimitEnv(t, strconv.Itoa(txPageSize))

	ss := newSenderSession("test-collector", collectorConfig{Address: "127.0.0.1", Port: "11019"})
	defer ss.cancel()
	if ss.txLimit != txPageSize {
		t.Fatalf("session txLimit = %d, want %d", ss.txLimit, txPageSize)
	}
	q := newTxQueue(ss.txLimit)
	page := make([]byte, txPageSize)
	if !q.push(page) {
		t.Fatal("a message of exactly the bound was refused")
	}
	if q.push([]byte{0}) {
		t.Fatal("a byte past the lowered bound was accepted")
	}
}
