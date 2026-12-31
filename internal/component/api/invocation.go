// Design: docs/architecture/api/commands.md -- preserve typed parameters until metadata is available.
package api

import (
	"strings"
	"unicode"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// prepareCommand reads one command generation for both construction and the
// read-only authorization decision. It builds the text before either the
// authorizer or executor sees it; transports never guess selector placement.
// The pipe list is written last, so the authorizer and the accounting record
// see the whole line that runs, chain included.
func (e *APIEngine) prepareCommand(input string, params map[string]string, pipe []command.PipeListElement) (string, bool, error) {
	built, readOnly, _, err := e.prepareCommandKind(input, params, pipe)
	return built, readOnly, err
}

func (e *APIEngine) prepareCommandKind(input string, params map[string]string, pipe []command.PipeListElement) (string, bool, plugin.RefusalKind, error) {
	var all []CommandMeta
	if e.commands != nil {
		var err error
		all, err = e.commands()
		if err != nil {
			return "", false, plugin.RefusalKindUnavailable, err
		}
	}
	// The metadata and the read-only decision are the bare command's: `show
	// network instance red <command>` runs <command>, and not the read-only
	// `show network instance`. The instance is put back once the line is built.
	bare, instance := command.BareLine(input)
	words, pipeAt, err := command.ScanExecution(bare)
	if err != nil {
		return "", false, plugin.RefusalKindLine, err
	}
	meta, err := invocationCommandMeta(words, all)
	if err != nil {
		return "", false, plugin.RefusalKindLine, err
	}
	built, err := buildInvocation(bare, params, words, pipeAt, meta)
	if err != nil {
		return "", false, plugin.RefusalKindLine, err
	}
	built, err = appendPipeList(built, words, pipe, meta)
	if err != nil {
		return "", false, plugin.RefusalKindLine, err
	}
	built, err = command.InstanceLine(built, instance)
	if err != nil {
		return "", false, plugin.RefusalKindLine, err
	}
	if meta == nil {
		return built, false, plugin.RefusalKindUnspecified, nil
	}
	return built, meta.ReadOnly, plugin.RefusalKindUnspecified, nil
}

// buildInvocation normalizes structured flags using the matched declaration.
// Exact paths take typed inline placement. An existing raw invocation is
// retained byte-for-byte and receives only a keyword suffix: it is never
// rebuilt, and supplied selector values are never inserted a second time.
//
// The parameters are written into the command part, before the first pipe
// outside quotes (pipeAt, from command.ScanExecution), so they reach the
// handler as arguments and the chain stays the chain the caller typed.
// WriteInvocation quotes a value holding a pipe or a quote, so no parameter
// opens an operation.
func buildInvocation(input string, params map[string]string, words []string, pipeAt int, meta *CommandMeta) (string, error) {
	if len(params) == 0 {
		return input, nil
	}
	if err := ValidateParams(params); err != nil {
		return "", err
	}
	var defs []command.InvocationArg
	if meta != nil {
		defs = make([]command.InvocationArg, len(meta.Params))
		for i, p := range meta.Params {
			defs[i] = command.InvocationArg{Name: p.Name, Anchor: p.Anchor, Flag: p.Flag, PositionalOnly: p.PositionalOnly}
		}
	}
	values, err := command.NormalizeInvocationFlags(defs, params)
	if err != nil {
		name := input
		if meta != nil {
			name = meta.Name
		}
		return "", command.InvocationFlagError(name, err)
	}
	commandPart, chain := input, ""
	if pipeAt >= 0 {
		commandPart = strings.TrimRightFunc(input[:pipeAt], unicode.IsSpace)
		chain = input[pipeAt:]
	}
	var output textbuf.Buffer
	if meta != nil && strings.EqualFold(strings.Join(words, " "), meta.Name) {
		command.WriteInvocation(&output, strings.Fields(meta.Name), defs, values)
	} else {
		output.Str(commandPart)
		command.WriteInvocation(&output, nil, defs, values)
	}
	if chain != "" {
		output.Byte(' ').Str(chain)
	}
	return output.String(), nil
}

// appendPipeList writes the route's pipe list (command.PipeListParameter)
// after the invocation built, so its stages run after the parameters and after
// any chain the caller typed in the line, in the order the list holds them.
// command.WritePipeList judges each name against the matched command's pipe
// operations and quotes each argument word. With no command matched there is
// no set to judge the names against, so the list is refused rather than
// written unjudged.
func appendPipeList(built string, words []string, pipe []command.PipeListElement, meta *CommandMeta) (string, error) {
	if len(pipe) == 0 {
		return built, nil
	}
	if meta == nil {
		var problem textbuf.Buffer
		problem.Str("Cannot apply the pipe list to ").Quoted(strings.Join(words, " ")).Str(": no command matches it")
		return "", opererr.New(problem.String(),
			"No command ran. A pipe list is judged against the pipe operations of the command it follows.",
			"ze help command")
	}
	var output textbuf.Buffer
	output.Str(built)
	if err := command.WritePipeList(&output, meta.Name, pipe); err != nil {
		return "", err
	}
	return output.String(), nil
}

// invocationCommandMeta uses the dispatcher's own token matcher and original
// declarations. It does not derive a second grammar from metadata spelling.
// Longest matching path wins. A match that reads a word of another command, no
// longer than itself, as a value its leaf refuses loses to that command, as it does
// in the dispatcher (command.TakesPathWord): to the longest one among the commands
// the line spells word for word. Two other distinct matches of one length are
// refused.
func invocationCommandMeta(words []string, all []CommandMeta) (*CommandMeta, error) {
	var selected *CommandMeta
	var selectors map[string]string
	for i := range all {
		meta := &all[i]
		if selected != nil && len(meta.Name) < len(selected.Name) {
			continue
		}
		_, bound, matched := command.MatchInvocationPath(words, meta.Name, meta.ArgDefs)
		if !matched {
			continue
		}
		if selected != nil && len(meta.Name) == len(selected.Name) && !strings.EqualFold(meta.Name, selected.Name) {
			if command.TakesPathWord(words, strings.Fields(meta.Name), meta.ArgDefs, bound, strings.Fields(selected.Name)) {
				continue
			}
			if !command.TakesPathWord(words, strings.Fields(selected.Name), selected.ArgDefs, selectors, strings.Fields(meta.Name)) {
				var problem, fix textbuf.Buffer
				problem.Str("Cannot choose a command for ").Quoted(strings.Join(words, " ")).
					Str(": both ").Quoted(selected.Name).Str(" and ").Quoted(meta.Name).Str(" match")
				fix.Str("ze help command ")
				command.WriteInvocationValue(&fix, meta.Name)
				return nil, opererr.New(problem.String(),
					"No command ran. Supply the complete unambiguous path and arguments shown by command help.", fix.String())
			}
		}
		selected, selectors = meta, bound
	}
	if len(selectors) == 0 {
		return selected, nil
	}
	path := strings.Fields(selected.Name)
	var named *CommandMeta
	for i := range all {
		meta := &all[i]
		if named != nil && len(meta.Name) < len(named.Name) {
			continue
		}
		if command.TakesPathWord(words, path, selected.ArgDefs, selectors, strings.Fields(meta.Name)) {
			named = meta
		}
	}
	if named != nil {
		return named, nil
	}
	return selected, nil
}
