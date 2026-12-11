// Design: docs/architecture/cli/output-and-pipes.md -- show sysctl subjects narrowed with | limit
// Related: register.go -- OnExecuteCommand dispatch, commandDecls, pipeDecls readers

package sysctl

import (
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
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

	// heldSysctlKeysShown bounds the registered keys an unknown key's refusal
	// lists; `show sysctl keys` lists them all.
	heldSysctlKeysShown = 16
)

// answerSysctlKeys answers `show sysctl keys`: the catalog of registered
// keys, or with `| limit key <key>` the detail of that key. The dispatcher
// judged the key's form (sysctl-key); a well-formed key that neither the
// registry, the store nor the kernel holds is refused here, listing
// registered keys, because its detail would carry the key alone.
func (s *store) answerSysctlKeys(pipes []sdk.PipeOperation) (any, error) {
	key, narrowed, err := sysctlLimitValue(pipes, limitKeyKey, fixShowSysctlKey)
	if err != nil {
		return nil, err
	}
	if narrowed {
		detail, held := s.describeKey(key)
		if !held {
			return nil, unknownSysctlKey(key, sysctlKeyNames())
		}
		return detail, nil
	}
	return listKnownKeys(), nil
}

// answerSysctlProfiles answers `show sysctl profiles`: the catalog of
// registered profiles, or with `| limit profile <name>` the detail of that
// profile, refusing a name the profile registry does not hold.
func answerSysctlProfiles(pipes []sdk.PipeOperation) (any, error) {
	profile, narrowed, err := sysctlLimitValue(pipes, limitKeyProfile, fixShowSysctlProfile)
	if err != nil {
		return nil, err
	}
	if narrowed {
		detail, held := describeProfile(profile)
		if !held {
			return nil, unknownSysctlProfile(profile, sysctlProfileNames())
		}
		return detail, nil
	}
	return listProfiles(), nil
}

// unknownSysctlKey refuses `| limit key <key>` for a key that neither the key
// registry, the store nor the kernel holds, listing at most
// heldSysctlKeysShown registered keys, so such a key never answers a detail
// that carries the key alone.
func unknownSysctlKey(key string, held []string) error {
	var problem textbuf.Buffer
	problem.Str("unknown sysctl key ").Quoted(key)
	if len(held) == 0 {
		return opererr.New(problem.String(),
			"neither the sysctl key registry nor the kernel answers it, and no sysctl key is registered in this build",
			cmdShowSysctlKeys)
	}
	slices.Sort(held)
	var why textbuf.Buffer
	why.Str("neither the sysctl key registry nor the kernel answers it; the registered keys")
	if len(held) > heldSysctlKeysShown {
		why.Str(" (").Str(strconv.Itoa(heldSysctlKeysShown)).Str(" of ").Str(strconv.Itoa(len(held))).
			Str(", show sysctl keys lists them all)")
		held = held[:heldSysctlKeysShown]
	}
	why.Str(" are ").Join(held, ", ")
	return opererr.New(problem.String(), why.String(), cmdShowSysctlKeys)
}

// sysctlKeyNames answers the name of every key the registry holds, templates
// included (`net.ipv4.conf.<iface>.forwarding`).
func sysctlKeyNames() []string {
	keys := sysctlreg.All()
	names := make([]string, 0, len(keys))
	for i := range keys {
		names = append(names, keys[i].Name)
	}
	return names
}

// sysctlProfileNames answers the name of every profile the registry holds.
func sysctlProfileNames() []string {
	profiles := sysctlreg.AllProfiles()
	names := make([]string, 0, len(profiles))
	for i := range profiles {
		names = append(names, profiles[i].Name)
	}
	return names
}

// pipeDecls declares the `| limit` keys of the two sysctl catalogs and the
// value kind of each. It has two readers and MUST stay one function: init()
// puts it on the registry.Registration, and runSysctlPlugin sends it in the
// Stage 1 sdk.Registration.
func pipeDecls() []sdk.PipeDecl {
	return []sdk.PipeDecl{
		{
			Command:     cmdShowSysctlKeys,
			Name:        pipeOpLimit,
			Description: "Show the detail of one sysctl key",
			Argument:    "text",
			Keys:        []string{limitKeyKey},
			KeyValues:   []rpc.KeyValueDecl{{Key: limitKeyKey, Kind: valueKindSysctlKey}},
		},
		{
			Command:     cmdShowSysctlProfiles,
			Name:        pipeOpLimit,
			Description: "Show the detail of one sysctl profile",
			Argument:    "text",
			Keys:        []string{limitKeyProfile},
			KeyValues:   []rpc.KeyValueDecl{{Key: limitKeyProfile, Kind: command.ValueKindName}},
		},
	}
}

// showSysctlRetiredSpellings declares the retired `show sysctl key <key>` and
// `show sysctl profile <name>`, which reach `show sysctl` as words. The
// dispatcher answers each with the pipe that replaced it and refuses any other
// word after `show sysctl`; a word is never copied into the fix, because
// `show sysctl` has no `| limit` key to type it.
func showSysctlRetiredSpellings() []rpc.RetiredSpellingDecl {
	const (
		whyKey     = "show sysctl key was retired; one key's detail is show sysctl keys narrowed with | limit key"
		whyProfile = "show sysctl profile was retired; one profile's detail is show sysctl profiles narrowed with | limit profile"
	)
	return []rpc.RetiredSpellingDecl{
		{Pattern: limitKeyKey, Why: whyKey, Replacement: fixShowSysctlKey},
		{Pattern: limitKeyKey + " *", Why: whyKey, Replacement: fixShowSysctlKey},
		{Pattern: limitKeyProfile, Why: whyProfile, Replacement: fixShowSysctlProfile},
		{Pattern: limitKeyProfile + " *", Why: whyProfile, Replacement: fixShowSysctlProfile},
	}
}

// unknownSysctlProfile refuses `| limit profile <name>` for a profile the
// registry does not hold, listing the ones it holds: a name kind's owner
// refuses a name it does not hold, so an unknown profile never answers an
// empty detail.
func unknownSysctlProfile(name string, held []string) error {
	var problem textbuf.Buffer
	problem.Str("unknown sysctl profile ").Quoted(name)
	if len(held) == 0 {
		return opererr.New(problem.String(), "no sysctl profile is registered in this build", cmdShowSysctlProfiles)
	}
	slices.Sort(held)
	var why textbuf.Buffer
	why.Str("the registered sysctl profiles are ").Join(held, ", ")
	return opererr.New(problem.String(), why.String(), "show sysctl profiles | limit profile "+held[0])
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
