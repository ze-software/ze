// Design: docs/architecture/firewall/README.md -- the finding about a device that Ze cannot tell
// Related: binding.go -- bindTables, which answers the doubts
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
	binding uint64 // The place of the binding among all of them.
	byName  map[string]deviceDoubt
}

// bindingCount numbers the bindings in their order, which is that of reconcileMu.
var bindingCount atomic.Uint64

// deviceFindings holds the findings that stand on the report bus.
var deviceFindings = struct {
	sync.Mutex
	binding uint64            // The newest binding that was reported.
	raised  map[string]string // The problem of each interface.
}{}

func newDeviceDoubts(byName map[string]deviceDoubt) *deviceDoubts {
	return &deviceDoubts{binding: bindingCount.Add(1), byName: byName}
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
			"run ze show doctor, clear what it says about the interfaces or VPP, then commit"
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
		"run ze show interface scan, correct the failure that it reports, then commit"
}

// report makes the findings on the report bus those of d: it logs and raises each new one
// once, and clears each that no longer holds. Passes report after they released reconcileMu,
// so a binding that is older than the last reported one changes nothing. A nil d, of a pass
// that gave the dataplane no tables, changes nothing either. Safe for concurrent use. The
// caller MUST NOT hold reconcileMu.
func (d *deviceDoubts) report() {
	if d == nil {
		return
	}
	deviceFindings.Lock()
	defer deviceFindings.Unlock()
	if d.binding < deviceFindings.binding {
		return
	}
	deviceFindings.binding = d.binding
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
