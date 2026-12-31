// Design: docs/architecture/fleet-config.md -- what a device lets its hub run
// Related: relay_grant.go -- RelayGrant, the profile the configuration of this device names
// Related: relay_authorizer.go -- relayAuthorizer, the class limit over that profile
// Related: cmd_fleet.go -- handleFleetDisable, which refuses a command of the hub

package managed

import (
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The word an operator of the hub types before the line, one for each class.
const (
	relayWordRead    = "run"
	relayWordOperate = "operate"
)

// tokenPipe separates the operations of a pipe chain in a typed token stream
// (command.TypedLineTokens).
const tokenPipe = "|"

// shellPipe is tokenPipe as the operator types it to `ze` in a shell.
const shellPipe = "'|'"

// RelayRequest is one command the hub asks this device to run. The name of the
// operator on the hub is not part of it, because it is audit data and decides
// nothing.
type RelayRequest struct {
	Line       string     // the command as typed on the hub, pipe chain included
	Class      RelayClass // the limit the hub stated
	Client     string     // the name this device has on the hub, for the fix of a refusal
	HubAddress string     // the address of the hub, for audit and accounting
}

// RelayCommand is a command of the hub this device agreed to hand to its
// dispatcher. Only AdmitRelayCommand makes one, so none exists without a granted
// profile and a class. It is for one dispatch of its own line.
type RelayCommand struct {
	request RelayRequest
	limit   *relayAuthorizer
}

// AdmitRelayCommand judges request before anything is dispatched. It refuses
// when grant names no profile, when the class is unknown, when the line cannot
// be read, when a pipe stage would write a file on this device, when the command
// holds a session or works in the private configuration workspace of one user,
// and when it would send a command to another device.
//
// local MUST be the device's local authorizer, which never asks a RADIUS or
// TACACS+ server, and nil until the daemon accepted its local users and
// profiles: before that, a profile the operator defined under a built-in name
// would be read as the built-in one. d MUST be the dispatcher that then runs the
// line. Anything missing refuses.
func AdmitRelayCommand(request *RelayRequest, grant RelayGrant, local aaa.Authorizer, d *plugindispatch.Dispatcher) (*RelayCommand, *opererr.Error) {
	policy, refusal := admitRelayBase(request, grant, local, d)
	if refusal != nil {
		return nil, refusal
	}
	words, err := command.TypedLineTokens(request.Line)
	if err != nil {
		return nil, opererr.Wrap(err,
			"this device cannot read the command its hub sent",
			"a quote or a backslash in it is not finished, so nothing was run",
			"correct the quotes of the command, then send it again")
	}
	if len(words) == 0 {
		return nil, opererr.New("the hub sent an empty command",
			"there is nothing to run on this device",
			relayLine(request.Client, relayWordRead, "show version"))
	}
	if stage := localOnlyStage(words); stage >= 0 {
		return nil, relayLocalStageRefusal(request, words, stage)
	}
	admitted := &RelayCommand{
		request: *request,
		limit:   &relayAuthorizer{profile: policy, class: request.Class},
	}
	admitted.limit.kindOf = relayCommandKind(d, admitted.limit.noteName)
	// The class is judged by the dispatcher, which alone knows whether the
	// command it resolves only reads. The answers that do not need it are given
	// here, before anything is dispatched. true is the reading that can refuse
	// least, so no command is refused here that the dispatcher admits.
	switch judged := admitted.limit.judge(words, true); judged {
	case relayJudgmentSession, relayJudgmentWorkspace, relayJudgmentRelay, relayJudgmentUnreadable:
		return nil, admitted.refusalOf(judged)
	case relayJudgmentNone, relayJudgmentProfile, relayJudgmentClass:
	}
	return admitted, nil
}

// AdmitRelayInspect judges a completion or help ask from the hub. Empty lines
// are permitted, and allowOpenQuote permits unfinished double quotes during
// completion.
func AdmitRelayInspect(request *RelayRequest, grant RelayGrant, local aaa.Authorizer, d *plugindispatch.Dispatcher, allowOpenQuote bool) (*RelayCommand, *opererr.Error) {
	policy, refusal := admitRelayBase(request, grant, local, d)
	if refusal != nil {
		return nil, refusal
	}
	admitted := &RelayCommand{
		request: *request,
		limit:   &relayAuthorizer{profile: policy, class: request.Class},
	}
	admitted.limit.kindOf = relayCommandKind(d, admitted.limit.noteName)
	if strings.TrimSpace(request.Line) == "" {
		return admitted, nil
	}
	words, err := inspectWords(request.Line, allowOpenQuote)
	if err != nil {
		return nil, opererr.Wrap(err,
			"this device cannot read the command its hub sent",
			"a quote or a backslash in it is not finished, so nothing ran",
			"correct the quotes of the command, then ask again")
	}
	if len(words) == 0 {
		return admitted, nil
	}
	switch judged := admitted.limit.judge(words, true); judged {
	case relayJudgmentSession, relayJudgmentWorkspace, relayJudgmentRelay, relayJudgmentUnreadable:
		return nil, admitted.refusalOf(judged)
	case relayJudgmentNone, relayJudgmentProfile, relayJudgmentClass:
	}
	return admitted, nil
}

func admitRelayBase(request *RelayRequest, grant RelayGrant, local aaa.Authorizer, d *plugindispatch.Dispatcher) (relayPolicy, *opererr.Error) {
	if refusal := grant.refusal(); refusal != nil {
		return nil, refusal
	}
	switch request.Class {
	case RelayClassRead, RelayClassOperate:
	case RelayClassUnspecified:
		return nil, relayClassUnknown()
	default: // the class arrives from the hub, so the set is open
		return nil, relayClassUnknown()
	}
	if d == nil {
		return nil, relayNotReady()
	}
	profile, _ := grant.Profile()
	policy, bound := bindRelayProfile(local, profile)
	if !bound {
		return nil, relayNotReady()
	}
	return policy, nil
}

func inspectWords(line string, allowOpenQuote bool) ([]string, error) {
	if !allowOpenQuote {
		return command.TypedLineTokens(line)
	}
	words, pipeAt, _, err := command.ScanInvocation(line)
	if pipeAt >= 0 {
		words, _, _, err = command.ScanInvocation(line[:pipeAt])
	}
	return words, err
}

// registeredName is the name of the builtin the line runs, with no argument, or
// "" for a command that no builtin has, such as one of a plugin. The caller MUST
// ask before it dispatches the line, because a builtin inside the command is
// judged by the same limit.
func (c *RelayCommand) registeredName() string {
	name := c.limit.named.Load()
	if name == nil {
		return ""
	}
	return *name
}

// Caller is the identity the command is dispatched with. It leaves
// RendersResidualChain false on purpose: the dispatcher then runs the pipe chain
// itself, and refuses a stage that writes a file.
func (c *RelayCommand) Caller() plugin.CallerIdentity {
	return plugin.CallerIdentity{
		Username:   relayIdentity,
		RemoteAddr: c.request.HubAddress,
		Surface:    managedhub.RelaySurface,
		Authorizer: c.limit,
	}
}

// Refusal answers the error the hub gets for err, what the dispatcher answered
// for this command. A refusal the class limit caused names the limit and the way
// around it. Every other error is err itself, so a refusal of the profile reads
// as it does for a local user who holds that profile.
func (c *RelayCommand) Refusal(err error) error {
	if refusal := c.limitRefusal(err); refusal != nil {
		return refusal
	}
	return err
}

// limitRefusal answers the refusal the class limit caused err with, or nil when
// err has another cause.
func (c *RelayCommand) limitRefusal(err error) *opererr.Error {
	if !isUnauthorized(err) {
		return nil
	}
	return c.refusalOf(relayJudgment(c.limit.last.Load()))
}

func isUnauthorized(err error) bool {
	if errors.Is(err, plugindispatch.ErrUnauthorized) {
		return true
	}
	return errors.Is(err, plugin.ErrStreamUnauthorized)
}

// refusalOf is the text of a judgment, or nil for one the limit did not refuse.
// It names the whole line the hub sent, also when the judged command is one
// inside it, because that is the line its operator can send again.
func (c *RelayCommand) refusalOf(judged relayJudgment) *opererr.Error {
	line, hidden := shownLine(c.request.Line)
	var problem textbuf.Buffer
	switch judged {
	case relayJudgmentClass:
		return opererr.New(
			problem.Str("this device did not run ").Quoted(line).Str(": Ze treats it as a command that can change the device").String(),
			"run on the hub is only for commands that read. A command that only a plugin declares counts as a change, "+
				"because a plugin does not say which of its commands only read",
			hidden+relayLine(c.request.Client, relayWordOperate, line))
	case relayJudgmentSession:
		return opererr.New(
			problem.Str("this device did not run ").Quoted(line).Str(": the command keeps a session open and reads what you type").String(),
			"a hub sends one command and reads its answer, so there is no session to type into",
			hidden+relayOnDevice(line))
	case relayJudgmentWorkspace:
		return opererr.New(
			problem.Str("this device did not run ").Quoted(line).Str(": it works in the private workspace of one user").String(),
			"each workspace belongs to one user of the device, and all commands of a hub run under one shared name, "+
				"so one operator of the hub would see the files of another",
			hidden+relayOnDevice(line))
	case relayJudgmentRelay:
		return opererr.New(
			problem.Str("this device did not run ").Quoted(line).Str(": it would send a command to another device").String(),
			"a command goes from a hub to its own devices and no further, so that each device grants its own hub only",
			hidden+relayOnDevice(line))
	case relayJudgmentUnreadable:
		return opererr.New(
			problem.Str("this device did not run ").Quoted(line).Str(": it names no command").String(),
			"without a command to judge, Ze cannot say whether your hub may run it",
			relayLine(c.request.Client, relayWordRead, "show version"))
	case relayJudgmentNone, relayJudgmentProfile:
		return nil
	}
	return nil
}

// isRelayedCall reports whether the hub sent the command cmdCtx runs. Both facts
// are set by RelayCommand.Caller and neither can be typed, so one is enough.
func isRelayedCall(cmdCtx *plugindispatch.CommandContext) bool {
	if cmdCtx == nil {
		return false
	}
	return cmdCtx.Surface == managedhub.RelaySurface || cmdCtx.Username == relayIdentity
}

// localOnlyStage answers the index in words of the pipe token before the first
// operation that only the operator's own process may run, such as save, and -1
// when there is none. The pipe catalog says which ones they are.
func localOnlyStage(words []string) int {
	catalog := command.PipeOperatorCatalog()
	for i, word := range words[:len(words)-1] {
		if word != tokenPipe {
			continue
		}
		for j := range catalog {
			if !catalog[j].LocalOnly {
				continue
			}
			if strings.EqualFold(words[i+1], catalog[j].Name) {
				return i
			}
		}
	}
	return -1
}

// relayLocalStageRefusal refuses the operation after the pipe token at stage. Its
// fix moves that operation, and what follows it, out of the quotes, where the
// hub's operator runs it.
func relayLocalStageRefusal(request *RelayRequest, words []string, stage int) *opererr.Error {
	var problem textbuf.Buffer
	operation := strings.ToLower(words[stage+1])
	word := relayWordRead
	if request.Class == RelayClassOperate {
		word = relayWordOperate
	}
	inner, hidden := shownLine(retypedLine(words[:stage], tokenPipe))
	outer := retypedLine(words[stage:], shellPipe)
	return opererr.New(
		problem.Str("this device did not run ").Quoted(config.DisplayCommand(request.Line)).
			Str(": a hub may not use | ").Str(operation).Str(" on a device").String(),
		"| "+operation+" writes a file where the command runs, which is this device and not the machine you type on",
		hidden+relayLine(request.Client, word, inner)+" "+outer)
}

// shownLine is line as a refusal shows it, with a secret value hidden, and what a
// fix that shows it then says first: the operator cannot run the command until
// that value is typed again. hidden is empty when no value is hidden.
func shownLine(line string) (shown, hidden string) {
	shown = config.DisplayCommand(line)
	if shown == line {
		return shown, ""
	}
	for _, placeholder := range []string{redact.Placeholder, config.SecretDataPlaceholder} {
		if strings.Contains(shown, placeholder) {
			return shown, "type the hidden value again in this command; "
		}
	}
	return shown, ""
}

// retypedLine writes typed tokens as a line that reads back as the same tokens.
// pipe is how the pipe between two operations is written: tokenPipe inside a
// quoted word, shellPipe where the shell reads the line.
func retypedLine(tokens []string, pipe string) string {
	written := make([]string, len(tokens))
	for i, token := range tokens {
		if token == tokenPipe {
			written[i] = pipe
			continue
		}
		written[i] = configtext.QuoteCommandWord(token)
	}
	return textbuf.Join(written, " ")
}

// shellLine writes line as it is typed after `ze` in a shell. The shell would take
// a bare pipe for its own, so each one is quoted. A line that holds no pipe, or
// that cannot be read, is answered as it is.
func shellLine(line string) string {
	words, err := command.TypedLineTokens(line)
	if err != nil {
		return line
	}
	if !slices.Contains(words, tokenPipe) {
		return line
	}
	return retypedLine(words, shellPipe)
}

func relayClassUnknown() *opererr.Error {
	return opererr.New(
		"the hub sent a command without saying whether it may change this device",
		"this device then cannot tell which commands to refuse, so it ran nothing",
		"run the same version of Ze on the hub and on this device, then send the command again")
}

func relayNotReady() *opererr.Error {
	return opererr.New(
		"this device cannot run a command of its hub yet",
		"the part of Ze that checks what a command may do is not running, so nothing was run",
		"wait until the device has started, then send the command again")
}

// relayLine is the command an operator types on the hub to run line on this
// device.
func relayLine(client, word, line string) string {
	device := "<name>"
	if client != "" {
		device = configtext.QuoteCommandWord(client)
	}
	return "on the hub: ze request fleet command device " + device + " " + word + " " + configtext.QuoteCommandWord(line)
}

// relayOnDevice is the fix of a command that only runs on the device itself.
func relayOnDevice(line string) string {
	return "log in to the device, then run: ze " + shellLine(line)
}
