// Design: docs/architecture/storage-backends.md -- indexed rollback through the store owner.
// Related: ../rollback_config.go -- inactive configuration publication.
// Related: data_rpc.go -- restoreDaemonConfig stages the active source for reload.

package cli

import (
	"errors"
	"path/filepath"
	"strconv"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const configRollbackUsage = "request data config rollback name <name> revision <N>"

// handleDataConfigRollback shares the exact stored history selector with the
// local adapter. The running source is staged and reloaded under its confirmed
// window worker; other stored names use the guarded version transaction.
func handleDataConfigRollback(ctx *plugindispatch.CommandContext, args command.ValidatedArgs) (*zePlugin.Response, error) {
	target := dataRPC.Load()
	if target == nil {
		return configRollbackRefusal("this daemon serves no store", nil), nil
	}
	name, found := args.Value("name")
	if !found {
		return configRollbackRefusal("a stored config name is required", nil), nil
	}
	if name == "" {
		return configRollbackRefusal("the stored config name is empty", nil), nil
	}
	if !storage.PlainConfigName(name) {
		return configRollbackRefusal("the stored config name must be a filename without a directory", nil), nil
	}
	name, err := storage.StoredConfigName(target.Store, name)
	if err != nil {
		return configRollbackRefusal("the stored config name is refused", err), nil
	}
	value, found := args.Value("revision")
	if !found {
		return configRollbackRefusal("a one-based revision number is required", nil), nil
	}
	revision, err := strconv.Atoi(value)
	if err != nil {
		return configRollbackRefusal("the revision number is invalid", err), nil
	}
	if revision < 1 {
		return configRollbackRefusal("the revision number must be at least 1", nil), nil
	}
	if err := ctx.Context().Err(); err != nil {
		return configRollbackRefusal("the rollback request was canceled", err), nil
	}
	if name == filepath.Base(target.ConfigPath) {
		return rollbackDaemonConfig(ctx, target, name, revision), nil
	}
	if client, managed := managedhub.ClientNameFromConfigKey(name); managed {
		if !managedhub.ResolveFleetDeviceScope(ctx).AllowsDevice(client) {
			return configRollbackRefusal("this account may not roll back configuration for managed client "+client, nil), nil
		}
		if target.ServesClient == nil {
			return configRollbackRefusal("managed client "+client+" is not served by this daemon", nil), nil
		}
		if !target.ServesClient(client) {
			return configRollbackRefusal("managed client "+client+" is not configured on this hub", nil), nil
		}
	}
	var selected storage.VersionInfo
	var stamp string
	err = confirm.WriteOutsideRecorded(target.Store, name, func() error {
		var rollbackErr error
		selected, stamp, rollbackErr = storage.RollbackConfig(target.Store, name, revision)
		return rollbackErr
	})
	if err != nil {
		return configRollbackRefusal("the stored rollback could not finish", err), nil
	}
	return configRolledBack(name, revision, selected, stamp), nil
}

func rollbackDaemonConfig(ctx *plugindispatch.CommandContext, target *DataRPCTarget, name string, revision int) *zePlugin.Response {
	rollbackCtx := sourceaccess.WithCommitOrigin(ctx.Context(), commandCommitOrigin(ctx))
	var window *confirm.Window
	if target.Window != nil {
		window = target.Window()
	}
	var selected storage.VersionInfo
	var stamp string
	var refusalErr error
	err := confirm.WriteOutside(window, confirm.WriteReplacement, func() error {
		// The live worker excludes window opens during this stored-record
		// check, giving the same ownership guarantee as an offline writer.
		return confirm.WriteOutsideRecorded(target.Store, target.ConfigPath, func() error {
			version, data, readErr := storage.ReadRollbackRevision(target.Store, target.ConfigPath, revision)
			if readErr != nil {
				return readErr
			}
			if freezeErr := checkDaemonConfigNotFrozen(target); freezeErr != nil {
				refusalErr = freezeErr
				return freezeErr
			}
			if lockErr := checkDaemonConfigLockout(rollbackCtx, target, data,
				"request data config rollback: "+name+" was not rolled back", "show config history "+name); lockErr != nil {
				refusalErr = lockErr
				return lockErr
			}
			selected = version
			var reloadErr error
			stamp, reloadErr = restoreDaemonConfig(rollbackCtx, target, data)
			return reloadErr
		})
	})
	if refusalErr != nil {
		if opErr, ok := errors.AsType[*opererr.Error](refusalErr); ok {
			return zePlugin.OperatorErrorResponse(opErr)
		}
	}
	if err != nil {
		return configRollbackRefusal("the running configuration rollback could not finish", err)
	}
	return configRolledBack(name, revision, selected, stamp)
}

func configRolledBack(name string, revision int, selected storage.VersionInfo, stamp string) *zePlugin.Response {
	return &zePlugin.Response{
		Status: zePlugin.StatusDone,
		Data: zePlugin.Map{
			"name": name, "revision": revision, "source-version": selected.Stamp,
			"source-time": selected.Date, "version": stamp,
		},
	}
}

// configRollbackRefusal answers a rollback that did not finish. An operator
// error the store gave (the freeze of a managed device, a key the freeze could
// not read) is answered as the store wrote it: it is already the whole
// operator error, and wrapping it would end the answer on another fix than its
// own.
func configRollbackRefusal(problem string, cause error) *zePlugin.Response {
	if refusal, given := storage.FreezeRefusal(cause); given {
		return zePlugin.OperatorErrorResponse(refusal)
	}
	if refusal, rescued := confirm.RescueRefusal(cause); rescued {
		return zePlugin.OperatorErrorResponse(refusal)
	}
	return zePlugin.OperatorErrorResponse(opererr.Wrap(cause,
		"request data config rollback: "+problem,
		"no different revision is substituted; inspect the reported history or pending transaction before retrying",
		configRollbackUsage))
}
