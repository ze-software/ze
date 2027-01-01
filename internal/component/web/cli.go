// Design: docs/architecture/web-interface.md -- CLI bar and command handlers
// Related: handler.go -- URL routing and content negotiation
// Related: handler_config.go -- Config handlers that CLI commands dispatch to
// Related: editor.go -- Editor manager for command execution
// Related: cli_terminal.go -- terminal mode and rendering helpers

package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const configEditPath = "/config/edit/"

// CommandCompleter provides operational command completions for terminal mode.
type CommandCompleter interface {
	Complete(input string) []contract.Completion
	CompleteChecked(input string) ([]contract.Completion, error)
	Explain(input string) (string, bool)
}

// CommandCompleterFactory binds operational completion to the authenticated
// request's context and policy generation. A static source may ignore them.
type CommandCompleterFactory func(context.Context, plugin.CallerIdentity) CommandCompleter

// Web command transports use these field names for the command and context.
const (
	webCommandField = "command"
	webPathField    = "path"
	webFileField    = "file"
)

// Shared configuration words at command, form and path boundaries.
const (
	configWordChanges   = "changes"
	configWordConfirmed = "confirmed"
	configWordRevision  = "revision"
	configWordSession   = "session"
	configWordSessions  = "sessions"
	configWordUser      = "user"
)

// maxCommandLength is the maximum allowed CLI command text length.
const maxCommandLength = 4096

// Config payloads are bounded independently from the command line; form
// encoding can use three bytes for each byte of the selected file.
const editorContentMax = 4 << 20
const editorRequestMax = 3*editorContentMax + 65536

// maxAutocompleteInput is the maximum allowed autocomplete input length.
const maxAutocompleteInput = 1024

// maxCompletionResults caps the number of autocomplete candidates returned.
const maxCompletionResults = 50

// CLI verb constants matching the SSH CLI command grammar. A word that is also
// a canonical CLI verb takes its spelling from the verb registry
// (internal/component/command), so the web bar and the SSH CLI cannot end up
// spelling one verb two ways; the rest are editor-mode words the registry holds
// no entry for.
const (
	verbClear      = command.VerbClear
	verbEdit       = "edit"
	verbSet        = command.VerbSet
	verbDelete     = command.VerbDelete
	verbShow       = command.VerbShow
	verbTop        = "top"
	verbUp         = "up"
	verbCommit     = command.VerbCommit
	verbDiscard    = "discard"
	discardAll     = "all"
	verbHelp       = "help"
	verbCompare    = "compare"
	verbSave       = "save"
	verbHistory    = "history"
	verbRollback   = "rollback"
	verbRename     = "rename"
	verbCopy       = "copy"
	verbInsert     = "insert"
	verbDeactivate = "deactivate"
	verbActivate   = "activate"
	verbErrors     = "errors"
	verbRun        = "run"
	verbConfigure  = "configure"
	verbExit       = "exit"
	verbQuit       = "quit"
	verbLoad       = "load"
	verbOption     = "option"
)

// cliCommand holds the parsed verb and arguments from a CLI bar input.
// Operator is the position the operator typed the line at, the request's
// `path`: every fix a refusal proposes is framed for it (cli.FrameFix), never
// for the position a command resolves at, which `top <command>` empties. Each
// editor sets it where it parses the line, and commandBehindTop keeps it.
type cliCommand struct {
	Verb      string
	Args      []string
	Operator  []string
	parseErr  error
	words     cli.CommandWords
	content   *string
	confirmed bool
}

// commandBehindTop answers the command `top <command>` runs once at the root:
// the words after `top`, with the operator's position kept, so a fix the inner
// command proposes is exact from where the operator stands (Q-9). Bare `top`
// answers false: it moves to the root. The web terminal and the CLI bar both
// read `top` here, so one line means one thing in both editors, as on the SSH
// editor (cli.Model cmdTop).
func commandBehindTop(cmd cliCommand) (cliCommand, bool) {
	if cmd.Verb != verbTop {
		return cliCommand{}, false
	}
	if len(cmd.Args) == 0 {
		return cliCommand{}, false
	}
	return cliCommand{Verb: cmd.Args[0], Args: cmd.Args[1:], Operator: cmd.Operator, words: cmd.words.Tail(), content: cmd.content, confirmed: cmd.confirmed}, true
}

// parseCLICommand splits raw command text into a verb and argument list.
// Handles quoted strings for arguments containing spaces.
func parseCLICommand(input string) cliCommand {
	input = strings.TrimSpace(input)
	if input == "" {
		return cliCommand{}
	}

	parsed, err := cli.ParseCommandWords(input)
	if err != nil {
		return cliCommand{parseErr: err}
	}
	tokens := parsed.Tokens()
	if len(tokens) == 0 {
		return cliCommand{}
	}

	return cliCommand{
		Verb:  tokens[0],
		Args:  tokens[1:],
		words: parsed,
	}
}

// formatCLIPrompt returns the CLI bar prompt string for the given context path.
// Format: ze[<space-separated path>]# or ze# at root.
func formatCLIPrompt(path []string) string {
	if len(path) == 0 {
		return "ze# "
	}

	var tb textbuf.Buffer
	return tb.Str("ze[").Join(path, " ").Str("]# ").String()
}

const (
	terminalModeConfig      = "config"
	terminalModeOperational = "operational"
)

func normalizeTerminalMode(mode string) string {
	if strings.EqualFold(strings.TrimSpace(mode), terminalModeOperational) {
		return terminalModeOperational
	}
	return terminalModeConfig
}

func formatTerminalPrompt(mode string, path []string) string {
	if normalizeTerminalMode(mode) == terminalModeOperational {
		return "ze> "
	}
	return formatCLIPrompt(path)
}

// HandleCLIPage renders the CLI terminal page content for the workbench.
// Layout matches the SSH CLI: output viewport fills available space, two-line
// message area shows feedback and hints, prompt + input at the very bottom.
func HandleCLIPage(renderer *Renderer) template.HTML {
	return renderer.renderComponent("cli_page", cliPage(cliPageData{
		Prompt:        formatTerminalPrompt(terminalModeConfig, nil),
		Mode:          terminalModeConfig,
		LocalControls: cliLocalOutputControls(),
	}))
}

func refuseEditorEntry(w http.ResponseWriter) {
	http.Error(w, opererr.New(plugin.UnauthorizedMessage+": "+plugin.ConfigAuthEnter,
		"Your profile does not allow access to the configuration editor.",
		"Ask an administrator for a profile whose edit section allows `config enter`").Error(), http.StatusForbidden)
}

// HandleCLIPageHTTP returns an HTTP handler for /cli/ that renders the CLI
// terminal in the Finder layout (topbar + full-page terminal, no sidebar).
// Both the Finder and Workbench link to this same page.
func HandleCLIPageHTTP(renderer *Renderer, insecure bool, mgr *EditorManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("history") == "1" {
			writeCLIHistory(w, r, mgr)
			return
		}
		username := GetUsernameFromRequest(r)
		data := cliPageData{Mode: terminalModeConfig, LocalControls: cliLocalOutputControls()}
		if !authorizeRequest(r, nil, plugin.ConfigAuthEnter, false) {
			data.Mode = terminalModeOperational
		}
		data.InitialCommand = r.URL.Query().Get(webCommandField)
		data.ContextPath = r.URL.Query().Get(webPathField)
		path, pathErr := decodeConfigPath(data.ContextPath)
		if len(data.InitialCommand) > maxCommandLength {
			http.Error(w, opererr.New("The command supplied to the CLI page is too long.",
				"The load-content request was not opened.",
				"Open /cli and enter a shorter load command").Error(), http.StatusBadRequest)
			return
		}
		if pathErr != nil {
			http.Error(w, opererr.New("The configuration context supplied to the CLI page is invalid.",
				"The load-content request was not opened.",
				"Open /cli and enter the load command from its configuration context").Error(), http.StatusBadRequest)
			return
		}
		if data.InitialCommand != "" {
			if data.Mode != terminalModeConfig {
				refuseEditorEntry(w)
				return
			}
			cmd := parseCLICommand(data.InitialCommand)
			for {
				inner, ok := commandBehindTop(cmd)
				if !ok {
					break
				}
				cmd = inner
			}
			// GET may open the content picker, but never execute a mutation.
			if cmd.parseErr != nil {
				http.Error(w, opererr.New("The CLI page can open only a load-content request.",
					"The command was not run because opening a URL must not change configuration.",
					"Open /cli and type the command in the terminal").Error(), http.StatusBadRequest)
				return
			}
			if cmd.Verb != verbLoad {
				http.Error(w, opererr.New("The CLI page can open only a load-content request.",
					"The command was not run because opening a URL must not change configuration.",
					"Open /cli and type the command in the terminal").Error(), http.StatusBadRequest)
				return
			}
		}
		data.Prompt = formatTerminalPrompt(data.Mode, path)
		content := renderer.renderComponent("cli_page", cliPage(data))
		layoutData := LayoutData{
			Title:      "Ze: CLI",
			Content:    content,
			HasSession: RequestHasSession(r),
			CLIPrompt:  formatCLIPrompt(nil),
			Username:   username,
			Insecure:   insecure,
			ActiveUI:   uiModeTokenCLI,
		}
		if err := renderer.RenderLayout(w, layoutData); err != nil {
			http.Error(w, fmt.Sprintf("render: %v", err), http.StatusInternalServerError)
		}
	}
}

// HandleCLICommand returns a POST handler for /cli that dispatches CLI bar
// commands in integrated mode. The command text is parsed into verb + args
// and dispatched to the appropriate EditorManager method.
//
// Returns HTMX multi-target responses: content swap + breadcrumb OOB +
// notification OOB as appropriate per command type.
func HandleCLICommand(mgr *EditorManager, schema *config.Schema, renderer *Renderer) http.HandlerFunc {
	return HandleCLICommandWithAuthorizer(mgr, schema, renderer, nil)
}

// HandleCLICommandWithAuthorizer returns a POST handler for /cli that enforces
// profile RBAC before integrated-mode config mutations.
func HandleCLICommandWithAuthorizer(mgr *EditorManager, schema *config.Schema, renderer *Renderer, authorizer aaa.Authorizer) http.HandlerFunc {
	return HandleCLICommandWithAuthorizerAndAudit(mgr, schema, renderer, authorizer, nil)
}

// HandleCLICommandWithAuthorizerAndAudit returns a POST handler for /cli that
// enforces profile RBAC and records each successful discard in recorder.
func HandleCLICommandWithAuthorizerAndAudit(mgr *EditorManager, schema *config.Schema, renderer *Renderer, authorizer aaa.Authorizer, recorder audit.Recorder, dispatchers ...CommandDispatcher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		username := GetUsernameFromRequest(r)
		if username == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, editorRequestMax)

		if err := r.ParseForm(); err != nil {
			http.Error(w, fmt.Sprintf("parse form: %v", err), http.StatusBadRequest)
			return
		}

		command := r.FormValue(webCommandField)
		if len(command) > maxCommandLength {
			http.Error(w, "command too long", http.StatusBadRequest)
			return
		}

		pathStr := r.FormValue(webPathField)
		contextPath, pathErr := decodeConfigPath(pathStr)
		if pathErr != nil {
			http.Error(w, "invalid path", http.StatusBadRequest)
			return
		}

		if !authorizeWebConfigMutation(w, r, authorizer, username, plugin.ConfigAuthEnter) {
			return
		}
		cmd := parseCLICommand(command)
		historyPath := contextPath
		if cmd.Verb != verbUp {
			if cmd.Verb != verbTop {
				historyPath = adjustListContext(schema, contextPath)
			}
		}
		r = recordCLIHistory(w, r, mgr, terminalModeConfig, historyPath, command, nil)
		if cmd.parseErr != nil {
			writeCLINotification(w, renderer, cmd.parseErr.Error(), "error")
			return
		}
		if cmd.Verb == "" {
			http.Error(w, "empty command", http.StatusBadRequest)
			return
		}
		// Shared terminalAuthCommand intentionally leaves navigation verbs
		// (edit/up/top) unauthorized: the web bar only changes the viewed subtree,
		// it does not create a mutable API config session.
		if authCommand := terminalAuthCommand(cmd); authCommand != "" {
			if !authorizeWebConfigMutation(w, r, authorizer, username, authCommand) {
				return
			}
		}
		// If the path ends at a named list (not an entry), step back one level.
		// The CLI can't be "at" a list -- you're before it or inside an entry.
		// Skip for navigation commands (up/top) that manage their own path.
		if cmd.Verb != verbUp && cmd.Verb != verbTop {
			contextPath = adjustListContext(schema, contextPath)
		}
		cmd.Operator = contextPath
		if values, ok := r.PostForm["content"]; ok {
			if len(values) > 0 {
				if len(values[0]) > editorContentMax {
					http.Error(w, opererr.New("The selected configuration exceeds the 4 MiB limit.",
						candidateUnchangedWhy,
						"Select a configuration file smaller than 4 MiB in /cli").Error(), http.StatusRequestEntityTooLarge)
					return
				}
				cmd.content = &values[0]
			}
		}

		dispatchCLICommand(w, r, cmd, contextPath, mgr, schema, renderer, username, recorder, dispatchers...)
	}
}

// knownCLIVerbs is the set of CLI verbs handled by the web CLI bar.
// Must match the SSH CLI command set (model_commands.go).
var knownCLIVerbs = map[string]bool{
	verbEdit: true, verbSet: true, verbDelete: true, verbShow: true,
	verbTop: true, verbUp: true, verbCommit: true, verbDiscard: true,
	verbHelp: true, verbCompare: true, verbSave: true,
	verbHistory: true, verbRollback: true, verbRename: true, verbCopy: true,
	verbInsert: true, verbDeactivate: true, verbActivate: true,
	verbErrors: true,
	verbLoad:   true, verbOption: true,
}

// dispatchCLICommand routes a parsed CLI command to the appropriate handler.
// Returns an error notification for unrecognized verbs. `top <command>` runs
// the command again here with the root as its position; the page's position
// changes only when a navigation handler answers one (writeCLIResponse), so
// the inner command keeps it unless it navigates. The recursion is bounded by
// the words of the line, which maxCommandLength caps.
func dispatchCLICommand(w http.ResponseWriter, r *http.Request, cmd cliCommand, contextPath []string, mgr *EditorManager, schema *config.Schema, renderer *Renderer, username string, recorder audit.Recorder, dispatchers ...CommandDispatcher) {
	var dispatch CommandDispatcher
	if len(dispatchers) > 0 {
		dispatch = dispatchers[0]
	}
	if _, err := mgr.GetOrCreate(username); err != nil {
		http.Error(w, mgr.sessionRefusal(err).Error(), http.StatusInternalServerError)
		return
	}
	line := cmd.words.String()
	action, detail, err := terminalAuditContext(mgr, username, cmd, line)
	if err != nil {
		http.Error(w, mgr.sessionRefusal(err).Error(), http.StatusInternalServerError)
		return
	}
	result := executeTerminalCommand(r.Context(), schema, mgr.snapshotTree(username), mgr, username, r.RemoteAddr, contextPath, terminalModeConfig, cmd, line, dispatch)
	// The CLI bar's output pane has no message area, so a display's notice
	// stays on the line above its output.
	result.output = result.paneOutput()
	if result.completion != nil {
		defer result.completion.TransportComplete()
	}
	if terminalAuditSucceeded(cmd, result) {
		dropped, refusal := terminalAuditDetail(mgr, username, cmd, result, detail)
		if refusal != nil {
			http.Error(w, refusal.Error(), http.StatusInternalServerError)
			return
		}
		recordWebAudit(recorder, r, username, action, dropped)
	}
	if terminalCommandFailed(result.output) {
		writeCLINotification(w, renderer, result.output, "error")
		return
	}
	base := cmd
	for {
		inner, underTop := commandBehindTop(base)
		if !underTop {
			break
		}
		base = inner
	}
	if result.input != "" {
		query := url.Values{webCommandField: {line}, webPathField: {encodeConfigPath(contextPath)}}
		if receipt := r.FormValue("submission"); receipt != "" {
			query.Set("submission", receipt)
		}
		htmxRedirect(w, r, "/cli?"+query.Encode())
		return
	}
	if !result.navigated {
		switch base.Verb {
		case verbSet, verbDelete:
			htmxRedirect(w, r, buildConfigEditURL(result.path))
			return
		case verbDiscard:
			// `discard session <id>` answers in the pane, as a display does. So
			// does a discard with a warning, which a redirect would lose.
			ownOnly := result.discarded && !result.otherSession
			if ownOnly && result.warning == "" {
				htmxRedirect(w, r, configEditPath)
				return
			}
		case verbCommit:
			if result.output == terminalOutputCommitSuccessful {
				htmxRedirect(w, r, configEditPath)
				return
			}
		}
	}
	if result.navigated {
		view, err := buildConfigViewData(schema, mgr.snapshotTree(username), result.path)
		if err != nil {
			writeCLINotification(w, renderer, err.Error(), "error")
			return
		}
		writeCLIResponse(w, renderer, result.path, view)
		return
	}
	writeHTML(w, string(renderer.renderComponent("cli_show_response", cliShowResponse(cliShowData{
		Prompt: formatCLIPrompt(result.path), ContextPath: encodeConfigPath(result.path),
		Content: result.output, Crumbs: buildBreadcrumbs(result.path),
		PathBar: &FragmentData{CLIPathSegments: buildPathBarSegments(result.path)},
	}))))
}

// discardAuditDetail answers the config-discard detail of a path discard that
// succeeded: the part of before, the user's diff read just ahead of it, that
// the discard dropped (audit.DroppedDiff). It keeps the changes outside its
// path, and the row MUST NOT name those as dropped. The terminal and the CLI bar
// call it. MUST be called after discard succeeds.
// A nil refusal means the remaining changes were reviewed successfully.
func discardAuditDetail(mgr *EditorManager, username, before string) (string, *opererr.Error) {
	after, err := mgr.auditDiff(username)
	if err != nil {
		return "", mgr.reviewRefusal(err)
	}
	return audit.DroppedDiff(before, after), nil
}

// adjustListContext corrects the web URL path for CLI use.
// The web can display a named node's table (e.g., /show/bgp/peer/), but in the CLI
// you are always before the named node or after (inside an entry) -- never at it.
// Path ["bgp", "peer"] becomes ["bgp"]. Path ["bgp", "peer", "thomas"] stays.
func adjustListContext(schema *config.Schema, path []string) []string {
	if len(path) == 0 {
		return path
	}
	node, err := walkSchema(schema, path)
	if err != nil {
		return path
	}
	if _, isList := node.(*config.ListNode); isList && !isListEntryPath(schema, path) {
		return path[:len(path)-1]
	}
	return path
}

// HandleCLIComplete returns a GET handler for /cli/complete that provides
// tab-completion candidates for the CLI bar input.
func HandleCLIComplete(completer *cli.Completer, mgr *EditorManager, schema *config.Schema) http.HandlerFunc {
	return HandleCLICompleteWithCommandCompleter(completer, nil, mgr, schema)
}

// HandleCLICompleteWithCommandCompleter returns a completion handler that can
// complete config-mode paths and operational-mode command trees.
func HandleCLICompleteWithCommandCompleter(completer *cli.Completer, commandCompleter CommandCompleter, mgr *EditorManager, schema *config.Schema) http.HandlerFunc {
	return HandleCLICompleteWithSource(completer, func(context.Context, plugin.CallerIdentity) CommandCompleter { return commandCompleter }, nil, mgr, schema)
}

// HandleCLICompleteWithSource resolves its completer only after authentication,
// preserving the actual caller and cancellation for live runtime queries.
func HandleCLICompleteWithSource(completer *cli.Completer, source CommandCompleterFactory, registered func(string) bool, mgr *EditorManager, schema *config.Schema) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		username := GetUsernameFromRequest(r)
		if username == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		input := r.URL.Query().Get("input")
		if len(input) > maxAutocompleteInput {
			var reason textbuf.Buffer
			reason.Str("The input is ").Int(int64(len(input))).Str(" bytes; completion stops at ").Int(maxAutocompleteInput).Str(" bytes so it never truncates what you typed.")
			http.Error(w, opererr.New(
				"Command completion refuses an input longer than 1,024 bytes.",
				reason.String(),
				"Run the command without completing it, or shorten the line before pressing Tab or '?'",
			).Error(), http.StatusBadRequest)
			return
		}

		pathStr := r.URL.Query().Get(webPathField)
		contextPath, pathErr := decodeConfigPath(pathStr)
		if pathErr != nil {
			http.Error(w, "invalid path", http.StatusBadRequest)
			return
		}
		commandCompleter := source(r.Context(), plugin.CallerIdentity{
			Username: username, RemoteAddr: r.RemoteAddr, Surface: audit.Web,
			Authorizer: plugin.CallerAuthorizer(r.Context()),
		})
		submittedMode := normalizeTerminalMode(r.URL.Query().Get("mode"))
		mode := submittedMode
		if mode == terminalModeOperational {
			if cli.ShouldEnterConfigMode(input, registered) {
				mode = terminalModeConfig
			}
		}

		if mode == terminalModeConfig && !authorizeRequest(r, nil, plugin.ConfigAuthEnter, false) {
			refuseEditorEntry(w)
			return
		}

		if r.URL.Query().Get("explain") == boolTrue {
			text, found := explainCLIInput(commandCompleter, input, mode)
			answer := struct {
				Explanation string `json:"explanation"`
				Found       bool   `json:"found"`
			}{Explanation: text, Found: found}
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(answer); err != nil {
				http.Error(w, opererr.Wrap(err, "The command explanation could not be sent to your browser.",
					"The completion request produced no complete JSON answer.",
					"Open /cli and request the command explanation again").Error(), http.StatusInternalServerError)
			}
			return
		}

		result, completionErr := completeCLIInput(completer, commandCompleter, mgr, schema, username, input, contextPath, mode)
		if completionErr != nil {
			status := http.StatusBadGateway
			var denial interface{ PermissionDenied() bool }
			if errors.As(completionErr, &denial) {
				if denial.PermissionDenied() {
					status = http.StatusForbidden
				}
			}
			if errors.Is(completionErr, context.Canceled) {
				status = http.StatusRequestTimeout
			}
			if errors.Is(completionErr, context.DeadlineExceeded) {
				status = http.StatusGatewayTimeout
			}
			http.Error(w, cliCompletionFailure(completionErr).Error(), status)
			return
		}
		completions := result.Candidates
		// Local preferences belong to the operator's current operational mode,
		// even when a partial editor command selects schema completion above.
		if submittedMode == terminalModeOperational {
			completions = append(completions, cli.SessionFormatCompletions(schema, input)...)
		}
		if len(completions) > maxCompletionResults {
			completions = completions[:maxCompletionResults]
		}

		type completionItem struct {
			Text        string  `json:"text"`
			Description string  `json:"description"`
			Explanation string  `json:"explanation,omitempty"`
			Type        string  `json:"type"`
			Suggested   bool    `json:"suggested,omitempty"`
			Before      *string `json:"before,omitempty"`
			Insert      *string `json:"insert,omitempty"`
		}

		hasSpan := result.TailBytes >= 0 && result.TailBytes <= len(input)
		var spanBefore string
		if hasSpan {
			spanBefore = input[:len(input)-result.TailBytes]
		}

		items := make([]completionItem, len(completions))
		for i, c := range completions {
			item := completionItem{
				Text:        c.Text,
				Description: c.ShortHelp,
				Explanation: c.Description,
				Type:        c.Type,
				Suggested:   c.Suggested,
			}
			if hasSpan && c.InsertText != "" {
				b := spanBefore
				ins := c.InsertText
				item.Before = &b
				item.Insert = &ins
			}
			items[i] = item
		}

		w.Header().Set("Content-Type", "application/json")

		if err := json.NewEncoder(w).Encode(items); err != nil {
			http.Error(w, opererr.Wrap(err, "The command completions could not be sent to your browser.",
				"The completion request produced no complete JSON answer.",
				"Open /cli and request command completion again").Error(), http.StatusInternalServerError)
		}
	}
}

// cliCompletionFailure preserves a producer's actionable refusal. The checked
// completer interface also permits plain transport errors, which need browser
// context and a recovery action at this boundary.
func cliCompletionFailure(err error) *opererr.Error {
	if refusal, ok := errors.AsType[*opererr.Error](err); ok {
		return refusal
	}
	return opererr.Wrap(err, "Command completion is unavailable.",
		"Available commands could not be checked; the completion request did not run a command.",
		"Open /cli and request command completion again")
}

// explainCLIInput selects the operational input exactly as config-mode run
// does. A config path has no operational explanation, so no text is invented.
func explainCLIInput(completer CommandCompleter, input, mode string) (string, bool) {
	if completer == nil {
		return "", false
	}
	if mode == terminalModeOperational {
		return completer.Explain(input)
	}
	line, _ := cli.LineBehindTop(input)
	rest, underRun := strings.CutPrefix(line, verbRun+" ")
	if !underRun {
		return "", false
	}
	return completer.Explain(rest)
}

// completeCLIInput answers one completion request. The completer is shared by
// every logged-in user, so the user's candidate tree is passed into the call,
// read under that user's session lock (EditorManager.ReadTree): no other
// user's request and no edit of the same session can change it mid-walk.
func completeCLIInput(completer *cli.Completer, commandCompleter CommandCompleter, mgr *EditorManager, schema *config.Schema, username, input string, contextPath []string, mode string) (contract.CompletionResult, error) {
	if mode == terminalModeOperational {
		if commandCompleter == nil {
			return contract.CompletionResult{}, nil
		}
		return completeCommandChecked(commandCompleter, input)
	}
	line, underTop := cli.LineBehindTop(input)
	input = line
	if underTop {
		contextPath = nil
	}
	if commandCompleter != nil {
		if rest, ok := strings.CutPrefix(input, verbRun+" "); ok {
			return completeCommandChecked(commandCompleter, rest)
		}
	}

	contextPath = adjustListContext(schema, contextPath)
	if mgr == nil {
		return contract.CompletionResult{Candidates: withoutHeartbeatCommits(input, completer.Complete(nil, input, contextPath))}, nil
	}
	var completions []contract.Completion
	inSession := mgr.ReadTree(username, func(tree *config.Tree) {
		completions = completer.Complete(tree, input, contextPath)
	})
	if !inSession {
		// No editing session yet: there is no candidate config to read, so
		// the answer comes from the schema alone.
		return contract.CompletionResult{Candidates: withoutHeartbeatCommits(input, completer.Complete(nil, input, contextPath))}, nil
	}
	return contract.CompletionResult{Candidates: withoutHeartbeatCommits(input, completions)}, nil
}

// withoutHeartbeatCommits drops from the candidates for input every commit
// subcommand that needs a heartbeat, and what may follow one: a browser never
// has a heartbeat, so the web editor always refuses them. The terminal editors
// share the completer and do offer them. It reuses the array of candidates.
func withoutHeartbeatCommits(input string, candidates []contract.Completion) []contract.Completion {
	words := strings.Fields(input)
	if len(words) == 0 {
		return candidates
	}
	if words[0] != verbCommit {
		return candidates
	}
	for _, sub := range contract.CommitSubcommands() {
		if !sub.NeedsHeartbeat {
			continue
		}
		if len(words) > 1 && words[1] == sub.Keyword {
			return candidates[:0]
		}
		candidates = slices.DeleteFunc(candidates, func(c contract.Completion) bool { return c.Text == sub.Keyword })
	}
	return candidates
}

func completeCommandChecked(commandCompleter CommandCompleter, input string) (contract.CompletionResult, error) {
	if checked, ok := commandCompleter.(contract.CheckedCommandCompleter); ok {
		return checked.CompleteCheckedResult(input)
	}
	items, err := commandCompleter.CompleteChecked(input)
	return contract.CompletionResult{Candidates: items}, err
}
