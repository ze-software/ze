// Design: website/AI.md -- the published command surfaces come from the live catalog
// Detail: commands.go renders the CLI reference; equivalents.go the vendor map; derived.go llms.txt.
// Related: build.go writes data/cli-commands.json before any producer runs.
package site

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	clicatalog "github.com/ze-software/ze/internal/le/cli/catalog"
)

// catalogFile is the published command catalog, relative to the artifact.
//
// refreshCommandSurfaces writes it from the live binary before any producer
// runs, so a producer reads the same catalog the site publishes rather than
// building the daemon a second time.
const catalogFile = "data/cli-commands.json"

// hiddenCommandFailuresFile is the published hidden-command failure catalog,
// relative to the artifact.
//
// publishHiddenCommandFailures writes it from the live registries before any
// producer runs, so the CLI reference can render a collapsible section for
// hidden commands that declare failures without adding them to
// data/cli-commands.json or the operator verb tables.
const hiddenCommandFailuresFile = "data/hidden-command-failures.json"

// catalogCommand is one command of the live catalog.
//
// The shape is spelled here rather than imported from the producer, so a change
// to the published contract shows up as a compile or a decode error in this
// package instead of following the producer in silence. It is the same reason
// internal/le/doc/yangcontract spells it a third time for its drift fixture.
type catalogCommand struct {
	Path      string `json:"path"`
	ShortHelp string `json:"short-help,omitempty"`
	// Description is the command's own explanation, from the YANG description.
	// Description is the one-line summary from the ze:help beside it: two
	// declarations, never one authored
	// string cut in two. A list row takes the summary and the per-command
	// detail page takes the long form, so neither surface guesses a split.
	Description string `json:"description,omitempty"`
	Mode        string `json:"mode"`
	WireMethod  string `json:"wire-method,omitempty"`
	// Backend names the data planes that implement the command. It is empty
	// when the command model restricts it to none, which means every backend
	// implements it (internal/component/command/node.go, Node.Backend).
	Backend []string `json:"backend,omitempty"`
	// TaskSupport says whether the MCP server answers this command with a task
	// handle. It is empty when the command declares no level, which is the
	// `optional` default (ze-extensions.yang, extension task-support).
	TaskSupport string `json:"task-support,omitempty"`
	// Usage is the invocation form an operator types, generated from the
	// command model. It replaces the retired `syntax` field, which a Python
	// helper scraped out of the description prose and truncated at the first
	// ". ", leaving several values cut mid-bracket.
	Usage string `json:"usage,omitempty"`
	// Grammar is that same form as an ordered token list, for a machine reader
	// that must not parse brackets out of a string. No surface renders it: a
	// person reads the line itself, which command.UsageLine writes from these
	// same tokens, so a second rendering would state one fact twice. It is
	// modeled because the model is what says which published fields this
	// package has considered (catalogfields_test.go).
	Grammar []catalogToken `json:"grammar,omitempty"`
	Args    []catalogArg   `json:"args,omitempty"`
	// PipeOperations is everything the command answers to after a pipe, as
	// one list (internal/component/command, PipeOperationEntry). The surfaces
	// read it through Operators, Pipes and Aliases, which project it.
	PipeOperations []catalogPipeOperation `json:"pipe-operations,omitempty"`
	AnswerShape    string                 `json:"answer-shape,omitempty"`
	AddressFields  []string               `json:"address-fields,omitempty"`
	// ColumnOrders are the answer's JSON keys in the order a person reads
	// them, one list per record shape the command renders. A command that
	// answers an outer record and a list of rows declares two orders. A flat
	// list states neither of them.
	//
	// `| table` prints this order and `| json` deliberately ignores it. So a
	// reader comparing the two renderings is told the order rather than left
	// to infer it (internal/plugins/help/help_command.go, commandEntry.ColumnOrders).
	ColumnOrders [][]string `json:"column-orders,omitempty"`
	// Failures are the operational failure modes declared for this exact
	// command path. Absent when the command declares none.
	Failures []commandFailure `json:"failures,omitempty"`
	// Examples are the canonical example invocations declared for this exact
	// command path. Absent when the command declares none.
	Examples []catalogExample `json:"examples,omitempty"`
	// Subcommands names the children an operator can type after this command.
	Subcommands []string `json:"subcommands,omitempty"`
}

// commandFailure is one declared operational failure mode of a command: what
// the operator sees, an optional explanation of why it happens or matters, and
// the exact command or corrective action that fixes it.
type commandFailure struct {
	Message string `json:"message"`
	Why     string `json:"why,omitempty"`
	Fix     string `json:"fix"`
}

// catalogExample is one declared canonical example invocation of a command:
// the invocation without a leading "ze " prefix and its single-line summary.
type catalogExample struct {
	Command string `json:"command"`
	Summary string `json:"summary"`
}

// hiddenCommandFailure describes one hidden command that declares operational
// failure modes, read from data/hidden-command-failures.json.
type hiddenCommandFailure struct {
	Path      string           `json:"path"`
	Owner     string           `json:"owner"`
	ShortHelp string           `json:"short-help,omitempty"`
	Failures  []commandFailure `json:"failures"`
}

type catalogArg struct {
	Name string `json:"name"`
	Type string `json:"type"`
	// Values is the closed set the argument's type states, and it is empty
	// when the type states none. It is what stops a reader guessing what an
	// argument of type enum accepts.
	Values    []string `json:"values,omitempty"`
	Mandatory bool     `json:"mandatory,omitempty"`
	// ShortHelp is the leaf's ze:help summary and Description its long
	// explanation, as `ze help command '|' json` publishes them. Neither is
	// derived from the other, and an undeclared text is absent.
	ShortHelp   string `json:"short-help,omitempty"`
	Description string `json:"description,omitempty"`
}

// catalogToken is one element of a command's invocation form
// (internal/component/command/usage.go, UsageToken).
type catalogToken struct {
	Text   string   `json:"text"`
	Values []string `json:"values,omitempty"`
	// Group holds the values a modifier group carries, in declaration order.
	// Only a group token has one.
	Group []catalogToken `json:"group,omitempty"`
	Kind  string         `json:"kind"`
}

// catalogPipeOperation is one entry of a command's `pipe-operations` list.
type catalogPipeOperation struct {
	Name string `json:"name"`
	// Source is one of the pipeSource values: where the word comes from.
	Source string `json:"source"`
	// Argument is the argument kind the operation takes, "none" for none.
	Argument string `json:"argument"`
	// Keys names the YANG key tokens accepted as the first argument of a keyed
	// command operation (`| <op> <key> <value>`), omitted when not keyed.
	Keys        []string `json:"keys,omitempty"`
	Available   string   `json:"available"`
	Class       string   `json:"class,omitempty"`
	Overridable bool     `json:"overridable,omitempty"`
	LocalOnly   bool     `json:"local-only,omitempty"`
	Description string   `json:"description"`
	Expansion   string   `json:"expansion,omitempty"`
	// Protocol names the protocol provider that adds the operation, which a
	// line reaches only by selecting that protocol: provider entries only.
	Protocol string `json:"protocol,omitempty"`
}

// The sources a pipe operation names (internal/component/command, PipeSource
// and PipeSourceProvider). An entry carrying anything else is refused by name,
// because no projection below would publish it and it would vanish in silence.
const (
	pipeSourceGeneric  = "generic"
	pipeSourceOverride = "override"
	pipeSourceCommand  = "command"
	pipeSourceAlias    = "alias"
	pipeSourceProvider = "provider"
)

// pipeArgumentNone is the argument kind of an operation that takes no value.
const pipeArgumentNone = "none"

// catalogPipe is an operation the command runs itself: an override of a
// generic, or a name of its own.
type catalogPipe struct {
	Name        string
	Description string
	Argument    string
	Keys        []string
}

// catalogOperator is a catalog operator the command answers to: a generic, or
// an override the command runs in the generic's place, which keeps the
// generic's class and contract.
type catalogOperator struct {
	Name        string
	Source      string
	Class       string
	Available   string
	Overridable bool
	LocalOnly   bool
	Description string
}

// catalogProviderPipe is an operation a protocol provider adds to the command:
// its `| limit` keys or one of its views. A line reaches it only by selecting
// Protocol, so every surface names the protocol beside the operation.
type catalogProviderPipe struct {
	catalogPipe
	Protocol string
}

// catalogAlias is a named chain the command answers to.
type catalogAlias struct {
	Name        string
	Description string
	Expansion   string
}

// Operators answers the catalog operators the command answers to, its
// generics and its overrides, in list order. An override is listed here and
// in Pipes, because both facts are true of it: it is the catalog operator,
// and the command runs it.
func (command *catalogCommand) Operators() []catalogOperator {
	var operators []catalogOperator
	for index := range command.PipeOperations {
		operation := &command.PipeOperations[index]
		switch operation.Source {
		case pipeSourceGeneric, pipeSourceOverride:
			operators = append(operators, catalogOperator{
				Name: operation.Name, Source: operation.Source, Class: operation.Class,
				Available: operation.Available, Overridable: operation.Overridable,
				LocalOnly: operation.LocalOnly, Description: operation.Description,
			})
		default:
			// A command operation and an alias are no catalog operator.
		}
	}
	return operators
}

// Pipes answers the operations the command runs itself, its overrides and its
// own names, sorted by name: the list places an override in its generic's
// place, and a reader scans the command's own pipes alphabetically.
func (command *catalogCommand) Pipes() []catalogPipe {
	var pipes []catalogPipe
	for index := range command.PipeOperations {
		operation := &command.PipeOperations[index]
		switch operation.Source {
		case pipeSourceOverride, pipeSourceCommand:
			pipes = append(pipes, catalogPipe{
				Name: operation.Name, Description: operation.Description, Argument: operation.Argument, Keys: operation.Keys,
			})
		default:
			// A generic and an alias run nothing in the command's handler,
			// and a provider's operation is ProviderPipes'.
		}
	}
	sort.Slice(pipes, func(left, right int) bool { return pipes[left].Name < pipes[right].Name })
	return pipes
}

// ProviderPipes answers the operations the protocol providers of the command
// add, in list order: the catalog groups them under their protocol, protocols
// sorted, keys before views.
func (command *catalogCommand) ProviderPipes() []catalogProviderPipe {
	var pipes []catalogProviderPipe
	for index := range command.PipeOperations {
		operation := &command.PipeOperations[index]
		if operation.Source != pipeSourceProvider {
			continue
		}
		pipes = append(pipes, catalogProviderPipe{
			Name: operation.Name, Description: operation.Description, Argument: operation.Argument, Keys: operation.Keys,
			Protocol: operation.Protocol,
		})
	}
	return pipes
}

// Aliases answers the named chains the command answers to, in list order.
func (command *catalogCommand) Aliases() []catalogAlias {
	var aliases []catalogAlias
	for index := range command.PipeOperations {
		operation := &command.PipeOperations[index]
		if operation.Source != pipeSourceAlias {
			continue
		}
		aliases = append(aliases, catalogAlias{
			Name: operation.Name, Description: operation.Description, Expansion: operation.Expansion,
		})
	}
	return aliases
}

// The availability values an operator declares, and the order the surfaces
// present them in. An operator carrying anything else is refused by name rather
// than published under a label nobody wrote.
const (
	availabilityAlways        = "always"
	availabilityWithRows      = "with-rows"
	availabilityWhenStreaming = "when-streaming"
	availabilityLocalOnly     = "local-only"
)

// availabilityOrder is the presentation order, widest availability first. It is
// a slice rather than a map because the order IS the published contract and a
// Go map states none.
var availabilityOrder = []string{
	availabilityAlways, availabilityWithRows, availabilityWhenStreaming, availabilityLocalOnly,
}

// availabilityLabels name each availability for a reader.
var availabilityLabels = map[string]string{
	availabilityAlways:        "Always",
	availabilityWithRows:      "With rows",
	availabilityWhenStreaming: "While streaming",
	availabilityLocalOnly:     "Local process only",
}

// modeLabels name each command mode for a reader.
var modeLabels = map[string]string{
	"daemon": "Daemon", "read-only": "Read-only", "offline": "Offline",
}

// taskSupportLabels say what each MCP task-support level means for a reader.
// The wording is the extension's own (ze-extensions.yang, extension
// task-support): a level a reader cannot interpret is a level nobody acts on.
var taskSupportLabels = map[string]string{
	"required":  "required: the MCP server always answers with a task handle",
	"optional":  "optional: the MCP call is synchronous",
	"forbidden": "forbidden: the MCP server never answers with a task handle",
}

// taskSupportDefault is what a command that declares no level takes. The
// default is stated rather than left blank, because "nothing is declared" is
// the answer to a question a reader still has.
const taskSupportDefault = "optional: the MCP call is synchronous, which is the default"

// backendsUnrestricted is what an empty backend list means: the command model
// restricts the command to no backend, so every backend implements it.
const backendsUnrestricted = "any backend"

// subcommandsNone is what an empty subcommand list means. The page and the
// mirror read one constant so the two cannot state the absence differently.
const subcommandsNone = "none: this command takes no subcommand"

// argumentValuesAny is what an argument with no closed set accepts. The absence
// is a fact about the argument's type, so the surfaces state it rather than
// leaving the reader with an empty cell.
const argumentValuesAny = "any value of this type"

// operatorClassLabels name each operator class for a reader.
var operatorClassLabels = map[string]string{
	"global": "Output and control", "stream": "Streaming", "data": "Row data",
}

// loadCommandCatalog reads the catalog this build published.
//
// It fails when the file is absent rather than publishing an empty command
// surface: an empty catalog would leave 398 pages unwritten and every check
// downstream would read the absence as success.
func loadCommandCatalog(output string) ([]catalogCommand, error) {
	path := filepath.Join(output, filepath.FromSlash(catalogFile))
	content, err := os.ReadFile(path) //nolint:gosec // a site build reads the artifact it was pointed at
	if err != nil {
		return nil, fmt.Errorf("read the published command catalog %s: %w", path, err)
	}
	var commands []catalogCommand
	if err := json.Unmarshal(content, &commands); err != nil {
		return nil, fmt.Errorf("read the published command catalog %s: %w", path, err)
	}
	if len(commands) == 0 {
		return nil, fmt.Errorf("the published command catalog %s names no command", path)
	}
	sort.Slice(commands, func(left, right int) bool { return commands[left].Path < commands[right].Path })
	for index := range commands {
		if err := (&commands[index]).validate(); err != nil {
			return nil, err
		}
	}
	return commands, nil
}

// validate refuses a command the surfaces cannot render honestly.
//
// An operator whose availability nothing names would be published without its
// qualifier, and the qualifier is part of the contract: a reader who cannot see
// that `match` needs rows will pipe into it and get an error.
func (command *catalogCommand) validate() error {
	if command.Path == "" {
		return fmt.Errorf("the published command catalog holds a command with no path")
	}
	if command.Mode == "" {
		return fmt.Errorf("command %q states no mode", command.Path)
	}
	for index := range command.PipeOperations {
		operation := &command.PipeOperations[index]
		switch operation.Source {
		case pipeSourceGeneric, pipeSourceOverride, pipeSourceCommand, pipeSourceAlias:
			// The protocol is published beside a provider's operation alone,
			// so on any other entry it would vanish in silence.
			if operation.Protocol != "" {
				return fmt.Errorf("command %q: pipe operation %q of source %q names the protocol %q, "+
					"which only a provider operation carries", command.Path, operation.Name, operation.Source,
					operation.Protocol)
			}
		case pipeSourceProvider:
			// A line reaches a provider's operation only by selecting its
			// protocol, so one published without it names no way to reach it.
			if operation.Protocol == "" {
				return fmt.Errorf("command %q: provider pipe operation %q names no protocol",
					command.Path, operation.Name)
			}
		default:
			return fmt.Errorf("command %q: pipe operation %q names the unknown source %q",
				command.Path, operation.Name, operation.Source)
		}
	}
	for _, operator := range command.Operators() {
		if _, known := availabilityLabels[operator.Available]; !known {
			return fmt.Errorf("command %q: operator %q declares the unknown availability %q",
				command.Path, operator.Name, operator.Available)
		}
	}
	if err := validateCommandFailures(command.Path, command.Failures); err != nil {
		return err
	}
	if err := validateCommandExamples(command.Path, command.Examples); err != nil {
		return err
	}
	return nil
}

// validateCommandExamples checks that every declared example carries both a
// command invocation and a summary.
func validateCommandExamples(commandPath string, examples []catalogExample) error {
	for index, example := range examples {
		if strings.TrimSpace(example.Command) == "" {
			return fmt.Errorf("command %q: example %d states no command", commandPath, index)
		}
		if strings.TrimSpace(example.Summary) == "" {
			return fmt.Errorf("command %q: example %d states no summary", commandPath, index)
		}
	}
	return nil
}

// validateCommandFailures checks that every declared failure carries both an
// operator-visible message and a corrective fix.
func validateCommandFailures(commandPath string, failures []commandFailure) error {
	for index, failure := range failures {
		if strings.TrimSpace(failure.Message) == "" {
			return fmt.Errorf("command %q: failure %d states no message", commandPath, index)
		}
		if strings.TrimSpace(failure.Fix) == "" {
			return fmt.Errorf("command %q: failure %d states no fix", commandPath, index)
		}
	}
	return nil
}

// loadHiddenCommandFailures reads the hidden-command failure catalog this build
// published. When the file is absent (for example in a unit-test fixture that
// stages only data/cli-commands.json), it returns nil with no error so the
// hidden-commands section is omitted. Malformed JSON or incomplete entries are
// refused.
func loadHiddenCommandFailures(output string) ([]hiddenCommandFailure, error) {
	path := filepath.Join(output, filepath.FromSlash(hiddenCommandFailuresFile))
	content, err := os.ReadFile(path) //nolint:gosec // a site build reads the artifact it was pointed at
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the published hidden command failures %s: %w", path, err)
	}
	var entries []hiddenCommandFailure
	if err := json.Unmarshal(content, &entries); err != nil {
		return nil, fmt.Errorf("read the published hidden command failures %s: %w", path, err)
	}
	sort.Slice(entries, func(left, right int) bool { return entries[left].Path < entries[right].Path })
	for index := range entries {
		entry := &entries[index]
		if strings.TrimSpace(entry.Path) == "" {
			return nil, fmt.Errorf("the published hidden command failures %s holds an entry with no path", path)
		}
		if strings.TrimSpace(entry.Owner) == "" {
			return nil, fmt.Errorf("hidden command %q states no owner", entry.Path)
		}
		if len(entry.Failures) == 0 {
			return nil, fmt.Errorf("hidden command %q declares no failures", entry.Path)
		}
		if err := validateCommandFailures(entry.Path, entry.Failures); err != nil {
			return nil, err
		}
	}
	return entries, nil
}

// commandSlugSeparator matches every run this slugifier collapses to one dash.
var commandSlugSeparator = regexp.MustCompile(`[^a-z0-9]+`)

// commandSlug answers the URL segment and the anchor id of one command.
//
// It is derived from the registry PATH and never from the invocation form, so
// the page's own anchor, its detail page's directory and the identity the
// documentation drift check reads are one value rather than three.
func commandSlug(path string) string {
	return strings.Trim(commandSlugSeparator.ReplaceAllString(strings.ToLower(path), "-"), "-")
}

// Typed uses the same required values as the Markdown command catalog.
func (command *catalogCommand) Typed() string {
	return clicatalog.Typed(command.Path, command.Usage)
}

// commandModeLabel answers the reader's word for one mode, or the raw value
// when the catalog states a mode this site has no word for.
func commandModeLabel(mode string) string {
	if label, known := modeLabels[mode]; known {
		return label
	}
	return mode
}

// commandTaskSupportLabel answers what a command's task-support level means for
// a reader: the default when the command declares none, and the raw value when
// the catalog states a level this site has no wording for.
func commandTaskSupportLabel(level string) string {
	if level == "" {
		return taskSupportDefault
	}
	if label, known := taskSupportLabels[level]; known {
		return label
	}
	return level
}

// argumentRequiredLabel answers whether an argument is owed. Both command
// surfaces ask that question with the word "required" and answer it with this
// one, so a reader meets one vocabulary on either page.
func argumentRequiredLabel(argument catalogArg) string {
	if argument.Mandatory {
		return "yes"
	}
	return "no"
}

// pipeDisplayName answers how a command pipe is written for a reader: its name,
// any declared selector keys, and a value placeholder when the pipe takes one.
func pipeDisplayName(pipe catalogPipe) string {
	switch len(pipe.Keys) {
	case 0:
		if pipe.Argument != pipeArgumentNone {
			return pipe.Name + " <value>"
		}
		return pipe.Name
	case 1:
		return pipe.Name + " " + pipe.Keys[0] + " <value>"
	default:
		return pipe.Name + " <" + strings.Join(pipe.Keys, "|") + "> <value>"
	}
}

// operatorsByAvailability groups one command's operators, in availabilityOrder.
//
// An operator marked local-only appears twice: once under the availability it
// declares, and once under local-only. Both facts are true of it and the page
// states both, which is what the retired renderer did.
func operatorsByAvailability(command *catalogCommand) map[string][]string {
	grouped := make(map[string][]string, len(availabilityOrder))
	for _, operator := range command.Operators() {
		grouped[operator.Available] = append(grouped[operator.Available], operator.Name)
		if operator.LocalOnly {
			grouped[availabilityLocalOnly] = append(grouped[availabilityLocalOnly], operator.Name)
		}
	}
	return grouped
}

// The group sizes that decide how the catalog page splits its tables. A verb
// with more commands than commandGroupMax is split by subject, and a subject
// with fewer than commandSubgroupMin joins the verb's catch-all rather than
// becoming a one-row table of its own.
const (
	commandGroupMax    = 20
	commandSubgroupMin = 4
)

// commandGroup is one labeled table of the catalog page.
//
// The commands are pointers into the slice loadCommandCatalog answered, so
// grouping the 398-entry catalog copies no command.
type commandGroup struct {
	Label    string
	Commands []*catalogCommand
}

// groupCommands splits the catalog into the tables a reader scans.
//
// The rule is the retired renderer's, and it exists because `show` alone holds
// 254 commands across 67 subjects: splitting every subject out gives dozens of
// one-row tables, and splitting none gives one table nobody can scan. So a verb
// under the maximum stays whole, a frequent subject takes its own table, and
// the long tail shares the verb's "(other)" table.
func groupCommands(commands []catalogCommand) []commandGroup {
	byVerb := make(map[string][]*catalogCommand, len(commands))
	verbs := make([]string, 0, len(commands))
	for index := range commands {
		command := &commands[index]
		verb, _, _ := strings.Cut(command.Path, " ")
		if _, seen := byVerb[verb]; !seen {
			verbs = append(verbs, verb)
		}
		byVerb[verb] = append(byVerb[verb], command)
	}
	slices.Sort(verbs)

	groups := make([]commandGroup, 0, len(verbs))
	for _, verb := range verbs {
		entries := byVerb[verb]
		if len(entries) <= commandGroupMax {
			groups = append(groups, commandGroup{Label: verb, Commands: entries})
			continue
		}
		groups = append(groups, splitVerbBySubject(verb, entries)...)
	}
	return groups
}

// splitVerbBySubject breaks one oversized verb into its frequent subjects plus
// one catch-all. The catalog arrives sorted by path, so each bucket stays
// sorted without a second sort.
func splitVerbBySubject(verb string, entries []*catalogCommand) []commandGroup {
	bySubject := make(map[string][]*catalogCommand, len(entries))
	subjects := make([]string, 0, len(entries))
	for _, command := range entries {
		fields := strings.Fields(command.Path)
		subject := ""
		if len(fields) > 1 {
			subject = fields[1]
		}
		if _, seen := bySubject[subject]; !seen {
			subjects = append(subjects, subject)
		}
		bySubject[subject] = append(bySubject[subject], command)
	}
	slices.Sort(subjects)

	groups := make([]commandGroup, 0, len(subjects)+1)
	var other []*catalogCommand
	for _, subject := range subjects {
		bucket := bySubject[subject]
		if len(bucket) < commandSubgroupMin {
			other = append(other, bucket...)
			continue
		}
		label := verb
		if subject != "" {
			label = verb + " " + subject
		}
		groups = append(groups, commandGroup{Label: label, Commands: bucket})
	}
	if len(other) != 0 {
		sort.Slice(other, func(left, right int) bool { return other[left].Path < other[right].Path })
		groups = append(groups, commandGroup{Label: verb + " (other)", Commands: other})
	}
	return groups
}

// writePublishedPage writes one page and its Markdown mirror into the artifact.
//
// The two are written together because the mirror contract is per PAGE: every
// published route carries an index.md beside its index.html, and `./le site
// check` reports a route that carries only one of them.
func writePublishedPage(output, dest, page, mirror string) error {
	route := "/" + strings.TrimSuffix(dest, pageIndexFile)
	page, mirror, err := versionPageLinks(page, mirror, route)
	if err != nil {
		return fmt.Errorf("publish %s: %w", route, err)
	}
	if err := os.MkdirAll(output, 0o755); err != nil { //nolint:gosec // Published web content.
		return err
	}
	root, err := os.OpenRoot(output)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck // The individual file operations own the write verdict.
	published := versionPath(dest)
	parent, err := openCopyParent(root, filepath.Dir(filepath.FromSlash(published)))
	if err != nil {
		return err
	}
	if err := parent.Close(); err != nil {
		return err
	}
	path := filepath.Join(output, filepath.FromSlash(published))
	if err := writeAtomicFile(path, []byte(page), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := writeMarkdownMirror(path, mirror); err != nil {
		return err
	}
	if published == dest {
		return nil
	}
	return retirePreviousPages(root, published)
}
