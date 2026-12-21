// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- the sampling filter across a reload, an interface that comes back, and another program's filter
// Related: sampling_worker_integration_linux_test.go -- the interface, the frame and the collector these tests share

//go:build integration && linux

package flowexport_test

import (
	"bytes"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/plugins/flowexport"
	"github.com/ze-software/ze/internal/plugins/flowexport/sampling"
	"github.com/ze-software/ze/internal/plugins/flowexport/sflow"
	"github.com/ze-software/ze/internal/test/userns"
)

// VALIDATES: after a reload that changes the rate and the group of a sampled
// interface, a frame sent to it reaches the collector, at the new rate.
// PREVENTS: a reload that leaves the interface with no filter, because the old
// worker removed the one the new worker had installed.
func TestSamplingSurvivesAReload(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	peer := samplingVeth(t)
	collector := exportProducerListener(t)
	address, ok := collector.LocalAddr().(*net.UDPAddr)
	if !ok {
		t.Fatalf("a UDP collector has address type %T", collector.LocalAddr())
	}
	var run flowexport.Run
	t.Cleanup(run.Close)
	for _, step := range []struct{ rate, group uint32 }{{rate: 1000000, group: samplingGroup}, {rate: 1, group: samplingGroup + 1}} {
		cfg := collectorConfig(address.Port, "sflow")
		cfg.Sampling = []flowexport.SamplingConfig{{
			Interface: samplingLinkName, Rate: step.rate, Group: step.group, TruncSize: samplingTrunc,
		}}
		run.Apply(wiredExporter(t, cfg), cfg)
	}
	frame := samplingFrame(60)
	samplingSend(t, peer, frame)

	got := samplingAwait(t, collector, sflow.HeaderProtocolEthernet)
	if !bytes.Equal(got.header, frame) {
		t.Errorf("the sampled header is %x, want the frame %x", got.header, frame)
	}
	if got.rate != 1 {
		t.Errorf("sampling_rate = %d, want the new rate 1", got.rate)
	}
}

// VALIDATES: a frame the host sends, which another program samples as it leaves,
// is exported under the interface it left by, with input 0.
// PREVENTS: such a sample refused because it names no ingress interface.
func TestSamplingExportsAnotherProgramsEgressSample(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	samplingVeth(t)
	collector := samplingStart(t) // Ze samples the interface at ingress, and adds its clsact qdisc
	action := netlink.NewSampleAction()
	action.Rate, action.Group, action.TruncSize = 1, samplingGroup+1, samplingTrunc
	if err := netlink.FilterAdd(&netlink.MatchAll{
		LinkIndex: samplingLinkIndex,
		Parent:    netlink.HANDLE_MIN_EGRESS,
		Priority:  sampling.SampleFilterPriority,
		Protocol:  unix.ETH_P_ALL,
		Actions:   []netlink.Action{action},
	}); err != nil {
		t.Fatalf("sample the frames that leave (requires cls_matchall and act_sample): %v", err)
	}
	frame := samplingFrame(60)
	samplingSend(t, samplingLinkIndex, frame)

	got := samplingAwait(t, collector, sflow.HeaderProtocolEthernet)
	if !bytes.Equal(got.header, frame) {
		t.Errorf("the sampled header is %x, want the frame %x", got.header, frame)
	}
	if got.source != samplingLinkIndex {
		t.Errorf("source ifIndex = %d, want %d", got.source, samplingLinkIndex)
	}
	if got.input != 0 {
		t.Errorf("input ifIndex = %d, want 0: the frame did not arrive", got.input)
	}
	if got.output != samplingLinkIndex {
		t.Errorf("output ifIndex = %d, want %d", got.output, samplingLinkIndex)
	}
}

// samplingBus is the event bus between the interface monitor and the resolver. Emit
// calls each handler on the monitor's goroutine, as the daemon's bus does.
type samplingBus struct {
	mu       sync.Mutex
	handlers map[string][]func(any)
}

func (b *samplingBus) Emit(namespace, eventType string, payload any) (int, error) {
	b.mu.Lock()
	handlers := slices.Clone(b.handlers[namespace+"/"+eventType])
	b.mu.Unlock()
	for _, handle := range handlers {
		handle(payload)
	}
	return 0, nil
}

func (b *samplingBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.handlers == nil {
		b.handlers = map[string][]func(any){}
	}
	key := namespace + "/" + eventType
	b.handlers[key] = append(b.handlers[key], handler)
	return func() {}
}

// VALIDATES: an interface that is deleted and created again under the same name,
// with another index, is sampled again with no reload: the interface monitor, the
// resolver and the worker together.
// PREVENTS: a PPP interface that is no longer sampled after it reconnects.
func TestSamplingFollowsAnInterfaceThatIsCreatedAgain(t *testing.T) {
	const newIndex = samplingLinkIndex + 10
	if !userns.Enter(t) {
		return
	}
	samplingVeth(t)
	bus := &samplingBus{}
	t.Cleanup(iface.BindResolverEventsForConsumerTest(bus))
	backend := iface.GetBackend()
	if err := backend.StartMonitor(bus); err != nil {
		t.Fatalf("start the interface monitor: %v", err)
	}
	t.Cleanup(backend.StopMonitor)
	collector := samplingStart(t)

	old, err := netlink.LinkByName(samplingLinkName)
	if err != nil {
		t.Fatal(err)
	}
	if err := netlink.LinkDel(old); err != nil {
		t.Fatalf("delete the sampled interface: %v", err)
	}
	pair := &netlink.Veth{PeerName: samplingLinkName + "p"}
	pair.Name = samplingLinkName
	pair.Index = newIndex
	if err := netlink.LinkAdd(pair); err != nil {
		t.Fatalf("create the interface again: %v", err)
	}
	t.Cleanup(func() { _ = netlink.LinkDel(pair) })
	peer, err := netlink.LinkByName(pair.PeerName)
	if err != nil {
		t.Fatal(err)
	}
	for _, end := range []netlink.Link{pair, peer} {
		if err := netlink.LinkSetUp(end); err != nil {
			t.Fatalf("bring %s up: %v", end.Attrs().Name, err)
		}
	}
	samplingAwaitFilter(t, pair)
	samplingSend(t, peer.Attrs().Index, samplingFrame(60))

	if got := samplingAwait(t, collector, sflow.HeaderProtocolEthernet); got.source != newIndex {
		t.Errorf("source ifIndex = %d, want the new index %d", got.source, newIndex)
	}
}

// samplingAwaitFilter waits until Linux has an ingress filter on link. It asserts
// state, never elapsed time: the loop ends when the filter is there.
func samplingAwaitFilter(t *testing.T, link netlink.Link) {
	t.Helper()
	deadline := time.Now().Add(samplingWait)
	for {
		// Before the worker adds the clsact qdisc, Linux answers with an error.
		filters, err := netlink.FilterList(link, netlink.HANDLE_MIN_INGRESS)
		if err == nil && len(filters) > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("Ze did not sample the interface that came back (filters: %d, last error: %v)", len(filters), err)
		}
		// sleep(poll-interval): the loop returns when Linux lists an ingress filter on the link.
		time.Sleep(10 * time.Millisecond)
	}
}
