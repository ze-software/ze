// Design: docs/architecture/cli/output-and-pipes.md -- show sysctl subjects narrowed with | limit
// Related: register.go -- OnExecuteCommand dispatch, commandDecls, pipeDecls readers

package sysctl

import (
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	cmdShowSysctl         = "show sysctl"
	cmdShowSysctlKeys     = "show sysctl keys"
	cmdShowSysctlProfiles = "show sysctl profiles"

	pipeOpLimit     = "limit"
	limitKeyKey     = "key"
	limitKeyProfile = "profile"

	fixShowSysctlKey     = "show sysctl keys | limit key <key>"
	fixShowSysctlProfile = "show sysctl profiles | limit profile <name>"
)

// pipeDecls declares the `| limit` keys of the two sysctl catalogs. It has
// two readers and MUST stay one function: init() puts it on the
// registry.Registration, and runSysctlPlugin sends it in the Stage 1
// sdk.Registration.
func pipeDecls() []sdk.PipeDecl {
	return []sdk.PipeDecl{
		{
			Command:     cmdShowSysctlKeys,
			Name:        pipeOpLimit,
			Description: "Show the detail of one sysctl key",
			Argument:    "text",
			Keys:        []string{limitKeyKey},
		},
		{
			Command:     cmdShowSysctlProfiles,
			Name:        pipeOpLimit,
			Description: "Show the detail of one sysctl profile",
			Argument:    "text",
			Keys:        []string{limitKeyProfile},
		},
	}
}

// sysctlLimitValue answers the value of `| limit <key> <value>` in pipes, and
// false when the chain holds none. It refuses a second value, an empty value,
// and a limit key the command does not declare.
func sysctlLimitValue(pipes []sdk.PipeOperation, key, fix string) (string, bool, error) {
	var value string
	var found bool
	for _, op := range pipes {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			continue
		}
		if len(op.Args) != 2 {
			return "", false, unknownSysctlLimit(key, fix)
		}
		if !strings.EqualFold(op.Args[0], key) {
			return "", false, unknownSysctlLimit(key, fix)
		}
		if op.Args[1] == "" {
			return "", false, opererr.New("empty sysctl limit value", "name one "+key, fix)
		}
		if found {
			return "", false, opererr.New("more than one sysctl limit value",
				"the detail view answers one "+key+" at a time", fix)
		}
		value, found = op.Args[1], true
	}
	return value, found, nil
}

func unknownSysctlLimit(key, fix string) error {
	var tb textbuf.Buffer
	tb.Str("this command narrows with | limit ").Str(key).Str(" <value> only")
	return opererr.New("unknown sysctl limit", tb.String(), fix)
}

// refuseSysctlPositional refuses a word typed after a `show sysctl` subject.
// The retired `show sysctl key <key>` and `show sysctl profile <name>` reach
// `show sysctl` as words and are named with the pipe that replaced each.
func refuseSysctlPositional(command string, args []string) error {
	if command == cmdShowSysctl {
		switch strings.ToLower(args[0]) {
		case limitKeyKey:
			return opererr.New(`"show sysctl key" is retired`,
				"one key's detail is show sysctl keys narrowed with | limit key", fixShowSysctlKey)
		case limitKeyProfile:
			return opererr.New(`"show sysctl profile" is retired`,
				"one profile's detail is show sysctl profiles narrowed with | limit profile", fixShowSysctlProfile)
		}
	}
	fix := cmdShowSysctl
	switch command {
	case cmdShowSysctlKeys:
		fix = fixShowSysctlKey
	case cmdShowSysctlProfiles:
		fix = fixShowSysctlProfile
	}
	return opererr.New(command+" takes no positional arguments",
		"narrow the answer with a pipe operation", fix)
}
