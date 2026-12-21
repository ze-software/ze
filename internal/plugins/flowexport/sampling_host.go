// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- the interface of a sample another program took
// Related: sampling_source.go -- samplingWorker.foreignLink, which asks
// Related: sampling/link_linux.go -- ListLinks, which reads the interfaces

package flowexport

import (
	"errors"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/plugins/flowexport/sampling"
)

// hostLinksLife is how long hostLinks answers from one read of the interfaces.
const hostLinksLife = time.Second

// errNoSuchInterface says that no interface of the host has the index of a sample.
var errNoSuchInterface = errors.New("no interface of this host has the index Linux gave for the sample")

// hostLinks holds the interfaces of this host, for the samples of other programs.
// Linux lists every interface to answer for one, and the goroutine that reads the
// samples asks, so it lists them at most once per hostLinksLife, a list that
// failed included. An interface created since then is not found, and its samples
// are refused, until the next read.
//
// Bounded: one entry for each value of the 16 bits Linux gives of an index. NOT
// safe for concurrent use: the caller holds samplingWorker.mu.
type hostLinks struct {
	read    time.Time
	err     error
	byLow16 map[uint16]hostEntry
}

// hostEntry is the first interface found under its low 16 bits.
type hostEntry struct {
	sampling.HostLink
	twin string // another interface with the same low 16 bits, "" when there is none
}

// find answers the interface whose index Linux gave as index. An index that two
// interfaces share is an error, and errNoSuchInterface says that none has it.
func (h *hostLinks) find(index uint32) (sampling.HostLink, error) {
	if now := time.Now(); h.read.IsZero() || now.Sub(h.read) >= hostLinksLife {
		h.list(now)
	}
	if h.err != nil {
		return sampling.HostLink{}, h.err
	}
	entry, found := h.byLow16[uint16(index)] //nolint:gosec // the low 16 bits are the key
	if !found {
		return sampling.HostLink{}, fmt.Errorf("%w: %d", errNoSuchInterface, index)
	}
	if entry.twin != "" {
		return sampling.HostLink{}, fmt.Errorf("interfaces %s and %s share the low 16 bits (%d) of their index, so the sample can be from either; delete one of them and create it again", entry.Name, entry.twin, uint16(index)) //nolint:gosec // the low 16 bits are what they share
	}
	if !entry.MatchesIndex(index) {
		return sampling.HostLink{}, fmt.Errorf("%w: %d", errNoSuchInterface, index)
	}
	return entry.HostLink, nil
}

func (h *hostLinks) list(now time.Time) {
	h.read = now
	h.byLow16 = make(map[uint16]hostEntry)
	links, err := listLinksFn()
	h.err = err
	if err != nil {
		return
	}
	for _, link := range links {
		low := uint16(link.Index) //nolint:gosec // the low 16 bits are the key
		entry, shared := h.byLow16[low]
		if shared {
			entry.twin = link.Name
		} else {
			entry.HostLink = link
		}
		h.byLow16[low] = entry
	}
}
