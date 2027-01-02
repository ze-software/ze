// Design: docs/architecture/config/environment.md -- option, then environment, then the operator's ze.conf
// Related: heartbeat_wire.go -- OperatorHeartbeat, the values the client announces
// Related: ../../resolve/cli/local_config.go -- ReadLocalConfig, the search for the operator's ze.conf

package sshclient

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"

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
	tree, local, warning := operatorConfigTree()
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
	heartbeat, warnings = setHeartbeatValue(heartbeat, warnings, tree, local, heartbeatIntervalName, OperatorHeartbeat.WithInterval)
	heartbeat, warnings = setHeartbeatValue(heartbeat, warnings, tree, local, heartbeatLossLimitName, OperatorHeartbeat.WithLossLimit)
	return heartbeat, warnings, nil
}

// operatorConfigTree parses the operator's own ze.conf. It answers an empty tree
// when there is none, and an empty tree with a warning when the operator has one
// that cannot be used.
func operatorConfigTree() (tree *zeconfig.Tree, local resolvecli.LocalConfig, warning *opererr.Error) {
	local, err := resolvecli.ReadLocalConfig(nil)
	if errors.Is(err, resolvecli.ErrNoLocalConfig) {
		return zeconfig.NewTree(), local, nil
	}
	if unreadable, ok := errors.AsType[*resolvecli.LocalConfigError](err); ok {
		return zeconfig.NewTree(), local, unreadableConfigWarning(unreadable)
	}
	if err == nil {
		tree, err = zeconfig.ParseTreeForValidation(string(local.Data))
	}
	if err != nil {
		return zeconfig.NewTree(), local, unusableConfigWarning(local, "is not a valid configuration", err)
	}
	return tree, local, nil
}

// heartbeatSettingsWhy does not say which values apply instead of the operator's:
// the router decides that when the commit is typed, and this client does not know the
// router's values.
const heartbeatSettingsWhy = "Ze reads your own heartbeat settings from it, or from the file that --config-file names. " +
	"The answer to commit monitored names the values that it uses"

// noHeartbeatSetting ends the problem line of each warning about the ze.conf.
const noHeartbeatSetting = ": Ze uses no heartbeat setting from it"

// unusableConfigWarning says that Ze read the operator's ze.conf and took no heartbeat
// value from it. Its fix is the command that shows what is wrong: a configuration in
// the store is no file, so it is printed for the validator to read.
func unusableConfigWarning(local resolvecli.LocalConfig, state string, cause error) *opererr.Error {
	var problem, fix textbuf.Buffer
	if !local.Stored {
		return opererr.Wrap(cause,
			problem.Str(local.Path).Byte(' ').Str(state).Str(noHeartbeatSetting).String(), heartbeatSettingsWhy,
			fix.Str("ze config validate ").Str(hostKeyShellArg(local.Path)).String())
	}
	dir, name := filepath.Dir(local.Path), filepath.Base(local.Path)
	return opererr.Wrap(cause,
		problem.Str(name).Str(" in the configuration store of ").Str(dir).Byte(' ').Str(state).Str(noHeartbeatSetting).String(),
		heartbeatSettingsWhy,
		fix.Str("ze --config-dir ").Str(hostKeyShellArg(dir)).Str(" config cat ").Str(hostKeyShellArg(name)).
			Str(" | ze config validate -").String())
}

// unreadableConfigWarning says that Ze could not read a place that can hold the
// operator's ze.conf, and nil when that place is not theirs. The folder that every ze on
// a router uses belongs to the router, and an account with no right to read it has no
// settings there: a warning at each login would ask them to repair what works. An
// operator who named the place with ze.config.file or ze.config.dir is always told.
func unreadableConfigWarning(unreadable *resolvecli.LocalConfigError) *opererr.Error {
	if unreadable.OtherAccount() {
		if !unreadable.Named {
			return nil
		}
	}
	var problem textbuf.Buffer
	if unreadable.Stored {
		problem.Str("the configuration store at ")
	}
	return opererr.Wrap(unreadable.Cause,
		problem.Str(unreadable.Path).Str(" cannot be read").Str(noHeartbeatSetting).String(),
		heartbeatSettingsWhy, unreadableConfigFix(unreadable))
}

// unreadableConfigFix is the command for the kind of failure.
func unreadableConfigFix(unreadable *resolvecli.LocalConfigError) string {
	var fix textbuf.Buffer
	path := hostKeyShellArg(unreadable.Path)
	if errors.Is(unreadable.Cause, syscall.EISDIR) {
		// A folder with another name than the file was named as the file, and it can be
		// the configuration folder of the router, with its store. Nothing may tell the
		// operator to move that one: name the file in it instead.
		if filepath.Base(unreadable.Path) != "ze.conf" {
			return fix.Str("ze --config-file ").Str(hostKeyShellArg(filepath.Join(unreadable.Path, "ze.conf"))).Str(" cli").String()
		}
		return fix.Str("mv ").Str(path).Byte(' ').Str(hostKeyShellArg(unreadable.Path + ".old")).String()
	}
	if unreadable.OtherAccount() {
		if grant := ownReadGrant(unreadable.Path); grant != "" {
			return fix.Str("chmod ").Str(grant).Byte(' ').Str(path).String()
		}
	} else if unreadable.Stored {
		// The cause names the repair of the store, and the doctor checks the rest of it.
		return fix.Str("ze --config-dir ").Str(hostKeyShellArg(storeFolderOf(unreadable.Path))).Str(" doctor").String()
	}
	// The place is of no use to this account. Ze starts without a file that does not
	// exist, so this works before the operator has written one.
	return "ze --config-file \"$HOME/ze.conf\" cli"
}

// ownReadGrant is the mode that gives this account the access it lacks to path, when it
// owns path and can set it, and empty otherwise.
func ownReadGrant(path string) string {
	var st unix.Stat_t
	// refuse-by-default: guards unreadableConfigFix -- a path that cannot be looked at is not one this account can open up
	if err := unix.Stat(path, &st); err != nil {
		return ""
	}
	if int(st.Uid) != os.Geteuid() {
		return ""
	}
	need, grant := uint32(0o400), "u+r"
	if uint32(st.Mode)&unix.S_IFMT == unix.S_IFDIR { //nolint:unconvert // Mode is uint16 on darwin and freebsd
		need, grant = 0o500, "u+rx"
	}
	if uint32(st.Mode)&need == need { //nolint:unconvert // Mode is uint16 on darwin and freebsd
		return ""
	}
	return grant
}

// storeFolderOf is the folder of the store that failed at path, which is the folder
// itself or a configuration in its store.
func storeFolderOf(path string) string {
	if info, err := os.Stat(path); err == nil {
		if info.IsDir() {
			return path
		}
	}
	return filepath.Dir(path)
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
	local resolvecli.LocalConfig,
	name string,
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
	return heartbeat, append(warnings, unusableConfigWarning(local, "holds a heartbeat "+name+" that Ze does not accept", err))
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
