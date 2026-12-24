package detect

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/ddosevent"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/test/instanceroutes"
)

// VALIDATES: spec-vrf-4a AC-12 -- a victim whose address is in a named instance is
// local, and the detector names that instance. When the attacked device is not known, the
// default instance is asked first and wins. A read that fails and leaves the victim remote is reported, and the report names
// the instance.
// PREVENTS: an attack on an address of a named instance that gets the FORWARD hook, and
// a failed read of an instance taken for "not local" without a word.
//
// MUTATION: take the loop over NamedRefs out of classifyDirection, or ask it before the
// default instance, or drop the error of a named instance.
func TestDDoSLocalAddressOfInstance(t *testing.T) {
	inBoth, inRed := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")
	nowhere := netip.MustParseAddr("203.0.113.10")
	backend := &instanceroutes.Backend{
		Local: map[string][]netip.Addr{networkinstance.DefaultName: {inBoth}, "red": {inBoth, inRed}},
		Fail:  map[string]error{},
	}
	instanceroutes.Load(t, backend, "blue", "red")
	publisher := &detectStubPublisher{}
	queue := issuequeue.Start(publisher)
	t.Cleanup(queue.Stop)
	d := &detector{}
	d.setIssueQueue(queue)

	check := func(victim netip.Addr, wantDirection ddosevent.Direction, wantInstance string, wantAsked ...string) {
		t.Helper()
		backend.Asked = nil
		direction, instance := d.classifyDirection("", netip.PrefixFrom(victim, victim.BitLen()))
		if direction != wantDirection || instance != wantInstance {
			t.Errorf("%s = %s in %q, want %s in %q", victim, direction, instance, wantDirection, wantInstance)
		}
		if !slices.Equal(backend.Asked, wantAsked) {
			t.Errorf("%s: asked %v, want %v", victim, backend.Asked, wantAsked)
		}
	}
	const main = networkinstance.DefaultName
	check(inBoth, ddosevent.DirectionLocal, "", main)
	check(inRed, ddosevent.DirectionLocal, "red", main, "blue", "red")
	check(nowhere, ddosevent.DirectionRemote, "", main, "blue", "red")
	queue.Flush()
	if raised := publisher.raisedByCode(codeDoctorDDoSDetectDirectionFallback); len(raised) != 0 {
		t.Fatalf("reads that succeeded were reported: %+v", raised)
	}

	backend.Fail["blue"] = errors.New("table unread")
	check(inRed, ddosevent.DirectionLocal, "red", main, "blue", "red")
	queue.Flush()
	if raised := publisher.raisedByCode(codeDoctorDDoSDetectDirectionFallback); len(raised) != 0 {
		t.Errorf("a victim found in red was reported as assumed remote: %+v", raised)
	}
	check(nowhere, ddosevent.DirectionRemote, "", main, "blue", "red")
	queue.Flush()
	raised := publisher.raisedByCode(codeDoctorDDoSDetectDirectionFallback)
	if len(raised) != 1 {
		t.Fatalf("%d reports for an instance that could not be read, want 1", len(raised))
	}
	if !strings.Contains(raised[0].Message, "network instance blue: table unread") {
		t.Errorf("the report does not name the instance: %q", raised[0].Message)
	}
}
