// Design: docs/architecture/api/process-protocol.md -- current export-offer callback.
// Related: selected_current.go -- CurrentSelection remains read-only and separate.
// Related: ipc/current_export_offer.go -- independent wire and typed callback.
package server

import (
	"context"
	"errors"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// CurrentExportOfferOwnerOf resolves the exact live authenticated SelectedOwner
// for the exporting process of key and reports whether it declared
// current-export-offer at Stage 1. Call only outside reactor, peer, and socket
// locks.
func (s *Server) CurrentExportOfferOwnerOf(key instancekey.Key) (plugin.SelectedOwner, bool, error) {
	manager := s.procManager.Load()
	if manager == nil {
		return plugin.SelectedOwner{}, false, errors.New("current-export-offer: process manager is unavailable")
	}
	proc := manager.Get(key)
	if proc == nil {
		return plugin.SelectedOwner{}, false, errors.New("current-export-offer: exporting process is absent or restarting")
	}
	reg := proc.Registration()
	if reg == nil {
		return plugin.SelectedOwner{}, false, errors.New("current-export-offer: exporting process has not completed Stage 1 registration")
	}
	if !reg.Done {
		return plugin.SelectedOwner{}, false, errors.New("current-export-offer: exporting process has not completed Stage 1 registration")
	}
	if proc.Stage() != plugin.StageRunning {
		return plugin.SelectedOwner{}, false, errors.New("current-export-offer: exporting process has not finished startup")
	}
	owner, err := proc.SelectedOwner()
	if err != nil {
		return plugin.SelectedOwner{}, reg.CurrentExportOffer, err
	}
	if !reg.CurrentExportOffer {
		return owner, false, nil
	}
	if _, err := s.exportOfferConnection(owner); err != nil {
		return plugin.SelectedOwner{}, true, err
	}
	return owner, true, nil
}

// CurrentExportOffer invokes ze-plugin-callback:current-export-offer on the
// exact authenticated owner's current connection, on either DirectBridge or
// framed PluginConn. It refuses processes that did not declare
// current-export-offer at Stage 1, and checks process incarnation and
// connection identity both before and after the callback.
func (s *Server) CurrentExportOffer(ctx context.Context, owner plugin.SelectedOwner, input rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
	connection, err := s.exportOfferConnection(owner)
	if err != nil {
		return nil, err
	}
	output, err := connection.SendCurrentExportOffer(ctx, input)
	if err != nil {
		return nil, err
	}
	current, err := s.exportOfferConnection(owner)
	if err != nil {
		return nil, err
	}
	if current != connection {
		return nil, errors.New("current-export-offer: exporting connection changed; reconcile from the current process incarnation")
	}
	if err := output.Validate(input); err != nil {
		return nil, err
	}
	return output, nil
}

func (s *Server) exportOfferConnection(owner plugin.SelectedOwner) (*ipc.PluginConn, error) {
	if err := owner.Current(); err != nil {
		return nil, err
	}
	key, named := owner.Sender().Issuer()
	if !named {
		return nil, errors.New("current-export-offer: caller is not an exporting process; use the authenticated owner")
	}
	manager := s.procManager.Load()
	if manager == nil {
		return nil, errors.New("current-export-offer: process manager is unavailable; restart ze before renewing export authority")
	}
	proc := manager.Get(key)
	if proc == nil {
		return nil, errors.New("current-export-offer: exporting process is absent; reconcile from the current process incarnation")
	}
	if proc.Done() != owner.Done() {
		return nil, errors.New("current-export-offer: exporting process incarnation changed; reconcile from the current process incarnation")
	}
	if proc.EngineDone() != owner.Ended() {
		return nil, errors.New("current-export-offer: exporting engine incarnation changed; reconcile from the current process incarnation")
	}
	reg := proc.Registration()
	if reg == nil {
		return nil, errors.New("current-export-offer: exporting process has no Stage 1 registration; declare current-export-offer")
	}
	if !reg.CurrentExportOffer {
		return nil, errors.New("current-export-offer: exporting process did not declare current-export-offer at Stage 1")
	}
	connection := proc.Conn()
	if connection == nil {
		return nil, errors.New("current-export-offer: exporting connection has ended; reconcile from the current process incarnation")
	}
	if err := owner.Current(); err != nil {
		return nil, err
	}
	return connection, nil
}
