// Design: docs/research/vpp-deployment-reference.md -- runtime statistics ownership

package vpp

import (
	"errors"
	"io"
	"strings"
	"testing"

	"go.fd.io/govpp/adapter"
)

type portableIPsecStatsClient struct {
	*portableRuntimeStatsClient
	dumpFn func(patterns ...string) ([]adapter.StatEntry, error)
}

func (c *portableIPsecStatsClient) DumpStats(patterns ...string) ([]adapter.StatEntry, error) {
	return c.dumpFn(patterns...)
}

type fakeRawStatsAPI struct {
	adapter.StatsAPI
	dumpFn func(patterns ...string) ([]adapter.StatEntry, error)
}

func (f *fakeRawStatsAPI) DumpStats(patterns ...string) ([]adapter.StatEntry, error) {
	return f.dumpFn(patterns...)
}

func ipsecStatEntry(name string, data adapter.Stat) adapter.StatEntry {
	return adapter.StatEntry{
		Name: []byte(name),
		Type: data.Type(),
		Data: data,
	}
}

// VALIDATES: IPsecSACountersForGeneration reduces multi-worker /net/ipsec/sa
// combined counters accurately and fails closed on nil owner, absent lease,
// wrong owner, retired generation (before and mid-read), closed lease, missing
// raw dumper, DumpStats error, missing or duplicate entry, wrong stat type,
// and nil raw client on processStatsConnection.
// PREVENTS: fabricated zero IPsec SA counters, cross-generation stat reads,
// or silent partial reduction when workers have uneven slice lengths.
func TestIPsecSACountersForGeneration(t *testing.T) {
	newBoundLease := func(t *testing.T, dumpFn func(patterns ...string) ([]adapter.StatEntry, error)) (*Connector, *runtimeStats) {
		t.Helper()
		runtimeStatsTestState(t)
		peer, _ := newPeerTestWitness(t, 4242)
		conn := &Connector{
			connected:  true,
			conn:       &portableWitnessedConn{peer: peer},
			generation: 7,
		}
		base := newPortableRuntimeStatsClient(peer, fullMockStatsProvider())
		var client runtimeStatsClient = base
		if dumpFn != nil {
			client = &portableIPsecStatsClient{
				portableRuntimeStatsClient: base,
				dumpFn:                     dumpFn,
			}
		}
		lease := &runtimeStats{
			owner:      conn,
			generation: 7,
			client:     client,
		}
		setActiveStatsProvider(lease)
		t.Cleanup(lease.Close)
		return conn, lease
	}

	t.Run("reduces multi-worker uneven slices and ignores unrelated entries", func(t *testing.T) {
		var gotPatterns []string
		conn, _ := newBoundLease(t, func(patterns ...string) ([]adapter.StatEntry, error) {
			gotPatterns = append([]string(nil), patterns...)
			return []adapter.StatEntry{
				ipsecStatEntry("/net/ipsec/other", adapter.CombinedCounterStat{{{99, 9999}}}),
				ipsecStatEntry(ipsecSACounterStatName, adapter.CombinedCounterStat{
					// Worker 0: length 2, index 0 zeroed, index 1 populated.
					{
						{0, 0},
						{5, 512},
					},
					// Worker 1: length 3, index 0 zeroed, index 1 adds to worker 0, index 2 unique.
					{
						{0, 0},
						{3, 288},
						{11, 1408},
					},
				}),
			}, nil
		})

		got, err := IPsecSACountersForGeneration(conn, 7)
		if err != nil {
			t.Fatalf("IPsecSACountersForGeneration: %v", err)
		}
		if len(gotPatterns) != 1 || gotPatterns[0] != ipsecSACounterStatPattern {
			t.Fatalf("DumpStats patterns = %v, want [%q]", gotPatterns, ipsecSACounterStatPattern)
		}
		want := []CombinedCounter{
			{Packets: 0, Bytes: 0},
			{Packets: 8, Bytes: 800},
			{Packets: 11, Bytes: 1408},
		}
		if len(got) != len(want) {
			t.Fatalf("len(counters) = %d, want %d (%+v)", len(got), len(want), got)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("counter[%d] = %+v, want %+v", i, got[i], want[i])
			}
		}
	})

	t.Run("empty worker vector returns empty slice", func(t *testing.T) {
		conn, _ := newBoundLease(t, func(...string) ([]adapter.StatEntry, error) {
			return []adapter.StatEntry{
				ipsecStatEntry(ipsecSACounterStatName, adapter.CombinedCounterStat{}),
			}, nil
		})

		got, err := IPsecSACountersForGeneration(conn, 7)
		if err != nil {
			t.Fatalf("IPsecSACountersForGeneration: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("len(counters) = %d, want 0", len(got))
		}
	})

	t.Run("nil owner refused", func(t *testing.T) {
		runtimeStatsTestState(t)
		if _, err := IPsecSACountersForGeneration(nil, 7); err == nil {
			t.Fatal("expected error for nil owner")
		}
	})

	t.Run("no active stats provider refused", func(t *testing.T) {
		runtimeStatsTestState(t)
		conn := &Connector{connected: true, generation: 7}
		if _, err := IPsecSACountersForGeneration(conn, 7); err == nil {
			t.Fatal("expected error when no stats provider is active")
		}
	})

	t.Run("wrong API owner refused", func(t *testing.T) {
		_, _ = newBoundLease(t, func(...string) ([]adapter.StatEntry, error) {
			t.Fatal("DumpStats must not run for wrong API owner")
			return nil, nil
		})
		other := &Connector{connected: true, generation: 7}
		if _, err := IPsecSACountersForGeneration(other, 7); err == nil {
			t.Fatal("expected error for wrong API owner")
		}
	})

	t.Run("retired generation before read refused", func(t *testing.T) {
		var dumped bool
		conn, _ := newBoundLease(t, func(...string) ([]adapter.StatEntry, error) {
			dumped = true
			return nil, nil
		})
		if _, err := IPsecSACountersForGeneration(conn, 8); !errors.Is(err, errVppGenerationChanged) {
			t.Fatalf("generation mismatch err = %v, want %v", err, errVppGenerationChanged)
		}
		conn.mu.Lock()
		conn.generation = 8
		conn.mu.Unlock()
		if _, err := IPsecSACountersForGeneration(conn, 7); !errors.Is(err, errVppGenerationChanged) {
			t.Fatalf("live generation retired err = %v, want %v", err, errVppGenerationChanged)
		}
		if dumped {
			t.Fatal("DumpStats ran after generation retired")
		}
	})

	t.Run("retired generation mid-read refused", func(t *testing.T) {
		var conn *Connector
		conn, _ = newBoundLease(t, func(...string) ([]adapter.StatEntry, error) {
			conn.mu.Lock()
			conn.generation = 8
			conn.mu.Unlock()
			return []adapter.StatEntry{
				ipsecStatEntry(ipsecSACounterStatName, adapter.CombinedCounterStat{{{4, 400}}}),
			}, nil
		})
		got, err := IPsecSACountersForGeneration(conn, 7)
		if !errors.Is(err, errVppGenerationChanged) {
			t.Fatalf("mid-read generation change err = %v, want %v", err, errVppGenerationChanged)
		}
		if got != nil {
			t.Fatalf("mid-read generation change returned counters %+v, want nil", got)
		}
	})

	t.Run("closed lease refused", func(t *testing.T) {
		conn, lease := newBoundLease(t, func(...string) ([]adapter.StatEntry, error) {
			t.Fatal("DumpStats must not run on a closed lease")
			return nil, nil
		})
		lease.Close()
		setActiveStatsProvider(lease)
		if _, err := IPsecSACountersForGeneration(conn, 7); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("closed lease err = %v, want %v", err, io.ErrClosedPipe)
		}
	})

	t.Run("client without rawStatsDumper refused", func(t *testing.T) {
		conn, _ := newBoundLease(t, nil)
		if _, err := IPsecSACountersForGeneration(conn, 7); err == nil {
			t.Fatal("expected error when stats client lacks rawStatsDumper")
		}
	})

	t.Run("DumpStats error propagated", func(t *testing.T) {
		wantErr := errors.New("stats segment busy")
		conn, _ := newBoundLease(t, func(...string) ([]adapter.StatEntry, error) {
			return nil, wantErr
		})
		got, err := IPsecSACountersForGeneration(conn, 7)
		if !errors.Is(err, wantErr) {
			t.Fatalf("DumpStats err = %v, want wrapping %v", err, wantErr)
		}
		if got != nil {
			t.Fatalf("DumpStats error returned counters %+v, want nil", got)
		}
	})

	t.Run("missing /net/ipsec/sa entry refused", func(t *testing.T) {
		conn, _ := newBoundLease(t, func(...string) ([]adapter.StatEntry, error) {
			return []adapter.StatEntry{
				ipsecStatEntry("/net/ipsec/other", adapter.CombinedCounterStat{{{1, 64}}}),
			}, nil
		})
		if _, err := IPsecSACountersForGeneration(conn, 7); err == nil {
			t.Fatal("expected error when /net/ipsec/sa entry is absent")
		}
	})

	t.Run("duplicate /net/ipsec/sa entries refused", func(t *testing.T) {
		conn, _ := newBoundLease(t, func(...string) ([]adapter.StatEntry, error) {
			entry := ipsecStatEntry(ipsecSACounterStatName, adapter.CombinedCounterStat{{{1, 64}}})
			return []adapter.StatEntry{entry, entry}, nil
		})
		if _, err := IPsecSACountersForGeneration(conn, 7); err == nil {
			t.Fatal("expected error on duplicate /net/ipsec/sa entries")
		}
	})

	t.Run("wrong stat data type refused", func(t *testing.T) {
		conn, _ := newBoundLease(t, func(...string) ([]adapter.StatEntry, error) {
			return []adapter.StatEntry{
				ipsecStatEntry(ipsecSACounterStatName, adapter.SimpleCounterStat{{1, 2}}),
			}, nil
		})
		_, err := IPsecSACountersForGeneration(conn, 7)
		if err == nil {
			t.Fatal("expected error for wrong stat data type")
		}
		if !strings.Contains(err.Error(), "SimpleCounterStat") {
			t.Fatalf("wrong type error %q did not name SimpleCounterStat", err)
		}
	})

	t.Run("processStatsConnection DumpStats nil-raw refusal and forwarding", func(t *testing.T) {
		var nilConn *processStatsConnection
		if _, err := nilConn.DumpStats(ipsecSACounterStatPattern); err == nil {
			t.Fatal("expected error for nil processStatsConnection")
		}
		emptyConn := &processStatsConnection{}
		if _, err := emptyConn.DumpStats(ipsecSACounterStatPattern); err == nil {
			t.Fatal("expected error for processStatsConnection with nil raw client")
		}

		var gotPatterns []string
		wantEntries := []adapter.StatEntry{
			ipsecStatEntry(ipsecSACounterStatName, adapter.CombinedCounterStat{{{2, 128}}}),
		}
		conn := &processStatsConnection{
			raw: &fakeRawStatsAPI{
				dumpFn: func(patterns ...string) ([]adapter.StatEntry, error) {
					gotPatterns = append([]string(nil), patterns...)
					return wantEntries, nil
				},
			},
		}
		entries, err := conn.DumpStats(ipsecSACounterStatPattern)
		if err != nil {
			t.Fatalf("processStatsConnection.DumpStats: %v", err)
		}
		if len(gotPatterns) != 1 || gotPatterns[0] != ipsecSACounterStatPattern {
			t.Fatalf("forwarded patterns = %v, want [%q]", gotPatterns, ipsecSACounterStatPattern)
		}
		if len(entries) != 1 || string(entries[0].Name) != ipsecSACounterStatName {
			t.Fatalf("forwarded entries = %+v, want 1 %s entry", entries, ipsecSACounterStatName)
		}
	})
}
