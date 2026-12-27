// Design: docs/research/vpp-deployment-reference.md -- runtime statistics ownership
// Related: runtime_stats.go -- the generation-bound owner serving IPsec SA counters

package vpp

import (
	"errors"
	"fmt"
	"io"

	"go.fd.io/govpp/adapter"
)

const (
	ipsecSACounterStatName    = "/net/ipsec/sa"
	ipsecSACounterStatPattern = "^/net/ipsec/sa$"
)

// CombinedCounter holds the reduced packet and byte counts across all VPP
// worker threads for a single indexed combined counter entry.
type CombinedCounter struct {
	Packets uint64
	Bytes   uint64
}

type rawStatsDumper interface {
	DumpStats(patterns ...string) ([]adapter.StatEntry, error)
}

var _ rawStatsDumper = (*processStatsConnection)(nil)

// IPsecSACountersForGeneration reads VPP's /net/ipsec/sa combined counter
// vector for the stats lease bound to owner and generation, summing all worker
// threads per SA stat index.
//
// It serves only the lease published for this exact owner and generation and
// re-checks the live generation before and after reading the stats segment.
// Any missing lease, retired generation, missing or duplicate stat entry,
// unexpected stat type, or stats read error returns an error rather than
// fabricated zero counters. Safe for concurrent use.
func IPsecSACountersForGeneration(owner *Connector, generation uint64) ([]CombinedCounter, error) {
	reader, err := statsForGeneration(owner, generation)
	if err != nil {
		return nil, err
	}
	return reader.ipsecSACounters()
}

// ipsecSACounters serializes the raw stats dump under s.mu and enforces
// generation and peer-witness checks both before and after reading.
func (s *runtimeStats) ipsecSACounters() ([]CombinedCounter, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, io.ErrClosedPipe
	}
	if err := s.checkGeneration(); err != nil {
		return nil, err
	}
	dumper, ok := s.client.(rawStatsDumper)
	if !ok {
		return nil, errors.New("vpp: active stats client does not support raw stat dumps")
	}
	entries, err := dumper.DumpStats(ipsecSACounterStatPattern)
	if err != nil {
		return nil, fmt.Errorf("dump %s: %w", ipsecSACounterStatName, err)
	}
	if err := s.checkGeneration(); err != nil {
		return nil, err
	}
	var matched *adapter.StatEntry
	for i := range entries {
		if string(entries[i].Name) != ipsecSACounterStatName {
			continue
		}
		if matched != nil {
			return nil, fmt.Errorf("vpp: stats segment returned duplicate %s entries", ipsecSACounterStatName)
		}
		matched = &entries[i]
	}
	if matched == nil {
		return nil, fmt.Errorf("vpp: stats segment has no %s entry", ipsecSACounterStatName)
	}
	vec, ok := matched.Data.(adapter.CombinedCounterStat)
	if !ok {
		return nil, fmt.Errorf("vpp: stats entry %s has unexpected data type %T", ipsecSACounterStatName, matched.Data)
	}
	return reduceCombinedCounters(vec), nil
}

func reduceCombinedCounters(vec adapter.CombinedCounterStat) []CombinedCounter {
	var maxLen int
	for _, worker := range vec {
		maxLen = max(maxLen, len(worker))
	}
	out := make([]CombinedCounter, maxLen)
	for _, worker := range vec {
		for idx, counter := range worker {
			out[idx].Packets += counter.Packets()
			out[idx].Bytes += counter.Bytes()
		}
	}
	return out
}
