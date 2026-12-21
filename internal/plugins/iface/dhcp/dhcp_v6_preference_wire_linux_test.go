// Design: docs/features/interfaces.md -- DHCPv6 client lifecycle
// Related: dhcp_v6_exchange_linux.go -- v6Preference and v6AdvertiseCollector, under test
// Related: rfc9915_dhcp_v6_link_linux_test.go -- the recording connection these tests inject into

//go:build linux

package ifacedhcp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv6"

	"github.com/ze-software/ze/internal/core/clock"
)

// TestDHCPv6PreferenceIsReadFromTheWire sends Advertises through the vendored
// decoder into the Advertise collector.
//
// VALIDATES: RFC 9915 Section 18.2.1 on decoded messages -- an Advertise with
// preference 255 ends the collection at once, and among lower values the
// highest is the one chosen when the listen window ends.
// PREVENTS: every server preference read as 0. The library gave the Preference
// option a type of its own, v6Preference still looked for OptionGeneric, and
// the tests that build that option in memory never met the decoder.
// METHOD: the production link over a recording connection, so each Advertise is
// octets until nclient6 decodes it.
func TestDHCPv6PreferenceIsReadFromTheWire(t *testing.T) {
	t.Run("255 ends the collection", func(t *testing.T) {
		w := testWorker(t, dHCPConfig{})
		collector := &v6AdvertiseCollector{w: w}
		answer, err := collectAdvertises(t, w, collector, 10*time.Second, 20, 255)
		if err != nil {
			t.Fatalf("exchange: %v, want the preference 255 Advertise before the window closes", err)
		}
		if got := v6Preference(answer); got != 255 {
			t.Errorf("answer has preference %d, want 255", got)
		}
	})

	t.Run("the highest is chosen at the end of the window", func(t *testing.T) {
		w := testWorker(t, dHCPConfig{})
		collector := &v6AdvertiseCollector{w: w}
		_, err := collectAdvertises(t, w, collector, time.Second, 10, 200, 30)
		if !errors.Is(err, errV6NoAnswer) {
			t.Fatalf("exchange error = %v, want errV6NoAnswer: no preference below 255 ends the window", err)
		}
		if collector.seen != 3 {
			t.Fatalf("the collector saw %d Advertises, want 3", collector.seen)
		}
		if got := v6Preference(collector.windowClosed()); got != 200 {
			t.Errorf("chosen Advertise has preference %d, want 200", got)
		}
	})
}

// collectAdvertises runs one Solicit exchange into collector over the
// production link and answers it with one Advertise per preference, in order.
// The Advertises are injected once the Solicit is out: the library drops an
// answer whose transaction is not pending.
func collectAdvertises(t *testing.T, w *v6Worker, collector *v6AdvertiseCollector, window time.Duration, preferences ...uint8) (*dhcpv6.Message, error) {
	t.Helper()

	link, conn := newRecordingLink(t)
	solicit := newTestSolicit(t)
	var answer *dhcpv6.Message
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		answer, err = link.exchange(context.Background(), clock.RealClock{}, window, solicit, collector.accept)
	}()

	<-conn.written
	for _, preference := range preferences {
		options := append(lease10x16x30(), dhcpv6.OptPreference(preference))
		advertise := testWorkerAnswer(w, dhcpv6.MessageTypeAdvertise, options...)
		advertise.TransactionID = solicit.TransactionID
		conn.inject <- advertise.ToBytes()
	}
	<-done
	return answer, err
}
