// Design: docs/architecture/api/commands.md -- the local route of `show interface`
// Related: register.go -- registers showInterfaceLocal under `show interface`
// Related: main.go -- loadKernelBackend, the backend load this route shares with Run
//
// `ze show interface` is a plain local command: it describes the host the
// caller runs on, so it answers in the caller's process. It answers from the
// producer the daemon's `show interface` answers from (iface.ShowInterfaceQuery),
// so one line gives one answer on both routes, and the one-word shorthand
// (`ze show interface eth0`, `ze show interface errors`), which the judgment
// hands this handler as its pipe form, answers as that pipe form does. The
// handler answers data, and the route renders it through the pipe chain the
// operator typed (`ze show interface '|' json`), as the daemon route does.

package cli

import (
	"github.com/ze-software/ze/internal/component/command"
	ifacepkg "github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// showInterfaceLocal answers `ze show interface`. InvokeLocal has judged the
// line: a word typed after the command arrives as its view or its `| limit
// name`, and a token left is a flag the command does not declare, which is
// refused by name (refuseShowInterfaceTokens). Every refusal is answered
// before the backend is loaded, so a refused line never touches it.
func showInterfaceLocal(validated command.ValidatedArgs) (answer command.LocalAnswer) {
	query, refusal := judgeShowInterface(validated)
	if refusal != nil {
		return command.LocalRefusal(1, command.LocalErrorLine(refusal))
	}
	closeBackend, loadRefusal := loadKernelBackend()
	if loadRefusal != nil {
		return command.LocalRefusal(1, command.LocalErrorLine(loadRefusal))
	}
	defer func() {
		if warning := closeBackend(); warning != nil {
			answer.Diagnostic += "warning: " + warning.Error() + "\n"
		}
	}()
	return answerShowInterface(query)
}

// judgeShowInterface answers the query the judged line asks, or the refusal
// of a token the judgment left or of its pipe operations. It reads no
// backend, so showInterfaceLocal answers every refusal before it loads one.
func judgeShowInterface(validated command.ValidatedArgs) (ifacepkg.ShowInterfaceQuery, error) {
	if refusal := refuseShowInterfaceTokens(validated.Tokens()); refusal != nil {
		return ifacepkg.ShowInterfaceQuery{}, refusal
	}
	// NewShowInterfaceQuery answers a *opererr.Error: returned as it is, its
	// nil would reach the caller as a non-nil error and refuse every line.
	query, refusal := ifacepkg.NewShowInterfaceQuery(validated.PipeOperations())
	if refusal != nil {
		return ifacepkg.ShowInterfaceQuery{}, refusal
	}
	return query, nil
}

// answerShowInterface answers query from the loaded backend: the payload the
// daemon answers, for the route to render.
func answerShowInterface(query ifacepkg.ShowInterfaceQuery) command.LocalAnswer {
	payload, refusal := query.Answer()
	if refusal != nil {
		return command.LocalRefusal(1, command.LocalErrorLine(refusal))
	}
	return command.LocalAnswer{Payload: payload}
}

// refuseShowInterfaceTokens refuses the tokens the judgment left: `show
// interface` declares no flag (registry.RegisterCommandFlags), so every flag
// is refused by name, a rendering flag with the pipe that renders its format
// (`show interface | json`). The judgment turned every other word into a view
// or a `| limit` value, or refused it, and keeps a word as a token only on a
// line holding an undeclared flag, which is refused first. A token left with
// no flag before it would be a word nobody judged, so it is refused too.
func refuseShowInterfaceTokens(tokens []string) error {
	if refusal := command.RefuseUndeclaredFlags(ifacepkg.ShowInterfaceCommand, tokens); refusal != nil {
		return refusal
	}
	if len(tokens) == 0 {
		return nil
	}
	var problem textbuf.Buffer
	problem.Str("ze show interface: unexpected word ").Quoted(tokens[0])
	return opererr.New(problem.String(),
		"the word was never judged as a view or an interface name",
		"show interface | limit name <name>")
}
