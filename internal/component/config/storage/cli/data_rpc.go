// Design: docs/architecture/hub-architecture.md -- request data RPCs beside request reload.
// Related: register_data_rpc.go -- registers the handlers.
// Related: data_rpc_relayed.go -- hubLinkFromHubError and localLoginFromHubError, the refusals of a hub.
// Related: cmd/ze/hub/main.go -- the daemon installs the target, with the reload a SIGHUP runs (main_reload.go).

package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/command"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/zefs"
)

// DataRPCTarget is what the request data RPCs act on: the daemon's own live
// store, the config it serves, the reload that accepts and promotes a staged
// candidate (the SIGHUP chain), and the managed clients it serves as a hub.
type DataRPCTarget struct {
	Store      storage.Storage
	ConfigPath string
	Reload     func(context.Context) error
	// RestoreWithInputs owns staging and accepting a live config together with
	// its validated saved filter inputs. Nil refuses input-bearing restores.
	RestoreWithInputs func(context.Context, storage.RestoreSelection) (string, error)
	// ServesClient is nil without a managed registry. A registry with no
	// declared clients returns false for every name.
	ServesClient func(name string) bool
	// Window returns the daemon's confirmed-commit window, nil when it has
	// none. A config restore is refused while one is open, because the
	// window's revert would wipe it (confirm.WriteOutside). Window itself is
	// nil when the daemon runs no window at all.
	Window func() *confirm.Window
}

// dataRPC holds the target once the daemon has built its reload. Until then,
// and in a daemon with no store, it is nil and both RPCs refuse.
var dataRPC atomic.Pointer[DataRPCTarget]

// InstallDataRPC publishes the target the RPCs act on. The daemon MUST call it
// after its reload function exists, and MUST call it with nil before it closes
// the store.
func InstallDataRPC(target *DataRPCTarget) { dataRPC.Store(target) }

// keywordPath names the artifact path keyword of the backup and restore RPCs,
// and the answer key that echoes it. keywordClient does the same for the
// restore's client target, keywordName names the source config a config restore
// reads, and keywordKey names the store key leaf of `delete data key` and the
// answer key that echoes it, and the key column of every answer row that names
// a store key. keywordContent names the base64 content leaf of `update data
// key`, and keywordBytes the answer key that counts the bytes a command wrote.
const (
	keywordPath    = "path"
	keywordClient  = "client"
	keywordName    = "name"
	keywordKey     = "key"
	keywordContent = "content"
	keywordBytes   = "bytes"
)

// pathDeleteDataKey and pathUpdateDataKey are the commands `delete data key`
// and `update data key` are typed as, which their refusals name first and the
// local `ze data write` sends, and usageUpdateDataKey is the whole command, the
// fix of a refusal that says what to type.
const (
	pathDeleteDataKey  = "delete data key"
	pathUpdateDataKey  = "update data key"
	usageUpdateDataKey = "update data key <key> content <base64>"
)

// findingSeverity, findingCheck, findingKind and findingDetail are answer keys
// of one integrity finding row: how bad it is, the check that found it, its
// kind and what it found. `show data check` answers its rows with all four and
// orders its columns by them, and `request data repair` answers its history
// findings with the same kind and detail.
const (
	findingSeverity = "severity"
	findingCheck    = "check"
	findingKind     = "kind"
	findingDetail   = "detail"
)

// dataBackupArgs is one parsed `request data backup` line.
type dataBackupArgs struct {
	path  string
	spare int
	force bool
}

// handleDataBackup answers `request data backup path <abs> [spare <n>] [force]`.
func handleDataBackup(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*zePlugin.Response, error) {
	args := validated.Tokens()
	target := dataRPC.Load()
	if target == nil {
		return dataRefusal(errors.New("request data backup: this daemon serves no store")), nil
	}
	parsed, err := parseDataBackupArgs(args)
	if err != nil {
		return dataRefusal(fmt.Errorf("request data backup: %w", err)), nil
	}
	if err := storage.CheckArtifactPath(parsed.path); err != nil {
		return dataRefusal(fmt.Errorf("request data backup: %w", err)), nil
	}
	result, err := storage.Backup(target.Store, parsed.path, parsed.force, zefs.Spare(parsed.spare))
	if err != nil {
		return dataRefusal(fmt.Errorf("request data backup: %w", err)), nil
	}
	return &zePlugin.Response{
		Status: zePlugin.StatusDone,
		Data: zePlugin.Map{
			keywordPath:  result.Path,
			"keys":       result.Keys,
			keywordBytes: result.Bytes,
			"warning":    "the file holds credentials and private keys; it is mode 0600",
		},
	}, nil
}

// parseDataBackupArgs reads `path <abs> [spare <n>] [force]`, keywords in any
// order, each at most once.
func parseDataBackupArgs(args []string) (dataBackupArgs, error) {
	parsed := dataBackupArgs{}
	seen := map[string]bool{}
	for i := 0; i < len(args); i++ {
		keyword := args[i]
		if seen[keyword] {
			return dataBackupArgs{}, fmt.Errorf("%s given twice", keyword)
		}
		seen[keyword] = true
		if keyword == "force" {
			parsed.force = true
			continue
		}
		if keyword != keywordPath && keyword != "spare" {
			return dataBackupArgs{}, fmt.Errorf("unknown keyword %q: the keywords are path, spare and force", keyword)
		}
		if i+1 >= len(args) {
			return dataBackupArgs{}, fmt.Errorf("%s needs a value", keyword)
		}
		i++
		if keyword == keywordPath {
			parsed.path = args[i]
			continue
		}
		spare, err := strconv.Atoi(args[i])
		if err != nil {
			return dataBackupArgs{}, fmt.Errorf("spare %q is not an integer in the range 0 to 100", args[i])
		}
		parsed.spare = spare
	}
	if parsed.path == "" {
		return dataBackupArgs{}, errors.New("path <absolute-file> is required")
	}
	return parsed, nil
}

// dataRestoreArgs is one parsed `request data restore` line.
type dataRestoreArgs struct {
	path       string
	mode       restoreMode
	sourceName string
	client     string
}

// handleDataRestore answers `request data restore path <abs> config [name <n>]
// [client <c>]`. Local restore accepts the config and any saved filter inputs
// through the running owner. A confirmed-commit window refuses local restore
// because its revert would undo the change. Managed delivery accepts only
// config text and therefore refuses a selection with saved inputs.
func handleDataRestore(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*zePlugin.Response, error) {
	args := validated.Tokens()
	target := dataRPC.Load()
	if target == nil {
		return dataRefusal(errors.New("request data restore: this daemon serves no store")), nil
	}
	parsed, err := parseDataRestoreArgs(args)
	if err != nil {
		return dataRefusal(fmt.Errorf("request data restore: %w", err)), nil
	}
	if err := storage.CheckArtifactPath(parsed.path); err != nil {
		return dataRefusal(fmt.Errorf("request data restore: %w", err)), nil
	}
	if parsed.mode == restoreModeFull {
		response, err := acceptFullRestore(ctx, func(admission *storage.RecoveryAdmission, prepare func(string) error) (storage.RecoveryReceipt, error) {
			return admission.StagePath(ctx.Context(), parsed.path, prepare)
		})
		if response != nil {
			if response.Status == zePlugin.StatusDone {
				if data, ok := response.Data.(zePlugin.Map); ok {
					data[keywordPath] = parsed.path
				}
			}
		}
		return response, err
	}
	if parsed.client != "" {
		if !managedhub.ResolveFleetDeviceScope(ctx).AllowsDevice(parsed.client) {
			return dataRefusal(fmt.Errorf("request data restore: this account may not restore configuration for client %s", parsed.client)), nil
		}
	}
	restoreCtx := sourceaccess.WithCommitOrigin(ctx.Context(), commandCommitOrigin(ctx))
	response := restoreSelectedConfigFromSource(restoreCtx, target, parsed.client, func(deviceName string) (storage.RestoreSelection, error) {
		return ReadSelectedRestoreSource(restoreCtx, parsed.path, parsed.sourceName, deviceName)
	})
	if response.Status == zePlugin.StatusDone {
		if data, ok := response.Data.(zePlugin.Map); ok {
			data[keywordPath] = parsed.path
		}
	}
	return response, nil
}

// RestoreSelectedConfigFromSource restores a validated selection through the
// installed runtime owner. read MUST return all selected bytes and release
// source ownership before returning. The runtime owner stages and publishes
// the selection after that release.
func RestoreSelectedConfigFromSource(ctx context.Context, client string, read func(deviceName string) (storage.RestoreSelection, error)) *zePlugin.Response {
	target := dataRPC.Load()
	if target == nil {
		return dataRefusal(errors.New("request data restore: this daemon serves no store"))
	}
	return restoreSelectedConfigFromSource(ctx, target, client, read)
}

func restoreSelectedConfigFromSource(ctx context.Context, target *DataRPCTarget, client string, read func(string) (storage.RestoreSelection, error)) *zePlugin.Response {
	if err := ctx.Err(); err != nil {
		return dataRefusal(fmt.Errorf("request data restore: %w", err))
	}
	deviceName := filepath.Base(target.ConfigPath)
	if client != "" {
		if target.ServesClient == nil {
			return dataRefusal(fmt.Errorf("request data restore: client %s: this daemon serves no managed client; only a hub with a client entry under bus hub server serves one", client))
		}
		if !target.ServesClient(client) {
			return dataRefusal(fmt.Errorf("request data restore: client %s: this hub has no client entry named %s under bus hub server", client, client))
		}
		deviceName = managedhub.ClientConfigKey(client)
	}
	selected, err := read(deviceName)
	if err != nil {
		return dataRefusal(fmt.Errorf("request data restore: %w", err))
	}
	if err := ctx.Err(); err != nil {
		return dataRefusal(fmt.Errorf("request data restore: %w", err))
	}
	sourceName := selected.Name()
	if sourceName == "" {
		return zePlugin.OperatorErrorResponse(opererr.New("Configuration restore has no validated selection.",
			"Choose a configuration from a verified backup before retrying.",
			"ze request data restore path <backup-file> config name <source-name>"))
	}
	hasInputs := selected.HasFilterInputs()
	if client != "" {
		if hasInputs {
			return zePlugin.OperatorErrorResponse(opererr.New("Cannot restore configuration "+sourceName+" to managed client "+client+".",
				"Managed delivery carries only configuration text. To restore directly on the client, run ze request fleet disable there and stop Ze.",
				"ze data restore <backup-file> config name <source-name>"))
		}
		stamp, err := storage.RestoreConfig(target.Store, deviceName, selected.Data())
		if errors.Is(err, storage.ErrCandidateExists) {
			return dataRefusal(fmt.Errorf("request data restore: a change to %s is already staged; commit or discard it first", deviceName))
		}
		if err != nil {
			return dataRefusal(fmt.Errorf("request data restore: %w", err))
		}
		return &zePlugin.Response{Status: zePlugin.StatusDone, Data: zePlugin.Map{
			"source-name": sourceName, "config-name": deviceName,
			keywordClient: client, answerVersion: stamp,
		}}
	}
	if hasInputs {
		if target.RestoreWithInputs == nil {
			return zePlugin.OperatorErrorResponse(opererr.New("Cannot restore the saved filter inputs for configuration "+sourceName+" to this running daemon.",
				"Stop Ze and restore the configuration together with the inputs that its filters need.",
				"ze data restore <backup-file> config name <source-name>"))
		}
	}
	if freezeErr := checkDaemonConfigNotFrozen(target); freezeErr != nil {
		return zePlugin.OperatorErrorResponse(freezeErr)
	}
	if lockErr := checkDaemonConfigLockout(ctx, target, selected.Data(),
		"request data restore: "+sourceName+" was not restored", fixValidateConfigFile); lockErr != nil {
		if opErr, ok := errors.AsType[*opererr.Error](lockErr); ok {
			return zePlugin.OperatorErrorResponse(opErr)
		}
		return dataRefusal(fmt.Errorf("request data restore: %w", lockErr))
	}
	var window *confirm.Window
	if target.Window != nil {
		window = target.Window()
	}
	var stamp string
	writeErr := confirm.WriteOutside(window, confirm.WriteReplacement, func() error {
		var restoreErr error
		if hasInputs {
			stamp, restoreErr = target.RestoreWithInputs(ctx, selected)
		} else {
			stamp, restoreErr = restoreDaemonConfig(ctx, target, selected.Data())
		}
		return restoreErr
	})
	if writeErr != nil {
		if refusal, rescued := confirm.RescueRefusal(writeErr); rescued {
			return zePlugin.OperatorErrorResponse(refusal)
		}
		return dataRefusal(fmt.Errorf("request data restore: %w", writeErr))
	}
	return &zePlugin.Response{
		Status: zePlugin.StatusDone,
		Data: zePlugin.Map{
			"source-name": sourceName,
			"config-name": deviceName,
			answerVersion: stamp,
		},
	}
}

// errConfigChangeStaged is restoreDaemonConfig's refusal of a stage over a
// candidate somebody else staged, so a caller can tell it from a reload that
// refused the config.
var errConfigChangeStaged = errors.New("a config change is already staged; commit or discard it first")

// restoreDaemonConfig stages data as the daemon's candidate and promotes it by
// the reload, returning the version stamp. It refuses with
// errConfigChangeStaged when another change is already staged.
// Config-only local restore, `update data config` for the daemon's own config
// and its indexed rollback take this path. A missing reload owner refuses
// before staging because a store-only server cannot apply a live config.
func restoreDaemonConfig(ctx context.Context, target *DataRPCTarget, data []byte) (string, error) {
	if target.Reload == nil {
		return "", opererr.New("The running configuration has no reload owner.",
			"No candidate was staged because no loaded configuration owner can apply it.",
			"ze start")
	}
	stamp, err := storage.WriteCandidateVersion(target.Store, target.ConfigPath, data, time.Now())
	if errors.Is(err, storage.ErrCandidateExists) {
		return "", errConfigChangeStaged
	}
	if err != nil {
		return "", fmt.Errorf("stage candidate: %w", err)
	}
	if err := target.Reload(ctx); err != nil {
		return "", fmt.Errorf("the reload refused the config, the active config is unchanged: %w", err)
	}
	return stamp, nil
}

// parseDataRestoreArgs selects exactly one mode. A full restore carries no
// configuration selector: its distinct owner replaces every stored key.
func parseDataRestoreArgs(args []string) (dataRestoreArgs, error) {
	parsed := dataRestoreArgs{}
	for i := 0; i < len(args); i++ {
		keyword := args[i]
		if keyword == restoreKeywordConfig {
			if parsed.mode != restoreModeUnspecified {
				return dataRestoreArgs{}, errors.New("select exactly one restore mode: config or full")
			}
			parsed.mode = restoreModeConfig
			continue
		}
		if keyword == restoreKeywordFull {
			if parsed.mode != restoreModeUnspecified {
				return dataRestoreArgs{}, errors.New("select exactly one restore mode: config or full")
			}
			parsed.mode = restoreModeFull
			continue
		}
		if keyword != keywordPath && keyword != keywordName && keyword != keywordClient {
			return dataRestoreArgs{}, fmt.Errorf("unknown keyword %q: the keywords are path, config, full, name and client", keyword)
		}
		if i+1 >= len(args) {
			return dataRestoreArgs{}, fmt.Errorf("%s needs a value", keyword)
		}
		i++
		switch keyword {
		case keywordPath:
			parsed.path = args[i]
		case keywordName:
			parsed.sourceName = args[i]
		case keywordClient:
			parsed.client = args[i]
		}
	}
	if parsed.path == "" {
		return dataRestoreArgs{}, errors.New("path <absolute-file> is required")
	}
	if parsed.mode == restoreModeUnspecified {
		return dataRestoreArgs{}, errors.New("the config keyword is required for a config restore; choose config or full explicitly")
	}
	if parsed.mode == restoreModeFull {
		if parsed.sourceName != "" {
			return dataRestoreArgs{}, errors.New("name selects one configuration; full restores every key and takes no name")
		}
		if parsed.client != "" {
			return dataRestoreArgs{}, errors.New("client selects one served configuration; full restores this daemon's entire store")
		}
	}
	return parsed, nil
}

// handleDataKeyDelete answers `delete data key <key>`. It removes one
// runtime-state key through the store handle the daemon owns: opening the store
// afresh here would be a second writer, which the owner lock refuses. Every
// refusal runs before the store is touched. The answer names the key removed.
func handleDataKeyDelete(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*zePlugin.Response, error) {
	target := dataRPC.Load()
	if target == nil {
		return zePlugin.OperatorErrorResponse(opererr.New(
			"delete data key: this daemon serves no store",
			"the daemon publishes its store to this command only while the store is open, so it is starting, stopping, or runs with no store",
			"ze data rm <key>")), nil
	}
	key, found := validated.Value(keywordKey)
	if !found {
		return zePlugin.OperatorErrorResponse(opererr.New(
			"delete data key: no key was given",
			"the command removes exactly one store key, the value typed after key",
			"delete data key <key>")), nil
	}
	if !storage.RuntimeKey(key) {
		return zePlugin.OperatorErrorResponse(configurationKeyError(pathDeleteDataKey, key)), nil
	}
	if zefs.IsFleetAuditProtectedKey(key) {
		return zePlugin.OperatorErrorResponse(fleetAuditProtectedKeyError(pathDeleteDataKey, key)), nil
	}
	if refusal := hubLinkFromHubError(ctx, pathDeleteDataKey, key); refusal != nil {
		return zePlugin.OperatorErrorResponse(refusal), nil
	}
	if refusal := localLoginFromHubError(ctx, pathDeleteDataKey, key); refusal != nil {
		return zePlugin.OperatorErrorResponse(refusal), nil
	}
	if refusal := runningOwnerError(pathDeleteDataKey, key); refusal != nil {
		return zePlugin.OperatorErrorResponse(refusal), nil
	}
	if err := target.Store.RemoveKey(key); err != nil {
		return zePlugin.OperatorErrorResponse(removeKeyError(key, err)), nil
	}
	return &zePlugin.Response{
		Status: zePlugin.StatusDone,
		Data:   zePlugin.Map{keywordKey: key},
	}, nil
}

// handleDataKeyUpdate answers `update data key <key> content <base64>`. It
// writes one runtime-state key, creating it or replacing it, through the store
// handle the daemon owns, as handleDataKeyDelete removes one. The validator has
// already judged content against its leaf (the length and the base64 pattern),
// and the handler decodes it again rather than trust that: a decode it cannot
// do is refused. The decoded bytes are the key's value and nothing else, never
// a path. Every refusal runs before the store is touched, and none quotes the
// content. The answer names the key and the bytes written.
func handleDataKeyUpdate(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*zePlugin.Response, error) {
	target := dataRPC.Load()
	if target == nil {
		return zePlugin.OperatorErrorResponse(opererr.New(
			pathUpdateDataKey+": this daemon serves no store",
			"the daemon publishes its store to this command only while the store is open, so it is starting, stopping, or runs with no store",
			"ze data write <key> <file>")), nil
	}
	key, found := validated.Value(keywordKey)
	if !found {
		return zePlugin.OperatorErrorResponse(opererr.New(
			pathUpdateDataKey+": no key was given",
			"the command writes exactly one store key, the value typed after key",
			usageUpdateDataKey)), nil
	}
	encoded, found := validated.Value(keywordContent)
	if !found {
		return zePlugin.OperatorErrorResponse(opererr.New(
			pathUpdateDataKey+": no content was given",
			"the command writes the bytes typed after content, base64-encoded",
			usageUpdateDataKey)), nil
	}
	if !storage.RuntimeKey(key) {
		return zePlugin.OperatorErrorResponse(configurationKeyError(pathUpdateDataKey, key)), nil
	}
	if zefs.IsFleetAuditProtectedKey(key) {
		return zePlugin.OperatorErrorResponse(fleetAuditProtectedKeyError(pathUpdateDataKey, key)), nil
	}
	if refusal := hubLinkFromHubError(ctx, pathUpdateDataKey, key); refusal != nil {
		return zePlugin.OperatorErrorResponse(refusal), nil
	}
	if refusal := localLoginFromHubError(ctx, pathUpdateDataKey, key); refusal != nil {
		return zePlugin.OperatorErrorResponse(refusal), nil
	}
	if refusal := runningOwnerError(pathUpdateDataKey, key); refusal != nil {
		return zePlugin.OperatorErrorResponse(refusal), nil
	}
	content, err := command.DecodeContent(encoded)
	if err != nil {
		// The shared decoder's error never repeats the supplied bytes.
		return zePlugin.OperatorErrorResponse(opererr.Wrap(err,
			pathUpdateDataKey+": content is not base64",
			"content carries the key's bytes in base64 (RFC 4648 Section 4, with = padding), the encoding ze data write sends a file in, so the key is unchanged",
			usageUpdateDataKey)), nil
	}
	if len(content) == 0 {
		var fix textbuf.Buffer
		fix.Str("delete data key ").Str(configtext.QuoteCommandWord(key))
		return zePlugin.OperatorErrorResponse(opererr.New(
			pathUpdateDataKey+": the content is empty",
			"a key is written with at least one byte; a key that should hold nothing is removed, so "+key+" is unchanged",
			fix.String())), nil
	}
	if err := target.Store.WriteKey(key, content); err != nil {
		return zePlugin.OperatorErrorResponse(opererr.Wrap(err,
			pathUpdateDataKey+": the store refused to write "+key,
			"the key holds what it held before the command",
			"ze doctor")), nil
	}
	return &zePlugin.Response{
		Status: zePlugin.StatusDone,
		Data:   zePlugin.Map{keywordKey: key, keywordBytes: len(content)},
	}, nil
}

// configurationKeyError refuses a key the daemon's key commands do not reach:
// any key storage.RuntimeKey does not call runtime state. commandPath is the
// command the operator typed, which the refusal names first.
func configurationKeyError(commandPath, key string) *opererr.Error {
	return opererr.New(
		commandPath+": "+key+" is configuration, not runtime state",
		commandPath+" reaches runtime state only, a key under meta/ outside meta/config/, because a raw change to a configuration key bypasses its versions, pointers and history",
		usageUpdateDataConfig)
}

// fleetAuditProtectedKeyError refuses direct live mutation of fleet audit
// manifest, journal pages, cursors, and device receipt keys while the daemon
// runs. commandPath is the command the operator typed, which the refusal names
// first.
func fleetAuditProtectedKeyError(commandPath, key string) *opererr.Error {
	return opererr.New(
		commandPath+": "+key+" is protected fleet audit state",
		"live mutation of fleet audit manifest, journal pages, cursors, and device receipt keys is refused while the daemon runs so the audit trail stays append-only and consistent",
		"show fleet audit (or check store health with ze doctor)")
}

// keyOwners answers the plugin process names granted write access to a store
// key (a plugin that only reads it is no owner, so it never blocks an operator
// write), and pluginStates answers the running plugin server's state. They are variables
// only so a test can stand in for the grants and the server; the daemon reads
// the real registries. Both answer value types, so the guard below holds no
// handle on a plugin and works the same for a plugin that runs in another
// process.
var (
	keyOwners    = statestore.PluginKeyOwners
	pluginStates = pluginserver.PluginDoctorSnapshot
)

// runningOwnerError refuses a change to a key while a plugin granted that key
// runs: the plugin manages the key while it runs, so a change under it leaves
// the plugin's view and the store disagreeing. The owner comes from the key
// grants (compiled registration identity) and the running state from the plugin
// snapshot (PluginDoctorState.RegistrationName), so an aliased compiled owner
// still blocks operator writes while a foreign external program sharing that
// name does not. The refusal message and restart command name the configured
// endpoint alias (PluginDoctorState.Name). commandPath is the command the
// operator typed, which the refusal names first.
//
// A nil answer means the key may change: no plugin holds a grant for it, or no
// plugin holding one runs. A key no plugin is granted needs no snapshot, so it
// is never refused because the plugin state is unavailable. A key with an owner
// is refused while the snapshot is unavailable (plugins not started yet, or a
// server that is stopping), because nothing then says whether the owner runs.
func runningOwnerError(commandPath, key string) *opererr.Error {
	owners := keyOwners(key)
	if len(owners) == 0 {
		return nil
	}
	snapshot, err := pluginStates()
	if err != nil {
		return opererr.Wrap(err,
			commandPath+": cannot tell yet whether the plugin that owns "+key+" runs",
			"the key is granted to "+strings.Join(owners, ", ")+", and the daemon has not started its plugins yet or is stopping them, so the key is unchanged",
			"ze show health")
	}
	for i := range snapshot.Plugins {
		state := &snapshot.Plugins[i]
		if !state.Running {
			continue
		}
		if state.RegistrationName != "" && slices.Contains(owners, state.RegistrationName) {
			return opererr.New(
				commandPath+": plugin "+state.Name+" manages "+key+" while it runs",
				"a change made under the running plugin leaves its own view of the key and the store disagreeing, so the key is unchanged; a restart makes the plugin take up its own state again",
				process.RestartCommand(state.Name))
		}
	}
	return nil
}

// removeKeyError explains a removal the store refused. A key the store does
// not hold is named as such, as the local ze data rm reports it, and is never
// answered as a success.
func removeKeyError(key string, err error) *opererr.Error {
	if errors.Is(err, fs.ErrNotExist) {
		return opererr.Wrap(err,
			"delete data key: the store holds no key "+key,
			"nothing was removed: the key was already removed, or its name is mistyped",
			"show data list")
	}
	return opererr.Wrap(err,
		"delete data key: the store refused to remove "+key,
		"the key is unchanged",
		"ze doctor")
}

// dataRefusal is the error answer the backup and restore RPCs give, carrying
// the reason.
// commandCommitOrigin resolves the trusted transport identity for a daemon
// command bridge RPC. None of these RPCs support confirmed commits, so the
// returned origin always has Confirmed and SupportsConfirm set to false unless
// the caller is a positively verified local console.
func commandCommitAccount(username string) string {
	if aaa.IsReservedName(username) {
		return ""
	}
	return username
}

func commandCommitOrigin(ctx *plugindispatch.CommandContext) sourceaccess.CommitOrigin {
	if ctx == nil {
		return sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceUnspecified, "", "", false, false)
	}
	if origin, ok := sourceaccess.CommitOriginFromContext(ctx.Context()); ok {
		if origin.LocalVerified {
			return origin
		}
		if origin.Account == "" {
			origin.Account = commandCommitAccount(ctx.Username)
		}
		if origin.Surface != sourceaccess.SurfaceUnspecified {
			return origin.WithConfirmed(false).WithSupportsConfirm(false)
		}
		if origin.RemoteAddr.IsValid() {
			return origin.WithConfirmed(false).WithSupportsConfirm(false)
		}
	}
	return sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceFromAudit(ctx.Surface), commandCommitAccount(ctx.Username), ctx.RemoteAddr, false, false).
		WithLocalAddr(sourceaccess.HTTPLocalAddr(ctx.Context())).
		WithNetworkInstance(sourceaccess.HTTPNetworkInstance(ctx.Context()))
}

// checkDaemonConfigNotFrozen refuses an operator's mutation of the daemon's
// own stored configuration while the device is managed by a hub, before the
// lockout guard parses the candidate text. WriteCandidateVersion enforces the
// same freeze atomically under the config lock; checking it first keeps a
// managed device's refusal on storage.ErrConfigFrozen instead of a lockout
// parse error.
func checkDaemonConfigNotFrozen(target *DataRPCTarget) *opererr.Error {
	if target == nil {
		return nil
	}
	if target.Store == nil {
		return nil
	}
	frozen, err := storage.OwnConfigFrozen(target.Store)
	if err != nil {
		if opErr, ok := errors.AsType[*opererr.Error](err); ok {
			return opErr
		}
		return opererr.Wrap(err,
			"the configuration was not changed: could not verify whether this device is managed by a hub",
			"the store could not answer whether local changes are frozen",
			"ze show data check",
		)
	}
	if frozen {
		return storage.ErrConfigFrozen
	}
	return nil
}

// checkDaemonConfigLockout runs the management commit lockout guard before a
// daemon config restore, import, or rollback stages or reloads candidate.
// Unparseable candidate or running config text fails closed with an operator
// error rather than bypassing the lockout check. problem is that error's first
// line, the command the operator typed and the config it did not change, and
// candidateFix is the command that helps with a candidate that does not parse.
// For a remote origin this check is the first reader of the candidate, so a
// plain syntax error is refused here and never reaches the reload.
func checkDaemonConfigLockout(ctx context.Context, target *DataRPCTarget, candidate []byte, problem, candidateFix string) error {
	origin, ok := sourceaccess.CommitOriginFromContext(ctx)
	if !ok {
		origin = sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceUnspecified, "", "", false, false)
	}
	if origin.LocalVerified {
		return nil
	}
	if origin.Confirmed {
		return nil
	}
	var previous []byte
	if target != nil && target.Store != nil {
		if data, err := storage.ReadActiveConfig(target.Store, target.ConfigPath); err == nil {
			previous = data
		}
	}
	err := zeconfig.CheckCommitLockoutContent(origin, nil, string(previous), string(candidate))
	if err == nil {
		return nil
	}
	if errors.Is(err, zeconfig.ErrLockoutRunningConfigParse) {
		return opererr.Wrap(err, problem,
			"Ze cannot check that the change keeps your management access, because it cannot read the running configuration, so nothing changed. Correct that file with the command below, or make the change with commit confirmed over SSH or the web editor",
			"ze config validate")
	}
	if errors.Is(err, zeconfig.ErrLockoutConfigParse) {
		return opererr.Wrap(err, problem,
			"Ze cannot read the new configuration, so the active config and the running daemon are unchanged",
			candidateFix)
	}
	return err
}

func dataRefusal(err error) *zePlugin.Response {
	return &zePlugin.Response{Status: zePlugin.StatusError, Error: err.Error()}
}
