// Design: docs/architecture/config/environment.md -- option, then environment, then the operator's ze.conf
// Related: heartbeat_wire.go -- OperatorHeartbeat, the values the client announces
// Related: ../../resolve/cli/local_config.go -- ReadLocalConfig, the search for the operator's ze.conf

package sshclient

import (
	"errors"
	"io"
	"strconv"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	resolvecli "github.com/ze-software/ze/internal/component/resolve/cli"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// heartbeatContainer is the configuration path of the heartbeat settings, and
// heartbeatKeyPrefix is the same path in the spelling of an override. The option
// and the variable of each leaf come from that path.
const (
	heartbeatContainer = "system/ssh/heartbeat"
	heartbeatKeyPrefix = "ze.system.ssh.heartbeat."
)

// operatorHeartbeatSettings reads the heartbeat settings of the operator's own
// machine: the option first, then the environment, then their ze.conf.
//
// The error is a refused option, which the caller MUST report before it
// connects. A refused variable, or a ze.conf that cannot be read or parsed, sets
// nothing and answers a warning instead, because a broken local file must not
// keep an operator out of a router. The caller MUST show each warning.
//
// A client built without ze_ssh has no such setting, so it answers none.
func operatorHeartbeatSettings() (OperatorHeartbeat, []*opererr.Error, error) {
	if _, err := zeconfig.YANGSchema(); err != nil {
		return OperatorHeartbeat{}, []*opererr.Error{opererr.Wrap(err,
			"your heartbeat settings could not be read: Ze uses none of them",
			"this ze could not load its own configuration schema", "ze doctor")}, nil
	}
	_, answer := zeconfig.LookupCLIConfigFlag(env.CLIFlagName(heartbeatKeyPrefix + heartbeatIntervalName))
	if answer != zeconfig.CLIOptionSettable {
		return OperatorHeartbeat{}, nil, nil
	}

	var warnings []*opererr.Error
	tree, path, warning := operatorConfigTree()
	if warning != nil {
		warnings = append(warnings, warning)
	}
	for _, name := range []string{heartbeatIntervalName, heartbeatLossLimitName} {
		found, err := heartbeatOverrideFindings(tree, name)
		if err != nil {
			return OperatorHeartbeat{}, nil, err
		}
		warnings = append(warnings, found...)
	}
	zeconfig.ApplyConfigPathOverridesReadOnly(tree, nil)

	var heartbeat OperatorHeartbeat
	heartbeat, warnings = setHeartbeatValue(heartbeat, warnings, tree, path, heartbeatIntervalName, OperatorHeartbeat.WithInterval)
	heartbeat, warnings = setHeartbeatValue(heartbeat, warnings, tree, path, heartbeatLossLimitName, OperatorHeartbeat.WithLossLimit)
	return heartbeat, warnings, nil
}

// operatorConfigTree parses the operator's own ze.conf. It answers an empty tree
// when there is none, and an empty tree with a warning when the file cannot be
// used.
func operatorConfigTree() (tree *zeconfig.Tree, path string, warning *opererr.Error) {
	local, err := resolvecli.ReadLocalConfig(nil)
	if errors.Is(err, resolvecli.ErrNoLocalConfig) {
		return zeconfig.NewTree(), "", nil
	}
	if err != nil {
		path = "your ze.conf"
		if unreadable, ok := errors.AsType[*resolvecli.LocalConfigError](err); ok {
			path, err = unreadable.Path, unreadable.Cause
		}
		return zeconfig.NewTree(), path, unusableConfigWarning(path, "cannot be read", err)
	}
	tree, err = zeconfig.ParseTreeForValidation(string(local.Data))
	if err != nil {
		return zeconfig.NewTree(), local.Path, unusableConfigWarning(local.Path, "is not a valid configuration", err)
	}
	return tree, local.Path, nil
}

// unusableConfigWarning says that Ze took no heartbeat value from the operator's
// ze.conf. It does not say which values apply instead: the router decides that
// when the commit is typed, and this client does not know the router's values.
func unusableConfigWarning(path, state string, cause error) *opererr.Error {
	var problem, fix textbuf.Buffer
	return opererr.Wrap(cause,
		problem.Str(path).Byte(' ').Str(state).Str(": Ze uses no heartbeat setting from it").String(),
		"Ze reads your own heartbeat settings from this file. The answer to commit monitored names the values that it uses",
		fix.Str("ze config validate ").Str(hostKeyShellArg(path)).String())
}

// heartbeatOverrideFindings judges the option and the variable of one leaf. The
// error is a refused option. tree MUST still hold the values of ze.conf alone,
// because they apply when Ze ignores a variable.
func heartbeatOverrideFindings(tree *zeconfig.Tree, name string) ([]*opererr.Error, error) {
	key := heartbeatKeyPrefix + name
	var warnings []*opererr.Error
	for _, finding := range zeconfig.ScanEnvironmentFindings(nil) {
		if env.Normalize(finding.Key) != env.Normalize(key) {
			continue
		}
		var problem textbuf.Buffer
		switch finding.Kind {
		case env.ScanFindingInvalidValue:
			if env.HasCLI(key) {
				return nil, refusedHeartbeatOption(env.CLIFlagName(key), finding.Detail)
			}
			problem.Str(finding.RawName).Str(" has a value that Ze does not accept: ").Str(heartbeatFallback(tree, name))
		case env.ScanFindingKeyOverlap:
			problem.Str("two variables set the heartbeat ").Str(name).Str(": Ze uses ").Str(finding.RawName)
		case env.ScanFindingUnspecified, env.ScanFindingUnknownKey, env.ScanFindingNonOverridable:
			// A settable leaf is neither unknown nor read-only, and no scan
			// answers the zero kind.
			continue
		}
		warnings = append(warnings, opererr.New(problem.String(), finding.Detail, finding.Fix))
	}
	return warnings, nil
}

// refusedHeartbeatOption refuses an option before the client connects. The
// command line is judged first when it is read, so this is for a caller that set
// the option another way.
func refusedHeartbeatOption(option, reason string) *opererr.Error {
	var problem, fix textbuf.Buffer
	return opererr.New(
		problem.Str(option).Str(" has a value that Ze does not accept").String(),
		reason,
		fix.Str(option).Byte(' ').Int(HeartbeatValueMax).Str("   (any whole number from ").
			Int(HeartbeatValueMin).Str(" to ").Int(HeartbeatValueMax).Byte(')').String())
}

// heartbeatFallback says what Ze does in place of a variable that it refused.
func heartbeatFallback(tree *zeconfig.Tree, name string) string {
	if _, set := heartbeatLeaf(tree, name); set {
		return "Ze uses the value in your ze.conf"
	}
	return "Ze does not use it"
}

// heartbeatLeaf answers the text of one leaf, and whether tree sets it. It never
// answers a YANG default: the router must learn which values the operator set,
// because an operator who set none has no pair to compare with its own.
func heartbeatLeaf(tree *zeconfig.Tree, name string) (text string, set bool) {
	container := tree.GetContainerPath(heartbeatContainer)
	if container == nil {
		return "", false
	}
	return container.Get(name)
}

// setHeartbeatValue moves one leaf of tree into heartbeat through set, which
// checks its range. The parser and the override check have judged the value
// already, so a refusal here is one that they missed, and it still warns.
func setHeartbeatValue(
	heartbeat OperatorHeartbeat,
	warnings []*opererr.Error,
	tree *zeconfig.Tree,
	path, name string,
	set func(OperatorHeartbeat, uint8) (OperatorHeartbeat, error),
) (OperatorHeartbeat, []*opererr.Error) {
	text, found := heartbeatLeaf(tree, name)
	if !found {
		return heartbeat, warnings
	}
	value, err := strconv.ParseUint(text, 10, 8)
	if err == nil {
		var updated OperatorHeartbeat
		if updated, err = set(heartbeat, uint8(value)); err == nil {
			return updated, warnings
		}
	}
	return heartbeat, append(warnings, unusableConfigWarning(path, "holds a heartbeat "+name+" that Ze does not accept", err))
}

// writeHeartbeatWarnings writes each warning for a session whose screen the
// router draws, so this client cannot put it on that screen.
func writeHeartbeatWarnings(w io.Writer, warnings []*opererr.Error) error {
	var tb textbuf.Buffer
	for _, warning := range warnings {
		tb.Str("warning: ").Err(warning).Byte('\n')
	}
	_, err := io.WriteString(w, tb.String())
	return err
}
