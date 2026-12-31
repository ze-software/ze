// Design: docs/architecture/cli/command-completion.md -- completion after a network instance
// Related: completer.go -- TreeCompleter.CompleteChecked, which hands a line of the instance form here
// Related: instance_line.go -- the grammar of the instance form and the commands that answer in one

package command

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// splitInstanceStart is SplitInstance for a line still being typed: it also
// takes the instance out of a line that ends at the name.
func splitInstanceStart(words []string) (bare []string, instance string) {
	if len(words) != instanceRestAt {
		return SplitInstance(words)
	}
	bare, instance = SplitInstance(append(slices.Clone(words), "rest"))
	if instance == "" {
		return words, ""
	}
	return bare[:1], instance
}

// instanceCandidates answers the word of the instance form that can follow
// words, the verb and what was typed of `network instance <name>`: a word of
// the form while a command of the verb answers in an instance, then the names
// of the instances (instanceNames).
func (c *TreeCompleter) instanceCandidates(words []string, partial string) ([]Suggestion, error) {
	if len(words) == 0 {
		return nil, nil
	}
	if len(words) > instanceNameAt {
		return nil, nil
	}
	if !answersInInstanceUnder(c.root, words[0]) {
		return nil, nil
	}
	form := []string{instanceWordNetwork, instanceWordInstance}
	typed := len(words) - 1
	for i := range typed {
		if !strings.EqualFold(words[i+1], form[i]) {
			return nil, nil
		}
	}
	if typed < len(form) {
		if !strings.HasPrefix(form[typed], partial) {
			return nil, nil
		}
		return []Suggestion{{Text: form[typed], Description: "One network instance", Type: SuggestionCommand}}, nil
	}
	return c.instanceNames(words, partial)
}

// instanceNames answers the names of the network instances that start with
// partial, after words, which end at the word `instance`.
//
// A name can be that of a customer, so this process never offers the names it
// knows (NetworkInstances). It asks for the values the argument of `show network
// instance` can take, through the query of the session: the daemon answers them
// only to a user who can run that command. A refusal is returned as the refusal
// of any other live value is. A tree with no such query, that of a process that
// has no daemon to ask, offers no name.
func (c *TreeCompleter) instanceNames(words []string, partial string) ([]Suggestion, error) {
	list := FindNode(c.root, []string{VerbShow, instanceWordNetwork, instanceWordInstance})
	if list == nil {
		return nil, nil
	}
	if list.ArgumentHints == nil {
		return nil, nil
	}
	// completeWords already asked for the arguments of the command itself.
	if res := c.resolve(words); res.node == list {
		return nil, nil
	}
	live, err := list.ArgumentHints(HintRequest{Partial: partial})
	if err != nil {
		return nil, err
	}
	var names []Suggestion
	for _, candidate := range live {
		if strings.HasPrefix(candidate.Text, partial) {
			names = append(names, candidate)
		}
	}
	return names, nil
}

// completeInInstance answers the candidates that follow bare, the words of the
// bare command typed for instance. It offers a command word that leads to a
// command that answers in an instance, and the words of a command that is one.
func (c *TreeCompleter) completeInInstance(bare []string, instance, partial string) ([]Suggestion, error) {
	ans, err := c.completeInInstanceAnswer("", bare, instance, partial, false, true)
	if err != nil {
		return nil, err
	}
	return ans.Suggestions, nil
}

func (c *TreeCompleter) completeInInstanceAnswer(rawInput string, bare []string, instance, partial string, quoteOpen, onRequest bool) (CompletionAnswer, error) {
	path := c.commandPath(bare)
	answers := AnswersInInstance(path)
	ans, err := c.completeWordsAnswer(rawInput, bare, instance, partial, quoteOpen, onRequest)
	if err != nil {
		return CompletionAnswer{}, err
	}
	if ans.Pending {
		return ans, nil
	}
	var offered []Suggestion
	for _, suggestion := range ans.Suggestions {
		if suggestion.Type == SuggestionCommand {
			var child textbuf.Buffer
			child.Str(path).Byte(' ').Str(suggestion.Text)
			if answersInInstanceUnder(c.root, child.String()) {
				offered = append(offered, suggestion)
			}
			continue
		}
		if !answers {
			continue
		}
		if providerOutsideInstance(path, suggestion.Text) {
			continue
		}
		offered = append(offered, suggestion)
	}
	ans.Suggestions = offered
	return ans, nil
}

// providerOutsideInstance reports whether protocol, on command, is answered by a
// provider that does not answer in a network instance, so the dispatcher refuses
// a line of the instance form that selects it.
func providerOutsideInstance(command, protocol string) bool {
	provider, found := ProtocolProviderFor(command, protocol)
	if !found {
		return false
	}
	return !AnswersInInstance(provider.HiddenCommand)
}

// stageInInstance answers suggestions, the candidates for stage, the pipe stage
// being typed, less each value of `| limit protocol` that command, typed for a
// network instance, refuses (providerOutsideInstance).
func stageInInstance(command, stage string, suggestions []Suggestion) []Suggestion {
	words := strings.Fields(stage)
	if len(words) < 2 {
		return suggestions
	}
	if !strings.EqualFold(words[0], pipeNameLimit) {
		return suggestions
	}
	if !strings.EqualFold(words[1], providerSelectorKey) {
		return suggestions
	}
	return slices.DeleteFunc(suggestions, func(suggestion Suggestion) bool {
		return providerOutsideInstance(command, suggestion.Text)
	})
}

// commandPath answers the leading words that name a command of the tree, with
// the argument words after it left out.
func (c *TreeCompleter) commandPath(words []string) string {
	res := c.resolve(words)
	return textbuf.Join(res.registered, " ")
}
