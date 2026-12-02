// Design: (none -- new feature, shell completion generation)
// Overview: main.go -- completion dispatch
// Related: bash.go -- bash completion uses words at tab time
// Related: zsh.go -- zsh completion uses words at tab time
// Related: fish.go -- fish completion uses words at tab time
// Related: nushell.go -- nushell completion uses words at tab time
// Related: peers.go -- dynamic peer selector completion from running daemon

package completion

import (
	"io"
	"os"
	"strings"

	cli "github.com/ze-software/ze/internal/component/cli/client"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/completion/script"
)

// words outputs tab-separated "word\tdescription" pairs for shell completion.
// Called by shell completion scripts at tab time to get contextual completions.
// Delegates to command.TreeCompleter so CLI interactive and shell completion
// share the same walker and ValueHints.
//
// Usage:
//
//	ze completion words <verb> [path...] — the command tree under `ze <verb>`
//	ze completion words <root> [path...] — the sub-verbs a root command registers
func words(args []string) int {
	return writeWords(os.Stdout, args)
}

// writeWords writes completion pairs to w. Separated for testability.
func writeWords(w io.Writer, args []string) int {
	if len(args) == 0 {
		return 0
	}

	tree, path, err := completionTree(args)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // one-shot error to stderr
		return 1
	}
	if tree == nil {
		return 0
	}

	tc := command.NewTreeCompleter(tree)

	// Build input string from path args. Trailing space signals "list all
	// children" (no prefix filter) -- the shell handles its own filtering.
	var tb textbuf.Buffer
	input := tb.Join(path, " ").String()
	if len(path) > 0 {
		input = tb.Reset().Str(input).Byte(' ').String()
	}

	suggestions := tc.Complete(input)
	for _, s := range suggestions {
		// Skip pipe operators -- not relevant for shell completion.
		if s.Type == "pipe" {
			continue
		}
		if err := writeCompletionRecord(w, s.Text, s.Description); err != nil {
			return 1
		}
	}
	return 0
}

// writeCompletionRecord writes one shell-completion record in the shape every
// Ze completion script reads (script.WriteRecord, which owns the format and
// its folding of a multi-line summary).
func writeCompletionRecord(w io.Writer, candidate, summary string) error {
	return script.WriteRecord(w, candidate, summary)
}

// completionTree answers the tree args complete against and the path left to
// walk in it. A nil tree with no error means args name nothing completable.
// The error is the YANG loader's refusal of the schema.
func completionTree(args []string) (*command.Node, []string, error) {
	args, pending := flagContext(args)
	if pending != registry.FlagValueNone {
		return nil, nil, nil
	}
	if len(args) == 0 {
		return nil, nil, nil
	}
	// A canonical verb roots a tree of its own, so completion walks that tree
	// relative to the verb. The set is command.Verbs rather than a list written
	// here, so a verb added to the vocabulary completes without a second edit.
	// When a registered root shares the verb's spelling (`ze resolve` is both),
	// its sub-verbs supplement the verb tree rather than shadowing it.
	if command.IsVerb(args[0]) {
		tree, err := cli.BuildVerbCommandTree(args[0])
		if err != nil {
			return nil, nil, err
		}
		rootTree, found, err := rootCommandTree(args[0])
		if err != nil {
			return nil, nil, err
		}
		if found {
			mergeMissingChildren(tree, rootTree)
		}
		return tree, args[1:], nil
	}
	tree, found, err := rootCommandTree(args[0])
	if err != nil {
		return nil, nil, err
	}
	if found {
		return tree, args[1:], nil
	}
	return nil, nil, nil
}

// mergeMissingChildren copies any top-level sub-verb children from src that
// dst does not already hold, so a root sharing a canonical verb's spelling
// adds its own sub-verbs without replacing the verb's YANG command tree.
func mergeMissingChildren(dst, src *command.Node) {
	if dst == nil {
		return
	}
	if src == nil {
		return
	}
	if len(src.Children) == 0 {
		return
	}
	if dst.Children == nil {
		dst.Children = make(map[string]*command.Node, len(src.Children))
	}
	for name, child := range src.Children {
		if _, exists := dst.Children[name]; !exists {
			dst.Children[name] = child
		}
	}
}

// rootCommandTree builds the tree of the registered root command name; found
// is false when none is registered. The error is the YANG loader's refusal of
// the schema, met while merging the `show` descriptions.
func rootCommandTree(name string) (*command.Node, bool, error) {
	for _, cmd := range registry.ListRoot() {
		if cmd.Name != name {
			continue
		}
		root := &command.Node{Name: name, ShortHelp: cmd.Meta.ShortHelp}
		subs := cmd.Meta.ResolveSubs()
		if subs != "" {
			root.Children = make(map[string]*command.Node)
			for _, verb := range rootSubVerbs(subs) {
				root.Children[verb.Name] = &command.Node{Name: verb.Name, ShortHelp: verb.Hint}
			}
		}
		if err := mergeShowDescriptions(name, root); err != nil {
			return nil, false, err
		}
		if name == "env" {
			wireEnvKeyHints(root)
		}
		return root, true, nil
	}
	return nil, false, nil
}

// rootSubVerb is one second word a root's Subs hint names, with the rest of
// its item as the hint a completion shows beside it.
type rootSubVerb struct {
	Name string
	Hint string
}

// rootSubVerbs answers the second words a root's registered Subs hint names:
// the first word of each comma-separated item, kept only when it is a word an
// operator types. Subs is a one-line hint for humans (registry.Meta), so an
// item can open with a flag (`-c`), an optional group (`[`), a placeholder
// (`<plugin-name>`) or a number; none of those is a verb. Both `ze completion
// words <root>` and the generated shell scripts read this one parser.
func rootSubVerbs(subs string) []rootSubVerb {
	var verbs []rootSubVerb
	for item := range strings.SplitSeq(subs, ",") {
		name, hint, _ := strings.Cut(strings.TrimSpace(item), " ")
		if !isSubVerbWord(name) {
			continue
		}
		verbs = append(verbs, rootSubVerb{Name: name, Hint: hint})
	}
	return verbs
}

// isSubVerbWord reports whether word is spelled like a command verb: a
// lowercase letter, then lowercase letters, digits or hyphens.
func isSubVerbWord(word string) bool {
	if word == "" {
		return false
	}
	if word[0] < 'a' {
		return false
	}
	if word[0] > 'z' {
		return false
	}
	for i := 1; i < len(word); i++ {
		c := word[i]
		if c >= 'a' && c <= 'z' {
			continue
		}
		if c >= '0' && c <= '9' {
			continue
		}
		if c == '-' {
			continue
		}
		return false
	}
	return true
}

func mergeShowDescriptions(name string, root *command.Node) error {
	if root.Children == nil {
		return nil
	}
	showTree, err := cli.BuildVerbCommandTree(command.VerbShow)
	if err != nil {
		return err
	}
	src := showTree.Children[name]
	if src == nil || src.Children == nil {
		return nil
	}
	for childName, child := range root.Children {
		if child.ShortHelp == "" {
			if srcChild, ok := src.Children[childName]; ok && srcChild.ShortHelp != "" {
				child.ShortHelp = srcChild.ShortHelp
			}
		}
	}
	return nil
}

func wireEnvKeyHints(root *command.Node) {
	if root.Children == nil {
		return
	}
	for _, leaf := range []string{"get", "registered"} {
		if node, ok := root.Children[leaf]; ok {
			node.ValueHints = command.EnvValueHints
		}
	}
}
