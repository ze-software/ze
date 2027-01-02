// Design: docs/functional-tests.md -- the metrics of the interfaces when VPP does not answer the listing
// Related: vpp_fixture_wedged.go -- the rig: the silent stub, the daemon and the readers
// Related: plugin_fixture_08_flap.go -- oneCounter08 and totalCounter08, which read one series by its labels
// Related: register_vpp_wedged.go -- the names the .ci files run

package fixture

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The ports of VPP have the names that VPP gives them. A scrape has those of the config.
// The stub has the counters of eth0 alone.
const listingBody = `interface {
	backend vpp;
	ethernet wan0 { os-name eth0; unit 0 { ipv4 { address [ 10.76.0.1/24 ]; } } }
	ethernet lan0 { os-name eth1; }
	ethernet lan1 { os-name eth2; }
	ethernet spare { os-name eth3; disable; }
	bond uplink { mode active-backup; member [ lan0 lan1 ]; unit 0 { ipv4 { address [ 10.77.0.1/24 ]; } } }
}
`

const (
	listingTimeouts = "ze_iface_backend_timeouts_total"

	listingTraffic = "traffic"
	listingLink    = "link"
	listingBond    = "bond"

	listingWan    = "wan0"
	listingUplink = "uplink"
	listingSpare  = "spare"

	listingUnreadable = "unreadable"
	listingPresent    = "present"
	listingDisabled   = "disabled"
)

// listedState is the state that one subject of one interface must have.
type listedState struct{ about, name, state string }

// listingWorks is what a scrape shows while VPP answers the listing.
var listingWorks = []listedState{
	{listingTraffic, listingWan, listingPresent},
	{listingLink, listingWan, "up"},
	{listingLink, listingUplink, "up"},
	{listingBond, listingUplink, listingPresent},
	{listingBond, listingWan, "not-configured"},
	{listingTraffic, listingSpare, listingDisabled},
	{listingLink, listingSpare, listingDisabled},
}

// listingIsUnreadable is what it shows when nobody can tell. What the config alone says
// stays: wan0 is no bond, and spare is turned off.
var listingIsUnreadable = []listedState{
	{listingTraffic, listingWan, listingUnreadable},
	{listingLink, listingWan, listingUnreadable},
	{listingLink, listingUplink, listingUnreadable},
	{listingBond, listingUplink, listingUnreadable},
	{listingBond, listingWan, "not-configured"},
	{listingTraffic, listingSpare, listingDisabled},
	{listingLink, listingSpare, listingDisabled},
}

// listingStatesHold checks that each subject has the state it must have, and no other
// state at 1.
func listingStatesHold(page string, states []listedState) error {
	const name = "ze_interface_state"
	for _, want := range states {
		object := []string{`about="` + want.about + `"`, `interface="` + want.name + `"`}
		value, err := oneCounter08(page, name, append(slices.Clone(object), `state="`+want.state+`"`)...)
		if err != nil {
			return err
		}
		if value != 1 {
			return fmt.Errorf("%s of %s is not %s", want.about, want.name, want.state)
		}
		if held := totalCounter08(page, name, object...); held != 1 {
			return fmt.Errorf("%s of %s has %g states at 1, want one", want.about, want.name, held)
		}
	}
	return nil
}

// listingNumbers answers the lines of the numbers of wan0 and uplink, in the order of the
// page, which is always the same.
func listingNumbers(page string) []string {
	var lines []string
	for line := range strings.SplitSeq(page, "\n") {
		if !strings.HasPrefix(line, "ze_interface_") {
			continue
		}
		if strings.HasPrefix(line, "ze_interface_state{") {
			continue
		}
		for _, name := range []string{listingWan, listingUplink} {
			if strings.Contains(line, `interface="`+name+`"`) {
				lines = append(lines, line)
			}
		}
	}
	return lines
}

func listingOctets(page string, want float64) error {
	got, err := oneCounter08(page, "ze_interface_bytes_total",
		`about="traffic"`, `interface="`+listingWan+`"`, `direction="in"`)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("wan0 received %g octets, want %g", got, want)
	}
	return nil
}

// awaitPage polls the metrics page until every one of holds accepts it, and answers that
// page. what names the state.
func (rig *wedgedVPP) awaitPage(ctx context.Context, what string, holds ...func(page string) error) (string, error) {
	var page string
	var err error
	if Poll(ctx, WaitAttempts(40, wedgedPollDelay, 400), wedgedPollDelay, func() bool {
		if page, err = busFetchMetrics(ctx, rig.metricsPort); err != nil {
			return false
		}
		for _, accept := range holds {
			if err = accept(page); err != nil {
				return false
			}
		}
		return true
	}) {
		return page, nil
	}
	return "", fmt.Errorf("%s: %w", what, err)
}

// awaitTimeouts waits until ze counted count unanswered requests of the interfaces. The
// listings are the only ones that go on, one after the other.
func (rig *wedgedVPP) awaitTimeouts(ctx context.Context, count int) (string, error) {
	return rig.awaitPage(ctx, "no listing failed while VPP is silent", func(page string) error {
		timeouts, found := metricValue09(page, listingTimeouts)
		if !found {
			return fmt.Errorf("the metrics page has no %s", listingTimeouts)
		}
		if int(timeouts) < count {
			return fmt.Errorf("%s is %g, want %d", listingTimeouts, timeouts, count)
		}
		return nil
	})
}

// startListingRig starts ze on four ports and a bond, and waits until the scrape shows
// them with numbers that are not 0. Without that, a number that stays says nothing. It
// answers that page.
//
// A dump of VPP has no reply of its own: it ends with the answer to a ping. So the stub
// stays silent on the ping, and the listing never ends. The health check of ze sends the
// same ping, and its limit is above everything that this test waits for.
func startListingRig(ctx context.Context, args []string, replyLimit string) (rig *wedgedVPP, page string, stop func(), err error) {
	rig, stop, err = startWedgedVPPWith(ctx, args, &wedgedSetup{
		message: vppMsgControlPing, body: listingBody, replyLimit: replyLimit,
		recovery:  "recovery { alive-time 300; verify-time 20; deadline 600; long-read-time 300; }",
		ports:     []string{"eth0", "eth1", "eth2", "eth3"},
		withStats: true,
	})
	if err != nil {
		return nil, "", nil, err
	}
	if page, err = rig.listingStarted(ctx); err != nil {
		stop()
		return nil, "", nil, err
	}
	return rig, page, stop, nil
}

func (rig *wedgedVPP) listingStarted(ctx context.Context) (string, error) {
	works := func(page string) error { return listingStatesHold(page, listingWorks) }
	if _, err := rig.awaitPage(ctx, "the interfaces are not in the metrics", works); err != nil {
		return "", err
	}
	if err := writeFileAtomic(rig.trafficFile(), "1000\n"); err != nil {
		return "", err
	}
	page, err := rig.awaitPage(ctx, "the traffic is not in the metrics", works,
		func(page string) error { return listingOctets(page, 1000) })
	if err != nil {
		return "", err
	}
	for _, member := range []string{"configured", "active"} {
		count, err := oneCounter08(page, "ze_interface_members",
			`about="bond"`, `interface="`+listingUplink+`"`, `member="`+member+`"`)
		if err != nil {
			return "", err
		}
		if count != 2 {
			return "", fmt.Errorf("uplink has %g members that are %s, want 2", count, member)
		}
	}
	return page, rig.nothingCounted(ctx, listingTimeouts)
}

// listingKept checks a page of the silence against the one from before it.
func listingKept(before, page string) error {
	if err := listingStatesHold(page, listingIsUnreadable); err != nil {
		return err
	}
	want, got := listingNumbers(before), listingNumbers(page)
	if !slices.Equal(want, got) {
		return fmt.Errorf("the numbers changed while nobody could read them:\nbefore %q\nnow    %q", want, got)
	}
	return nil
}

// listingReturns makes the stub answer again, and waits for the states of before and for
// the octets that came while it was silent.
func (rig *wedgedVPP) listingReturns(ctx context.Context) error {
	if err := rig.answerAgain(); err != nil {
		return err
	}
	if _, err := rig.awaitPage(ctx, "the interfaces did not come back after VPP answered again",
		func(page string) error { return listingStatesHold(page, listingWorks) },
		func(page string) error { return listingOctets(page, 2500) },
	); err != nil {
		return err
	}
	return rig.oneConnection()
}

// metricsListingFails gives ze a wait of one second for an answer, so each listing fails.
func metricsListingFails(ctx context.Context, args []string) error {
	rig, before, stop, err := startListingRig(ctx, args, wedgedReplyLimit)
	if err != nil {
		return err
	}
	defer stop()
	if err := rig.silence(); err != nil {
		return err
	}
	// A failed listing marks the subjects before ze counts it. They would also turn
	// unreadable without the mark, when no listing came for five seconds, and by then
	// four have failed. So the states must be there with the second one.
	page, err := rig.awaitTimeouts(ctx, 2)
	if err != nil {
		return err
	}
	if err := listingKept(before, page); err != nil {
		return fmt.Errorf("after the second listing that failed: %w", err)
	}
	failed, _ := metricValue09(page, listingTimeouts)
	if err := writeFileAtomic(rig.trafficFile(), "2500\n"); err != nil {
		return err
	}
	// One of these listings started after the traffic.
	if page, err = rig.awaitTimeouts(ctx, int(failed)+2); err != nil {
		return err
	}
	if err := listingKept(before, page); err != nil {
		return fmt.Errorf("after the traffic that no listing read: %w", err)
	}
	if err := rig.listingReturns(ctx); err != nil {
		return err
	}
	return importSay("the interfaces were unreadable with their numbers while each listing failed, and came back")
}

// metricsListingHangs gives ze a long wait for an answer, so one listing hangs.
func metricsListingHangs(ctx context.Context, args []string) error {
	rig, before, stop, err := startListingRig(ctx, args, "25s")
	if err != nil {
		return err
	}
	defer stop()
	if err := rig.silence(); err != nil {
		return err
	}
	page, err := rig.awaitPage(ctx, "the interfaces are not unreadable while the listing hangs",
		func(page string) error { return listingStatesHold(page, listingIsUnreadable) })
	if err != nil {
		return err
	}
	failed, found := metricValue09(page, listingTimeouts)
	if !found {
		return fmt.Errorf("the metrics page has no %s", listingTimeouts)
	}
	if failed != 0 {
		return errors.New("the interfaces became unreadable only after the listing failed, and not while it hung")
	}
	if err := listingKept(before, page); err != nil {
		return fmt.Errorf("while the listing hangs: %w", err)
	}
	if err := writeFileAtomic(rig.trafficFile(), "2500\n"); err != nil {
		return err
	}
	if err := rig.listingReturns(ctx); err != nil {
		return err
	}
	return importSay("the interfaces were unreadable with their numbers while one listing hung, and came back")
}
