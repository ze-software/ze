// Design: docs/architecture/firewall/README.md -- the finding about a device that Ze cannot tell
// Related: binding.go -- bindTables, which answers the doubts
// Related: device_worker.go -- deviceWorker.look, which reports those of the running tables
// Related: reconcile_pass.go -- passReport, which reports them after an ordinary pass
// Related: restore.go -- TableRestore.Settle, which reports those of a restore

package firewall

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// deviceDoubt is why a binding could not tell the device of one interface.
type deviceDoubt struct {
	device  string // What the running table has, for the log. Empty when it has none.
	problem string // For the operator. It is the same text while the doubt lasts.
	fix     string
	err     error
}

// deviceDoubts is what one binding could not tell.
type deviceDoubts struct {
	load   uint64 // The tables that the doubts are about, by their number in loadCount.
	byName map[string]deviceDoubt
	lost   []string // The interfaces that no device has any more, or that are new and have none.
}

// loadCount numbers the tables that a dataplane took, in the order in which it took them.
var loadCount atomic.Uint64

// deviceFindings holds the findings that stand on the report bus.
var deviceFindings = struct {
	sync.Mutex
	load   uint64            // The newest tables whose doubts were reported.
	raised map[string]string // The problem of each interface.
}{}

func newDeviceDoubts(byName map[string]deviceDoubt) *deviceDoubts {
	return &deviceDoubts{byName: byName}
}

// taken says that the dataplane took the tables that d is about, and answers d. The caller
// MUST hold reconcileMu and MUST have stored the tables as LastApplied.
func (d *deviceDoubts) taken() *deviceDoubts {
	d.load = loadCount.Add(1)
	return d
}

// doubtDevice is a rule whose interface has an unknown device. before is the one that it had.
func doubtDevice(name, before string, err error) deviceDoubt {
	cause, fix := doubtCause(name, err)
	var tb textbuf.Buffer
	tb.Str("Ze cannot tell which device interface ").Str(name).Str(" has, because ").Str(cause)
	if before == "" {
		tb.Str(". Its firewall rules match no packet")
	} else {
		tb.Str(". Its firewall rules stay on the device that they had")
	}
	return deviceDoubt{device: before, problem: tb.String(), fix: fix, err: err}
}

// doubtLink is a flowtable whose interface has a device that may not exist.
func doubtLink(name, device string, err error) deviceDoubt {
	cause, fix := doubtCause(name, err)
	var tb textbuf.Buffer
	problem := tb.Str("Ze cannot tell whether the device of interface ").Str(name).Str(" exists, because ").Str(cause).
		Str(". The flowtables that name it stay as they were").String()
	return deviceDoubt{device: device, problem: problem, fix: fix, err: err}
}

// doubtCause answers why the device of name cannot be told, and what clears that cause. The
// cause does not hold the error, which can differ each time and can name cards as Linux does.
func doubtCause(name string, err error) (cause, fix string) {
	if errors.Is(err, errBindTimeSpent) {
		return "reading the interfaces before it took the 10 seconds that Ze has for it",
			"run ze show doctor and clear what it says about the interfaces or VPP. Ze looks again every 5 seconds"
	}
	if iface.SelectorNamesNoSingleDevice(err) {
		// The selector of a VLAN, such as uplink.100, is the one of its parent.
		entry, _, _ := strings.Cut(name, ".")
		var tb textbuf.Buffer
		return "several cards have the MAC address of its mac match",
			tb.Str("run ze show interface scan, and take out the other card, or set interface ethernet ").Str(entry).
				Str(" mac match <mac-address> with an address that one card alone has, then commit").String()
	}
	return "the interfaces could not be read",
		"run ze show interface scan, correct the failure that it reports. Ze looks again every 5 seconds"
}

// report makes the findings on the report bus those of d: it logs and raises each new one
// once, and clears each that no longer holds. Passes report after they released reconcileMu,
// so doubts about older tables than the last reported ones change nothing. A nil d, of a pass
// that gave the dataplane no tables, changes nothing either. Safe for concurrent use. The
// caller MUST NOT hold reconcileMu.
func (d *deviceDoubts) report() {
	if d == nil {
		return
	}
	for _, name := range d.lost {
		loggerPtr.Load().Info("firewall: no device has an interface that a rule names, so the rule matches no packet until one has", "interface", name)
	}
	deviceFindings.Lock()
	defer deviceFindings.Unlock()
	if d.load < deviceFindings.load {
		return
	}
	deviceFindings.load = d.load
	raised := make(map[string]string, len(d.byName))
	for _, name := range slices.Sorted(maps.Keys(d.byName)) {
		doubt := d.byName[name]
		raised[name] = doubt.problem
		if deviceFindings.raised[name] == doubt.problem {
			continue
		}
		loggerPtr.Load().Warn("firewall: "+doubt.problem,
			"interface", name, "device", doubt.device, "error", doubt.err,
			"code", codeDoctorFirewallInterfaceDevice, "fix", doubt.fix)
		report.RaiseWarningFix(reportSourceFirewall, codeDoctorFirewallInterfaceDevice, name,
			report.FitMessage(doubt.problem), doubt.fix)
	}
	for name := range deviceFindings.raised {
		if _, stands := raised[name]; !stands {
			report.ClearWarning(reportSourceFirewall, codeDoctorFirewallInterfaceDevice, name)
		}
	}
	deviceFindings.raised = raised
}
