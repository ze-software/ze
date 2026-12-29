// Design: docs/architecture/config/yang-config-design.md — show command display
// Overview: model_commands.go — command dispatch
// Related: model_commands_option.go — display settings (option command)

package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	noSavedDraft            = "(no saved draft)"
	impliedScopeBus         = "bus"
	impliedScopeEndpoint    = "endpoint"
	impliedScopeParticipant = "participant"
	impliedPathSep          = "/"
)

// cmdShow displays configuration content.
// "show" renders the full tree; "show confirmed" shows committed config; "show saved" shows draft.
func (m *Model) cmdShow(args []string) (commandResult, error) {
	if m.editor == nil {
		return commandResult{}, fmt.Errorf("command %q requires config mode (no config file loaded)", cmdShow)
	}

	// `show sessions` lists the editing sessions. `sessions` is a keyword
	// here as `confirmed` and `saved` are: no config node bears the name.
	if len(args) > 0 {
		if args[0] == cmdSessions {
			return m.cmdShowSessionsRequest(args[1:])
		}
	}

	// Reject subcommands that moved to pipe filters or option.
	if len(args) > 0 {
		switch args[0] {
		case cmdBlame, cmdChanges, cmdErrors, cmdHistory, cmdCompare, cmdImplied:
			return commandResult{}, fmt.Errorf("use 'show | %s' instead", args[0])
		case cmdAll, cmdNone:
			return commandResult{}, fmt.Errorf("use 'option %s' instead", args[0])
		}
		if isOptionColumn(args[0]) {
			return commandResult{}, fmt.Errorf("use 'option %s' instead", args[0])
		}
	}

	// Source selection: show confirmed [path...] | show saved [path...] | show [path...].
	source := ""
	pathArgs := args
	if len(pathArgs) > 0 && (pathArgs[0] == srcConfirmed || pathArgs[0] == srcSaved) {
		source = pathArgs[0]
		pathArgs = pathArgs[1:]
	}
	if err := m.refuseUnknownShowPath(source, pathArgs); err != nil {
		return commandResult{}, err
	}

	// Path arguments: "show bgp" or "show confirmed bgp peer" navigates temporarily for display.
	if len(pathArgs) > 0 {
		saved := m.contextPath
		m.contextPath = append(append([]string{}, m.contextPath...), pathArgs...)
		result, err := m.cmdShowDisplayWithSource(fmtTree, "", source)
		m.contextPath = saved
		return result, err
	}

	return m.cmdShowDisplayWithSource(fmtTree, "", source)
}

// cmdShowDisplay renders the working config with the specified format and optional compare baseline.
// Shorthand for cmdShowDisplayWithSource with empty source (= working config).
func (m *Model) cmdShowDisplay(format, compareTarget string) (commandResult, error) {
	return m.cmdShowDisplayWithSource(format, compareTarget, "")
}

// cmdShowDisplayWithSource renders config from the selected source with format and compare options.
// Source: "" or "edit" = working config, "confirmed" = on-disk original, "saved" = draft file.
func (m *Model) cmdShowDisplayWithSource(format, compareTarget, source string) (commandResult, error) {
	// Compare is ONE path for every source, and it runs before the per-source
	// rendering below because it needs TREES to prune against, not the pre-rendered
	// text that rendering produces. A separate compare branch per source is exactly
	// how `show saved | compare` kept dumping the whole config after the working
	// config was fixed.
	if compareTarget != "" {
		return m.compareView(format, compareTarget, source)
	}

	// For alternate sources, render that source directly.
	if !candidateSource(source) {
		shown, msg, err := m.alternateSource(source)
		if err != nil {
			return commandResult{}, err
		}
		if msg != "" {
			return commandResult{output: msg}, nil
		}
		result := m.showAlternateSource(m.renderSource(shown, format, config.FormScreen))
		m.attachImpliedPlainNotice(&result, shown.tree)
		return result, nil
	}

	// Default: working config.
	var workingTree *config.Tree
	if m.editor.treeValid {
		workingTree = m.editor.tree
	}
	// A user whose only edit is a login password has an empty file-form
	// subtree, but the display has a protected canonical password to show.
	masked := m.editor.DisplayContentAtPath(m.contextPath)
	if masked == "" {
		result := commandResult{output: emptyConfiguration}
		m.attachImpliedPlainNotice(&result, workingTree)
		return result, nil
	}

	recoverable, err := m.recoverableForView(masked)
	if err != nil {
		if !errors.Is(err, errKeepMaskedView) {
			return commandResult{}, err
		}
	}
	columns := m.showColumns()
	result := commandResult{recoverable: recoverable != nil}
	if !columns.AnyEnabled() && format != fmtConfig {
		result.configView = m.candidateConfigView(m.contextPath, masked, recoverable)
	} else {
		tree := recoverable
		if tree == nil {
			tree = config.MaskSecrets(m.editor.tree, m.editor.schema)
		}
		if columns.AnyEnabled() {
			result.output = m.editor.annotatedViewOfPrepared(tree, m.contextPath, columns, format == fmtConfig, config.FormScreen)
		} else {
			result.output = m.renderPreparedTreeAtPath(tree, m.contextPath, fmtConfig, config.FormScreen)
		}
	}
	m.attachImpliedPlainNotice(&result, workingTree)
	return result, nil
}

// cmdShowImplied renders the selected source together with every implied
// endpoint, effective participant bus block, and inserted filter member from
// config.BuildImpliedReport in either hierarchical text or set-command format.
func (m *Model) cmdShowImplied(format, source string) (commandResult, error) {
	if m.editor == nil {
		return commandResult{}, fmt.Errorf("command %q requires config mode (no config file loaded)", cmdShow)
	}

	targetTree, msg, err := m.sourceTree(source)
	if err != nil {
		return commandResult{}, err
	}
	if msg != "" {
		return commandResult{output: msg}, nil
	}
	if targetTree == nil {
		if source == "" && !m.editor.treeValid {
			return commandResult{}, opererr.New(
				"Cannot display implied configuration while the candidate has parse errors.",
				"Implied endpoints, bus wiring, and filters are computed from the parsed configuration tree.",
				"Run 'show | errors' to fix syntax issues, then retry 'show | implied'",
			)
		}
		targetTree = config.NewTree()
	}

	report, err := config.BuildImpliedReport(targetTree, config.ImpliedOptions{
		Offline:    true,
		ConfigFile: m.editor.originalPath,
	})
	if err != nil {
		return commandResult{}, err
	}

	scoped := scopeImpliedReport(report, m.contextPath)
	written := m.renderTreeAtPath(targetTree, m.contextPath, format, config.FormScreen)

	var rendered string
	if format == fmtConfig {
		rendered = config.RenderImpliedSet(written, scoped)
	} else {
		rendered = config.RenderImpliedText(written, scoped)
	}
	if rendered == "" {
		return commandResult{output: emptyConfiguration}, nil
	}
	return commandResult{output: rendered}, nil
}

// attachImpliedPlainNotice populates result.statusMessage with the plain-display
// implied notice when result has no status message yet and implied items are
// active within m.contextPath. Uses Offline: false so plain show never spawns
// external endpoint query processes and never fails on an unreachable binary.
func (m *Model) attachImpliedPlainNotice(result *commandResult, tree *config.Tree) {
	if result == nil {
		return
	}
	if result.statusMessage != "" {
		return
	}
	if tree == nil {
		return
	}
	if m.editor == nil {
		return
	}
	report, err := config.BuildImpliedReport(tree, config.ImpliedOptions{
		Offline:    false,
		ConfigFile: m.editor.originalPath,
	})
	if err != nil {
		return
	}
	scoped := scopeImpliedReport(report, m.contextPath)
	if scoped.IsEmpty() {
		return
	}
	result.statusMessage = config.ImpliedPlainNotice(scoped)
}

// scopeImpliedReport filters report to items under path when path is non-empty,
// returning report unchanged at the configuration root.
func scopeImpliedReport(report config.ImpliedReport, path []string) config.ImpliedReport {
	if len(path) == 0 {
		return report
	}

	var tb textbuf.Buffer
	rawPrefix := tb.Join(path, impliedPathSep).String()
	tb.Reset()
	slashPrefix := tb.Str(impliedPathSep).Str(rawPrefix).String()

	var scoped config.ImpliedReport
	for i := range report.Endpoints {
		if endpointMatchesScope(&report.Endpoints[i], path, rawPrefix) {
			scoped.Endpoints = append(scoped.Endpoints, report.Endpoints[i])
		}
	}
	for i := range report.Participants {
		if participantMatchesScope(&report.Participants[i], path, slashPrefix) {
			scoped.Participants = append(scoped.Participants, report.Participants[i])
		}
	}
	for i := range report.Filters {
		if pathMatchesScopePrefix(report.Filters[i].TargetPath, slashPrefix) {
			scoped.Filters = append(scoped.Filters, report.Filters[i])
		}
	}
	return scoped
}

func endpointMatchesScope(ep *config.ImpliedEndpoint, path []string, rawPrefix string) bool {
	if path[0] == impliedScopeBus {
		if len(path) == 1 {
			return true
		}
		if path[1] == impliedScopeEndpoint {
			if len(path) == 2 {
				return true
			}
			return path[2] == ep.Name
		}
	}
	if ep.ReasonSource == "" {
		return false
	}
	src := strings.TrimPrefix(ep.ReasonSource, impliedPathSep)
	if src == rawPrefix {
		return true
	}
	if strings.HasPrefix(src, rawPrefix+impliedPathSep) {
		return true
	}
	if strings.HasPrefix(src, rawPrefix+".") {
		return true
	}
	return strings.HasPrefix(src, rawPrefix+"=")
}

func participantMatchesScope(p *config.ImpliedParticipant, path []string, slashPrefix string) bool {
	if path[0] == impliedScopeBus {
		if len(path) == 1 {
			return true
		}
		if path[1] == impliedScopeParticipant {
			if len(path) == 2 {
				return true
			}
			return path[2] == p.Path
		}
	}
	if pathMatchesScopePrefix(p.Path, slashPrefix) {
		return true
	}
	if p.ParentPath == "" {
		return false
	}
	return pathMatchesScopePrefix(p.ParentPath, slashPrefix)
}

func pathMatchesScopePrefix(target, slashPrefix string) bool {
	if target == slashPrefix {
		return true
	}
	return strings.HasPrefix(target, slashPrefix+impliedPathSep)
}

// cmdShowFiltered renders config with a tree-level filter (active or inactive).
// The filter clones the tree and prunes it before serialization, then applies text filters.
func (m *Model) cmdShowFiltered(filter string, textFilters []PipeFilter) (commandResult, error) {
	content := m.editor.activeContentAtPath(m.contextPath)
	if filter == cmdInactive {
		content = m.editor.inactiveContentAtPath(m.contextPath)
	}

	if content == "" {
		var tb textbuf.Buffer
		return commandResult{output: tb.Str("(no ").Str(filter).Str(" configuration)").String()}, nil
	}

	if len(textFilters) == 0 {
		return commandResult{output: content}, nil
	}

	var err error
	for _, f := range textFilters {
		content, err = ApplyPipeFilter(content, f)
		if err != nil {
			return commandResult{}, err
		}
	}
	return commandResult{output: content}, nil
}

// showAlternateSource displays pre-rendered content from a non-working source
// (confirmed/saved). Compare is NOT handled here: it needs trees, and lives in
// compareView, which serves every source.
func (m *Model) showAlternateSource(content string) commandResult {
	if content == "" {
		return commandResult{output: emptyConfiguration}
	}
	return commandResult{configView: &viewportData{
		content:               content,
		path:                  m.contextPath,
		noValidationHighlight: true,
	}}
}

// renderShowContent produces display content using the appropriate serializer
// based on enabled columns and format preference.
func (m *Model) renderShowContent(columns config.ShowColumns, format string) string {
	if columns.AnyEnabled() {
		return m.editor.annotatedView(m.contextPath, columns, format == fmtConfig, config.FormFile)
	}
	if format == fmtConfig {
		return m.renderTreeAtPath(m.editor.tree, m.contextPath, fmtConfig, config.FormFile)
	}
	return m.editor.displayContentAtPath(m.contextPath, config.FormFile)
}

func (m *Model) renderTreeAtPath(tree *config.Tree, path []string, format string, form config.Form) string {
	if tree == nil || m.editor == nil || m.editor.schema == nil {
		return ""
	}
	// Mask every secret leaf value for display. MaskSecrets clones, so the
	// editor's working tree keeps the real value for validation and persistence.
	return m.renderPreparedTreeAtPath(config.MaskSecrets(tree, m.editor.schema), path, format, form)
}

// renderPreparedTreeAtPath serializes only values already authorized for this view.
func (m *Model) renderPreparedTreeAtPath(tree *config.Tree, path []string, format string, form config.Form) string {
	if tree == nil {
		return ""
	}
	if m.editor.schema == nil {
		return ""
	}
	if format == fmtConfig {
		return config.FilterSetByPath(config.SerializeSet(tree, m.editor.schema), m.editor.schema, path)
	}
	return m.editor.serializeView(tree, path, form)
}

// refuseUnknownShowPath refuses `show`, `show confirmed` and `show saved` at a
// path the configuration schema does not define. Such a path renders nothing,
// and "(empty configuration)" would then tell the operator that the source
// holds nothing there, when the path itself is wrong. The fix names the
// longest part of the path the schema knows.
func (m *Model) refuseUnknownShowPath(source string, pathArgs []string) error {
	if len(pathArgs) == 0 {
		return nil
	}
	if m.editor == nil {
		return nil
	}
	schema := m.editor.schema
	// refuse-by-default: guards cmdShow -- with no schema every source renders as raw text, so no path can be judged unknown
	if schema == nil {
		return nil
	}
	full := append(append([]string{}, m.contextPath...), pathArgs...)
	if schema.LookupTokenPath(full) != nil {
		return nil
	}
	known := len(full) - 1
	for known > 0 {
		if schema.LookupTokenPath(full[:known]) != nil {
			break
		}
		known--
	}
	// A freeform block takes any name below it, and LookupTokenPath does not
	// step over an inline list's entry key the way the render walk
	// (walkSchemaNode) does. Below either, the schema walk cannot call the rest
	// of the path wrong, so the render answers for it.
	switch schema.LookupTokenPath(full[:known]).(type) {
	case *config.FreeformNode, *config.InlineListNode:
		return nil
	}

	verb := showSourceCommand(source)
	var problem textbuf.Buffer
	problem.Str(verb).Str(": no configuration path \"").Join(full, " ").Byte('"')

	held := "the candidate configuration"
	switch source {
	case srcConfirmed:
		held = "the committed configuration"
	case srcSaved:
		held = "the saved draft"
	}
	var why textbuf.Buffer
	why.Str("The configuration schema defines nothing at this path, so ").Str(held).Str(" cannot hold a value there.")

	// The edit context is a path the schema knows, so the known part normally
	// covers it and the fix stays relative to where the operator stands.
	var fix textbuf.Buffer
	if known >= len(m.contextPath) {
		fix.Str(verb)
		for _, token := range full[len(m.contextPath):known] {
			fix.Byte(' ').Str(token)
		}
	} else {
		fix.Str(cmdTop).Byte(' ').Str(verb)
		for _, token := range full[:known] {
			fix.Byte(' ').Str(token)
		}
	}
	return opererr.New(problem.String(), why.String(), fix.String())
}

// showSourceCommand answers the show command that reads source: `show` for the
// candidate, `show confirmed` or `show saved` for the other two.
func showSourceCommand(source string) string {
	if source == "" {
		return cmdShow
	}
	var b textbuf.Buffer
	return b.Str(cmdShow).Byte(' ').Str(source).String()
}

// showColumns returns the ShowColumns based on current DB preferences.
func (m *Model) showColumns() config.ShowColumns {
	return config.ShowColumns{
		Author:  m.editor.showColumnEnabled(colAuthor),
		Date:    m.editor.showColumnEnabled(colDate),
		Source:  m.editor.showColumnEnabled(colSource),
		Changes: m.editor.showColumnEnabled(colChanges),
	}
}

// compareView renders `show [confirmed|saved] | compare <target>` for EVERY source:
// the displayed source and the baseline, each pruned to what differs, then serialized
// by the format pipe. compare selects the data, format presents it (ClassifyShowPipes
// draws the same line).
//
// forceChanges: the markers ARE the output of compare, so they cannot depend on the
// changes column the way a plain `show` does (setViewportData gates on it).
func (m *Model) compareView(format, compareTarget, source string) (commandResult, error) {
	baseline, msg, err := m.compareBaseline(compareTarget)
	if err != nil {
		return commandResult{}, err
	}
	if msg != "" {
		return commandResult{output: msg}, nil
	}

	displayed, msg, err := m.sourceTree(source)
	if err != nil {
		return commandResult{}, err
	}
	if msg != "" {
		return commandResult{output: msg}, nil
	}

	// Metadata columns annotate the working config only: the alternate sources
	// have none to show.
	var columns config.ShowColumns
	if source == "" {
		columns = m.showColumns()
	}

	// Without both trees there is nothing to prune against. Fall back to the
	// unpruned text views so a legacy or corrupt file stays VISIBLE rather than
	// blank: renderSource answers its raw text for exactly this reason. Isolation
	// is lost here; visibility is not. The saved draft never gets here unread: it
	// was refused above.
	if displayed == nil {
		return m.compareViewUnpruned(format, compareTarget, source, columns)
	}
	if baseline.tree == nil {
		return m.compareViewUnpruned(format, compareTarget, source, columns)
	}

	// Both trees are still unmasked here, so this is the last point that can see
	// a rotated secret. The rendering below masks each side to the same
	// placeholder, and the text diff then reads the two as equal.
	secrets := m.editor.changedSecretsBetween(baseline.tree, displayed, m.contextPath)

	content, original := m.comparePrunedViews(displayed, baseline.tree, columns, format)
	return commandResult{configView: &viewportData{
		content:         content,
		originalContent: original,
		hasOriginal:     true,
		forceChanges:    true,
		secretChanges:   secrets,
		path:            m.contextPath,
		// The pruned view is not the validated string, so it cannot position
		// validation errors.
		noValidationHighlight: true,
	}}, nil
}

// compareViewUnpruned is the pre-prune compare rendering, kept for a source or
// baseline the parser cannot turn into a tree.
func (m *Model) compareViewUnpruned(format, compareTarget, source string, columns config.ShowColumns) (commandResult, error) {
	baseline, msg, err := m.compareBaseline(compareTarget)
	if err != nil {
		return commandResult{}, err
	}
	if msg != "" {
		return commandResult{output: msg}, nil
	}
	original := m.renderSource(baseline, format, config.FormFile)
	content, err := m.sourceContent(source, columns, format)
	if err != nil {
		return commandResult{}, err
	}
	if content == "" {
		return commandResult{output: emptyConfiguration}, nil
	}
	view := &viewportData{
		content:         content,
		originalContent: original,
		hasOriginal:     true,
		forceChanges:    true,
		path:            m.contextPath,
	}
	if (source == "" || source == cmdEdit) && format == fmtTree && !columns.AnyEnabled() {
		view.lineMapping = m.validationLineMapping(content, m.contextPath)
	} else {
		view.noValidationHighlight = true
	}
	return commandResult{configView: view}, nil
}

// candidateSource reports whether a show source is the working config.
func candidateSource(source string) bool {
	return source == "" || source == cmdEdit
}

// configSource is a configuration other than the candidate, read to be shown or
// compared. tree is unmasked: render it with renderSource. It is nil when the
// text does not parse, and raw is then that text.
type configSource struct {
	tree *config.Tree
	raw  string
}

// sourceTree returns the parsed tree for a show source, or a message when the source
// has nothing to show. A nil tree with an empty message means the source could not be
// parsed: the caller falls back to the unpruned text views.
func (m *Model) sourceTree(source string) (*config.Tree, string, error) {
	if candidateSource(source) {
		if !m.editor.treeValid {
			return nil, "", nil
		}
		return m.editor.tree, "", nil
	}
	shown, msg, err := m.alternateSource(source)
	return shown.tree, msg, err
}

// alternateSource returns a show source other than the candidate, or a message
// when that source has nothing to show.
func (m *Model) alternateSource(source string) (configSource, string, error) {
	switch source {
	case srcConfirmed:
		committed, err := m.committedSource()
		return committed, "", err
	case srcSaved:
		return m.savedSource()
	default:
		return configSource{}, "", fmt.Errorf("unknown config source: %q", source)
	}
}

// savedSource returns the settings of the saved draft, or the message that
// there is none. A draft that cannot be read is an error: its text is never
// shown, because it holds the secrets of every user who saved.
func (m *Model) savedSource() (configSource, string, error) {
	tree, present, err := m.editor.savedDraftToShow()
	if err != nil {
		return configSource{}, "", err
	}
	// refuse-by-default: guards Model.alternateSource -- the message says that nobody saved a draft; one that cannot be read is an error above
	if !present {
		return configSource{}, noSavedDraft, nil
	}
	return configSource{tree: tree}, "", nil
}

// committedSource returns the committed configuration.
func (m *Model) committedSource() (configSource, error) {
	raw, err := m.editor.liveCommittedContent()
	if err != nil {
		return configSource{}, err
	}
	return m.parseSource(raw), nil
}

// parseSource parses a committed configuration or a stored version, by the rule
// of Editor.displayTreeOf: a text that the strict parse refuses is parsed again
// without its unknown fields, so that its secrets can be masked. A text that
// neither parse accepts is kept as it is, because the operator needs to see it
// to repair it. That text can show a secret.
func (m *Model) parseSource(raw string) configSource {
	unparsed := configSource{raw: raw}
	if m.editor.schema == nil {
		return unparsed
	}
	if raw == "" {
		return unparsed
	}
	if tree, _, err := parseConfigWithFormat(raw, m.editor.schema); err == nil {
		return configSource{tree: tree}
	}
	if tree, _, err := parseConfigLenient(raw, m.editor.schema); err == nil {
		return configSource{tree: tree}
	}
	return unparsed
}

// renderSource renders source at the context path with its secrets masked. A
// source that does not parse has no paths, so its text is the answer at the root,
// with what can be a secret hidden, and nothing is the answer below it.
func (m *Model) renderSource(source configSource, format string, form config.Form) string {
	if source.tree != nil {
		return m.renderTreeAtPath(source.tree, m.contextPath, format, form)
	}
	if len(m.contextPath) > 0 {
		return ""
	}
	return config.MaskUnreadText(source.raw, m.editor.schema)
}

// sourceContent renders a show source as text, the way it was rendered before
// tree-level pruning existed.
func (m *Model) sourceContent(source string, columns config.ShowColumns, format string) (string, error) {
	if candidateSource(source) {
		return m.renderShowContent(columns, format), nil
	}
	shown, msg, err := m.alternateSource(source)
	if err != nil {
		return "", err
	}
	if msg != "" {
		return msg, nil
	}
	return m.renderSource(shown, format, config.FormFile), nil
}

// comparePrunedViews renders both sides of a compare, each pruned to what differs.
//
// Both directions are pruned because they answer different questions: the displayed
// tree pruned against the baseline yields additions and modifications, while the
// baseline pruned against the displayed tree yields removals. A deleted node exists
// only in the baseline, so nothing but the second direction can show it.
//
// The two sides keep the rendering they had before pruning: content honors the
// metadata columns (as renderShowContent does), original does not. Pruning
// changes WHICH nodes are rendered, not how.
func (m *Model) comparePrunedViews(displayed, baseline *config.Tree, columns config.ShowColumns, format string) (content, original string) {
	displayedPruned := displayed.Clone()
	config.PruneUnchanged(displayedPruned, baseline, m.editor.schema)

	baselinePruned := baseline.Clone()
	config.PruneUnchanged(baselinePruned, displayed, m.editor.schema)

	return m.renderPrunedContent(displayedPruned, columns, format),
		m.renderTreeAtPath(baselinePruned, m.contextPath, format, config.FormFile)
}

// renderPrunedContent mirrors renderShowContent over an explicitly supplied tree.
func (m *Model) renderPrunedContent(tree *config.Tree, columns config.ShowColumns, format string) string {
	if columns.AnyEnabled() {
		return m.editor.annotatedViewOf(tree, m.contextPath, columns, format == fmtConfig, config.FormFile)
	}
	return m.renderTreeAtPath(tree, m.contextPath, format, config.FormFile)
}

// compareBaseline returns the configuration a compare target names, or a message
// when the target has nothing to compare with.
// Handles: "confirmed"/"committed", "saved", "rollback N", or a username.
func (m *Model) compareBaseline(target string) (configSource, string, error) {
	switch NormalizeCompareTarget(target) {
	case srcSaved:
		return m.savedSource()
	case cmdRollback:
		raw, err := m.resolveRollbackBaseline(strings.TrimPrefix(strings.TrimSpace(target), "rollback "))
		if err != nil {
			return configSource{}, "", err
		}
		return m.parseSource(raw), "", nil
	case srcConfirmed:
		committed, err := m.committedSource()
		return committed, "", err
	}

	// Treat as username: build baseline by reverting that user's changes.
	if baseline := m.editor.treeWithoutUser(target); baseline != nil {
		return configSource{tree: baseline}, "", nil
	}
	// The editor records no owners -- fall back to committed.
	committed, err := m.committedSource()
	return committed, "", err
}

// NormalizeCompareTarget maps compare aliases to the shared target names used
// by SSH and web CLI compare handling.
func NormalizeCompareTarget(target string) string {
	trimmed := strings.TrimSpace(target)
	switch trimmed {
	case "", srcConfirmed, "committed", "commit":
		return srcConfirmed
	case srcSaved:
		return srcSaved
	}
	if strings.HasPrefix(trimmed, "rollback ") {
		return cmdRollback
	}
	return trimmed
}

// resolveRollbackBaseline reads the Nth backup file content.
// N is 1-based (rollback 1 = most recent backup).
func (m *Model) resolveRollbackBaseline(nStr string) (string, error) {
	n, err := strconv.Atoi(strings.TrimSpace(nStr))
	if err != nil {
		return "", fmt.Errorf("invalid rollback number: %s", nStr)
	}

	if n < 1 {
		return "", fmt.Errorf("rollback number must be >= 1, got %d", n)
	}

	backups, err := m.editor.ListBackups()
	if err != nil {
		return "", fmt.Errorf("cannot list backups: %w", err)
	}

	if n > len(backups) {
		return "", fmt.Errorf("backup %d not found (have %d backups)", n, len(backups))
	}

	data, err := m.editor.readBackupContent(backups[n-1].Path)
	if err != nil {
		return "", fmt.Errorf("cannot read backup %d: %w", n, err)
	}

	return string(data), nil
}
