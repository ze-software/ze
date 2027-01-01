// Design: docs/architecture/vpp-direct-start.md -- an adopted VPP that lacks a plugin which the configuration enables.
// Related: runningvpp.go -- replaces a VPP that lacks a plugin it must not run without
// Related: startup_requirements.go -- skips the messages of an absent plugin
package vpp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/lcp"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// adoptedVPPSubject is the subject on the report bus of a plugin that an adopted VPP
// lacks. The report of a refused start has the same code and ends on its own.
const adoptedVPPSubject = "adopted-vpp"

// neededPlugin is a plugin without which VPP must not run, and who needs it.
type neededPlugin struct{ plugin, neededBy string }

// neededPlugins answers which of absent the settings cannot do without.
func (s *VPPSettings) neededPlugins(absent []string) []neededPlugin {
	var needed []neededPlugin
	for _, feature := range s.startup {
		if feature.neededBy != "" && slices.Contains(absent, feature.plugin) {
			needed = append(needed, neededPlugin{plugin: feature.plugin, neededBy: feature.neededBy})
		}
	}
	return needed
}

// withoutPlugins answers s without the features of absent, for the questions to a VPP
// that is known to lack them. s is unchanged.
func (s *VPPSettings) withoutPlugins(absent []string) *VPPSettings {
	if len(absent) == 0 {
		return s
	}
	reduced := *s
	reduced.startup = slices.DeleteFunc(slices.Clone(s.startup), func(feature startupFeature) bool {
		return slices.Contains(absent, feature.plugin)
	})
	return &reduced
}

// pluginsNotGiven answers which enabled plugins the VPP of inode was not given. known is
// false when nobody stored a list that can be read.
func (m *VPPManager) pluginsNotGiven(inode uint64) (absent []string, known bool, failure error) {
	if m.startFiles == nil {
		return nil, false, nil
	}
	given, err := m.startFiles.readModules(inode)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			logger().Warn("vpp: cannot read what the running VPP was given, so Ze asks VPP",
				"code", doctorVPPNotCheckedCode, "fix", vppRestartCommand(m.unitName), "error", err)
		}
		return nil, false, nil
	}
	choice, err := startupChoiceOf(m.settings)
	if err != nil {
		return nil, false, err
	}
	return missingFrom(choice.plugins, given.Plugins), true, nil
}

func missingFrom(enabled, given []string) []string {
	var absent []string
	for _, plugin := range enabled {
		if !slices.Contains(given, plugin) {
			absent = append(absent, plugin)
		}
	}
	return absent
}

// pluginsNotAnswering asks the connected VPP for the plugins that features need. A
// plugin is absent when VPP knows none of the messages that a feature uses. Every other
// failure is an error, because it says nothing about the plugin.
func (m *VPPManager) pluginsNotAnswering(ctx context.Context) ([]string, error) {
	generation, err := m.connector.ConnectionGeneration()
	if err != nil {
		return nil, err
	}
	channel, err := m.connector.NewChannel()
	if err != nil {
		return nil, err
	}
	defer channel.Close()
	var absent []string
	for _, question := range m.settings.pluginQuestions() {
		err := channel.CheckCompatiblity(question.messages...)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		current, generationErr := m.connector.ConnectionGeneration()
		if generationErr != nil {
			return nil, errors.Join(generationErr, err)
		}
		if current != generation {
			return nil, errors.Join(errVppGenerationChanged, err)
		}
		if err == nil {
			continue
		}
		unknown, answered := errors.AsType[*api.CompatibilityError](err)
		if !answered {
			return nil, err
		}
		if len(unknown.IncompatibleMessages) == len(question.messages) && !slices.Contains(absent, question.plugin) {
			absent = append(absent, question.plugin)
		}
	}
	return absent, nil
}

// pluginQuestion holds messages that only a VPP with plugin knows.
type pluginQuestion struct {
	plugin   string
	messages []api.Message
}

// pluginQuestions answers what to ask a VPP that nobody can say the plugins of.
func (s *VPPSettings) pluginQuestions() []pluginQuestion {
	var questions []pluginQuestion
	for _, feature := range s.startup {
		if feature.runtime != nil {
			questions = append(questions, pluginQuestion{plugin: feature.plugin, messages: feature.runtime.messages})
		}
	}
	if s.LCP.Enabled {
		// No feature declares this plugin: VPP's own settings enable it.
		questions = append(questions, pluginQuestion{plugin: pluginLinuxCP,
			messages: []api.Message{&lcp.LcpOsiProtoEnable{}, &lcp.LcpOsiProtoEnableReply{}}})
	}
	return questions
}

// reportAbsentPlugins says which enabled plugins the VPP that Ze uses now lacks, or ends
// that report.
func (m *VPPManager) reportAbsentPlugins() {
	absent := m.requirements.absentPlugins()
	if len(absent) == 0 {
		report.ClearWarning(processReportSource, doctorVPPModuleMissingCode, adoptedVPPSubject)
		return
	}
	notice := absentPluginsNotice(absent, m.unitName)
	report.RaiseWarningFix(processReportSource, doctorVPPModuleMissingCode, adoptedVPPSubject,
		report.FitMessage(notice.Message+": "+notice.Why), notice.Fix)
	logger().Warn("vpp: VPP runs without a plugin that the configuration enables", "code", doctorVPPModuleMissingCode,
		"problem", notice.Message, "why", notice.Why, "fix", notice.Fix)
}

func absentPluginsNotice(absent []string, unit string) *bundleRefusalError {
	return &bundleRefusalError{
		Code:    doctorVPPModuleMissingCode,
		Message: "VPP runs without " + joinNames(absent) + ", which the configuration enables",
		Why:     "VPP loads a plugin only when it starts, and this VPP was started before. The setting takes effect at the next restart of VPP, which stops its traffic until VPP is back",
		Fix:     vppRestartCommand(unit),
	}
}

// publishLCP tells the interface backend whether the VPP in use takes LCP commands.
func (m *VPPManager) publishLCP() {
	off := m.settings.LCP.Enabled && slices.Contains(m.requirements.absentPlugins(), pluginLinuxCP)
	if off == m.lcpOff {
		return
	}
	settings := m.settings.LCP
	settings.Enabled = !off
	setActiveLCPSettings(settings, true)
	m.lcpOff = off
}

// absentPluginFindings is the report of reportAbsentPlugins for ze doctor in a process
// of its own. The daemon wrote the enabled plugins into startup.conf when it started.
func absentPluginFindings(files vppStartFiles) []diagnostic.Diagnostic {
	record, err := readStartRecord(files.path(vppStartRecordFile))
	// refuse-by-default: guards checkVPPBundle -- without a record there is no running VPP to compare, and storedStartFindings reports one that cannot be read
	if err != nil {
		return nil
	}
	inode, err := pidfdInodeFn(record.PID)
	// refuse-by-default: guards checkVPPBundle -- a VPP that runs no more lacks nothing
	if err != nil {
		return nil
	}
	if inode != record.PidfdInode {
		return nil
	}
	given, err := files.readModules(inode)
	// refuse-by-default: guards checkVPPBundle -- a VPP without a list is reported as not checked
	if err != nil {
		return nil
	}
	text, err := os.ReadFile(filepath.Clean(files.path(vppStartupConfFile)))
	// refuse-by-default: guards checkVPPBundle -- nextStartRefusal reports a startup.conf that cannot be read
	if err != nil {
		return nil
	}
	choice, err := parseStartupChoice(string(text))
	// refuse-by-default: guards checkVPPBundle -- nextStartRefusal reports a startup.conf that cannot be parsed
	if err != nil {
		return nil
	}
	absent := missingFrom(choice.plugins, given.Plugins)
	if len(absent) == 0 {
		return nil
	}
	finding := refusalDiagnostic(absentPluginsNotice(absent, ""))
	finding.Severity = diagnostic.SeverityWarning
	return []diagnostic.Diagnostic{finding}
}
