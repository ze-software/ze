// Design: docs/architecture/web-interface.md -- private sources enter native selected or full restore.
// Related: ../storage/cli/data_rpc.go -- the shared selected-config publication.
// Related: ../storage/cli/data_rpc_full_restore.go -- the shared acceptance and restart boundary.
package cli

import (
	"io"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/artifact"
	"github.com/ze-software/ze/internal/component/config/storage"
	storagecli "github.com/ze-software/ze/internal/component/config/storage/cli"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

func artifactRestoreConfig(ctx *plugindispatch.CommandContext, owner *artifact.Owner, args command.ValidatedArgs) (*plugin.Response, error) {
	id := artifactValue(args, "artifact")
	restoreCtx := ctx.Context()
	if _, hasOrigin := sourceaccess.CommitOriginFromContext(restoreCtx); !hasOrigin {
		account := ctx.Username
		if aaa.IsReservedName(account) {
			account = ""
		}
		restoreCtx = sourceaccess.WithCommitOrigin(
			restoreCtx,
			sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceFromAudit(ctx.Surface), account, ctx.RemoteAddr, false, false).
				WithLocalAddr(sourceaccess.HTTPLocalAddr(restoreCtx)).
				WithNetworkInstance(sourceaccess.HTTPNetworkInstance(restoreCtx)),
		)
	}
	sourceName := artifactValue(args, "name")
	response := storagecli.RestoreSelectedConfigFromSource(restoreCtx, artifactValue(args, "client"), func(deviceName string) (storage.RestoreSelection, error) {
		var selected storage.RestoreSelection
		err := owner.ViewSource(restoreCtx, ctx.Username, id, func(path string) error {
			var err error
			selected, err = storagecli.ReadSelectedRestoreSource(restoreCtx, path, sourceName, deviceName)
			return err
		})
		return selected, err
	})
	if response.Status == plugin.StatusDone {
		if data, ok := response.Data.(plugin.Map); ok {
			data["artifact"] = id
		}
	}
	return response, nil
}

func artifactRestoreFull(ctx *plugindispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
	owner, err := artifactCommandOwner(ctx, args)
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(err,
			"The artifact restore could not start.", "No recovery source was accepted.", "ze request config artifact restore full help")), nil
	}
	return storagecli.AcceptFullRestoreWriter(ctx, func(destination io.Writer) error {
		return owner.ExportTo(ctx.Context(), ctx.Username, artifactValue(args, "artifact"), destination)
	})
}
