// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- the sampling filter across a reload and an interface that comes back

package flowexport

import (
	"errors"
	"maps"
	"testing"
	"testing/synctest"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/plugins/flowexport/sampling"
)

// stubLinuxFilters replaces the kernel's sampling filters by a map of interface
// index to rate for the life of the test. Like Linux, it keeps one filter for each
// device, whichever worker installed it and whatever name the device has now.
func stubLinuxFilters(t *testing.T) map[uint32]uint32 {
	t.Helper()
	origSetup, origRemove, origReader := setupSamplingFn, removeFilterFn, newPsampleReaderFn
	t.Cleanup(func() { setupSamplingFn, removeFilterFn, newPsampleReaderFn = origSetup, origRemove, origReader })
	filters := map[uint32]uint32{}
	setupSamplingFn = func(name string, rate, _, _ uint32) error {
		link, err := resolveLinkFn(name)
		if err != nil {
			return err
		}
		filters[link.Index] = rate
		return nil
	}
	removeFilterFn = func(index uint32) error {
		delete(filters, index) // no filter and no interface are no error
		return nil
	}
	newPsampleReaderFn = func() (psampleReader, error) { return newStubPsampleReader(), nil }
	return filters
}

// VALIDATES: after a reload, Linux has the filters of the new configuration and no
// other: an interface that stays keeps one, with its new rate, and an interface
// that was removed has none.
// PREVENTS: a reload after which Linux samples nothing and nobody is told, because
// the old worker deleted the filter the new one had installed.
func TestReloadKeepsTheSamplingFiltersOfTheNewConfiguration(t *testing.T) {
	filters := stubLinuxFilters(t)
	stubLinks(t,
		sampling.Link{Index: 3, Name: "eth0", Ethernet: true},
		sampling.Link{Index: 4, Name: "eth1", Ethernet: true})
	previous := activeExporter.Swap(nil)
	t.Cleanup(func() { activeExporter.Store(previous) })

	var run exporterRun
	t.Cleanup(run.stop)
	for _, step := range []struct {
		name     string
		sampling []SamplingConfig
		want     map[uint32]uint32
	}{
		{
			name:     "two interfaces",
			sampling: []SamplingConfig{{Interface: "eth0", Rate: 100, Group: 1}, {Interface: "eth1", Rate: 100, Group: 2}},
			want:     map[uint32]uint32{3: 100, 4: 100},
		},
		{
			name:     "one removed, one with another rate",
			sampling: []SamplingConfig{{Interface: "eth0", Rate: 200, Group: 1}},
			want:     map[uint32]uint32{3: 200},
		},
	} {
		cfg := &Config{Sampling: step.sampling}
		next, err := newExporter(cfg)
		if err != nil {
			t.Fatal(err)
		}
		run.stage(next, cfg)
		run.activate(nil)
		if !maps.Equal(filters, step.want) {
			t.Errorf("%s: filters = %v, want %v", step.name, filters, step.want)
		}
	}
}

// VALIDATES: an interface that is deleted and created again is sampled again under
// its new index, its old index is dropped at once, a device that only goes down
// and up keeps its filter, and an event still queued at the stop leaves none.
// PREVENTS: a PPP interface that is no longer sampled after its first reconnect.
func TestSamplingFollowsAnInterfaceCreatedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		filters := stubLinuxFilters(t)
		setup := setupSamplingFn
		setups := 0
		setupSamplingFn = func(name string, rate, group, truncSize uint32) error {
			setups++
			return setup(name, rate, group, truncSize)
		}
		stubLinks(t) // no other program's interface
		var device sampling.Link
		resolveLinkFn = func(string) (sampling.Link, error) {
			if device.Index == 0 {
				return sampling.Link{}, errors.New("no interface ppp0")
			}
			return device, nil
		}
		events := make(chan iface.LinkEvent, 8)
		origSubscribe := subscribeLinkFn
		defer func() { subscribeLinkFn = origSubscribe }()
		subscribeLinkFn = func(string) (<-chan iface.LinkEvent, func()) {
			return events, func() { close(events) }
		}
		const oldIndex, newIndex = 30, 31
		tell := func(kind iface.LinkEventKind) {
			events <- iface.LinkEvent{Name: "ppp0", Kind: kind}
			synctest.Wait()
		}
		w := newSamplingWorker(&exporter{}, []SamplingConfig{{Interface: "ppp0", Rate: 100, Group: 5}})
		seq := uint32(0)
		sampled := func(index uint32) (FlowSample, string) {
			seq++
			sample, name, err := w.flowSample(sampling.SampledPacket{
				IfIndex: index, Rate: 100, OrigSize: 60, Group: 5, GroupSeq: seq, Protocol: etherTypeIPv4,
			})
			if err != nil {
				return FlowSample{}, ""
			}
			return sample, name
		}

		device = sampling.Link{Index: oldIndex, Name: "ppp0"}
		w.Start()
		if _, name := sampled(oldIndex); name != "ppp0" {
			t.Fatalf("the sample is exported for %q, want ppp0", name)
		}

		tell(iface.LinkDown)
		tell(iface.LinkUp)
		if setups != 1 {
			t.Errorf("setups after the device went down and up = %d, want 1", setups)
		}

		device = sampling.Link{}
		clear(filters) // Linux deletes the filter with the device
		tell(iface.LinkDown)
		if sample, _ := sampled(oldIndex); sample.IfIndex != 0 {
			t.Errorf("a sample is exported under index %d after the interface went", sample.IfIndex)
		}

		device = sampling.Link{Index: newIndex, Name: "ppp0"}
		tell(iface.LinkAppeared)
		if want := (map[uint32]uint32{newIndex: 100}); !maps.Equal(filters, want) {
			t.Errorf("filters after the interface came back = %v, want %v", filters, want)
		}
		sample, name := sampled(newIndex)
		if sample.IfIndex != newIndex || name != "ppp0" {
			t.Errorf("the sample is exported as %d (%q), want %d (ppp0)", sample.IfIndex, name, newIndex)
		}
		seq += 3
		if sample, _ := sampled(newIndex); sample.Lost != 3 {
			t.Errorf("lost = %d, want 3: ppp0 is still alone in its group", sample.Lost)
		}

		device.Index++
		events <- iface.LinkEvent{Name: "ppp0", Kind: iface.LinkAppeared} // queued when Stop runs
		w.Stop()
		if len(filters) != 0 {
			t.Errorf("filters after the stop = %v, want none", filters)
		}
	})
}

// VALIDATES: a filter is removed from the device it was installed on when its name
// goes to another device, when its name goes away and when a lookup fails, and two
// devices that swap names are both sampled. The stop leaves no filter.
// PREVENTS: Linux sampling an interface that Ze has forgotten, also after the stop,
// and one interface's filter removed as the old filter of the other.
func TestSamplingFilterFollowsTheDeviceAndNotTheName(t *testing.T) {
	type devices map[string]uint32 // the index of the device each name resolves to
	for _, tt := range []struct {
		name  string
		after devices
		kind  iface.LinkEventKind
		want  map[uint32]uint32 // the rate of the filter on each device, by index
	}{
		{name: "the name goes to another device", after: devices{"eth0": 9, "eth1": 4}, kind: iface.LinkAppeared, want: map[uint32]uint32{9: 100, 4: 200}},
		{name: "the device is renamed", after: devices{"eth1": 4}, kind: iface.LinkAppeared, want: map[uint32]uint32{4: 200}},
		{name: "a lookup fails while the device goes down", after: devices{"eth1": 4}, kind: iface.LinkDown, want: map[uint32]uint32{4: 200}},
		{name: "two devices swap names", after: devices{"eth0": 4, "eth1": 3}, kind: iface.LinkAppeared, want: map[uint32]uint32{4: 100, 3: 200}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				filters := stubLinuxFilters(t)
				now := devices{"eth0": 3, "eth1": 4}
				stubLinks(t)
				resolveLinkFn = func(name string) (sampling.Link, error) {
					index, found := now[name]
					if !found {
						return sampling.Link{}, errors.New("no interface " + name)
					}
					return sampling.Link{Index: index, Name: name, Ethernet: true}, nil
				}
				events := map[string]chan iface.LinkEvent{"eth0": make(chan iface.LinkEvent, 1), "eth1": make(chan iface.LinkEvent, 1)}
				origSubscribe := subscribeLinkFn
				defer func() { subscribeLinkFn = origSubscribe }()
				subscribeLinkFn = func(name string) (<-chan iface.LinkEvent, func()) {
					return events[name], func() { close(events[name]) }
				}
				w := newSamplingWorker(&exporter{}, []SamplingConfig{
					{Interface: "eth0", Rate: 100, Group: 1},
					{Interface: "eth1", Rate: 200, Group: 2},
				})
				w.Start()
				synctest.Wait()

				now = tt.after
				for _, name := range []string{"eth0", "eth1"} {
					events[name] <- iface.LinkEvent{Name: name, Kind: tt.kind}
					synctest.Wait()
				}
				if !maps.Equal(filters, tt.want) {
					t.Errorf("filters = %v, want %v", filters, tt.want)
				}
				w.Stop()
				if len(filters) != 0 {
					t.Errorf("filters after the stop = %v, want none", filters)
				}
			})
		})
	}
}

// VALIDATES: a filter Linux did not remove when its interface went away is removed
// at the stop.
// PREVENTS: a filter that stays because one netlink request failed.
func TestSamplingFilterRemovalIsTriedAgainAtTheStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		filters := stubLinuxFilters(t)
		stubLinks(t, sampling.Link{Index: 3, Name: "eth0", Ethernet: true})
		events := make(chan iface.LinkEvent, 1)
		origSubscribe := subscribeLinkFn
		defer func() { subscribeLinkFn = origSubscribe }()
		subscribeLinkFn = func(string) (<-chan iface.LinkEvent, func()) {
			return events, func() { close(events) }
		}
		w := newSamplingWorker(&exporter{}, []SamplingConfig{{Interface: "eth0", Rate: 100, Group: 1}})
		w.Start()
		synctest.Wait()

		remove := removeFilterFn
		removeFilterFn = func(uint32) error { return errors.New("netlink request refused") }
		resolveLinkFn = func(string) (sampling.Link, error) { return sampling.Link{}, errors.New("netlink request refused") }
		events <- iface.LinkEvent{Name: "eth0", Kind: iface.LinkDown}
		synctest.Wait()
		if len(filters) != 1 {
			t.Fatalf("filters = %v, want the one that was not removed", filters)
		}
		removeFilterFn = remove
		w.Stop()
		if len(filters) != 0 {
			t.Errorf("filters after the stop = %v, want none", filters)
		}
	})
}

// VALIDATES: a device that comes back and cannot be sampled is told to the
// operator, once for the same cause however many link events arrive.
// PREVENTS: an interface lost to sampling without a word, and a log line for each
// link event.
func TestSamplingTellsASetupFailureOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stubLinuxFilters(t)
		stubLinks(t, sampling.Link{Index: 30, Name: "ppp0"})
		setupSamplingFn = func(string, uint32, uint32, uint32) error { return errors.New("no act_sample") }
		events := make(chan iface.LinkEvent, 8)
		origSubscribe := subscribeLinkFn
		defer func() { subscribeLinkFn = origSubscribe }()
		subscribeLinkFn = func(string) (<-chan iface.LinkEvent, func()) {
			return events, func() { close(events) }
		}
		logBuf := captureWarnings(t)
		w := newSamplingWorker(&exporter{}, []SamplingConfig{{Interface: "ppp0", Rate: 100, Group: 5}})
		w.Start()
		for range 3 {
			events <- iface.LinkEvent{Name: "ppp0", Kind: iface.LinkUp}
		}
		synctest.Wait()
		w.Stop()
		if got := warningLines(logBuf); len(got) != 1 {
			t.Errorf("warnings = %d, want 1:\n%s", len(got), logBuf.String())
		}
	})
}
