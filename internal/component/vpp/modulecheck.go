// Design: docs/architecture/vpp-direct-start.md -- what VPP loaded is asked once for each start, before Ze uses it.
// Overview: startup_cli.go -- runManagedStartupSteps runs the check before every other step
// Related: startfiles.go -- start-modules and start-check
package vpp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppShowPlugins       = "show plugins"
	vppShowCryptoEngines = "show crypto engines"
	vppShowDrivers       = "show device drivers"
	vppShowLogging       = "show logging"

	// engineInitFailed follows the name of an engine in the log line that VPP
	// v26.06 writes when the engine refuses to start (src/vnet/crypto/crypto.c).
	engineInitFailed = " crypto engine init failed"

	moduleMissingFix = "ze show diagnostic " + doctorVPPModuleMissingCode
	// startCheckSubject is the subject on the report bus of a start that failed
	// under doctor-vpp-process.
	startCheckSubject = "start-check"

	moduleAnswerTimeout = 10 * time.Second
)

// unusableVPPError says that the VPP which just answered is not going to be used,
// and has to be stopped. No daemon has programmed it.
type unusableVPPError struct{ refusal *bundleRefusalError }

func (e *unusableVPPError) Error() string { return e.refusal.Error() }
func (e *unusableVPPError) Unwrap() error { return e.refusal }

// errVPPConnectionLost says that a command got no answer because the connection to VPP
// is gone. That says nothing about what VPP loaded.
var errVPPConnectionLost = errors.New("the connection to VPP was lost")

// askVPP sends one command to VPP's command line and answers its text.
type askVPP func(ctx context.Context, command string) (string, error)

// settleModuleCheck decides whether Ze may use the VPP of owned, and stores the
// answer before it acts on it. VPP loads its plugins, crypto engines and drivers
// only while it starts, so one check holds for the life of the process, and an
// adopted VPP with a stored result is asked nothing.
//
// An *unusableVPPError means that the caller MUST stop this VPP. Any other error
// leaves it running: the daemon ends, and the next one finds what it needs.
func (m *VPPManager) settleModuleCheck(ctx context.Context, owned managedConnection) error {
	files, inode := *m.startFiles, owned.physical.inode
	// Without systemd Ze started this VPP itself just now, so no daemon stored a
	// result for it, and nothing forwards through it.
	started := m.unitName == ""
	if !started {
		stored, err := files.readCheck(inode)
		if err == nil {
			return m.adoptCheckedVPP(files, stored)
		}
		if !errors.Is(err, os.ErrNotExist) {
			return m.settleWithoutRecord(files, inode, started, err)
		}
	}
	asked, err := files.readModules(inode)
	if err != nil {
		return m.settleWithoutRecord(files, inode, started, err)
	}

	check, err := checkVPPModules(ctx, asked, m.askConnectedVPP(owned))
	if errors.Is(err, errVPPConnectionLost) {
		// Nothing is stored: this VPP was not refused, and its start failed.
		return &unusableVPPError{refusal: &bundleRefusalError{
			Code:    codeDoctorVPPProcess,
			Message: "VPP is not used: Ze lost its connection while it asked what VPP loaded",
			Fix:     processReportFix,
			Cause:   err,
		}}
	}
	if err != nil {
		return err
	}
	check.PidfdInode = inode
	if err := files.writeCheck(check); err != nil {
		return &unusableVPPError{refusal: &bundleRefusalError{
			Code:    codeDoctorVPPProcess,
			Message: "VPP is not used: Ze cannot store the result of its check",
			Fix:     "df -h " + files.dir,
			Cause:   err,
		}}
	}
	if check.Verdict == startVerdictRefused {
		return m.refuseCheckedVPP(files, check)
	}
	m.acceptVPP(files, check)
	return nil
}

// adoptCheckedVPP follows the result that an earlier daemon stored.
func (m *VPPManager) adoptCheckedVPP(files vppStartFiles, stored startCheck) error {
	switch stored.Verdict {
	case startVerdictRefused:
		return m.refuseCheckedVPP(files, stored)
	case startVerdictNotChecked:
		m.warnUncheckedVPP(files, nil)
		return nil
	case startVerdictUsable:
		m.acceptVPP(files, stored)
		return nil
	}
	panic("BUG: vpp: readCheck answered the verdict " + string(stored.Verdict))
}

// settleWithoutRecord decides about a VPP of which nobody can say what it was
// given. One that Ze started just now is stopped. One that ran before stays,
// because it may be forwarding, and "not checked" is stored for it. A failure of
// that write stops nothing: the warning names it.
func (m *VPPManager) settleWithoutRecord(files vppStartFiles, inode uint64, started bool, cause error) error {
	if started {
		return &unusableVPPError{refusal: &bundleRefusalError{
			Code:    codeDoctorVPPProcess,
			Message: "VPP is not used: Ze cannot read what it gave this VPP to load",
			Fix:     "df -h " + files.dir,
			Cause:   cause,
		}}
	}
	logger().Info("vpp: no usable record of what the running VPP was given", "error", cause)
	stored := files.writeCheck(startCheck{PidfdInode: inode, Verdict: startVerdictNotChecked})
	m.warnUncheckedVPP(files, stored)
	return nil
}

func (m *VPPManager) refuseCheckedVPP(files vppStartFiles, check startCheck) error {
	refusal := check.Refusal.asError()
	if err := files.writeRefusal(refusal); err != nil {
		logger().Warn("vpp: ze doctor cannot see why VPP was refused",
			"code", doctorVPPModuleMissingCode, "fix", "df -h "+files.dir, "error", err)
	}
	return &unusableVPPError{refusal: refusal}
}

func (m *VPPManager) acceptVPP(files vppStartFiles, check startCheck) {
	for _, engine := range check.Warnings {
		logger().Warn("vpp: a crypto engine refused this CPU, and VPP is used without it",
			"code", doctorVPPModuleMissingCode, "engine", engine.Engine, "reason", engine.Reason, "fix", moduleMissingFix)
	}
	report.ClearWarning(processReportSource, doctorVPPNotCheckedCode, componentVPP)
	m.endStartRefusal(files)
}

// warnUncheckedVPP reports a VPP that is used without a check. storeErr is why the
// result could not be stored, or nil.
func (m *VPPManager) warnUncheckedVPP(files vppStartFiles, storeErr error) {
	m.endStartRefusal(files)
	notice := notCheckedNotice(m.unitName, storeErr)
	report.RaiseWarningFix(processReportSource, doctorVPPNotCheckedCode, componentVPP,
		report.FitMessage(notice.Message+": "+notice.Why), notice.Fix)
	logger().Warn("vpp: VPP was not checked and stays in use",
		"code", doctorVPPNotCheckedCode, "problem", notice.Message, "why", notice.Why, "fix", notice.Fix)
}

// notCheckedNotice says that a running VPP was not checked. An empty unit is
// looked up, for ze doctor in its own process.
func notCheckedNotice(unit string, storeErr error) *bundleRefusalError {
	if unit == "" {
		resolved, err := resolveVPPUnitName()
		if err == nil {
			unit = resolved
		}
	}
	notice := &bundleRefusalError{
		Code:    doctorVPPNotCheckedCode,
		Message: "VPP was not checked: Ze cannot tell which plugins, crypto engines and drivers it was given",
		Why:     "Ze keeps this VPP, because it may be forwarding. A restart of VPP checks it, and stops its traffic until VPP is back",
		Fix:     "sudo systemctl restart " + unit,
	}
	if unit == "" {
		notice.Fix = "sudo systemctl restart 'ze-vpp@*.service'"
	}
	if storeErr != nil {
		notice.Why += ". Ze could not store this either, so ze doctor does not show it: " + storeErr.Error()
	}
	return notice
}

// endStartRefusal ends the report of an earlier refused start, once a VPP is in
// use.
func (m *VPPManager) endStartRefusal(files vppStartFiles) {
	if err := files.remove(vppStartRefusalFile); err != nil {
		logger().Warn("vpp: ze doctor goes on to show a refused start that is over",
			"code", codeDoctorVPPProcess, "fix", "sudo rm "+files.path(vppStartRefusalFile), "error", err)
	}
	clearStartRefusalReports()
	m.loggedRefusal = ""
}

// forgetVPPStart deletes what Ze stored about the last start of VPP, and ends its
// reports, when the configuration disables VPP.
func forgetVPPStart(files vppStartFiles) {
	if err := files.remove(vppStartRefusalFile, vppStartModulesFile, vppStartCheckFile); err != nil {
		logger().Warn("vpp: cannot remove the records of the last start of VPP",
			"code", codeDoctorVPPProcess, "fix", "sudo ls -l "+files.dir, "error", err)
	}
	report.ClearWarning(processReportSource, doctorVPPNotCheckedCode, componentVPP)
	clearStartRefusalReports()
}

func (m *VPPManager) askConnectedVPP(owned managedConnection) askVPP {
	return func(ctx context.Context, command string) (string, error) {
		// The limit is for one answer. A VPP that hangs is then refused as one that
		// cannot answer, and not taken for a daemon that ends.
		bounded, cancel := context.WithTimeout(ctx, moduleAnswerTimeout)
		defer cancel()
		text, err := queryCLI(bounded, m.connector, owned.generation, command)
		if err == nil {
			return text, nil
		}
		// A VPP that refuses the command answers a ping, and one that hangs lets it
		// time out. Any other failure of the ping is the connection itself.
		if pingErr := m.connector.Ping(ctx); pingErr != nil && !isProbeTimeoutError(pingErr) {
			return "", fmt.Errorf("%w: %w", errVPPConnectionLost, err)
		}
		return "", err
	}
}

// moduleKind is one of the three things that VPP loads and its command line lists.
type moduleKind struct {
	singular, plural string
	command          string
	parse            func(string) ([]string, error)
	asked            func(*vppModules) *[]string
}

var moduleKinds = []moduleKind{
	{singular: "plugin", plural: startupPluginsSection, command: vppShowPlugins, parse: listedPlugins,
		asked: func(m *vppModules) *[]string { return &m.Plugins }},
	{singular: "crypto engine", plural: "crypto engines", command: vppShowCryptoEngines, parse: listedCryptoEngines,
		asked: func(m *vppModules) *[]string { return &m.CryptoEngines }},
	{singular: "driver", plural: "drivers", command: vppShowDrivers, parse: listedDrivers,
		asked: func(m *vppModules) *[]string { return &m.Drivers }},
}

// checkVPPModules asks VPP what it loaded and compares it with asked. An answer
// that it cannot read is a refusal. The error is for a check that could not run to
// its end, because ctx ended or with errVPPConnectionLost: it says nothing about what
// VPP loaded.
func checkVPPModules(ctx context.Context, asked vppModules, ask askVPP) (startCheck, error) {
	check := startCheck{Verdict: startVerdictUsable, Asked: asked, Warnings: []refusedEngine{},
		Missing: vppModules{Plugins: []string{}, CryptoEngines: []string{}, Drivers: []string{}}}
	var problems, reasons []string
	for _, kind := range moduleKinds {
		wanted := *kind.asked(&asked)
		if len(wanted) == 0 {
			continue
		}
		text, err := ask(ctx, kind.command)
		if ctx.Err() != nil {
			return startCheck{}, ctx.Err()
		}
		if errors.Is(err, errVPPConnectionLost) {
			return startCheck{}, err
		}
		var listed []string
		if err == nil {
			listed, err = kind.parse(text)
		}
		if err != nil {
			*kind.asked(&check.Missing) = wanted
			problems = append(problems, "Ze cannot tell which "+kind.plural+" it loaded")
			reasons = append(reasons, "The answer of VPP to \""+kind.command+"\" cannot be read: "+err.Error())
			continue
		}
		var missing []string
		for _, name := range wanted {
			if !slices.Contains(listed, name) {
				missing = append(missing, name)
			}
		}
		if len(missing) != 0 && kind.command == vppShowCryptoEngines {
			missing, check.Warnings, err = refusedEngines(ctx, missing, ask)
			if ctx.Err() != nil {
				return startCheck{}, ctx.Err()
			}
			if err != nil {
				return startCheck{}, err
			}
		}
		if len(missing) == 0 {
			continue
		}
		*kind.asked(&check.Missing) = missing
		problems = append(problems, missingProblem(kind, missing))
		reasons = append(reasons, missingReason(kind, len(wanted), listed))
	}
	if len(problems) == 0 {
		return check, nil
	}
	check.Verdict = startVerdictRefused
	check.Refusal = &startRefusal{
		Code:    doctorVPPModuleMissingCode,
		Problem: "VPP is not used: " + strings.Join(problems, ", and "),
		Why:     strings.Join(reasons, ". "),
		Fix:     moduleMissingFix,
	}
	return check, nil
}

// refusedEngines takes out of missing each engine whose own start failed, which
// VPP logs with the reason. An older CPU cannot run every engine. When the log
// cannot be read, every engine stays missing. The only error is
// errVPPConnectionLost.
func refusedEngines(ctx context.Context, missing []string, ask askVPP) ([]string, []refusedEngine, error) {
	refused := []refusedEngine{}
	log, err := ask(ctx, vppShowLogging)
	if errors.Is(err, errVPPConnectionLost) {
		return missing, refused, err
	}
	// refuse-by-default: guards checkVPPModules -- without the log no engine is excused, so VPP is refused
	if err != nil {
		return missing, refused, nil //nolint:nilerr // the comment above says what a missing log means
	}
	lines := strings.Split(plainText(log), "\n")
	var unexplained []string
	for _, engine := range missing {
		reason, found := engineRefusal(lines, engine)
		if !found {
			unexplained = append(unexplained, engine)
			continue
		}
		refused = append(refused, refusedEngine{Engine: engine, Reason: reason})
	}
	return unexplained, refused, nil
}

func engineRefusal(lines []string, engine string) (string, bool) {
	for _, line := range lines {
		before, after, found := strings.Cut(line, engine+engineInitFailed)
		if !found {
			continue
		}
		if before != "" && !strings.HasSuffix(before, " ") {
			continue // The end of another engine's name.
		}
		reason := strings.TrimSpace(strings.TrimPrefix(after, ":"))
		if reason == "" {
			reason = "VPP gives no reason"
		}
		return reason, true
	}
	return "", false
}

func missingProblem(kind moduleKind, missing []string) string {
	name := kind.singular
	if len(missing) > 1 {
		name = kind.plural
	}
	return "its " + name + " " + joinNames(missing) + " did not load"
}

func missingReason(kind moduleKind, asked int, listed []string) string {
	name := kind.plural
	if asked == 1 {
		name = kind.singular
	}
	var reason textbuf.Buffer
	reason.Str("Ze gave VPP ").Int(int64(asked)).Byte(' ').Str(name).Str(", and VPP lists ")
	if len(listed) == 0 {
		return reason.Str("none").String()
	}
	sorted := slices.Sorted(slices.Values(listed))
	return reason.Str("only ").Str(joinNames(sorted)).String()
}

func joinNames(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	last := len(names) - 1
	return strings.Join(names[:last], ", ") + " and " + names[last]
}

// terminalStyle is a color or another style that VPP puts around a table cell.
var terminalStyle = regexp.MustCompile("\x1b\\[[0-9;]*m")

func plainText(answer string) string {
	return strings.ReplaceAll(terminalStyle.ReplaceAllString(answer, ""), "\r", "")
}

// tableRows answers the words of each line under the line that starts with the
// words of header. An answer without that line is empty, cut or in a layout that
// Ze does not know, and none of them says that nothing is loaded.
func tableRows(answer string, header ...string) ([][]string, error) {
	var rows [][]string
	seen := false
	for line := range strings.Lines(plainText(answer)) {
		words := strings.Fields(line)
		if !seen {
			seen = len(words) >= len(header) && slices.Equal(words[:len(header)], header)
			continue
		}
		if len(words) > 0 {
			rows = append(rows, words)
		}
	}
	if !seen {
		return nil, fmt.Errorf("it has no line with the columns %s", strings.Join(header, ", "))
	}
	return rows, nil
}

// listedPlugins reads the rows of "show plugins": a number with a dot, then the
// file name.
func listedPlugins(answer string) ([]string, error) {
	rows, err := tableRows(answer, "Plugin", "Version", "Description")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, row := range rows {
		number, dotted := strings.CutSuffix(row[0], ".")
		if dotted && isNumber(number) && len(row) > 1 {
			names = append(names, row[1])
		}
	}
	return names, nil
}

// listedCryptoEngines reads the rows of "show crypto engines": name, priority,
// description.
func listedCryptoEngines(answer string) ([]string, error) {
	rows, err := tableRows(answer, "Name", "Prio", "Description")
	if err != nil {
		return nil, err
	}
	return namesWithNumberAt(rows, 1), nil
}

// listedDrivers reads the rows of "show device drivers": name, bus, priority,
// shared object, description.
func listedDrivers(answer string) ([]string, error) {
	rows, err := tableRows(answer, "name", "bus", "priority")
	if err != nil {
		return nil, err
	}
	return namesWithNumberAt(rows, 2), nil
}

func namesWithNumberAt(rows [][]string, column int) []string {
	var names []string
	for _, row := range rows {
		if len(row) > column && isNumber(row[column]) {
			names = append(names, row[0])
		}
	}
	return names
}

func isNumber(word string) bool {
	_, err := strconv.Atoi(word)
	return err == nil
}
