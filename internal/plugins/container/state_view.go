// Design: docs/architecture/container/runtime.md -- shared state view and pipe helpers for container commands
// Related: list_cmd.go -- show container list handler
// Related: command_detail.go -- show container list | extensive detail builder
// Related: command_log.go -- show container log handler

package container

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/suggest"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// Pipe names and argument spellings shared between Stage 1 declarations,
// in-core registrations, and command handlers.
const (
	pipeOpLimit     = "limit"
	pipeOpExtensive = "extensive"
	pipeArgText     = "text"
	pipeArgNone     = "none"
	fixShowList     = "ze show container list"
)

// stateViewOf returns one ContainerFacts snapshot per configured container,
// sorted by name, taken under a single hold of the supervisor lock.
func stateViewOf(sup *supervisor) []ContainerFacts {
	sup.mu.Lock()
	defer sup.mu.Unlock()
	facts := make([]ContainerFacts, 0, len(sup.desired))
	for name := range sup.desired {
		facts = append(facts, sup.containerFactsLocked(name))
	}
	slices.SortFunc(facts, func(a, b ContainerFacts) int { return strings.Compare(a.Name, b.Name) })
	return facts
}

// configuredNames returns the sorted names of all currently configured
// containers.
func (s *supervisor) configuredNames() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	names := make([]string, 0, len(s.desired))
	for name := range s.desired {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// extractSingleLimitName reads at most one `| limit name <name>` operation from
// pipe, refusing duplicates with command.LimitFix.
func extractSingleLimitName(cmdPath string, pipe []sdk.PipeOperation) (name string, present bool, refusal *opererr.Error) {
	for _, op := range pipe {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			continue
		}
		if len(op.Args) != 2 {
			continue
		}
		if !strings.EqualFold(op.Args[0], leafName) {
			continue
		}
		if present {
			return "", false, opererr.New(
				cmdPath+": multiple limit name filters are not supported",
				cmdPath+" narrows to one container name at a time",
				command.LimitFix(cmdPath, leafName),
			)
		}
		name = op.Args[1]
		present = true
	}
	return name, present, nil
}

// hasPipeOp reports whether pipe contains an operation with the given name
// (compared case-insensitively).
func hasPipeOp(pipe []sdk.PipeOperation, opName string) bool {
	for _, op := range pipe {
		if strings.EqualFold(op.Name, opName) {
			return true
		}
	}
	return false
}

// unknownContainerError builds the E-1 refusal for a command targeting a
// container name not present in the configuration, including the closest
// configured name when one is within suggest.Command's edit distance.
func unknownContainerError(name string, configured []string) *opererr.Error {
	problem := "no container named " + name + " is configured"
	if closest := suggest.Command(name, configured); closest != "" {
		problem += "; closest configured name: " + closest
	}
	return opererr.New(
		problem,
		"the command acts on configured containers only",
		fixShowList,
	)
}
