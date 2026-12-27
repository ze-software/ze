// Design: docs/contributing/navigating-the-code.md -- subsystem README and design-doc read gates
// Overview: runtime.go -- nativeHookActions registers these checks
// Detail: docsread_paths.go -- coverage resolution, path extraction, and verdict formatting
//
// docsread.go holds the per-agent markdown read ledger recorders and the
// pre-edit, Bash, and subagent checks enforcing that agents read the enclosing
// subsystem README.md and its dedicated primary design document before
// editing, planning, or delegating work, and a code file's declared // Design:
// pages before editing it.
package hookruntime

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	docindex "github.com/ze-software/ze/internal/le/doc/index"
	"github.com/ze-software/ze/internal/le/doc/readrecord"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	speccitation "github.com/ze-software/ze/internal/le/spec/citation"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
	"github.com/ze-software/ze/internal/le/standards"
)

const sedCommand = "sed"

// sedRangeScript matches a 1-based positive line-range print script for
// `sed -n` such as `1,120p`, `1,$p`, `50p`, `1,+40p`, or `1,120p;120q`. Zero
// addresses (`0p`), regex filters (`/pat/p`), and write commands (`w`) are
// rejected so sed cannot disguise an invalid command, a search, or a file write
// as a page read.
var sedRangeScript = regexp.MustCompile(`^[1-9]\d*(?:,(?:[1-9]\d*|\$|\+\d+))?p(?:;[1-9]\d*q)?$`)

// docLedgerFile answers the per-agent markdown read ledger path for ctx
// (tmp/session/.doc-read-<fingerprint>), or "" when the session or agent
// identity cannot be named.
func docLedgerFile(ctx context) string {
	id := resolvedSessionID(ctx)
	if id == "" {
		return ""
	}
	fingerprint, err := lepath.AgentFingerprint(id, ctx.payload.AgentID)
	// refuse-by-default: guards recordDocReadPath -- an unnameable session or agent writes no ledger, leaving docs owed
	if err != nil {
		return ""
	}
	return readrecord.DocLedgerPath(readrecord.SessionDir(ctx.root), fingerprint)
}

// recordDocReadPath records abs into the caller's per-agent document read
// ledger when abs resolves to an existing regular Markdown file or tracked
// normative standards/ full-text file inside a Ze checkout. Missing files,
// directories, symlinks escaping the checkout, non-standard .txt files, XML
// drafts, license sidecars, and declined/reference files are ignored; read
// recording never blocks a tool call.
func recordDocReadPath(ctx context, abs string) {
	if abs == "" {
		return
	}
	checkout, rel, inside := gatedCheckout(ctx, abs)
	if !inside {
		return
	}
	if !standards.ValidLedgerPath(rel) {
		return
	}
	target := filepath.Join(checkout.root, filepath.FromSlash(rel))
	if !regularFileInsideRoot(checkout.root, target) {
		return
	}
	ledger := docLedgerFile(ctx)
	if ledger == "" {
		return
	}
	//nolint:errcheck // read-recording hooks never block; a missed record leaves the doc owed and the next edit names it
	_ = readrecord.AppendDocRead(ledger, checkout.markerKey(rel))
}

// regularFileInsideRoot reports whether target exists as a regular file whose
// resolved physical path remains inside the resolved checkout root.
func regularFileInsideRoot(root, target string) bool {
	info, err := os.Stat(target)
	// refuse-by-default: guards recordDocReadPath -- an absent or unreadable file is never credited as read
	if err != nil {
		return false
	}
	if !info.Mode().IsRegular() {
		return false
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	// refuse-by-default: guards recordDocReadPath -- an unresolvable checkout root cannot prove containment
	if err != nil {
		return false
	}
	resolvedTarget, err := filepath.EvalSymlinks(target)
	// refuse-by-default: guards recordDocReadPath -- an unresolvable target symlink cannot prove containment
	if err != nil {
		return false
	}
	relative, err := filepath.Rel(resolvedRoot, resolvedTarget)
	// refuse-by-default: guards recordDocReadPath -- a path that cannot be placed under root is never credited
	if err != nil {
		return false
	}
	return insideRoot(filepath.ToSlash(relative))
}

// ze point: documentation/directives/read-the-doc-before-you-search-or-delegate
// writeDocsCovered verifies that a code write targets a file covered by an
// enclosing subsystem README.md with a dedicated primary design document under
// docs/architecture/ and either a // Design: header or an exact/own-directory
// source anchor. While ai/doc-coverage-baseline.txt is non-empty it warns
// (exit 1); once empty or absent it blocks (exit 2).
func writeDocsCovered(ctx context) *verdict {
	if !oneOf(ctx.tool, toolWrite, toolEdit, toolMultiEdit) {
		return nil
	}
	checkout, rel, inside := gatedCheckout(ctx, absolutePath(ctx))
	// refuse-by-default: guards Run -- a file outside any Ze checkout is not governed by checkout doc coverage
	if !inside {
		return nil
	}
	if !isDocsCodeTarget(rel) {
		return nil
	}
	if isGeneratedGoTarget(ctx, checkout.root, rel) {
		return nil
	}
	cov, err := resolveCodePathCoverage(ctx, checkout, rel, nil, nil)
	if err != nil {
		return docsGateErrorVerdict(checkout.root, "could not resolve documentation coverage for "+checkout.name(rel)+": "+err.Error(),
			"Repair the unreadable index or README, then try again.")
	}
	if cov.Covered {
		return nil
	}
	mode, modeErr := resolveDocsGateMode(checkout.root)
	if modeErr != nil {
		return docsBaselineErrorVerdict(checkout.root, modeErr)
	}
	return &verdict{mode.code, formatDocsCoveredMessage(checkout, rel, &cov, mode)}
}

// ze point: documentation/directives/read-the-doc-before-you-search-or-delegate
// writeDocsRead verifies that the caller read the required subsystem README.md
// and dedicated primary design document before editing code or writing a plan
// under plan/, and, for a code edit, the edited file's declared // Design:
// pages too. While
// ai/doc-coverage-baseline.txt is non-empty it warns (exit 1); once empty or
// absent it blocks (exit 2).
func writeDocsRead(ctx context) *verdict {
	if !oneOf(ctx.tool, toolWrite, toolEdit, toolMultiEdit) {
		return nil
	}
	checkout, rel, inside := gatedCheckout(ctx, absolutePath(ctx))
	// refuse-by-default: guards Run -- a file outside any Ze checkout owes no checkout doc reads
	if !inside {
		return nil
	}
	if isDocsCodeTarget(rel) {
		return checkCodeDocsRead(ctx, checkout, rel)
	}
	if strings.HasPrefix(rel, planTree) {
		return checkPlanDocsRead(ctx, checkout, rel)
	}
	return nil
}

// checkCodeDocsRead enforces required subsystem README.md, primary design doc,
// and declared // Design: reads for one code edit. A _test.go file owes what a
// production file of its package owes (codeEditOwedPages).
func checkCodeDocsRead(ctx context, checkout documentCheckout, rel string) *verdict {
	if isGeneratedGoTarget(ctx, checkout.root, rel) {
		return nil
	}
	cov, err := resolveCodePathCoverage(ctx, checkout, rel, nil, nil)
	if err != nil {
		return docsGateErrorVerdict(checkout.root, "could not resolve required design docs for "+checkout.name(rel)+": "+err.Error(),
			"Repair the unreadable header, README, or anchor index, then try again.")
	}
	required, candidates := codeEditOwedPages(ctx, checkout.root, rel, cov)
	if len(required) == 0 {
		return nil
	}
	mode, modeErr := resolveDocsGateMode(checkout.root)
	if modeErr != nil {
		return docsBaselineErrorVerdict(checkout.root, modeErr)
	}
	ledgerPath := docLedgerFile(ctx)
	if ledgerPath == "" {
		return missingDocsSessionVerdict(mode, checkout.name(rel))
	}
	ledger, err := readrecord.ReadDocLedger(ledgerPath)
	if err != nil {
		return docsGateErrorVerdict(checkout.root, "could not read the doc-read ledger for "+checkout.name(rel)+": "+err.Error(),
			"Read the required pages again with the Read tool, then try again.")
	}
	unread := collectUnreadPages(ctx, checkout, ledger, required)
	if len(unread) == 0 {
		return nil
	}
	advisory := collectAdvisoryPages(candidates, required)
	return &verdict{mode.code, formatCodeUnreadMessage(checkout, rel, unread, advisory, mode)}
}

// checkPlanDocsRead enforces subsystem README.md and primary design doc reads
// for repository paths introduced by a Write, Edit, or MultiEdit under plan/.
// Each path owes subsystemEntryPages, the reading ai/META-DECISIONS.md asks of
// a spec author: the // Design: pages its files declare are the code edit's
// demand on whoever edits them, and a spec naming a package or a file it read
// as evidence would otherwise owe every page of that package whole. Those
// pages are listed as advisory in the refusal. For spec files
// (specpath.IsSpec), only declared change paths
// from `## Subsystems changed`, `## Files to Modify`, and `## Files to Create`
// of the resulting spec text are checked; `## Current Behavior` and prose owe
// nothing (matching writeSpecDoorsRead). Non-spec plan files scan newly added
// edit text. Plain spec relocations are skipped, and so is the main session's
// move to ready of a design Thomas approved (ctx.approvedReady), and an edit
// that keeps the approved design and declares no new path (ctx.designKept).
func checkPlanDocsRead(ctx context, checkout documentCheckout, rel string) *verdict {
	if _, only := ctx.relocated(); only {
		return nil
	}
	if ctx.approvedReady() {
		return nil
	}
	if ctx.designKept() {
		return nil
	}
	paths, refusal := planCheckedRepoPaths(ctx, checkout, rel)
	if refusal != nil {
		return refusal
	}
	if len(paths) == 0 {
		return nil
	}
	anchored, err := docindex.AnchoredDocumentsByPath(checkout.root)
	if err != nil {
		return docsGateErrorVerdict(checkout.root, "could not build documentation anchor index for "+checkout.name(rel)+": "+err.Error(),
			"Repair the unreadable documentation page, then try again.")
	}
	readmes := make(map[string]docindex.SubsystemReadme)
	mode, modeErr := resolveDocsGateMode(checkout.root)
	if modeErr != nil {
		return docsBaselineErrorVerdict(checkout.root, modeErr)
	}
	var (
		ledgerLoaded bool
		ledger       map[string]bool
		groups       []docsPathUnread
	)
	for _, refPath := range paths {
		cov, covErr := resolvePathCoverage(checkout.root, refPath, anchored, readmes)
		if covErr != nil {
			return docsGateErrorVerdict(checkout.root, "could not resolve required design docs for "+checkout.name(refPath)+": "+covErr.Error(),
				"Repair the unreadable README or header, then try again.")
		}
		required := subsystemEntryPages(cov)
		if len(required) == 0 {
			continue
		}
		if !ledgerLoaded {
			ledgerPath := docLedgerFile(ctx)
			if ledgerPath == "" {
				return missingDocsSessionVerdict(mode, checkout.name(rel))
			}
			loaded, readErr := readrecord.ReadDocLedger(ledgerPath)
			if readErr != nil {
				return docsGateErrorVerdict(checkout.root, "could not read the doc-read ledger for "+checkout.name(rel)+": "+readErr.Error(),
					"Read the required pages again with the Read tool, then try again.")
			}
			ledger = loaded
			ledgerLoaded = true
		}
		unread := collectUnreadPages(ctx, checkout, ledger, required)
		if len(unread) == 0 {
			continue
		}
		groups = append(groups, docsPathUnread{
			path:     refPath,
			unread:   unread,
			advisory: collectAdvisoryPages(slices.Concat(cov.DeclaredPages, cov.AnchorPages), required),
		})
	}
	if len(groups) == 0 {
		return nil
	}
	return &verdict{mode.code, formatPlanUnreadMessage(checkout, rel, groups, mode)}
}

// planCheckedRepoPaths answers the repository paths under checkout that
// checkPlanDocsRead judges for rel. Spec files (specpath.IsSpec) owe only the
// paths declared in `## Subsystems changed`, `## Files to Modify`, and
// `## Files to Create` of the spec text the edit leaves; non-spec plan files
// scan newly added edit text.
func planCheckedRepoPaths(ctx context, checkout documentCheckout, rel string) ([]string, *verdict) {
	if specpath.IsSpec(rel) {
		proposed, err := proposedSpecContent(ctx)
		if err != nil {
			return nil, docsGateErrorVerdict(checkout.root, "could not read "+checkout.name(rel)+": "+err.Error(),
				"Make the spec file readable, then try again.")
		}
		return extractSpecDeclaredRepoPaths(checkout.root, proposed), nil
	}
	text := addedEditText(ctx)
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	return extractCheckedRepoPaths(checkout.root, text), nil
}

// proposedSpecContent returns the spec text that ctx leaves on disk. When an
// Edit or MultiEdit old_string is absent from the file, the tool lands nothing
// and the spec left on disk is unchanged (matching writeSpecDoorsRead).
func proposedSpecContent(ctx context) (string, error) {
	if ctx.tool == toolWrite {
		return stringInput(ctx.input, "content"), nil
	}
	current, err := os.ReadFile(absolutePath(ctx)) //nolint:gosec // edit hook reads the target spec path it was invoked on
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	proposed, applied := proposedSpec(ctx, string(current))
	if !applied {
		proposed = string(current)
	}
	return proposed, nil
}

// extractSpecDeclaredRepoPaths normalizes and deduplicates the repository paths
// declared by a spec's `## Subsystems changed`, `## Files to Modify`, and
// `## Files to Create` sections, ignoring `## Current Behavior` and prose.
func extractSpecDeclaredRepoPaths(root, proposed string) []string {
	if strings.TrimSpace(proposed) == "" {
		return nil
	}
	rootPrefix := filepath.ToSlash(filepath.Clean(root)) + "/"
	var (
		paths []string
		seen  = make(map[string]bool)
	)
	add := func(raw string) {
		candidate, ok := normalizeCheckedRepoPath(root, rootPrefix, raw)
		if !ok {
			return
		}
		if seen[candidate] {
			return
		}
		seen[candidate] = true
		paths = append(paths, candidate)
	}
	for _, dir := range speccitation.SpecSubsystemDirs(proposed) {
		add(dir)
	}
	for _, filePath := range speccitation.SpecFileSectionPaths(proposed) {
		add(filePath)
	}
	return paths
}

// ze point: documentation/directives/read-the-doc-before-you-search-or-delegate
// bashDocRead records plain Bash prints of tracked Markdown files and tracked
// normative standards/ full-text files into the caller's per-agent doc-read
// ledger. It never refuses and skips calls an earlier check refused. Only
// simple commands joined by `&&` or `;` (with an optional leading `cd <dir>`)
// running `cat`, `sed -n <range>`, `head`, or `tail` with plain non-expanding
// operands and no pipelines, redirections, command substitutions, or variable
// expansions are credited; `grep`, `rg`, and every other command record
// nothing.
func bashDocRead(ctx context) *verdict {
	if ctx.earlierRefused() {
		return nil
	}
	command := stringInput(ctx.input, "command")
	if !mayReadLedgerDoc(command, ctx.payload.Cwd) {
		return nil
	}
	parse := ctx.commandParse()
	if !parse.parsed() {
		return nil
	}
	if treeMisreadsLine(command, parse) != "" {
		return nil
	}
	stmts, outside := afterIdentityLine(command, parse.file.Stmts, commandIdentityPrefix(ctx))
	if outside != "" {
		return nil
	}
	if calls, ok := docReadCalls(stmts); ok {
		if paths, resolved := resolveDocReadPaths(ctx, calls); resolved {
			for _, resolvedPath := range paths {
				recordDocReadPath(ctx, resolvedPath)
			}
		}
	}
	return nil
}

// mayReadLedgerDoc is a fast pre-filter for bashDocRead before AST inspection:
// it admits commands referencing Markdown, standards/ paths, or run from a
// working directory inside standards/. recordDocReadPath remains the sole
// strict allowlist via standards.ValidLedgerPath.
func mayReadLedgerDoc(command, cwd string) bool {
	if strings.Contains(command, ".md") {
		return true
	}
	if strings.Contains(command, "standards/") {
		return true
	}
	if strings.Contains(command, "standards") && strings.Contains(command, ".txt") {
		return true
	}
	return cwdUnderStandards(cwd)
}

func cwdUnderStandards(cwd string) bool {
	if cwd == "" {
		return false
	}
	slash := filepath.ToSlash(filepath.Clean(cwd))
	if strings.HasSuffix(slash, "/standards") {
		return true
	}
	return strings.Contains(slash, "/standards/")
}

// docReadCalls flattens stmts into simple CallExpr nodes when every statement is
// a plain command or `&&` list with no pipelines, redirections, negations,
// backgrounding, assignments, or compound constructs.
func docReadCalls(stmts []*syntax.Stmt) ([]*syntax.CallExpr, bool) {
	var calls []*syntax.CallExpr
	for _, stmt := range stmts {
		var ok bool
		calls, ok = appendDocReadCalls(calls, stmt, 0)
		if !ok {
			return nil, false
		}
	}
	if len(calls) == 0 {
		return nil, false
	}
	return calls, true
}

// appendDocReadCalls recursively flattens one statement into calls. Recursion
// is bounded by readerDepthMax (64), matching readerline.go.
func appendDocReadCalls(calls []*syntax.CallExpr, stmt *syntax.Stmt, depth int) ([]*syntax.CallExpr, bool) {
	if stmt == nil {
		return nil, false
	}
	if depth > readerDepthMax {
		return nil, false
	}
	if stmt.Negated {
		return nil, false
	}
	if stmt.Background {
		return nil, false
	}
	if stmt.Coprocess {
		return nil, false
	}
	if len(stmt.Redirs) != 0 {
		return nil, false
	}
	switch cmd := stmt.Cmd.(type) {
	case *syntax.CallExpr:
		if len(cmd.Assigns) != 0 {
			return nil, false
		}
		if len(cmd.Args) == 0 {
			return nil, false
		}
		return append(calls, cmd), true
	case *syntax.BinaryCmd:
		if cmd.Op != syntax.AndStmt {
			return nil, false
		}
		left, ok := appendDocReadCalls(calls, cmd.X, depth+1)
		if !ok {
			return nil, false
		}
		return appendDocReadCalls(left, cmd.Y, depth+1)
	default:
		return nil, false
	}
}

// resolveDocReadPaths validates every simple command in calls (optional leading
// `cd <dir>`, then only `cat`, `sed -n <range>`, `head`, or `tail`) and
// resolves every operand to an existing readable regular file. If any command
// or operand is invalid, missing, or unopenable, it answers false so a failing
// `&&` prefix never credits unexecuted later commands.
func resolveDocReadPaths(ctx context, calls []*syntax.CallExpr) ([]string, bool) {
	logical := worktreeLineStart(ctx.root, ctx.payload.Cwd)
	physical, walked := plainReadPhysical(logical)
	if !walked {
		return nil, false
	}
	var paths []string
	for index, call := range calls {
		words, ok := plainCallWords(call)
		if !ok {
			return nil, false
		}
		if index == 0 && words[0] == "cd" {
			targetLogical, targetPhysical := cdTarget(logical, words[1:], make([]bool, len(words)-1))
			if targetLogical == "" {
				return nil, false
			}
			if targetPhysical == "" {
				return nil, false
			}
			physical, walked = plainReadPhysical(targetLogical)
			if !walked {
				return nil, false
			}
			logical = targetLogical
			continue
		}
		operands, ok := docReadOperands(words)
		if !ok {
			return nil, false
		}
		for _, operand := range operands {
			candidate := operand
			if !filepath.IsAbs(candidate) {
				candidate = physical + string(filepath.Separator) + operand
			}
			resolved, walked := plainReadPhysical(candidate)
			if !walked {
				return nil, false
			}
			info, err := os.Lstat(resolved)
			// refuse-by-default: guards bashDocRead -- an unreadable operand fails the command and credits nothing
			if err != nil {
				return nil, false
			}
			if !info.Mode().IsRegular() {
				return nil, false
			}
			file, err := os.Open(resolved) //nolint:gosec // operand verified as existing regular file before crediting read
			// refuse-by-default: guards bashDocRead -- an unopenable operand fails the command and credits nothing
			if err != nil {
				return nil, false
			}
			_ = file.Close() //nolint:errcheck // read-only openability check
			paths = append(paths, resolved)
		}
	}
	if len(paths) == 0 {
		return nil, false
	}
	return paths, true
}

// plainCallWords reads every argument of call through readWord and rejects any
// word that requires shell expansion (variable, command substitution, glob,
// brace, arithmetic, or tilde) or cannot be decoded.
func plainCallWords(call *syntax.CallExpr) ([]string, bool) {
	words := make([]string, 0, len(call.Args))
	for _, arg := range call.Args {
		val, err := readWord(arg)
		// refuse-by-default: guards resolveDocReadPaths -- an undecodable shell word cannot be credited as a file read
		if err != nil {
			return nil, false
		}
		if val.expands {
			return nil, false
		}
		words = append(words, val.text)
	}
	return words, true
}

// docReadOperands extracts the file operands of one allowed print command
// (`cat`, `sed -n <range>`, `head`, or `tail`) and rejects every other command
// (including `grep` and `rg`) and any disallowed flags.
func docReadOperands(words []string) ([]string, bool) {
	if len(words) < 2 {
		return nil, false
	}
	switch words[0] {
	case catCommand:
		return catDocOperands(words[1:])
	case sedCommand:
		return sedDocOperands(words[1:])
	case "head":
		return headTailDocOperands(words[1:], false)
	case "tail":
		return headTailDocOperands(words[1:], true)
	default:
		return nil, false
	}
}

// catDocOperands parses `cat [-n] [--] <file>...`.
func catDocOperands(args []string) ([]string, bool) {
	var operands []string
	endOptions := false
	for _, arg := range args {
		if !endOptions {
			if arg == "--" {
				endOptions = true
				continue
			}
			if arg == "-n" {
				continue
			}
			if strings.HasPrefix(arg, "-") {
				return nil, false
			}
		}
		if arg == "" {
			return nil, false
		}
		operands = append(operands, arg)
	}
	if len(operands) == 0 {
		return nil, false
	}
	return operands, true
}

// sedDocOperands parses `sed -n [-e] <range> [--] <file>...` (and `-ne <range>`),
// accepting only numeric line-range print scripts matched by sedRangeScript.
func sedDocOperands(args []string) ([]string, bool) {
	if len(args) < 3 {
		return nil, false
	}
	var index int
	flag := args[0]
	switch flag {
	case "-n":
		index = 1
		if index < len(args) && args[index] == "-e" {
			index++
		}
	case "-ne":
		index = 1
	default:
		return nil, false
	}
	if index >= len(args) {
		return nil, false
	}
	if !sedRangeScript.MatchString(args[index]) {
		return nil, false
	}
	index++
	if index < len(args) && args[index] == "--" {
		index++
	}
	return plainFileOperands(args[index:])
}

// headTailDocOperands parses `head` / `tail` with optional `-n <N>`, `-n<N>`,
// or `-<N>` (plus `-n +<N>` / `-n+<N>` for `tail`), followed by one or more
// file operands.
func headTailDocOperands(args []string, allowPlus bool) ([]string, bool) {
	index := 0
	seenCount := false
	for index < len(args) {
		arg := args[index]
		if arg == "--" {
			index++
			break
		}
		if !strings.HasPrefix(arg, "-") {
			break
		}
		if seenCount {
			return nil, false
		}
		if arg == "-n" {
			if index+1 >= len(args) {
				return nil, false
			}
			if !validLineCount(args[index+1], allowPlus) {
				return nil, false
			}
			seenCount = true
			index += 2
			continue
		}
		if count, ok := strings.CutPrefix(arg, "-n"); ok {
			if !validLineCount(count, allowPlus) {
				return nil, false
			}
			seenCount = true
			index++
			continue
		}
		if !validLineCount(arg[1:], false) {
			return nil, false
		}
		seenCount = true
		index++
	}
	return plainFileOperands(args[index:])
}

// plainFileOperands verifies that every remaining argument is a non-empty
// non-option file operand and that at least one operand is present.
func plainFileOperands(args []string) ([]string, bool) {
	if len(args) == 0 {
		return nil, false
	}
	operands := make([]string, 0, len(args))
	for _, arg := range args {
		if arg == "" {
			return nil, false
		}
		if strings.HasPrefix(arg, "-") {
			return nil, false
		}
		operands = append(operands, arg)
	}
	return operands, true
}

// validLineCount reports whether text is a positive decimal line count
// (optionally prefixed with `+` when allowPlus is true, as in `tail -n +10`).
func validLineCount(text string, allowPlus bool) bool {
	if allowPlus {
		text = strings.TrimPrefix(text, "+")
	}
	if text == "" {
		return false
	}
	for index := range len(text) {
		ch := text[index]
		if ch < '0' {
			return false
		}
		if ch > '9' {
			return false
		}
	}
	count, err := strconv.ParseUint(text, 10, 64)
	if err != nil {
		return false
	}
	return count > 0
}

// ze point: documentation/directives/read-the-doc-before-you-search-or-delegate
// agentDocsRead verifies that a subagent spawn (Claude Task/Agent or
// Antigravity invoke_subagent) naming repository paths in its prompt read, in
// the spawner's ledger, each page the brief owes the spawner for every named
// path AND named in the prompt each page the brief owes the agent.
// briefRequiredPages decides both sets: an existing file owes every required
// page `./le doc coverage path` lists plus the subsystem README.md and primary
// design doc, read and cited (fileBriefPages); a directory, a path not yet on
// disk, or the subsystem README.md itself owes the spawner only that README.md
// and the prompt the README.md and primary design doc, because the agent's own
// edit gates hold it to the primary design doc and the full per-package
// reading (directoryBriefPages). A path whose primary design doc is unknown
// (no README.md, or a README.md declaring none) falls back to every required
// page, read and cited. In a test judge's brief (testJudgeBrief) a named file
// owes what its directory does. While ai/doc-coverage-baseline.txt is non-empty
// it warns (exit 1); once empty or absent it blocks (exit 2).
func agentDocsRead(ctx context) *verdict {
	prompt := stringInput(ctx.input, "prompt")
	if strings.TrimSpace(prompt) == "" {
		return nil
	}
	checkout := documentCheckout{root: ctx.root}
	paths := extractCheckedRepoPaths(checkout.root, prompt)
	if len(paths) == 0 {
		return nil
	}
	anchored, err := docindex.AnchoredDocumentsByPath(checkout.root)
	if err != nil {
		return docsGateErrorVerdict(checkout.root, "could not build documentation anchor index for subagent brief: "+err.Error(),
			"Repair the unreadable documentation page, then try again.")
	}
	readmes := make(map[string]docindex.SubsystemReadme)
	mode, modeErr := resolveDocsGateMode(checkout.root)
	if modeErr != nil {
		return docsBaselineErrorVerdict(checkout.root, modeErr)
	}
	judge := testJudgeBrief(ctx, prompt)
	var (
		ledgerLoaded bool
		ledger       map[string]bool
		gaps         []docsBriefGap
	)
	for _, refPath := range paths {
		cov, covErr := resolvePathCoverage(checkout.root, refPath, anchored, readmes)
		if covErr != nil {
			return docsGateErrorVerdict(checkout.root, "could not resolve required design docs for "+checkout.name(refPath)+": "+covErr.Error(),
				"Repair the unreadable README or header, then try again.")
		}
		owed, owedErr := briefRequiredPages(checkout.root, refPath, cov)
		if owedErr != nil {
			return docsGateErrorVerdict(checkout.root, "could not inspect "+checkout.name(refPath)+" for subagent brief: "+owedErr.Error(),
				"Repair the unreadable path, then try again.")
		}
		if judge {
			owed = directoryBriefPages(cov)
		}
		if len(owed.read) == 0 && len(owed.cited) == 0 {
			continue
		}
		if !ledgerLoaded {
			ledgerPath := docLedgerFile(ctx)
			if ledgerPath == "" {
				return missingDocsSessionVerdict(mode, "subagent brief")
			}
			loaded, readErr := readrecord.ReadDocLedger(ledgerPath)
			if readErr != nil {
				return docsGateErrorVerdict(checkout.root, "could not read the doc-read ledger for subagent brief: "+readErr.Error(),
					"Read the required pages again with the Read tool, then try again.")
			}
			ledger = loaded
			ledgerLoaded = true
		}
		unread := collectUnreadPages(ctx, checkout, ledger, owed.read)
		uncited := collectUncitedPages(prompt, checkout, owed.cited)
		if len(unread) == 0 && len(uncited) == 0 {
			continue
		}
		gaps = append(gaps, docsBriefGap{
			path:    refPath,
			unread:  unread,
			uncited: uncited,
		})
	}
	if len(gaps) == 0 {
		return nil
	}
	return &verdict{mode.code, formatAgentBriefMessage(checkout, gaps, mode)}
}

const (
	// readOnlyAgent is the agent type that carries no edit tool.
	readOnlyAgent = "ze-read"
	// testJudgeSkill is the skill that judges a change to a test.
	testJudgeSkill = "ze-test-judge"
)

// testJudgeBrief reports whether a spawn hands a test change to its independent
// judge: a read-only agent told to run the ze-test-judge skill. The judge reads
// the code each test exercises itself and edits nothing, so the design pages of
// every file the brief names, read whole by the spawner, protect no edit. They
// can run to a megabyte for a one-word change to an expected list. An agent that
// can edit never qualifies, whatever its prompt names.
func testJudgeBrief(ctx context, prompt string) bool {
	if stringInput(ctx.input, "subagent_type") != readOnlyAgent {
		return false
	}
	return strings.Contains(prompt, testJudgeSkill)
}

// briefPages is what a subagent brief owes for one path it names: read holds
// the pages the spawner must have read before it delegates, and cited the
// pages the prompt must name so the agent reads them.
type briefPages struct {
	read  []string
	cited []string
}

// briefRequiredPages returns the pages a subagent brief owes for refPath, a
// path the brief names. An existing file owes what fileBriefPages returns: its
// own declared // Design: pages are few and are what the brief is about. A
// directory, or a path not yet on disk whose coverage comes from a
// directory ancestor, owes what directoryBriefPages returns, and so does the
// subsystem README.md itself: every brief names it as the subsystem's entry
// page, so naming it must not make the spawner owe the primary design doc
// that naming the directory does not.
func briefRequiredPages(root, refPath string, cov docindex.PathCoverage) (briefPages, error) {
	info, statErr := os.Stat(filepath.Join(root, filepath.FromSlash(refPath)))
	if statErr == nil {
		if info.IsDir() {
			return directoryBriefPages(cov), nil
		}
		if refPath == cov.SubsystemReadme {
			return directoryBriefPages(cov), nil
		}
		return fileBriefPages(root, refPath, cov)
	}
	if errors.Is(statErr, fs.ErrNotExist) {
		return directoryBriefPages(cov), nil
	}
	return briefPages{}, statErr
}

// fileBriefPages returns what a brief owes for a named existing file other
// than the subsystem README.md. A _test.go file owes what codeEditOwedPages
// owes: the subsystem README.md, the primary design doc, and the pages its own
// // Design: header names, never the package-wide union of sibling production
// design pages. Every other file owes the subsystem README.md (when one covers
// the file), the primary design doc (when known) and the file's
// cov.RequiredPages.
func fileBriefPages(root, refPath string, cov docindex.PathCoverage) (briefPages, error) {
	if strings.HasSuffix(refPath, docsTestGoSuffix) {
		content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(refPath))) //nolint:gosec // refPath is a validated checkout-relative path
		if err != nil {
			return briefPages{}, err
		}
		own := validatedDesignPages(root, string(content))
		pages := docindex.BuildRequiredPages(cov.SubsystemReadme, cov.PrimaryDesignDoc, own, nil, false)
		return briefPages{
			read:  pages,
			cited: pages,
		}, nil
	}
	pages := prependUniquePages(cov.RequiredPages, cov.SubsystemReadme, cov.PrimaryDesignDoc)
	return briefPages{
		read:  pages,
		cited: pages,
	}, nil
}

// directoryBriefPages returns what a brief owes for a named directory, a path
// not yet on disk, or the subsystem README.md. The prompt must name
// subsystemEntryPages, the subsystem README.md and primary design doc (every
// required page when the README.md declares no primary design doc), so the
// agent knows to read them.
// When the primary design doc is known, the spawner owes only the README.md:
// the agent's own spec-edit and code-edit gates hold it to the primary design
// doc and every per-file page before its edit lands, so the spawner reading a
// large primary design doc whole only duplicates the agent's read and defeats
// delegation. When no primary design doc is declared (no README.md, or a
// README.md declaring none), the spawner keeps every required page rather than
// dropping every design doc from its read gate.
func directoryBriefPages(cov docindex.PathCoverage) briefPages {
	cited := subsystemEntryPages(cov)
	if cov.PrimaryDesignDoc == "" {
		return briefPages{read: cited, cited: cited}
	}
	if cov.SubsystemReadme == "" {
		return briefPages{read: cited, cited: cited}
	}
	return briefPages{read: []string{cov.SubsystemReadme}, cited: cited}
}

// subsystemEntryPages returns the subsystem README.md and primary design doc
// of cov when the primary design doc is known, or cov.RequiredPages when it is
// not. The primary design doc is only ever set from a parsed README.md, so a
// known primary implies a known README.md, and a README.md that declares no
// primary design doc keeps every Design page of the package. It is what a plan
// edit owes for every path it names (checkPlanDocsRead) and what a subagent
// brief prompt must name for a named directory or missing path
// (directoryBriefPages).
func subsystemEntryPages(cov docindex.PathCoverage) []string {
	// Without a primary design doc the reduced set would drop every Design page.
	if cov.PrimaryDesignDoc == "" {
		return cov.RequiredPages
	}
	return prependUniquePages(nil, cov.SubsystemReadme, cov.PrimaryDesignDoc)
}
