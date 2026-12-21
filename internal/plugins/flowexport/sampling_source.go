// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- which interface a sample is from, and the samples lost before it
// Related: sampling_worker.go -- samplingWorker, which owns both
// Related: sampling_host.go -- hostLinks, the interfaces Ze does not sample
// Related: sampling/sample.go -- SampledPacket, Link

package flowexport

import (
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/plugins/flowexport/sampling"
)

const (
	etherTypeIPv4 = 0x0800
	etherTypeIPv6 = 0x86DD
)

// foreignSampleName is the metric's interface for a sample another program took.
const foreignSampleName = "unknown"

// reorderMax is how far behind the newest sample of its group a sample can
// arrive. Two CPUs number their samples before they queue them, so neighbors
// can change places. Further behind, the group started again from zero. It is the
// number of bits of groupSequence.received.
const reorderMax = 64

// groupSequence counts the samples Linux took into one psample group and Ze did
// not receive. psample_sample_packet (net/psample/psample.c) numbers the samples
// of a group in one sequence, and only while somebody listens, so a gap is a
// loss. The sequence does not say which interface lost: only a group that one
// sampler samples into can tell. NOT safe for concurrent use: the caller holds
// samplingWorker.mu.
type groupSequence struct {
	shared  bool // several samplers sample into the group, or did
	started bool
	newest  uint32
	// received has a bit for each of the reorderMax numbers behind newest, the
	// nearest in bit 0. A bit that is clear is a number a gap counted as missing.
	received uint64
	// missing is the numbers skipped that no exported sample has told, less the
	// late ones. Below zero, a late one took back a loss that was told already, and
	// the next losses pay for it: drops MUST NOT go back.
	missing int64
}

// observe counts the samples missing between the newest one and seq.
func (g *groupSequence) observe(seq uint32) {
	ahead := int32(seq - g.newest) //nolint:gosec // the sequence wraps modulo 2^32, and so must the distance
	switch {
	case !g.started, ahead < -reorderMax:
		// No gap counted the numbers behind the first sample, so none of them can
		// take a loss back.
		g.started = true
		g.received = ^uint64(0)
	case ahead > 0:
		g.missing += int64(ahead) - 1
		g.received = g.received<<ahead | 1<<(ahead-1) // Go shifts all bits out past 63
	case ahead == 0: // two CPUs took the same number, so none is missing
	default:
		// A late sample brings a number a gap counted. A group that started again
		// from zero with few samples behind it repeats numbers Ze has received.
		late := uint64(1) << (-ahead - 1)
		if g.received&late == 0 {
			g.received |= late
			g.missing--
		}
		return
	}
	g.newest = seq
}

// take answers the missing samples no exported sample has told yet.
func (g *groupSequence) take() uint32 {
	lost := max(g.missing, 0)
	g.missing -= lost
	return uint32(lost) //nolint:gosec // sFlow counts drops modulo 2^32
}

// sampledLink is an interface Ze samples. Its Index is 0 while the interface does
// not exist.
type sampledLink struct {
	sampling.Link
	group  uint32 // the psample group Ze gave it
	filter uint32 // the index of the interface that has the filter installed for this name, 0 for none
}

// addLink records an interface Ze samples and the psample group it samples into.
// An interface that was created again replaces its old index.
func (w *samplingWorker) addLink(link sampling.Link, group uint32) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for i := range w.links {
		if w.links[i].Name == link.Name {
			w.links[i].Link = link
			return
		}
	}
	w.links = append(w.links, sampledLink{Link: link, group: group})
	if seq, shared := w.groups[group]; shared {
		seq.shared = true
		return
	}
	w.groups[group] = &groupSequence{}
}

// forgetLink drops the index of an interface that Ze samples no longer. Linux can
// give the index to another one.
func (w *samplingWorker) forgetLink(name string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for i := range w.links {
		if w.links[i].Name == name {
			w.links[i].Index = 0
		}
	}
}

// linkIndex answers the index Ze samples an interface under, or 0 when it does
// not sample it.
func (w *samplingWorker) linkIndex(name string) uint32 {
	w.mu.Lock()
	defer w.mu.Unlock()
	for i := range w.links {
		if w.links[i].Name == name {
			return w.links[i].Index
		}
	}
	return 0
}

// setFilter records that the filter installed for name is on the interface with the
// index given, or nowhere when it is 0. Linux keeps one sample filter for each
// interface, so a name that had its filter there has none now: when two sampled
// interfaces swap names, each installs its filter over the other's.
func (w *samplingWorker) setFilter(name string, index uint32) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for i := range w.links {
		if w.links[i].Name == name {
			w.links[i].filter = index
		} else if w.links[i].filter == index {
			w.links[i].filter = 0
		}
	}
}

// filterIndex answers the index of the interface that has the filter installed for
// name, or 0 when Linux has none.
func (w *samplingWorker) filterIndex(name string) uint32 {
	w.mu.Lock()
	defer w.mu.Unlock()
	for i := range w.links {
		if w.links[i].Name == name {
			return w.links[i].filter
		}
	}
	return 0
}

// foreignSampleError is why Ze cannot export a sample another program took.
type foreignSampleError struct{ cause error }

func (e foreignSampleError) Error() string {
	return "another program on this host took the sample: " + e.cause.Error()
}

func (e foreignSampleError) Unwrap() error { return e.cause }

// flowSample answers what to export for a sample Linux took, and the name its
// metric carries.
//
// Samples do NOT arrive only for the interfaces ze set up: the psample multicast
// group carries every producer on this host. A sample from another producer is
// exported anyway, and that is a decision rather than an oversight (owner,
// 2026-08-18): filtering on the sample group would make ze export nothing, and
// say nothing, if the configured group and the installed tc action ever drifted
// apart. Its interface is looked up on the host, and its metric is "unknown".
func (w *samplingWorker) flowSample(pkt sampling.SampledPacket) (FlowSample, string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	link, own, err := w.ownLink(pkt)
	if !own {
		link, err = w.foreignLink(pkt)
	}

	// Each sample of the group took a number, so each is observed, the ones Ze
	// refuses below included.
	seq, configured := w.groups[pkt.Group]
	if configured {
		seq.observe(pkt.GroupSeq)
		// A sample of an interface that is gone can be the last one Ze's own
		// filter took on it, so it does not show another sampler.
		if !own && !errors.Is(err, errNoSuchInterface) {
			seq.shared = true
		}
	}

	start := HeaderEthernet
	if err == nil && !link.Ethernet {
		start, err = ipHeaderFormat(link.Name, pkt.Protocol)
	}
	if err != nil {
		if !own {
			err = foreignSampleError{cause: err}
		}
		return FlowSample{}, "", err
	}

	sample := FlowSample{
		IfIndex:  link.Index,
		Rate:     pkt.Rate,
		OrigSize: pkt.OrigSize,
		Start:    start,
		Header:   pkt.Header,
	}
	if own {
		// Once shared, the group can tell no more losses, and the drops a collector
		// already has keep their value: a counter MUST NOT go back.
		if configured && !seq.shared {
			sample.Lost = seq.take()
		}
		sample.Output = w.otherEnd(pkt.EgressIfIndex)
		return sample, link.Name, nil
	}
	if pkt.EgressIfIndex != 0 {
		sample.Egress = true
		sample.Input = w.otherEnd(pkt.IfIndex)
	}
	return sample, foreignSampleName, nil
}

// ipHeaderFormat answers what a packet starts with on an interface that has no
// Ethernet header.
func ipHeaderFormat(ifName string, etherType uint16) (HeaderFormat, error) {
	switch etherType {
	case etherTypeIPv4:
		return HeaderIPv4, nil
	case etherTypeIPv6:
		return HeaderIPv6, nil
	}
	return 0, fmt.Errorf("interface %s has no Ethernet header, and the sampled packet is neither IPv4 nor IPv6 (EtherType %#04x), so sFlow has no name for its header", ifName, etherType)
}

// ownLink answers the interface of a sample Ze's own filter took, and false for a
// sample another program took. Ze samples at ingress, into the group it gave the
// interface, so the group and the ingress index decide. An egress index does not:
// a switch that samples at ingress for Linux can name it too (mlxsw,
// mlxsw_sp_psample_md_init). Linux gives only the low 16 bits of an index, so two
// interfaces of one group can match: that is an error, because Ze does not guess.
func (w *samplingWorker) ownLink(pkt sampling.SampledPacket) (link sampling.Link, own bool, err error) {
	for _, sampled := range w.links {
		if sampled.Index == 0 {
			continue
		}
		if sampled.group != pkt.Group {
			continue
		}
		if !sampled.MatchesIndex(pkt.IfIndex) {
			continue
		}
		if own && link.Index != sampled.Index {
			return sampling.Link{}, true, fmt.Errorf("sampled interfaces %s and %s share the low 16 bits (%d) of their index, which is all Linux gives, and their group, so the sample can be from either; give each its own group", link.Name, sampled.Name, pkt.IfIndex)
		}
		link, own = sampled.Link, true
	}
	return link, own, nil
}

// foreignLink answers the interface another program sampled: the egress one when
// the sample names it, because the packet starts as that interface sends it.
func (w *samplingWorker) foreignLink(pkt sampling.SampledPacket) (sampling.Link, error) {
	index := pkt.EgressIfIndex
	if index == 0 {
		index = pkt.IfIndex
	}
	if index == 0 {
		return sampling.Link{}, errors.New("it names no interface")
	}
	found, err := w.host.find(index)
	if err != nil {
		return sampling.Link{}, err
	}
	return found.Link, found.Refusal
}

// otherEnd answers the whole index of the interface at the other end of a sampled
// packet's path, or 0: the egress one of a packet sampled as it arrived, and the
// ingress one of a packet sampled as it left. sFlow v5 Section 5, input and output
// port: "0 if interface is not known." Linux names none, or Ze cannot tell it.
func (w *samplingWorker) otherEnd(index uint32) uint32 {
	if index == 0 {
		return 0
	}
	found, err := w.host.find(index)
	// refuse-by-default: guards flowSample -- 0 is the sFlow value for an interface that is not known
	if err != nil {
		return 0
	}
	return found.Index
}
