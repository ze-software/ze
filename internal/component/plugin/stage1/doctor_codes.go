// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/plugin/stage1.
// Related: register.go -- registers these codes and their report-bus event codes in init().

package stage1

import (
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
)

const (
	// CodeDoctorPluginSchemaChanged is the doctor diagnostic code "doctor-plugin-schema-changed".
	CodeDoctorPluginSchemaChanged = "doctor-plugin-schema-changed"
	// CodeDoctorPluginSchemaUndeclared is the doctor diagnostic code "doctor-plugin-schema-undeclared".
	CodeDoctorPluginSchemaUndeclared = "doctor-plugin-schema-undeclared"
	// CodeDoctorPluginSchemaRefused is the doctor diagnostic code "doctor-plugin-schema-refused".
	CodeDoctorPluginSchemaRefused = "doctor-plugin-schema-refused"

	// stage1EventSource preserves the plugin-server report-bus source name.
	stage1EventSource = "plugin-server"
	fixShowErrors     = "ze show errors"
	fixShowWarnings   = "ze show warnings"
	exampleShowDoctor = "ze show doctor"
	restartDaemonFix  = "restart ze"
	subjectCutMark    = "..."
)

// logger emits Stage 1 validation logs under the plugin.server log subsystem.
var logger = slogutil.LazyLogger("plugin.server")

// stage1DoctorDiagnosticCodes is the explanation metadata for the schema doctor
// codes owned by this package.
var stage1DoctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  CodeDoctorPluginSchemaChanged,
		Title: "Restarted plugin declared other YANG modules",
		Description: "ze reads the YANG modules of an external plugin (its config, command and rpc modules) once, when ze starts, joins them to the schema of the whole configuration and to the command tree, and every reader of the configuration and of the commands keeps them. " +
			"This plugin was started again while ze ran, after it ended or by `request plugin restart`, and its new declaration carries other modules: another module text, name or namespace, a module where it declared none, or none where it declared one. " +
			"ze refused the plugin at its first startup stage and does not run it. The running configuration, the modules ze holds and every other plugin are unchanged. " +
			"The warning says what differs. Restart ze to load the new modules, or put back the program that declares the modules ze started with and restart the plugin.",
		Examples: []string{exampleShowDoctor, fixShowWarnings, "ze show diagnostic doctor-plugin-schema-changed"},
	},
	{
		Code:  CodeDoctorPluginSchemaUndeclared,
		Title: "External plugin gave ze no config schema",
		Description: "At start ze runs each external plugin the configuration declares before it parses the whole configuration, and reads the plugin's config schema (its YANG module) from the plugin's declaration. " +
			"ze holds no schema of this plugin: its program could not be started, it sent no declaration within its bound, its connection ended first, or its declaration carries no YANG module. " +
			"A configuration section that only this plugin's schema defines is then an unknown keyword, and ze refuses to start with it; the refusal names this code beside the unknown keyword, and `ze doctor` reports the plugin from the record that refusal leaves, until ze next starts cleanly. " +
			"A configuration with no such section starts, the plugin that sent no declaration does not run, and the warning stays until ze restarts. " +
			"The fix is the conformance check of the plugin's run line, which starts the program the way ze does and shows what its declaration lacks. Correct the program or the run line, then restart ze.",
		Examples:     []string{exampleShowDoctor, fixShowWarnings, "ze show diagnostic doctor-plugin-schema-undeclared"},
		RelatedCodes: []string{diagnostic.CodeDoctorPluginStopped, CodeDoctorPluginSchemaRefused},
	},
	{
		Code:  CodeDoctorPluginSchemaRefused,
		Title: "External plugin's YANG module refused at start",
		Description: "At start ze joins the YANG modules each external plugin declares (its config, command and rpc modules) to the modules compiled into ze, before it parses the configuration. " +
			"ze refused a module: it does not compile, its name or namespace is held by another module, it defines a top-level node another module already defines, " +
			"it names a validator or a reference source ze does not hold, the name or namespace the plugin declared is not the one in the text, " +
			"it declares a command path or a wire method another module declares, a ze:rpc names an rpc no module defines, " +
			"or it declares definitions ze reads nowhere (config outside a -conf module, commands outside a -cmd module, a typedef no module imports). " +
			"ze does not start with a module it refused: the refusal ends the start, on the terminal and in the log, and names the plugin, the module, the cause and the command that shows it. " +
			"No daemon runs afterwards. ze records the refusal before it exits, and `ze doctor` reports it from that record, with the time, until ze next starts cleanly. Correct the plugin's module, then start ze again.",
		Examples:     []string{"ze doctor", "ze show diagnostic doctor-plugin-schema-refused", "ze show plugin conformance run './my-plugin'"},
		RelatedCodes: []string{CodeDoctorPluginSchemaUndeclared, CodeDoctorPluginSchemaChanged, diagnostic.CodeDoctorBuildRegistrationUnheld},
	},
}

// stage1EventCodes are the report-bus event codes this package raises.
var stage1EventCodes = []diagnostic.EventCode{
	{Code: CodeDoctorPluginSchemaChanged},
	{Code: CodeDoctorPluginSchemaUndeclared},
	{Code: CodeDoctorPluginSchemaRefused},
}

func registerDoctorCodes() {
	for _, meta := range stage1DoctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: stage1: doctor code registration refused: " + err.Error())
		}
	}
	for _, event := range stage1EventCodes {
		if err := diagnostic.RegisterEventCode(event); err != nil {
			panic("BUG: stage1: event code registration refused: " + err.Error())
		}
	}
}

// fitSubject answers subject cut to the longest subject the report bus accepts,
// at a UTF-8 rune boundary and ending in subjectCutMark when it was cut.
func fitSubject(subject string) string {
	if len(subject) <= report.SubjectMax {
		return subject
	}
	cut := report.SubjectMax - len(subjectCutMark)
	for cut > 0 && !utf8.RuneStart(subject[cut]) {
		cut--
	}
	return subject[:cut] + subjectCutMark
}

// busFix answers fix when the report bus can carry it, and fallback otherwise.
func busFix(fix, fallback string) string {
	if len(fix) <= report.FixMax {
		return fix
	}
	return fallback
}
