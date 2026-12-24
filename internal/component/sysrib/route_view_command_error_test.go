// Design: docs/architecture/rib/unified-locrib.md -- system routing command ownership.
// VALIDATES: command refusals name a usable command without disturbing valid reads.

package sysrib

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// The control read is show rib through a running route-view worker: show rib
// answers from the daemon's Loc-RIB scan, which only a started consumer reads.
func TestRouteViewUnknownCommandNamesRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client, _ := candidatesThroughAuthority(t, ctx, locrib.NewRIB())
	defer closeRuntimeFeedClient(t, ctx, client)

	handler := routeViewCommandHandler(ctx, client.rib, client)
	status, _, err := handler(sdk.CommandInstance{}, "", "show rib", nil, "", nil)
	if err != nil || status != "done" {
		t.Fatalf("registered read control: status=%q err=%v", status, err)
	}
	status, _, err = handler(sdk.CommandInstance{}, "", "show unknown-routing-view", nil, "", nil)
	if status != "error" || err == nil {
		t.Fatalf("unknown command was not refused: status=%q err=%v", status, err)
	}
	var refusal *opererr.Error
	if !errors.As(err, &refusal) {
		t.Fatalf("command refusal carries no operator recovery: %v", err)
	}
	if !strings.Contains(refusal.Problem(), "show unknown-routing-view") || refusal.Why() == "" {
		t.Fatalf("refusal does not identify the requested command: %v", err)
	}
	if refusal.Fix() != "ze show rib" || !strings.HasSuffix(err.Error(), "fix: ze show rib") {
		t.Fatalf("refusal names no registered recovery command: %v", err)
	}
}

// VALIDATES: show rib through a handler whose consumer never opened is refused
// with the not-started recovery.
// PREVENTS: the nil route-view client read through a nil pointer (a panic in
// routeViewClient.enqueue) instead of an operator refusal.
func TestRouteViewShowRIBWithoutConsumerRefused(t *testing.T) {
	handler := routeViewCommandHandler(context.Background(), newSysRIB(), nil)
	status, _, err := handler(sdk.CommandInstance{}, "", "show rib", nil, "", nil)
	if status != "error" || err == nil {
		t.Fatalf("show rib with no consumer: status=%q err=%v, want a refusal", status, err)
	}
	var refusal *opererr.Error
	if !errors.As(err, &refusal) {
		t.Fatalf("refusal carries no operator recovery: %v", err)
	}
	if !strings.Contains(refusal.Problem(), "has not started") || refusal.Fix() == "" {
		t.Fatalf("refusal does not say the worker has not started: %v", err)
	}
}
