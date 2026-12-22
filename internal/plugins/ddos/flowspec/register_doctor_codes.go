// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/plugins/ddos/flowspec.

package flowspec

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorDDoSFlowspecOrphanAnnouncement = "doctor-ddos-flowspec-orphan-announcement"
	codeDoctorDDoSFlowspecNoDetector         = "doctor-ddos-flowspec-no-detector"
	codeDoctorDDoSFlowspecNoFlowData         = "doctor-ddos-flowspec-no-flow-data"
	codeDoctorDDoSFlowspecFallbackNoVictim   = "doctor-ddos-flowspec-fallback-no-victim"
)

// exampleDoctorJSON is the command that prints every finding of ze doctor.
const exampleDoctorJSON = "ze doctor '|' json"

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeDoctorDDoSFlowspecOrphanAnnouncement,
		Title:       "A DDoS FlowSpec rule may still be at the BGP peers with no responder to withdraw it",
		Description: "ddos-flowspec records each FlowSpec rule it announces in its runtime state key meta/ddos-flowspec/announcement and removes the record when the rule is withdrawn. A record that no running responder holds as its live announcement means one of three things. No withdrawal of the rule was sent at all: the plugin or the daemon stopped, or was killed, with the rule announced, or the ddos flowspec section was removed while the plugin was not running. A withdrawal was sent and is not known to have reached the BGP peers, because the BGP engine did not take it, refused to send it, or its answer did not come back, on the way out, at start, or when the section was removed. Or the BGP engine sent the withdrawal and the plugin could not remove the record after it. Until the rule is withdrawn, every BGP peer that took it may still discard or rate-limit traffic to the victim prefix. The plugin withdraws a recorded rule and removes its record each time it starts; a second withdrawal of a rule the peers no longer hold changes nothing. To withdraw it now, send the withdrawal the report prints, then remove the record with ze data rm meta/ddos-flowspec/announcement, which works while ze runs. Keep that order: a record removed before its rule is withdrawn leaves the rule at the peers with no trace in the store and no report to find it. ze refuses the removal while a ddos-flowspec plugin runs, because that plugin manages the record: then run ze request plugin restart ddos-flowspec, whose start withdraws the recorded rule and removes the record. A record that cannot be decoded is reported as corrupt and never sent: check the peers for a FlowSpec rule ze announced, withdraw it, then remove the record; while a ddos-flowspec plugin runs, its next announcement replaces the record.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-ddos-flowspec-orphan-announcement"},
	},
	{
		Code:        codeDoctorDDoSFlowspecNoDetector,
		Title:       "The DDoS FlowSpec responder has no detector to act on",
		Description: "`ddos flowspec response-level` is enforce and `ddos detect enabled` is not true. The responder announces a rule only when it hears of an attack, and the detector on the same router reports attacks to it. The detector of another router does not reach it. So no rule is announced. The finding's fix turns the detector on with `set ddos detect enabled true`, and adds the commands for the sources its rules are built from when they are not enabled. On VPP (`interface backend vpp`) no flow record exists to build a rule from. A ze built without both `flow-export` and `traffic usage` refuses to turn the detector on, and one built without `flow-export` can announce the `blackhole-fallback` rule only. Where no rule can be announced, the fix removes the responder with `delete ddos flowspec`. The warning does not apply if another plugin on this router publishes the attack events. With `response-level alert`, the default, the responder announces nothing in any case, and this finding is not reported.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-ddos-flowspec-no-detector"},
	},
	{
		Code:        codeDoctorDDoSFlowspecNoFlowData,
		Title:       "The DDoS FlowSpec responder has no flow data to build a rule from",
		Description: "ddos flowspec and ddos detect are configured, and the detector gets no flow record. The FlowSpec responder announces a rule only once an attack is characterized, and the detector characterizes an attack from the flows that `flow-export conntrack` records. `traffic usage` names the victim address and records no flow, so it does not replace flow-export. With `ddos flowspec response-level alert`, the default, the responder announces no rule in any case, and without flow data it does not log the rule it would announce either. With `response-level enforce`, no rule is announced without flow data, with one exception: `ddos flowspec blackhole-fallback` answers a critical attack at once with a coarse rule, when `traffic usage` counts addresses (`track-ip`) on a listed interface and so names the victim. Feed the responder with `set flow-export conntrack enabled true`, and keep `ddos detect characterize-enable` true. No collector is needed. To announce rules, also run `set ddos flowspec response-level enforce`. On VPP (`interface backend vpp`) Ze has no source of flow records, because both sources read the Linux kernel: remove the responder there with `delete ddos flowspec`. A ze built without `flow-export` cannot record the flow data, and no command adds it. When `blackhole-fallback` is wanted and has no victim, the fix is then what makes `traffic usage` name one. In every other case the finding names the missing build tag, and the fix removes the responder.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-ddos-flowspec-no-flow-data"},
	},
	{
		Code:        codeDoctorDDoSFlowspecFallbackNoVictim,
		Title:       "The DDoS FlowSpec blackhole-fallback rule can never be announced",
		Description: "`ddos flowspec blackhole-fallback` is true with `response-level enforce`, and nothing names the victim of an attack early enough for it. The fallback answers a critical attack at once with a coarse rule, before the detector reads the flow records of the attack. Only `traffic usage` with `track-ip` true on a listed interface that is not disabled names the victim by then, and ze never announces a rule with no victim. `flow-export conntrack` still feeds the rules built after the attack is characterized, so those are announced. The finding's fix gives the `traffic usage` commands when an interface is listed under `traffic usage interfaces`. With none listed, list the interface to watch, commit, and run `ze doctor` again: `ze show interface` shows the names. A ze built without `traffic usage` cannot feed the fallback, and the finding names the missing build tag. To do without the fallback, run `set ddos flowspec blackhole-fallback false`.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-ddos-flowspec-fallback-no-victim"},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: flowspec: doctor code registration refused: " + err.Error())
		}
	}
}
