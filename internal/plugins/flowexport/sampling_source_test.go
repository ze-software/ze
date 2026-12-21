// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- which interface a sample is from, and the samples lost before it

package flowexport

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ze-software/ze/internal/plugins/flowexport/sampling"
)

// stubLinks makes links the interfaces of the host for the life of the test.
func stubLinks(t *testing.T, links ...sampling.Link) {
	t.Helper()
	origResolve, origList := resolveLinkFn, listLinksFn
	t.Cleanup(func() { resolveLinkFn, listLinksFn = origResolve, origList })
	resolveLinkFn = func(name string) (sampling.Link, error) {
		for _, link := range links {
			if link.Name == name {
				return link, nil
			}
		}
		return sampling.Link{}, errors.New("no interface " + name)
	}
	listLinksFn = func() ([]sampling.HostLink, error) {
		var all []sampling.HostLink
		for _, link := range links {
			all = append(all, sampling.HostLink{Link: link})
		}
		return all, nil
	}
}

// samplingWorkerOver answers a worker that samples links into the given groups.
func samplingWorkerOver(links []sampling.Link, groups ...uint32) *samplingWorker {
	w := newSamplingWorker(nil, nil)
	for i, link := range links {
		w.addLink(link, groups[i])
	}
	return w
}

// VALIDATES: a sample from an interface with no Ethernet header is exported as
// IPv4 or IPv6 by its EtherType, and one that is neither is refused with a
// message that names the interface. An Ethernet interface ignores the EtherType.
// PREVENTS: an IP packet from WireGuard or a tunnel exported as an Ethernet
// frame, which a collector decodes into invented MAC addresses.
func TestFlowSampleHeaderFormatFollowsTheInterface(t *testing.T) {
	w := samplingWorkerOver([]sampling.Link{
		{Index: 3, Name: "eth0", Ethernet: true},
		{Index: 4, Name: "wg0"},
	}, 1, 1)
	tests := []struct {
		name      string
		ifIndex   uint32
		etherType uint16
		want      HeaderFormat
		wantErr   string
	}{
		{name: "IPv4 over WireGuard", ifIndex: 4, etherType: 0x0800, want: HeaderIPv4},
		{name: "IPv6 over WireGuard", ifIndex: 4, etherType: 0x86dd, want: HeaderIPv6},
		{name: "MPLS over a tunnel", ifIndex: 4, etherType: 0x8847, wantErr: "interface wg0 has no Ethernet header"},
		{name: "IPv4 over Ethernet", ifIndex: 3, etherType: 0x0800, want: HeaderEthernet},
		{name: "MPLS over Ethernet", ifIndex: 3, etherType: 0x8847, want: HeaderEthernet},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sample, _, err := w.flowSample(sampling.SampledPacket{IfIndex: tt.ifIndex, Rate: 1, OrigSize: 60, Group: 1, Protocol: tt.etherType})
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want it to say %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if sample.Start != tt.want {
				t.Errorf("header format = %d, want %d", sample.Start, tt.want)
			}
		})
	}
}

// VALIDATES: the low 16 bits Linux gives are mapped back to the whole index of
// the one sampled interface they match. Two that match, and a sample with no
// ingress interface, are refused.
// PREVENTS: samples of interface 65543 exported as samples of interface 7, whose
// counters the same collector receives.
func TestFlowSampleIfIndexIsWhole(t *testing.T) {
	const high = 1<<16 + 7
	stubLinks(t, sampling.Link{Index: 9, Name: "other", Ethernet: true})

	w := samplingWorkerOver([]sampling.Link{{Index: high, Name: "eth0", Ethernet: true}}, 1)
	for read, want := range map[uint32]struct {
		index uint32
		name  string
	}{
		7:    {high, "eth0"},
		high: {high, "eth0"},
		9:    {9, "unknown"}, // sampled by another program, and exported (owner, 2026-08-18)
	} {
		sample, name, err := w.flowSample(sampling.SampledPacket{IfIndex: read, Rate: 1, OrigSize: 60, Group: 1})
		if err != nil {
			t.Errorf("ifindex %d: %v", read, err)
			continue
		}
		if sample.IfIndex != want.index {
			t.Errorf("ifindex %d is exported as %d, want %d", read, sample.IfIndex, want.index)
		}
		if name != want.name {
			t.Errorf("ifindex %d: metric name %q, want %q", read, name, want.name)
		}
	}
	for _, read := range []uint32{0, 8} {
		if sample, _, err := w.flowSample(sampling.SampledPacket{IfIndex: read, Rate: 1, OrigSize: 60, Group: 1}); err == nil {
			t.Errorf("ifindex %d is exported as %d, want an error", read, sample.IfIndex)
		}
	}

	twins := samplingWorkerOver([]sampling.Link{
		{Index: 7, Name: "eth0", Ethernet: true},
		{Index: high, Name: "eth1", Ethernet: true},
	}, 1, 1)
	_, _, err := twins.flowSample(sampling.SampledPacket{IfIndex: 7, Rate: 1, OrigSize: 60, Group: 1})
	if err == nil {
		t.Fatal("a sample that two interfaces match is exported, want an error")
	}
	for _, name := range []string{"eth0", "eth1"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("the error does not name %s: %v", name, err)
		}
	}
}

// VALIDATES: a sample is Ze's only when its group is the one Ze gave the interface
// its index matches. Any other is looked up on the host, which refuses an index
// that two interfaces share; and the group tells two sampled interfaces apart.
// PREVENTS: a sample another program took on interface 65543 exported as a sample
// of interface 7, because Ze samples interface 7.
func TestFlowSampleGroupTellsWhoSampled(t *testing.T) {
	const high = 1<<16 + 7
	eth0 := sampling.Link{Index: 7, Name: "eth0", Ethernet: true}
	eth1 := sampling.Link{Index: high, Name: "eth1", Ethernet: true}
	stubLinks(t, eth0, eth1)
	w := samplingWorkerOver([]sampling.Link{eth0, eth1}, 1, 2)
	for group, want := range map[uint32]sampling.Link{1: eth0, 2: eth1} {
		sample, name, err := w.flowSample(sampling.SampledPacket{IfIndex: 7, Rate: 1, OrigSize: 60, Group: group})
		if err != nil {
			t.Errorf("group %d: %v", group, err)
			continue
		}
		if sample.IfIndex != want.Index || name != want.Name {
			t.Errorf("group %d is exported as %d (%s), want %d (%s)", group, sample.IfIndex, name, want.Index, want.Name)
		}
	}
	if sample, _, err := w.flowSample(sampling.SampledPacket{IfIndex: 7, Rate: 1, OrigSize: 60, Group: 3}); err == nil {
		t.Errorf("a sample of another program, from either interface, is exported as %d, want an error", sample.IfIndex)
	}
}

// VALIDATES: a sample taken as the packet left is exported under the egress
// interface, with the header that interface sends, and its input is the ingress
// interface, or 0 when Linux names none or Ze cannot tell it.
// PREVENTS: a packet a WireGuard interface sent exported as an Ethernet frame that
// arrived on eth0, and a packet the host itself sent refused.
func TestFlowSampleAtEgress(t *testing.T) {
	eth0 := sampling.Link{Index: 3, Name: "eth0", Ethernet: true}
	stubLinks(t, eth0,
		sampling.Link{Index: 4, Name: "wg0"},
		sampling.Link{Index: 5, Name: "eth5", Ethernet: true},
		sampling.Link{Index: 1<<16 + 5, Name: "eth6", Ethernet: true})
	w := samplingWorkerOver([]sampling.Link{eth0}, 1)
	for _, tt := range []struct {
		name            string
		ingress, egress uint32
		wantSource      uint32
		wantInput       uint32
		wantStart       HeaderFormat
	}{
		{name: "forwarded to a tunnel", ingress: 3, egress: 4, wantSource: 4, wantInput: 3, wantStart: HeaderIPv4},
		{name: "forwarded to Ethernet", ingress: 4, egress: 3, wantSource: 3, wantInput: 4, wantStart: HeaderEthernet},
		{name: "sent by the host", egress: 3, wantSource: 3, wantStart: HeaderEthernet},
		{name: "ingress shared by two", ingress: 5, egress: 3, wantSource: 3, wantStart: HeaderEthernet},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// The group is not the one Ze gave eth0, so another program took the sample.
			sample, name, err := w.flowSample(sampling.SampledPacket{
				IfIndex: tt.ingress, EgressIfIndex: tt.egress, Rate: 1, OrigSize: 60, Group: 2, Protocol: etherTypeIPv4,
			})
			if err != nil {
				t.Fatal(err)
			}
			if !sample.Egress {
				t.Error("the sample is not marked as taken at egress")
			}
			if sample.IfIndex != tt.wantSource {
				t.Errorf("source = %d, want %d", sample.IfIndex, tt.wantSource)
			}
			if sample.Input != tt.wantInput {
				t.Errorf("input = %d, want %d", sample.Input, tt.wantInput)
			}
			if sample.Start != tt.wantStart {
				t.Errorf("header format = %d, want %d", sample.Start, tt.wantStart)
			}
			if name != "unknown" {
				t.Errorf("metric name %q, want unknown", name)
			}
		})
	}
	if sample, _, err := w.flowSample(sampling.SampledPacket{IfIndex: 3, EgressIfIndex: 5, Rate: 1, OrigSize: 60}); err == nil {
		t.Errorf("a sample from either of two egress interfaces is exported as %d, want an error", sample.IfIndex)
	}
}

// VALIDATES: a sample of Ze's group from an interface Ze samples is Ze's, though
// Linux names the egress interface too, as mlxsw does for a packet a switch samples
// as it arrives. The egress interface is its output, or 0 when Ze cannot tell it.
// PREVENTS: each sample of a switch port exported as one another program took as the
// packet left, and the loss count of the group given up for it.
func TestFlowSampleAtIngressNamesItsOutput(t *testing.T) {
	const high = 1<<16 + 4
	eth0 := sampling.Link{Index: 3, Name: "eth0", Ethernet: true}
	stubLinks(t, eth0,
		sampling.Link{Index: high, Name: "wg0"},
		sampling.Link{Index: 5, Name: "eth5", Ethernet: true},
		sampling.Link{Index: 1<<16 + 5, Name: "eth6", Ethernet: true})
	w := samplingWorkerOver([]sampling.Link{eth0}, 1)
	for _, tt := range []struct {
		name       string
		seq        uint32
		egress     uint32
		wantOutput uint32
		wantLost   uint32
	}{
		{name: "whole index", seq: 1, egress: 4, wantOutput: high},
		{name: "shared by two", seq: 2, egress: 5},
		{name: "not on the host", seq: 3, egress: 9},
		{name: "not named", seq: 4},
		{name: "after two lost", seq: 7, egress: 4, wantOutput: high, wantLost: 2},
	} {
		sample, name, err := w.flowSample(sampling.SampledPacket{
			IfIndex: 3, EgressIfIndex: tt.egress, Rate: 1, OrigSize: 60, Group: 1, GroupSeq: tt.seq, Protocol: etherTypeIPv4,
		})
		if err != nil {
			t.Errorf("%s: %v", tt.name, err)
			continue
		}
		if name != "eth0" {
			t.Errorf("%s: metric name %q, want eth0", tt.name, name)
		}
		if sample.IfIndex != 3 {
			t.Errorf("%s: source = %d, want 3", tt.name, sample.IfIndex)
		}
		if sample.Egress {
			t.Errorf("%s: the sample is marked as taken at egress", tt.name)
		}
		if sample.Start != HeaderEthernet {
			t.Errorf("%s: header format = %d, want Ethernet", tt.name, sample.Start)
		}
		if sample.Output != tt.wantOutput {
			t.Errorf("%s: output = %d, want %d", tt.name, sample.Output, tt.wantOutput)
		}
		if sample.Lost != tt.wantLost {
			t.Errorf("%s: lost = %d, want %d", tt.name, sample.Lost, tt.wantLost)
		}
	}
}

// VALIDATES: a refusal of a sample another program took says so, and its fix does
// not name a Ze setting; a refusal of Ze's own sample keeps the fix that does.
// PREVENTS: an operator told to remove from the configuration an interface that
// was never in it.
func TestForeignSampleWarningNamesNoZeSetting(t *testing.T) {
	stubLinks(t, sampling.Link{Index: 9, Name: "tun9"})
	w := samplingWorkerOver([]sampling.Link{{Index: 4, Name: "wg0"}}, 1)
	for _, tt := range []struct {
		name    string
		ifIndex uint32
		foreign bool
	}{
		{name: "another program", ifIndex: 9, foreign: true},
		{name: "no interface", ifIndex: 0, foreign: true},
		{name: "Ze", ifIndex: 4},
	} {
		t.Run(tt.name, func(t *testing.T) {
			logBuf := captureWarnings(t)
			_, _, err := w.flowSample(sampling.SampledPacket{IfIndex: tt.ifIndex, Rate: 1, OrigSize: 60, Group: 1, Protocol: 0x8847})
			if err == nil {
				t.Fatal("the sample is exported, want an error")
			}
			var failures readFailures
			failures.add(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), err)
			out := logBuf.String()
			if got := strings.Contains(out, "another program on this host took the sample"); got != tt.foreign {
				t.Errorf("the warning names another program = %t, want %t:\n%s", got, tt.foreign, out)
			}
			if got := strings.Contains(out, "flow-export sampling"); got == tt.foreign {
				t.Errorf("the warning names \"flow-export sampling\" = %t, want %t:\n%s", got, !tt.foreign, out)
			}
		})
	}
}

// VALIDATES: the interfaces of the host are listed at most once a second for the
// samples of other programs, a list that failed included, and a change of the
// interfaces is seen at the next list.
// PREVENTS: every interface of the host listed for each sample, in the goroutine
// that must read the next one.
func TestHostLinksAreListedOncePerSecond(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stubLinks(t)
		lists := 0
		var links []sampling.HostLink
		listErr := errors.New("netlink busy")
		listLinksFn = func() ([]sampling.HostLink, error) {
			lists++
			return links, listErr
		}
		w := samplingWorkerOver(nil)
		export := func() error {
			_, _, err := w.flowSample(sampling.SampledPacket{IfIndex: 9, Rate: 1, OrigSize: 60})
			return err
		}
		for range 3 {
			if err := export(); !errors.Is(err, listErr) {
				t.Fatalf("error = %v, want the failed list", err)
			}
		}
		if lists != 1 {
			t.Errorf("a list that fails is read %d times in one second, want 1", lists)
		}

		listErr, links = nil, []sampling.HostLink{{Link: sampling.Link{Index: 9, Name: "other", Ethernet: true}}}
		time.Sleep(hostLinksLife)
		for range 3 {
			if err := export(); err != nil {
				t.Fatal(err)
			}
		}
		if lists != 2 {
			t.Errorf("lists after the next second = %d, want 2", lists)
		}

		links = nil
		time.Sleep(hostLinksLife)
		if err := export(); !errors.Is(err, errNoSuchInterface) {
			t.Errorf("error = %v, want %v", err, errNoSuchInterface)
		}
	})
}

// VALIDATES: each exported sample tells the samples of its group that Ze did not
// receive since the last one, in a group that one interface samples into. A late
// sample is no loss, and neither is a group that starts again.
// PREVENTS: a constant zero for the drops Ze can detect, and drops invented from
// a group that was created again.
func TestFlowSampleCountsLostSamples(t *testing.T) {
	steps := []struct {
		name string
		seq  uint32
		want uint32
	}{
		{name: "first sample", seq: 0xfffffffd, want: 0},
		{name: "next", seq: 0xfffffffe, want: 0},
		{name: "one lost at the wrap", seq: 0, want: 1},
		{name: "three lost", seq: 4, want: 3},
		{name: "early", seq: 6, want: 1},
		{name: "late", seq: 5, want: 0},
		// The loss the late one filled is told already, so this one pays it back.
		{name: "two lost, less the late one", seq: 9, want: 1},
		{name: "same number twice", seq: 9, want: 0},
		{name: "far ahead", seq: 1000, want: 990},
		{name: "group starts again", seq: 0, want: 0},
		{name: "next in the new group", seq: 1, want: 0},
		{name: "third in the new group", seq: 2, want: 0},
		{name: "group starts again with three samples behind it", seq: 0, want: 0},
		{name: "second", seq: 1, want: 0},
		{name: "third", seq: 2, want: 0},
		{name: "two lost after the short restart", seq: 5, want: 2},
	}
	w := samplingWorkerOver([]sampling.Link{{Index: 3, Name: "eth0", Ethernet: true}}, 5)
	for _, step := range steps {
		sample, _, err := w.flowSample(sampling.SampledPacket{IfIndex: 3, Rate: 1, OrigSize: 60, Group: 5, GroupSeq: step.seq})
		if err != nil {
			t.Fatal(err)
		}
		if sample.Lost != step.want {
			t.Errorf("%s: lost = %d, want %d", step.name, sample.Lost, step.want)
		}
	}
}

// VALIDATES: a late sample takes back one loss, once, and only when a gap counted its
// number: not a number behind the first sample, and not one more than 64 behind the
// newest, which starts the group again.
// PREVENTS: a real loss that a repeated number, or one no gap counted, hides.
func TestFlowSampleLateTakesBackOneCountedLoss(t *testing.T) {
	type step struct{ seq, lost uint32 }
	for _, tt := range []struct {
		name  string
		steps []step
	}{
		{name: "late", steps: []step{{1, 0}, {3, 1}, {2, 0}, {6, 1}, {8, 1}}},
		{name: "late twice", steps: []step{{1, 0}, {3, 1}, {2, 0}, {2, 0}, {7, 2}}},
		{name: "two late", steps: []step{{1, 0}, {4, 2}, {3, 0}, {2, 0}, {8, 1}}},
		{name: "behind the first", steps: []step{{10, 0}, {9, 0}, {12, 1}}},
		{name: "64 behind", steps: []step{{100, 0}, {165, 64}, {101, 0}, {168, 1}}},
		{name: "65 behind", steps: []step{{100, 0}, {166, 65}, {101, 0}, {104, 2}}},
		{name: "late across the wrap", steps: []step{{0xfffffffe, 0}, {1, 2}, {0xffffffff, 0}, {4, 1}}},
	} {
		w := samplingWorkerOver([]sampling.Link{{Index: 3, Name: "eth0", Ethernet: true}}, 5)
		for _, s := range tt.steps {
			sample, _, err := w.flowSample(sampling.SampledPacket{IfIndex: 3, Rate: 1, OrigSize: 60, Group: 5, GroupSeq: s.seq})
			if err != nil {
				t.Fatal(err)
			}
			if sample.Lost != s.lost {
				t.Errorf("%s: sequence %d: lost = %d, want %d", tt.name, s.seq, sample.Lost, s.lost)
			}
		}
	}
}

// VALIDATES: a gap in a group that several interfaces sample into is given to
// none of them, whether Ze samples both or another program samples the second.
// PREVENTS: drops of one interface reported as drops of another.
func TestFlowSampleLossInASharedGroupIsNotAssigned(t *testing.T) {
	stubLinks(t, sampling.Link{Index: 9, Name: "other", Ethernet: true})
	eth0 := sampling.Link{Index: 3, Name: "eth0", Ethernet: true}
	eth1 := sampling.Link{Index: 4, Name: "eth1", Ethernet: true}
	for _, tt := range []struct {
		name   string
		worker *samplingWorker
		second uint32
	}{
		{name: "two sampled interfaces", worker: samplingWorkerOver([]sampling.Link{eth0, eth1}, 5, 5), second: 4},
		{name: "another program", worker: samplingWorkerOver([]sampling.Link{eth0}, 5), second: 9},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, pkt := range []sampling.SampledPacket{
				{IfIndex: 3, GroupSeq: 1},
				{IfIndex: tt.second, GroupSeq: 2},
				{IfIndex: 3, GroupSeq: 9},
			} {
				pkt.Rate, pkt.OrigSize, pkt.Group = 1, 60, 5
				sample, _, err := tt.worker.flowSample(pkt)
				if err != nil {
					t.Fatal(err)
				}
				if sample.Lost != 0 {
					t.Errorf("sequence %d: lost = %d, want 0", pkt.GroupSeq, sample.Lost)
				}
			}
		})
	}
}

// VALIDATES: a late sample takes back a loss that no exported sample has told yet.
// PREVENTS: two samples that changed places around a refused one counted as a loss.
func TestFlowSampleLateTakesBackAnUntoldLoss(t *testing.T) {
	w := samplingWorkerOver([]sampling.Link{{Index: 4, Name: "wg0"}}, 5)
	for _, step := range []struct {
		seq      uint32
		protocol uint16
		refused  bool
	}{
		{seq: 1, protocol: etherTypeIPv4},
		{seq: 3, protocol: 0x8847, refused: true}, // counts 2 as missing, and tells nobody
		{seq: 2, protocol: etherTypeIPv4},
		{seq: 4, protocol: etherTypeIPv4},
	} {
		sample, _, err := w.flowSample(sampling.SampledPacket{IfIndex: 4, Rate: 1, OrigSize: 60, Group: 5, GroupSeq: step.seq, Protocol: step.protocol})
		if (err != nil) != step.refused {
			t.Fatalf("sequence %d: error = %v, want refused = %t", step.seq, err, step.refused)
		}
		if sample.Lost != 0 {
			t.Errorf("sequence %d: lost = %d, want 0", step.seq, sample.Lost)
		}
	}
}

// VALIDATES: a sample Ze refuses is not counted as lost by the next one.
// PREVENTS: MPLS over a tunnel reported as a lack of resources.
func TestFlowSampleRefusedIsNotLost(t *testing.T) {
	w := samplingWorkerOver([]sampling.Link{{Index: 4, Name: "wg0"}}, 5)
	pkt := sampling.SampledPacket{IfIndex: 4, Rate: 1, OrigSize: 60, Group: 5, GroupSeq: 1, Protocol: 0x0800}
	if _, _, err := w.flowSample(pkt); err != nil {
		t.Fatal(err)
	}
	pkt.GroupSeq, pkt.Protocol = 2, 0x8847
	if _, _, err := w.flowSample(pkt); err == nil {
		t.Fatal("an MPLS packet from wg0 is exported, want an error")
	}
	pkt.GroupSeq, pkt.Protocol = 3, 0x0800
	sample, _, err := w.flowSample(pkt)
	if err != nil {
		t.Fatal(err)
	}
	if sample.Lost != 0 {
		t.Errorf("lost = %d, want 0", sample.Lost)
	}
}
