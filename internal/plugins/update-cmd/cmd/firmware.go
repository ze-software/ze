// Design: docs/architecture/appliance/self-update.md -- update system firmware CLI handlers
// Relocated from internal/component/cmd/update/firmware.go (plugin self-containment).

package cmd

import (
	"context"
	"errors"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/system"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

func activeBackend() (system.UpdateBackend, *plugin.Response) {
	backend := system.ActiveBackend()
	if backend == nil {
		return nil, &plugin.Response{Status: plugin.StatusError, Error: "update checker not configured"}
	}
	return backend, nil
}

func reqCtx(ctx *plugindispatch.CommandContext) context.Context {
	if ctx != nil && ctx.RequestContext != nil {
		return ctx.RequestContext
	}
	return context.Background()
}

func handleFirmwareCheck(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	backend, errResp := activeBackend()
	if errResp != nil {
		return errResp, nil
	}

	ext, err := backend.Check(reqCtx(ctx))
	if err != nil {
		if errors.Is(err, system.ErrFirmwareUnsupported) {
			return unsupportedCheckResponse(backend, ext), nil
		}
		return errorResponse(backend, system.FirmwareResult{}, err), nil
	}
	st := ext.UpdateStatus
	data := map[string]any{
		fieldBackend:         string(backend.Name()),
		fieldRunningVersion:  st.RunningVersion,
		fieldUpdateAvailable: st.UpdateAvailable,
	}
	if st.RemoteVersion != "" {
		data["remote-version"] = st.RemoteVersion
	}
	if st.SigningKeyFingerprint != "" {
		data["signing-key-fingerprint"] = st.SigningKeyFingerprint
	}
	if !st.LastCheck.IsZero() {
		data["last-check"] = st.LastCheck.Format("2006-01-02T15:04:05Z07:00")
	}
	if st.LastError != "" {
		data["last-error"] = st.LastError
	}

	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(data)}, nil
}

func handleFirmwareDownload(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	backend, errResp := activeBackend()
	if errResp != nil {
		return errResp, nil
	}

	res, err := backend.Download(reqCtx(ctx))
	if err != nil {
		return errorResponse(backend, res, err), nil
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map(res.Map()),
	}, nil
}

func handleFirmwareApply(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	backend, errResp := activeBackend()
	if errResp != nil {
		return errResp, nil
	}

	res, err := backend.Apply(reqCtx(ctx))
	if err != nil {
		return errorResponse(backend, res, err), nil
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map(res.Map()),
	}, nil
}

func handleFirmwareRestart(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	backend, errResp := activeBackend()
	if errResp != nil {
		return errResp, nil
	}

	res, err := backend.Restart()
	if err != nil {
		return errorResponse(backend, res, err), nil
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map(res.Map()),
	}, nil
}

func handleFirmwareRollback(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	backend, errResp := activeBackend()
	if errResp != nil {
		return errResp, nil
	}

	res, err := backend.Rollback()
	if err != nil {
		return errorResponse(backend, res, err), nil
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map(res.Map()),
	}, nil
}

func unsupportedCheckResponse(backend system.UpdateBackend, status system.ExtendedUpdateStatus) *plugin.Response {
	msg := status.LastError
	if msg == "" {
		msg = status.Message
	}
	if msg == "" {
		msg = status.StatusText
	}
	if msg == "" {
		msg = status.DownloadStatus
	}
	if msg == "" {
		return errorResponse(backend, system.FirmwareResult{}, system.ErrFirmwareUnsupported)
	}
	return &plugin.Response{Status: plugin.StatusError, Error: "unsupported: " + msg}
}

func errorResponse(backend system.UpdateBackend, res system.FirmwareResult, err error) *plugin.Response {
	if errors.Is(err, system.ErrFirmwareUnsupported) {
		if res.Status == "" {
			res = system.UnsupportedResult(backend.Name())
		}
		return &plugin.Response{Status: plugin.StatusError, Error: res.Status + ": " + res.Message}
	}
	if opErr, ok := errors.AsType[*opererr.Error](err); ok {
		return plugin.OperatorErrorResponse(opErr)
	}
	return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}
}
