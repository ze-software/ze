// Design: docs/architecture/doctor-and-health-checks.md -- event codes.
// Related: early_stage1.go -- EarlyDeclaration, the outcome of each plugin boot ran before the full parse.
// Related: doctor_codes.go -- stage1EventCodes, which declares the two codes these findings carry.
// Related: stage1_schema.go -- doctor-plugin-schema-changed, the third schema code.
// Related: ../server/last_stop.go -- the record a refused start leaves for the next ze doctor.
// Related: ../../../../cmd/ze/hub/main.go -- boot calls these between the early Stage 1 and the full parse.

package stage1

import (
	"errors"

	"github.com/ze-software/ze/internal/component/config/yang"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// schemaJoinSubject names the join of the declared modules in an event that no
// one plugin owns: a refused module can clash with the module of another
// plugin, so the refusal can name two.
const schemaJoinSubject = "external-plugin-schema"

// schemalessWhy says what follows from a declaration that carries no YANG
// module, for the operator who wrote a config section meant for that plugin.
const schemalessWhy = "an external plugin brings its config section to ze as a YANG module in its declaration; " +
	"with none declared, ze holds no section of this plugin, and a section written for it is refused as an unknown keyword"

// commandsOnlyWhy says what follows from a declaration whose modules add only
// commands and rpcs, for the operator who wrote a config section meant for
// that plugin.
const commandsOnlyWhy = "an external plugin brings its config section to ze as a YANG module whose name ends in -conf, " +
	"or that augments a config node, in its declaration; with none such declared, ze holds no section of this plugin, " +
	"and a section written for it is refused as an unknown keyword"

// SchemalessRefusal answers the operator error boot adds, beside the refusal
// of a name no schema defines, for a declared external plugin that sent its
// declaration with no YANG module: the plugin, what follows, and the command
// that shows what the program declares.
//
// The caller MUST add it only beside a refusal config.RefusesUnknownNode holds
// for: a plugin that declares no module is no problem by itself.
//
// A plugin whose modules the process published, and that is named here, brought
// modules that add only commands and rpcs (DeclaresConfig): the problem then
// names those modules, so it never says that the plugin declared none.
func SchemalessRefusal(cfg plugin.PluginConfig) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("external plugin ").Quoted(cfg.Name)
	var modules []string
	published, _ := yang.PublishedExternalModules()
	for _, module := range published {
		if module.Plugin == cfg.Name {
			modules = append(modules, module.Module)
		}
	}
	if len(modules) == 0 {
		problem.Str(" declared no YANG module, so it defines no config section")
		return opererr.New(problem.String(), schemalessWhy, conformanceFix(cfg))
	}
	problem.Str(" declared YANG modules that define commands and no config (")
	for index, module := range modules {
		if index > 0 {
			problem.Str(", ")
		}
		problem.Quoted(module)
	}
	problem.Str("), so it defines no config section")
	return opererr.New(problem.String(), commandsOnlyWhy, conformanceFix(cfg))
}

// ReportUndeclaredSchema logs and raises doctor-plugin-schema-undeclared about
// the declared external plugin named name: ze holds no config schema of it,
// and refusal says why and names the command that fixes it (the Err of the
// plugin's EarlyDeclaration, or SchemalessRefusal).
//
// The warning is never cleared: the schema ze holds changes only when ze
// restarts, and a restarted process holds an empty report bus.
func ReportUndeclaredSchema(name string, refusal error) {
	message, fix := RefusalParts(refusal, fixShowWarnings)
	logger().Warn("external plugin gave ze no config schema", "plugin", name, "error", refusal,
		"fix", fix, "code", CodeDoctorPluginSchemaUndeclared)
	report.RaiseWarningFix(stage1EventSource, CodeDoctorPluginSchemaUndeclared, fitSubject(name),
		report.FitMessage(message), busFix(fix, fixShowWarnings))
}

// ReportRefusedSchema logs and raises doctor-plugin-schema-refused: the join
// of the modules the declared external plugins brought refused one, and
// refusal names the plugin, the module, the cause and the fix. The caller MUST
// end the start after it: ze does not run with a module it refused.
func ReportRefusedSchema(refusal error) {
	message, fix := RefusalParts(refusal, fixShowErrors)
	logger().Error("external plugin YANG module refused, ze does not start", "error", refusal,
		"fix", fix, "code", CodeDoctorPluginSchemaRefused)
	report.RaiseErrorFix(stage1EventSource, CodeDoctorPluginSchemaRefused, schemaJoinSubject,
		report.FitMessage(message), busFix(fix, fixShowErrors))
}

// RefusalParts answers the one-line message and the fix of refusal for an
// event or last-stop record: the problem and why of the operator error its
// chain carries, with that error's fix, and the error's own text with fallback
// when the chain carries none.
func RefusalParts(refusal error, fallback string) (message, fix string) {
	operator, ok := errors.AsType[*opererr.Error](refusal)
	if !ok {
		return refusal.Error(), fallback
	}
	var text textbuf.Buffer
	text.Str(operator.Problem()).Str(". ").Str(operator.Why())
	return text.String(), operator.Fix()
}
