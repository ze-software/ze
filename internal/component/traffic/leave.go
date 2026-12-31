// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- leaving a backend, and undoing a failed commit
// Related: register.go -- runEngine, whose apply handler calls these helpers
// Related: backend.go -- Backend and OriginalStateRestorer

package traffic

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// ErrDataplaneUnreachable marks an Apply that failed because the dataplane did
// not answer, and not because it refused the config. A commit that leaves such a
// backend goes on without it.
var ErrDataplaneUnreachable = errors.New("the dataplane does not answer")

// unreachableError adds ErrDataplaneUnreachable to a cause and keeps its text.
type unreachableError struct{ cause error }

func (e *unreachableError) Error() string { return e.cause.Error() }

func (e *unreachableError) Unwrap() []error { return []error{e.cause, ErrDataplaneUnreachable} }

// DataplaneUnreachable marks cause with ErrDataplaneUnreachable. The message
// stays that of cause, which MUST NOT be nil.
func DataplaneUnreachable(cause error) error { return &unreachableError{cause: cause} }

// ShapedInterfaceError says that a backend could not remove all of Ze's limits from
// one interface, so the interface can still limit traffic. Device is its kernel
// name. Fix is the command that removes what is left, or several with "; " between
// them, and MUST NOT be empty. Cause MUST NOT be nil.
type ShapedInterfaceError struct {
	Device string
	Fix    string
	Cause  error
}

func (e *ShapedInterfaceError) Error() string { return e.Cause.Error() }

func (e *ShapedInterfaceError) Unwrap() error { return e.Cause }

// MissingInterfaceError says that an Apply failed because the dataplane has no
// interface for one entry, and for no other reason. Interface is the config name
// of that entry. Cause MUST NOT be nil.
//
// It fails a commit. A start, an undo and a reapply go on without the interface
// (applyPresent).
type MissingInterfaceError struct {
	Interface string
	Cause     error
}

func (e *MissingInterfaceError) Error() string { return e.Cause.Error() }

func (e *MissingInterfaceError) Unwrap() error { return e.Cause }

// undoOwedError is the error of an apply that left its undo to the transaction
// rollback. It wraps sdk.ErrRunningConfigLost, without which the SDK does not
// call the rollback handler, and keeps the text of its cause: the undo was not
// tried yet, and the Rollback line of the reload answer says how it ended.
type undoOwedError struct{ cause error }

func (e *undoOwedError) Error() string { return e.cause.Error() }

func (e *undoOwedError) Unwrap() []error { return []error{e.cause, sdk.ErrRunningConfigLost} }

// codeDoctorTrafficLeftBehind names a dataplane that Ze stopped using without
// taking its traffic control out of it.
const codeDoctorTrafficLeftBehind = "doctor-traffic-left-behind"

const leftBehindFix = "sudo systemctl restart 'ze-vpp@*.service'"

// applyBudget is how long the traffic plugin asks a commit to give its apply.
const applyBudget = 10 * time.Second

// emptyTimeout is how long a commit waits for the backend it leaves. The backend
// that takes its place has what is left of programTimeout.
const emptyTimeout = applyBudget / 2

// programTimeout is how long a commit, an undo or a reapply waits for a dataplane
// that can stay silent to take a config (applyWithin). The rest of the budget is
// for the answer, so that the commit fails with the error of the dataplane and not
// with a missed deadline.
const programTimeout = applyBudget - 2*time.Second

// codeDoctorTrafficInterfaceMissing names an interface that a start, an undo or a
// reapply left out, because it does not exist.
const codeDoctorTrafficInterfaceMissing = "doctor-traffic-interface-missing"

// applyWithin runs apply, which programs b, and holds it to programTimeout counted
// from since. The caller holds the engine lock, and a dataplane that accepts
// requests and stays silent would keep it far longer: the bound of the VPP backend
// is for one request.
//
// A backend that implements OriginalStateRestorer programs the kernel, which
// cannot be interrupted and does not stay silent. It gets no bound: with many
// interfaces, one would only refuse work that goes well.
func applyWithin(ctx context.Context, b Backend, since time.Time, apply func(context.Context) error) error {
	if _, kernel := b.(OriginalStateRestorer); kernel {
		return apply(ctx)
	}
	deadline := since.Add(programTimeout)
	bounded, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	err := apply(bounded)
	if !errors.Is(err, ErrDataplaneUnreachable) {
		return err
	}
	// By the clock and not by bounded.Err(): the last reply timeout ends at the
	// same instant as bounded, and can be seen first.
	if time.Now().Before(deadline) {
		return err
	}
	return fmt.Errorf("the dataplane did not take the config within %s: %w", programTimeout, err)
}

// applyPresent makes b run wanted, for a start, an undo or a reapply. An interface
// that does not exist, or that has a queueing discipline Ze could not put back, is
// left out and reported: it holds no limits, and it MUST NOT keep the others from
// getting theirs. Any other error is answered.
//
// b gets the whole config at once, so that two entries which exchange their
// devices leave neither without limits. After an error, a backend that leaves
// alone the interfaces it is not given gets them one by one, so that one that fails
// does not stop the ones after it.
func applyPresent(ctx context.Context, b Backend, wanted map[string]InterfaceQoS) error {
	present := maps.Clone(wanted)
	limited := present
	err := applyLeavingOut(ctx, b, present)
	if err != nil {
		limited = nil
	}
	if _, oneByOne := b.(OriginalStateRestorer); !oneByOne {
		clearLeftOut(wanted, limited)
		return err
	}
	if err != nil {
		limited, err = applyOneByOne(ctx, b, present)
	}
	clearLeftOut(wanted, limited)
	// A refused commit, or an earlier Ze, can have limited another device for an
	// entry that has none now.
	return errors.Join(err, releaseInterfaces(ctx, b, wanted, present))
}

// applyOneByOne is applyLeavingOut for each interface of present alone. It answers
// the interfaces that got their limits, and the errors of the ones that failed.
func applyOneByOne(ctx context.Context, b Backend, present map[string]InterfaceQoS) (map[string]InterfaceQoS, error) {
	limited := map[string]InterfaceQoS{}
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(present)) {
		one := map[string]InterfaceQoS{name: present[name]}
		if err := applyLeavingOut(ctx, b, one); err != nil {
			errs = append(errs, err)
			continue
		}
		if len(one) == 0 {
			delete(present, name)
			continue
		}
		limited[name] = present[name]
	}
	return limited, errors.Join(errs...)
}

// applyAgain is applyPresent within the bound, for an undo and a reapply. A commit
// waits for either.
func applyAgain(ctx context.Context, b Backend, wanted map[string]InterfaceQoS) error {
	return applyWithin(ctx, b, time.Now(), func(ctx context.Context) error { return applyPresent(ctx, b, wanted) })
}

// applyLeavingOut is b.Apply, and applies again without the interfaces that do not
// exist or that Ze cannot give back later. It reports those and removes them from
// present.
func applyLeavingOut(ctx context.Context, b Backend, present map[string]InterfaceQoS) error {
	for {
		err := b.Apply(ctx, present)
		asked := len(present)
		for _, missing := range errorsOf[*MissingInterfaceError](err) {
			if _, ok := present[missing.Interface]; ok {
				reportMissing(missing)
				delete(present, missing.Interface)
			}
		}
		for _, refused := range errorsOf[*RefusedInterfaceError](err) {
			if _, ok := present[refused.Interface]; ok {
				reportRefused(refused)
				delete(present, refused.Interface)
			}
		}
		// Another attempt leaves an interface out, which bounds the loop.
		if len(present) == asked {
			return err
		}
	}
}

// restoreLeftovers gives back the interfaces that an earlier Ze limited, did not
// release because it crashed, and that the config names no more. One that stays
// limited is reported, and does not fail the start or the commit.
func restoreLeftovers(ctx context.Context, b Backend, name string) {
	restorer, ok := b.(LeftoverRestorer)
	// refuse-by-default: guards runEngine -- a backend with no leftovers removes what it is not given in its own Apply
	if !ok {
		return
	}
	reportUnrestored(name, restorer.RestoreLeftovers(ctx))
}

// reportMissing tells the operator which interface applyPresent left out. The
// warning stays until an apply limits the interface or no longer has its entry
// (clearLeftOut), because nothing in this component sees the interface come back. It
// takes the place of a finding that Ze refused the interface.
func reportMissing(missing *MissingInterfaceError) {
	fix := "delete traffic control interface " + missing.Interface
	loggerPtr.Load().Error("traffic-control: the config names an interface that does not exist, so Ze leaves it out and limits the other interfaces",
		"interface", missing.Interface, "error", missing.Cause,
		"code", codeDoctorTrafficInterfaceMissing, "fix", fix)
	report.ClearWarning(trafficReportSource, codeDoctorTrafficInterfaceRefused, missing.Interface)
	report.RaiseWarningFix(trafficReportSource, codeDoctorTrafficInterfaceMissing, missing.Interface,
		report.FitMessage("Ze does not limit traffic on interface "+missing.Interface+", because that interface does not exist. Ze limits the other interfaces. A commit that changes traffic control and keeps this entry fails while the interface does not exist. If the interface comes back, you need no other command: "+limitLater+": "+missing.Cause.Error()),
		fix)
}

// registerMissingCode registers the finding that reportMissing raises. Called
// once, from this package's init.
func registerMissingCode() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:        codeDoctorTrafficInterfaceMissing,
		Title:       "Traffic control names an interface that does not exist",
		Description: "The running config has a `traffic control` entry for an interface that does not exist. Ze found that at its start, when it undid a commit, or when VPP restarted. It limits the other interfaces and leaves this one out. If the interface is gone for good, delete its entry with the command of the finding and commit. A commit that changes `traffic control` and keeps the entry fails while the interface does not exist. The interface can also come back. " + limitLater + ". The finding clears at the next apply that finds the interface or no longer has the entry.",
		Examples:    []string{trafficShowWarnings, "delete traffic control interface eth1", "ze show diagnostic " + codeDoctorTrafficInterfaceMissing},
	}); err != nil {
		panic("BUG: traffic: register missing-interface diagnostic code: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorTrafficInterfaceMissing}); err != nil {
		panic("BUG: traffic: register missing-interface event code: " + err.Error())
	}
}

// interfacesOf answers the interfaces of cfg, and an empty set for no config.
func interfacesOf(cfg *trafficConfig) map[string]InterfaceQoS {
	if cfg == nil {
		return map[string]InterfaceQoS{}
	}
	return cfg.Interfaces
}

// releaseInterfaces gives the interfaces of held that kept does not name back to
// what they were before Ze, on a backend whose Apply leaves the interfaces it is
// not given alone. On any other backend it does nothing, because Apply removes
// them. It tries every interface and answers all the errors.
func releaseInterfaces(ctx context.Context, b Backend, held, kept map[string]InterfaceQoS) error {
	restorer, ok := b.(OriginalStateRestorer)
	// refuse-by-default: guards runEngine -- a backend with no restorer removes these interfaces in its own Apply
	if !ok {
		return nil
	}
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(held)) {
		if _, still := kept[name]; still {
			continue
		}
		if err := restorer.RestoreOriginal(ctx, name); err != nil {
			errs = append(errs, fmt.Errorf("release interface %q: %w", name, err))
		}
	}
	return errors.Join(errs...)
}

// putBack makes b run previous again after a commit programmed programmed, in
// full or in part. It applies previous also when an interface was not released.
func putBack(ctx context.Context, b Backend, programmed, previous map[string]InterfaceQoS) error {
	released := releaseInterfaces(ctx, b, programmed, previous)
	return errors.Join(released, applyAgain(ctx, b, previous))
}

// emptyBackend takes everything b programmed out of its dataplane, before
// another backend replaces b: Close releases no VPP policer. A backend that
// restores the original state of an interface does it for all of them in its
// Close, so nothing is asked of it here.
//
// unreached is the error of a dataplane that did not answer, which MUST NOT keep
// the operator from leaving it. The caller reports it once the commit succeeded
// (reportLeftBehind). err is a refusal, and fails the commit.
//
// The dataplane has emptyTimeout to answer. One that accepts requests and stays
// silent would otherwise take the whole apply budget, and the commit would fail.
func emptyBackend(ctx context.Context, b Backend) (unreached, err error) {
	if _, closeRestores := b.(OriginalStateRestorer); closeRestores {
		return nil, nil
	}
	bounded, cancel := context.WithTimeout(ctx, emptyTimeout)
	defer cancel()
	err = b.Apply(bounded, map[string]InterfaceQoS{})
	if errors.Is(err, ErrDataplaneUnreachable) {
		return err, nil
	}
	if errors.Is(err, ErrBackendNotReady) {
		return err, nil
	}
	// Only bounded has a deadline, so this one is emptyTimeout.
	if errors.Is(err, context.DeadlineExceeded) {
		return err, nil
	}
	return nil, err
}

// abandonBackend empties the backend of a commit that is undone. The previous
// backend comes back whatever the answer, so a failure is only reported.
func abandonBackend(ctx context.Context, b Backend, name string) {
	unreached, err := emptyBackend(ctx, b)
	if failed := errors.Join(unreached, err); failed != nil {
		reportLeftBehind(name, failed)
	}
}

// reportLeftBehind tells the operator that the dataplane of a backend Ze no
// longer uses can still police traffic. It is an event and not a warning: Ze
// does not watch that dataplane any more, so nothing would clear a warning.
func reportLeftBehind(name string, cause error) {
	loggerPtr.Load().Warn("traffic-control: the dataplane Ze stopped using can still limit traffic, because Ze could not remove its traffic control from it",
		"backend", name, "error", cause,
		"code", codeDoctorTrafficLeftBehind, "fix", leftBehindFix)
	report.RaiseErrorFix(trafficReportSource, codeDoctorTrafficLeftBehind, name,
		report.FitMessage("Ze stopped using backend "+name+" for traffic control and could not remove its limits, so that dataplane can still limit traffic: "+cause.Error()),
		leftBehindFix)
}

// reportUnrestored tells the operator which interfaces backend name left shaped.
// closeErr is the error of its Close or of restoreLeftovers, nil when none is left. The
// engine calls it for a commit that leaves the backend, and when it stops or fails to
// start.
func reportUnrestored(name string, closeErr error) {
	if closeErr == nil {
		return
	}
	shaped := errorsOf[*ShapedInterfaceError](closeErr)
	if len(shaped) == 0 {
		// The error names no interface, so any interface of the backend can be shaped.
		reportLeftBehind(name, closeErr)
		return
	}
	for _, left := range shaped {
		loggerPtr.Load().Warn("traffic-control: an interface can still limit traffic, because Ze could not remove all of its limits from it",
			"backend", name, "interface", left.Device, "error", left.Cause,
			"code", codeDoctorTrafficLeftBehind, "fix", left.Fix)
		report.RaiseErrorFix(trafficReportSource, codeDoctorTrafficLeftBehind, left.Device,
			report.FitMessage("Traffic control does not use interface "+left.Device+" any more, and Ze could not remove all of its limits from it, so that interface can still limit traffic: "+left.Cause.Error()),
			left.Fix)
	}
}

// errorsOf answers every error of type E that err wraps. errors.AsType stops at the
// first one, and a backend joins one for each interface.
func errorsOf[E error](err error) []E {
	var all []E
	for err != nil {
		if one, ok := err.(E); ok { //nolint:errorlint // walks the wrapped errors itself
			return append(all, one)
		}
		if joined, ok := err.(interface{ Unwrap() []error }); ok { //nolint:errorlint // walks the joined errors itself
			for _, one := range joined.Unwrap() {
				all = append(all, errorsOf[E](one)...)
			}
			return all
		}
		err = errors.Unwrap(err)
	}
	return all
}

// registerLeftBehindCode registers the finding that reportLeftBehind and
// reportUnrestored raise. Called once, from this package's init.
func registerLeftBehindCode() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:        codeDoctorTrafficLeftBehind,
		Title:       "Traffic control left in a dataplane Ze stopped using",
		Description: "Ze stopped using a `traffic control backend`, in a commit or in its rollback, and could not remove its limits from that dataplane. Or the traffic plugin stopped, or failed to start, and could not remove them. Or Ze started after a crash, and could not release a kernel interface that the config no longer names. The finding names the backend `vpp`, or the interface the kernel still shapes. For VPP, the commit went on because a VPP that does not answer must not keep you from leaving it. If that VPP process still runs, it can still limit traffic. A restart of VPP removes the limits: run `sudo systemctl restart 'ze-vpp@*.service'`, which stops its forwarding until it is ready again. A VPP that was stopped since holds none. When Ze uses `backend vpp` again, its first apply removes them too. For a kernel interface, run each command of the finding. It names only what Ze left there: `tc qdisc del dev <interface> root` removes the limits on what the interface sends, and the kernel then uses its default queueing discipline there. `tc filter del dev <interface> ingress protocol all prio 200` removes the limit on what it receives.",
		Examples:    []string{"ze show errors", leftBehindFix, "tc qdisc del dev eth0 root", "tc filter del dev eth0 ingress protocol all prio 200", "ze show diagnostic " + codeDoctorTrafficLeftBehind},
	}); err != nil {
		panic("BUG: traffic: register left-behind diagnostic code: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorTrafficLeftBehind}); err != nil {
		panic("BUG: traffic: register left-behind event code: " + err.Error())
	}
}
