// Design: docs/architecture/config/apply-ordering.md -- the ordered apply path
// Detail: ../../component/config/transaction/solver.go -- TopologicalSort, the order the swap driver observes
// Related: misc_fixture_shellports.go -- ifaceAddressSwapDriver, the single-interface renumber driver
//
// The two drivers behind test/reload/config-apply-ordering-address-swap.ci and
// test/reload/config-apply-ordering-mixed-root.ci.
//
// Both read the kernel's own netlink event stream through `ip monitor`. The
// order a transaction applied is not recoverable from the final state, and no
// function on the apply path writes one line per operation, so the event stream
// is the only place the order survives. It is what makes the applied ORDER a
// measurement instead of an inference from "the change landed at all".
package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

func init() {
	Register("reload/config-apply-ordering-address-swap-driver", configApplyOrderingSwapDriver)
	Register("reload/config-apply-ordering-mixed-root-driver", configApplyOrderingMixedRootDriver)
}

// The swap fixture's two interfaces and the two addresses that trade places.
// Each address changes interface, so the iface decomposer emits a create and a
// destroy for each one, and the surviving constraint rule orders both destroys
// ahead of both creates.
const (
	swapDeviceLeft   = "zdual0"
	swapDeviceRight  = "zdual1"
	swapAddressLeft  = "10.90.0.1/24"
	swapAddressRight = "10.91.0.1/24"
)

// The mixed-root fixture's one interface, its renumber, and the static route
// that can only be programmed once the new address exists: the gateway sits in
// the new prefix, so the kernel answers ENETUNREACH to a route installed first.
const (
	mixedDevice     = "zmix0"
	mixedAddressOld = "10.92.0.1/24"
	mixedAddressNew = "10.93.0.1/24"
	mixedRoute      = "172.30.0.0/24"
)

// monitorProbeAddress is added and removed on a device the test already owns,
// only so the driver can see its own event come back and know the monitor is
// listening. It is a /32 in a prefix no fixture configures, so it creates no
// route and no interface state the reload will reconcile.
const monitorProbeAddress = "10.99.0.1/32"

// configApplyOrderingSwapDriver proves the requirement's order on the real
// path: two interfaces trade addresses in one commit, and each address leaves
// its old interface before it arrives on the new one.
//
// The observable points are the netlink notifications, so the driver replays
// them over the known initial state and checks break-before-make on every
// step.
//
// That covers phases 3 and 4. Phases 2 and 5, the stop and the start of the
// peer bound to the address that moves, reach no kernel object the driver can
// read, so the check peer observes them and reports through fileSessionReturned
// (awaitSessionReturned). The driver signals the daemon only after that marker,
// so the reload is over before the signal lands.
func configApplyOrderingSwapDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("address swap driver takes no arguments")
	}
	pid, err := awaitOrderingDaemon(ctx)
	if err != nil {
		return err
	}
	settled := func() (bool, error) {
		return addressesMatch(ctx,
			[]deviceAddress{{swapDeviceLeft, swapAddressLeft}, {swapDeviceRight, swapAddressRight}},
			nil)
	}
	if err := pollKernel(ctx, 300, 100*time.Millisecond, settled); err != nil {
		return fmt.Errorf("the interfaces never carried their initial addresses %s and %s: %w", swapAddressLeft, swapAddressRight, err)
	}

	monitor, err := startNetlinkMonitor(ctx, "address")
	if err != nil {
		return err
	}
	defer monitor.stop()

	if err := awaitMonitorListening(ctx, monitor, swapDeviceLeft); err != nil {
		return err
	}
	if err := reloadOrderingConfig(pid); err != nil {
		return err
	}

	swapped := func() (bool, error) {
		return addressesMatch(ctx,
			[]deviceAddress{{swapDeviceLeft, swapAddressRight}, {swapDeviceRight, swapAddressLeft}},
			[]deviceAddress{{swapDeviceLeft, swapAddressLeft}, {swapDeviceRight, swapAddressRight}})
	}
	if err := pollKernel(ctx, 300, 100*time.Millisecond, swapped); err != nil {
		return fmt.Errorf("the addresses never swapped: %w\n%s", err, monitor.text())
	}

	events := parseKernelEvents(monitor.text())
	if err := writeOrderingEvents("swap-events.txt", events); err != nil {
		return err
	}
	if err := assertSwapOrder(events); err != nil {
		return err
	}
	if err := writeSwapFinalState(ctx, "swap-final.txt"); err != nil {
		return err
	}
	if err := awaitSessionReturned(ctx); err != nil {
		return err
	}
	return syscall.Kill(pid, syscall.SIGTERM)
}

// fileSessionReturned is the marker the check peer writes once its SECOND
// connection has carried the peer's routes again (`action=rewrite`, in
// test/reload/config-apply-ordering-address-swap.ci).
//
// The peer holds its first connection open for the whole reload
// (`option=linger`), so a second connection exists only because the daemon
// stopped the session in phase 2 and started it again in phase 5.
const fileSessionReturned = "session-returned.txt"

// awaitSessionReturned holds the driver until phase 5 has happened, because the
// next thing the driver does is signal the daemon.
//
// The driver reads the kernel, and phases 2 and 5 produce no netlink notification,
// so the check peer is what observes them and the marker file is
// how it reports it. Until 2026-09-11 this driver sent SIGTERM as soon as `ip
// addr` showed the addresses had moved, which is the end of phase 4. The signal
// landed inside the reload, so reloadComplete() (cmd/ze/hub/main_reload.go)
// never ran and the file's `sighup reload complete` expectation could not be met
// by any build.
func awaitSessionReturned(ctx context.Context) error {
	if waitForFile(ctx, fileSessionReturned, 200, 100*time.Millisecond) {
		return nil
	}
	return fmt.Errorf("the check peer never wrote %s: the session bound to %s was not stopped and started around the move, so phases 2 and 5 did not happen", fileSessionReturned, swapAddressLeft)
}

// assertSwapOrder replays the address notifications over the known initial
// state and checks the requirement's order on every step.
//
// Two claims, and each fails a different way. Each address is removed from the
// interface that held it BEFORE it is added to the interface that takes it,
// which a make-before-break order breaks. And no interface ever holds both
// addresses, which is the dual-presence window this policy replaced: the
// binder is stopped across the move, so there is no binding for a window to
// protect (docs/architecture/config/apply-ordering.md).
func assertSwapOrder(events []kernelEvent) error {
	held := map[string]map[string]bool{
		swapDeviceLeft:  {swapAddressLeft: true},
		swapDeviceRight: {swapAddressRight: true},
	}
	added := make(map[string]int, 2)
	removed := make(map[string]int, 2)
	for step, event := range events {
		if event.kind != kindAddress {
			continue
		}
		addresses, ours := held[event.device]
		if !ours || (event.target != swapAddressLeft && event.target != swapAddressRight) {
			continue
		}
		if event.deleted {
			delete(addresses, event.target)
			if _, seen := removed[event.target]; !seen {
				removed[event.target] = step
			}
		} else {
			addresses[event.target] = true
			if _, seen := added[event.target]; !seen {
				added[event.target] = step
			}
		}
		if len(held[swapDeviceLeft]) > 1 || len(held[swapDeviceRight]) > 1 {
			return fmt.Errorf("interface %s held both addresses after %s: the move was made before it was broken", event.device, event)
		}
	}
	for _, address := range []string{swapAddressLeft, swapAddressRight} {
		remove, wasRemoved := removed[address]
		add, wasAdded := added[address]
		switch {
		case !wasRemoved:
			return fmt.Errorf("no notification removed %s from the interface that held it", address)
		case !wasAdded:
			return fmt.Errorf("no notification added %s to the interface that takes it", address)
		case remove > add:
			return fmt.Errorf("%s arrived on its new interface before it left the old one", address)
		}
	}
	var tb textbuf.Buffer
	tb.Str("OK: break-before-make observed, ").
		Str(swapAddressLeft).Str(" and ").Str(swapAddressRight).
		Str(" each left one interface before arriving on the other\n").StdErr() //nolint:errcheck // fixture progress output
	return nil
}

// configApplyOrderingMixedRootDriver proves AC-1: one commit changes an
// interface address and a static route, and the address ordering survives the
// second root joining the transaction.
//
// The static plugin registers no decomposer, so it is the coarse node. The
// order the graph produces is destroy-address, then create-address, then the
// coarse node, and each of the three is a netlink notification.
func configApplyOrderingMixedRootDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("mixed root driver takes no arguments")
	}
	pid, err := awaitOrderingDaemon(ctx)
	if err != nil {
		return err
	}
	settled := func() (bool, error) { return deviceHasAddress(ctx, mixedDevice, mixedAddressOld) }
	if err := pollKernel(ctx, 300, 100*time.Millisecond, settled); err != nil {
		return fmt.Errorf("interface %s never carried its initial address %s: %w", mixedDevice, mixedAddressOld, err)
	}

	monitor, err := startNetlinkMonitor(ctx, "address", "route")
	if err != nil {
		return err
	}
	defer monitor.stop()

	if err := awaitMonitorListening(ctx, monitor, mixedDevice); err != nil {
		return err
	}
	if err := reloadOrderingConfig(pid); err != nil {
		return err
	}

	applied := func() (bool, error) {
		renumbered, err := addressesMatch(ctx,
			[]deviceAddress{{mixedDevice, mixedAddressNew}},
			[]deviceAddress{{mixedDevice, mixedAddressOld}})
		if err != nil {
			return false, err
		}
		if !renumbered {
			return false, nil
		}
		return routePresent(ctx, mixedRoute)
	}
	if err := pollKernel(ctx, 300, 100*time.Millisecond, applied); err != nil {
		return fmt.Errorf("the renumber and the static route did not both land: %w\n%s", err, monitor.text())
	}

	events := parseKernelEvents(monitor.text())
	if err := writeOrderingEvents("mixed-events.txt", events); err != nil {
		return err
	}
	if err := assertMixedRootOrder(events); err != nil {
		return err
	}
	return syscall.Kill(pid, syscall.SIGTERM)
}

// assertMixedRootOrder checks the three notifications arrived in the order the
// requirement gives: the old address is removed, the new one is added, and the
// coarse root's route is installed against it.
//
// Until 2026-09-11 the last check ran the other way and refused a route
// installed after the removal. That was make-before-break, which the
// requirement replaced with remove-then-add
// (docs/architecture/config/apply-ordering.md). What is load-bearing here is
// unchanged and is the middle check: the route binds a gateway in the NEW
// prefix, so the kernel answers ENETUNREACH to a route installed first.
func assertMixedRootOrder(events []kernelEvent) error {
	created := indexOfEvent(events, kernelEvent{kind: kindAddress, device: mixedDevice, target: mixedAddressNew})
	installed := indexOfEvent(events, kernelEvent{kind: kindRoute, device: mixedDevice, target: mixedRoute})
	destroyed := indexOfEvent(events, kernelEvent{kind: kindAddress, device: mixedDevice, target: mixedAddressOld, deleted: true})
	switch {
	case created < 0:
		return fmt.Errorf("no notification created %s on %s", mixedAddressNew, mixedDevice)
	case installed < 0:
		return fmt.Errorf("no notification installed the static route %s", mixedRoute)
	case destroyed < 0:
		return fmt.Errorf("no notification removed %s from %s", mixedAddressOld, mixedDevice)
	case destroyed > created:
		return fmt.Errorf("the new address %s arrived before the old one %s was removed", mixedAddressNew, mixedAddressOld)
	case created > installed:
		return fmt.Errorf("the static route %s was installed before its address %s existed", mixedRoute, mixedAddressNew)
	}
	var tb textbuf.Buffer
	tb.Str("OK: address ordering held across two roots, ").
		Str(mixedAddressOld).Str(" then ").Str(mixedAddressNew).Str(" then ").Str(mixedRoute).
		Byte('\n').StdErr() //nolint:errcheck // fixture progress output
	return nil
}

// awaitOrderingDaemon waits for the daemon both drivers reload and answers its
// pid.
func awaitOrderingDaemon(ctx context.Context) (int, error) {
	if !waitForFile(ctx, "daemon.pid", 300, 100*time.Millisecond) {
		return 0, errors.New("daemon.pid not found")
	}
	if !waitForFile(ctx, "daemon.ready", 300, 100*time.Millisecond) {
		return 0, errors.New("daemon.ready not found")
	}
	return readPID("daemon.pid")
}

// reloadOrderingConfig installs the second config and asks the daemon to reload
// it, which is the one commit both tests are about.
func reloadOrderingConfig(pid int) error {
	data, err := os.ReadFile(fileConfig2Conf)
	if err != nil {
		return err
	}
	if err := os.WriteFile(fileBGPConf, data, 0o600); err != nil {
		return err
	}
	return syscall.Kill(pid, syscall.SIGHUP)
}

// kindAddress and kindRoute name what a notification is about.
const (
	kindAddress = "address"
	kindRoute   = "route"
)

// kernelEvent is one netlink notification `ip monitor` printed, reduced to the
// four facts these drivers assert on.
type kernelEvent struct {
	deleted bool
	kind    string
	device  string
	target  string
}

func (e kernelEvent) String() string {
	var tb textbuf.Buffer
	verb := argAdd
	if e.deleted {
		verb = argDel
	}
	return tb.Str(verb).Byte(' ').Str(e.kind).Byte(' ').Str(e.target).Str(" dev ").Str(e.device).String()
}

// netlinkMonitor is one `ip monitor` child and the text it has printed so far.
//
// The caller MUST call stop, and stop MUST NOT be called before the last read
// of text: the child is what keeps the pipe open.
type netlinkMonitor struct {
	command *exec.Cmd
	output  *lockedBuffer
}

// startNetlinkMonitor starts `ip -4 monitor <objects...>`.
//
// iproute2 flushes stdout after each notification (ip/ipmonitor.c, accept_msg),
// so a reader sees a whole line as soon as the kernel produced it. BusyBox has
// no `ip monitor` at all, which is why the tests behind these drivers declare
// option=needs-linux and the QEMU run installs iproute2.
func startNetlinkMonitor(ctx context.Context, objects ...string) (*netlinkMonitor, error) {
	arguments := append([]string{"-4", "monitor"}, objects...)
	command, err := netfilterCommand(ctx, "ip", arguments...)
	if err != nil {
		return nil, err
	}
	output := new(lockedBuffer)
	command.Stdout = output
	command.Stderr = output
	if err := command.Start(); err != nil {
		return nil, fmt.Errorf("start ip monitor: %w", err)
	}
	return &netlinkMonitor{command: command, output: output}, nil
}

// text answers everything the monitor has printed so far.
func (m *netlinkMonitor) text() string { return m.output.String() }

// stop ends the child. It MUST be called after the last read of text.
func (m *netlinkMonitor) stop() {
	if m.command.Process == nil {
		return
	}
	_ = m.command.Process.Kill() //nolint:errcheck // the child is going away either way
	_ = m.command.Wait()         //nolint:errcheck // the exit status of a killed monitor says nothing
}

// awaitMonitorListening makes the monitor's readiness a fact rather than a
// wait.
//
// A monitor started but not yet subscribed misses the notifications the reload
// produces, and the test then fails with "the addresses never swapped" for a
// reason that has nothing to do with ordering. So the driver provokes one
// notification of its own on a device the test owns and waits to see it come
// back, then takes it away again.
func awaitMonitorListening(ctx context.Context, monitor *netlinkMonitor, device string) error {
	if out, err := runIP(ctx, "addr", argAdd, monitorProbeAddress, "dev", device); err != nil {
		return fmt.Errorf("add monitor probe address: %w: %s", err, out)
	}
	seen := func() bool { return strings.Contains(monitor.text(), monitorProbeAddress) }
	if !Poll(ctx, 200, 50*time.Millisecond, seen) {
		return errors.New("ip monitor never reported the probe address, so it was not listening")
	}
	if out, err := runIP(ctx, "addr", argDel, monitorProbeAddress, "dev", device); err != nil {
		return fmt.Errorf("remove monitor probe address: %w: %s", err, out)
	}
	gone := func() (bool, error) {
		return addressesMatch(ctx, nil, []deviceAddress{{device, monitorProbeAddress}})
	}
	if err := pollKernel(ctx, 200, 50*time.Millisecond, gone); err != nil {
		return fmt.Errorf("the monitor probe address was not seen to leave the device: %w", err)
	}
	return nil
}

// parseKernelEvents reads what `ip monitor` printed.
//
// A notification starts in column zero and its continuation lines are indented,
// so an indented line is skipped. A removal is the same line under a "Deleted "
// prefix.
func parseKernelEvents(text string) []kernelEvent {
	var events []kernelEvent
	for line := range strings.SplitSeq(text, "\n") {
		if line == "" || line[0] == ' ' || line[0] == '\t' {
			continue
		}
		deleted := false
		if after, found := strings.CutPrefix(line, "Deleted "); found {
			deleted, line = true, after
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if at := slices.Index(fields, "inet"); at >= 0 && at+1 < len(fields) {
			events = append(events, kernelEvent{
				deleted: deleted,
				kind:    kindAddress,
				device:  strings.TrimSuffix(fields[1], ":"),
				target:  fields[at+1],
			})
			continue
		}
		at := slices.Index(fields, "dev")
		if at >= 0 && at+1 < len(fields) && strings.Contains(fields[0], "/") {
			events = append(events, kernelEvent{
				deleted: deleted,
				kind:    kindRoute,
				device:  fields[at+1],
				target:  fields[0],
			})
		}
	}
	return events
}

// indexOfEvent answers where want first appears, or -1.
func indexOfEvent(events []kernelEvent, want kernelEvent) int {
	return slices.Index(events, want)
}

// writeOrderingEvents records the ordered stream beside the test's other
// artifacts, so a failure is read rather than reproduced.
func writeOrderingEvents(path string, events []kernelEvent) error {
	var tb textbuf.Buffer
	for _, event := range events {
		tb.Str(event.String()).Byte('\n')
	}
	return os.WriteFile(path, []byte(tb.String()), 0o600)
}

// writeSwapFinalState records which of the four device-and-address pairs the
// kernel still holds once the reload settled, one `device=cidr` line each.
//
// The raw `ip addr show` output would name both addresses whichever way the
// swap went, so the test could assert only that something is there. The pair
// form lets it assert the two that must be present and the two that must not.
func writeSwapFinalState(ctx context.Context, path string) error {
	var tb textbuf.Buffer
	for _, device := range []string{swapDeviceLeft, swapDeviceRight} {
		for _, address := range []string{swapAddressLeft, swapAddressRight} {
			held, err := deviceHasAddress(ctx, device, address)
			if err != nil {
				return err
			}
			if !held {
				continue
			}
			tb.Str(device).Byte('=').Str(address).Byte('\n')
		}
	}
	return os.WriteFile(path, []byte(tb.String()), 0o600)
}

// deviceAddress is one address on one device.
type deviceAddress struct {
	device string
	cidr   string
}

// addressesMatch reports whether the kernel holds every address in held and
// none in gone. A read that failed is an error, so it never counts as an
// address that left.
func addressesMatch(ctx context.Context, held, gone []deviceAddress) (bool, error) {
	for _, want := range held {
		present, err := deviceHasAddress(ctx, want.device, want.cidr)
		if err != nil {
			return false, err
		}
		if !present {
			return false, nil
		}
	}
	for _, unwanted := range gone {
		present, err := deviceHasAddress(ctx, unwanted.device, unwanted.cidr)
		if err != nil {
			return false, err
		}
		if present {
			return false, nil
		}
	}
	return true, nil
}

// pollKernel polls read until it answers true. When it never does, the error
// says whether the last read of the kernel failed or the state was not reached.
func pollKernel(ctx context.Context, attempts int, delay time.Duration, read func() (bool, error)) error {
	var readErr error
	reached := Poll(ctx, attempts, delay, func() bool {
		ok, err := read()
		readErr = err
		return ok
	})
	if reached {
		return nil
	}
	if readErr != nil {
		return fmt.Errorf("the last read of the kernel failed: %w", readErr)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("the wait ended before the kernel held that state: %w", err)
	}
	return errors.New("the kernel answered every read and never held that state")
}

// deviceHasAddress reports whether device carries cidr right now. A device it
// could not read is an error carrying what `ip` printed, never an absence.
func deviceHasAddress(ctx context.Context, device, cidr string) (bool, error) {
	out, err := runIP(ctx, "-4", "addr", "show", device)
	if err != nil {
		return false, fmt.Errorf("ip -4 addr show %s: %w: %s", device, err, out)
	}
	return strings.Contains(out, cidr), nil
}

// routePresent reports whether prefix is in the main table right now. A table
// it could not read is an error carrying what `ip` printed, never an absence.
func routePresent(ctx context.Context, prefix string) (bool, error) {
	out, err := runIP(ctx, "-4", "route", "show", prefix)
	if err != nil {
		return false, fmt.Errorf("ip -4 route show %s: %w: %s", prefix, err, out)
	}
	return strings.Contains(out, prefix), nil
}

// runIP answers what `ip` printed, on both streams, so a failure carries the
// kernel's own words.
func runIP(ctx context.Context, arguments ...string) (string, error) {
	command, err := netfilterCommand(ctx, "ip", arguments...)
	if err != nil {
		return "", err
	}
	out, err := command.CombinedOutput()
	return string(out), err
}
