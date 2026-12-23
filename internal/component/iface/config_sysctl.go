// Design: docs/features/interfaces.md -- Sysctl application for interfaces
// Related: config.go -- parsing, config_apply.go -- reconciliation, config_mirror.go -- mirroring

package iface

import (
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"

	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	"github.com/ze-software/ze/internal/core/report"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
)

const fixIfaceSysctlEmit = "ze show sysctl; ze request reload"

// reportSysctlEmitFailed logs a WARN and raises an error event on the report
// bus when publishing a per-interface sysctl event on the EventBus fails.
func reportSysctlEmitFailed(log *slog.Logger, ifaceName, key, profile, eventType string, err error) {
	subject := ifaceName + " " + eventType
	detail := map[string]any{
		reportSourceIface: ifaceName,
		"event":           eventType,
		reportKeyError:    err.Error(),
	}
	msg := "Interface sysctl event " + eventType + " on " + ifaceName + " could not be published to sysctl: " + err.Error()
	if key != "" {
		subject = ifaceName + " " + key
		detail["key"] = key
		msg = "Interface sysctl setting " + key + " on " + ifaceName + " could not be published to sysctl: " + err.Error()
	}
	if profile != "" {
		detail["profile"] = profile
	}
	log.Warn("iface: sysctl update could not be published to the sysctl plugin; the kernel tunable may remain at its previous value",
		"iface", ifaceName, "key", key, "profile", profile, "event", eventType, "err", err,
		"fix", fixIfaceSysctlEmit, "code", codeDoctorIfaceSysctlEmit)
	report.RaiseErrorFix(reportSourceIface, codeDoctorIfaceSysctlEmit, subject,
		report.FitMessage(msg), fixIfaceSysctlEmit, detail)
}

// sysctlDefault is the payload of a (sysctl, default) event: the value that a source asks for.
type sysctlDefault struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Source string `json:"source"`
}

// leafSysctlSource names the defaults that come from the leaves of the units on one device. The
// device is in it, so clearing them touches no default of another one.
func leafSysctlSource(osName string) string { return componentNameInterface + ":" + osName }

// unitsByDevice returns the enabled units of cfg by the device they configure. Units with no
// vlan-id share one. Those are in the order of their names, because the parsed config has none,
// and the last one wins on a kernel value that two of them set.
func unitsByDevice(cfg *ifaceConfig, devices map[string]string) map[string][]unitEntry {
	units := make(map[string][]unitEntry)
	forEachAppliedUnit(cfg, devices, func(device string, u *unitEntry) {
		name := unitOSName(device, u)
		units[name] = append(units[name], *u)
	})
	for _, list := range units {
		slices.SortFunc(list, func(a, b unitEntry) int { return strings.Compare(a.Label, b.Label) })
	}
	return units
}

// applyUnitSysctls brings the sysctl defaults of every device from those of previous to those of
// units, which are both from unitsByDevice. A device that only previous has gives its values back.
func applyUnitSysctls(units, previous map[string][]unitEntry) {
	devices := maps.Clone(previous)
	maps.Copy(devices, units)
	for _, device := range slices.Sorted(maps.Keys(devices)) {
		applyDeviceSysctls(device, units[device], previous[device])
	}
}

// applyDeviceSysctls does it for one device. A leaf of a unit wins over a profile, and only the
// winner is sent: Linux acts on each write, so a value in between can stop the forwarding of the
// device. A value that neither asks for any more goes back to the one from before Ze.
func applyDeviceSysctls(osName string, units, previous []unitEntry) {
	leaves, profiles := leafDefaults(osName, units), profilesOf(units)
	if len(profiles)+len(profilesOf(previous)) > 0 {
		applySysctlProfiles(osName, profiles, leaves...)
	}
	for _, before := range leafDefaults(osName, previous) {
		if !slices.ContainsFunc(leaves, func(leaf sysctlDefault) bool { return leaf.Key == before.Key }) {
			clearLeafDefaults(osName, leaves)
			break
		}
	}
	applySysctl(osName, units...)
}

func profilesOf(units []unitEntry) []string {
	var profiles []string
	for i := range units {
		profiles = append(profiles, units[i].SysctlProfiles...)
	}
	return profiles
}

// clearLeafDefaults withdraws every default from the leaves of a device. next holds those that the
// caller MUST send after it: the kernel keeps their value until then.
func clearLeafDefaults(osName string, next []sysctlDefault) {
	eb := GetEventBus()
	if eb == nil {
		return
	}
	keys := make([]string, 0, len(next))
	for _, leaf := range next {
		keys = append(keys, leaf.Key)
	}
	payload, _ := json.Marshal(struct {
		Source string   `json:"source"`
		Next   []string `json:"next,omitempty"`
	}{Source: leafSysctlSource(osName), Next: keys})
	if _, err := eb.Emit(sysctlevents.Namespace, sysctlevents.EventClearSourceDefaults, string(payload)); err != nil {
		reportSysctlEmitFailed(loggerPtr.Load(), osName, "", "", sysctlevents.EventClearSourceDefaults, err)
	}
}

// applySysctl emits the sysctl defaults of the leaves of the units on one device on the EventBus.
// The sysctl plugin receives these and writes them to the kernel.
func applySysctl(osName string, units ...unitEntry) {
	eb := GetEventBus()
	if eb == nil {
		return
	}
	for _, leaf := range leafDefaults(osName, units) {
		payload, _ := json.Marshal(leaf)
		if _, err := eb.Emit(sysctlevents.Namespace, sysctlevents.EventDefault, string(payload)); err != nil {
			reportSysctlEmitFailed(loggerPtr.Load(), osName, leaf.Key, "", sysctlevents.EventDefault, err)
		}
	}
}

// leafDefaults returns one default for each kernel value that a leaf of units sets. A leaf that is
// not configured (nil) gives none, and the last unit wins.
func leafDefaults(osName string, units []unitEntry) []sysctlDefault {
	var defaults []sysctlDefault
	set := func(key, value string) {
		for i := range defaults {
			if defaults[i].Key == key {
				defaults[i].Value = value
				return
			}
		}
		defaults = append(defaults, sysctlDefault{Key: key, Value: value, Source: leafSysctlSource(osName)})
	}
	for i := range units {
		u := &units[i]
		if s := u.IPv4; s != nil {
			if s.Forwarding != nil {
				set("net.ipv4.conf."+osName+".forwarding", sysctlBool(*s.Forwarding))
			}
			if s.ArpFilter != nil {
				set("net.ipv4.conf."+osName+".arp_filter", sysctlBool(*s.ArpFilter))
			}
			if s.ArpAccept != nil {
				set("net.ipv4.conf."+osName+".arp_accept", sysctlBool(*s.ArpAccept))
			}
			if s.ProxyARP != nil {
				set("net.ipv4.conf."+osName+".proxy_arp", sysctlBool(*s.ProxyARP))
			}
			if s.ArpAnnounce != nil {
				set("net.ipv4.conf."+osName+".arp_announce", strconv.Itoa(*s.ArpAnnounce))
			}
			if s.ArpIgnore != nil {
				set("net.ipv4.conf."+osName+".arp_ignore", strconv.Itoa(*s.ArpIgnore))
			}
			// The rp_filter sysctl judges what the Linux kernel forwards. A
			// backend with its own dataplane enforces the same leaf through
			// Backend.ReplaceIPv4RPF (rpf4.go, desiredIPv4RPF).
			if s.RPFCheck != nil {
				set("net.ipv4.conf."+osName+".rp_filter", strconv.Itoa(s.RPFCheck.rpfSysctlValue()))
			}
		}
		if u.MPLSEnable != nil {
			// RFC 3031: enabling MPLS label input on the interface. The global
			// net.mpls.platform_labels sysctl (label table size) is managed
			// separately via the sysctl config/known keys. A backend with its own
			// dataplane enforces the same leaf through Backend.ReplaceMPLSInput
			// (mplsinput.go, desiredMPLSInput).
			set("net.mpls.conf."+osName+".input", sysctlBool(*u.MPLSEnable))
		}
		if s := u.IPv6; s != nil {
			if s.Autoconf != nil {
				set("net.ipv6.conf."+osName+".autoconf", sysctlBool(*s.Autoconf))
			}
			if s.AcceptRA != nil {
				set("net.ipv6.conf."+osName+".accept_ra", strconv.Itoa(*s.AcceptRA))
			}
			if s.Forwarding != nil {
				set("net.ipv6.conf."+osName+".forwarding", sysctlBool(*s.Forwarding))
			}
			// IPv6 rpf-check has no sysctl (Linux limitation LL-IPV6-NO-RP-FILTER). It is
			// enforced by Backend.ReplaceIPv6RPF (rpf6.go, desiredIPv6RPF).
		}
	}
	return defaults
}

// sourceIPv6Forwarding names the sysctl default the interface component holds
// on net.ipv6.conf.all.forwarding. It is apart from leafSysctlSource so
// clearing it touches no per-device default.
const sourceIPv6Forwarding = "interface-ipv6-forwarding"

// forwardsIPv6 reports whether the unit sets ipv6 forwarding true.
func (u *unitEntry) forwardsIPv6() bool {
	if u.IPv6 == nil {
		return false
	}
	if u.IPv6.Forwarding == nil {
		return false
	}
	return *u.IPv6.Forwarding
}

// applyIPv6ForwardingSwitch holds net.ipv6.conf.all.forwarding at 1 while a
// unit forwards IPv6, and withdraws that default when none does. Linux
// forwards an IPv6 packet only while all.forwarding is 1, or while the ingress
// device's force_forwarding is 1 (net/ipv6/ip6_output.c ip6_forward): the
// per-device forwarding applySysctl writes decides only the host or router
// role, so on its own it routes nothing. The kernel copies the global value
// into every device; the sysctl store then writes back each unit's own
// forwarding leaf (store.write in internal/component/sysctl/sysctl.go), and
// withdrawing hands the key back to another source that still claims it, or
// to its value before Ze.
func applyIPv6ForwardingSwitch(on bool) {
	eb := GetEventBus()
	if eb == nil {
		return
	}
	log := loggerPtr.Load()

	if !on {
		payload, _ := json.Marshal(struct {
			Source string `json:"source"`
		}{Source: sourceIPv6Forwarding})
		if _, err := eb.Emit(sysctlevents.Namespace, sysctlevents.EventClearSourceDefaults, string(payload)); err != nil {
			log.Warn("iface: cannot withdraw the IPv6 forwarding switch; inspect with ze show sysctl", "err", err)
		}
		return
	}
	payload, _ := json.Marshal(struct {
		Key    string `json:"key"`
		Value  string `json:"value"`
		Source string `json:"source"`
	}{Key: "net.ipv6.conf.all.forwarding", Value: "1", Source: sourceIPv6Forwarding})
	if _, err := eb.Emit(sysctlevents.Namespace, sysctlevents.EventDefault, string(payload)); err != nil {
		log.Warn("iface: cannot turn the IPv6 forwarding switch on; units with ipv6 forwarding true do not route", "err", err)
	}
}

// applySysctlProfiles resolves named profiles and emits their settings as
// sysctl defaults via EventBus. Emits clear-profile-defaults first to remove
// stale keys from a previous config cycle, then emits one setting for each
// kernel value: the last profile wins on key overlap. The clear event names the
// keys that come next, because their value from before Ze in between can stop the
// forwarding of the interface. leaves holds what the leaves of the units on this device set. A
// leaf wins over a profile, so the event names its key and the profile's value is not sent: the
// caller MUST send leaves after this call. With no profile, only the clear event goes out.
func applySysctlProfiles(osName string, profiles []string, leaves ...sysctlDefault) {
	eb := GetEventBus()
	if eb == nil {
		return
	}
	log := loggerPtr.Load()

	var next []string // The kernel values that get a setting, in order.
	settings := make(map[string]sysctlDefault)
	var unknown []string
	for _, name := range profiles {
		p, ok := sysctlreg.LookupProfile(name)
		if !ok {
			if !slices.Contains(unknown, name) {
				unknown = append(unknown, name)
			}
			continue
		}
		for _, s := range sysctlreg.ResolveProfileSettings(p.Settings, osName) {
			key := sysctlreg.Canonical(s.Key)
			before, twice := settings[key]
			if !twice {
				next = append(next, key)
			} else if before.Value != s.Value {
				log.Info("iface: a later sysctl profile replaces a setting", "iface", osName, "key", s.Key,
					"value", s.Value, "profile", name, "replaced-value", before.Value, "replaced-source", before.Source)
			}
			settings[key] = sysctlDefault{Key: s.Key, Value: s.Value, Source: "profile:" + name}
		}
	}
	reportUnknownProfiles(log, osName, unknown)

	for _, leaf := range leaves {
		key := sysctlreg.Canonical(leaf.Key)
		replaced, both := settings[key]
		if !both {
			next = append(next, key)
			continue
		}
		if replaced.Value != leaf.Value {
			log.Info("iface: a leaf of the unit replaces a setting of its sysctl profile", "iface", osName,
				"key", leaf.Key, "value", leaf.Value, "replaced-value", replaced.Value, "replaced-source", replaced.Source)
		}
		delete(settings, key)
	}

	// Clear stale profile defaults for this interface before re-emitting.
	clearPayload, _ := json.Marshal(struct {
		Interface string   `json:"interface"`
		Next      []string `json:"next,omitempty"`
	}{Interface: osName, Next: next})
	if _, err := eb.Emit(sysctlevents.Namespace, sysctlevents.EventClearProfileDefaults, string(clearPayload)); err != nil {
		reportSysctlEmitFailed(log, osName, "", "", sysctlevents.EventClearProfileDefaults, err)
	}

	for _, key := range next {
		s, fromProfile := settings[key]
		if !fromProfile {
			continue
		}
		payload, _ := json.Marshal(s)
		if _, err := eb.Emit(sysctlevents.Namespace, sysctlevents.EventDefault, string(payload)); err != nil {
			reportSysctlEmitFailed(log, osName, s.Key, strings.TrimPrefix(s.Source, "profile:"), sysctlevents.EventDefault, err)
		}
	}
}
