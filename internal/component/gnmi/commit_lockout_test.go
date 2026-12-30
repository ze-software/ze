// Design: docs/architecture/api/architecture.md -- Management commit lockout guard gNMI tests
// Related: set.go -- gNMI Set RPC transport identity plumbing

package gnmi

import (
	"context"
	"net"
	"testing"
	"time"

	gpb "github.com/openconfig/gnmi/proto/gnmi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/ze-software/ze/internal/component/api"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/gnmi/yang"
	_ "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

type gnmiLockoutEditor struct {
	previous  map[string]any
	candidate map[string]any
	committed bool
}

func (e *gnmiLockoutEditor) EnableDeltaTracking()                    {}
func (e *gnmiLockoutEditor) SetValue([]string, string, string) error { return nil }
func (e *gnmiLockoutEditor) DeleteByPath([]string) error             { return nil }
func (e *gnmiLockoutEditor) Diff() string                            { return "+change\n" }
func (e *gnmiLockoutEditor) CommitDelta(origin sourceaccess.CommitOrigin, validate func(previous, candidate string) error) ([]string, error) {
	if validate != nil {
		if err := validate(e.OriginalContent(), e.WorkingContent()); err != nil {
			return nil, err
		}
	}
	if err := sourceaccess.CheckCommitLockout(origin, e.previous, e.candidate); err != nil {
		return nil, err
	}
	e.committed = true
	return nil, nil
}
func (e *gnmiLockoutEditor) VerifyDelta(origin sourceaccess.CommitOrigin, validate func(previous, candidate string) error) (previous, candidate string, err error) {
	if validate != nil {
		if err := validate(e.OriginalContent(), e.WorkingContent()); err != nil {
			return "", "", err
		}
	}
	if err := sourceaccess.CheckCommitLockout(origin, e.previous, e.candidate); err != nil {
		return "", "", err
	}
	return e.OriginalContent(), e.WorkingContent(), nil
}

func (e *gnmiLockoutEditor) StageDeltaCandidate(_ time.Time, origin sourceaccess.CommitOrigin, validate func(previous, candidate string) error) (string, string, []string, error) {
	if validate != nil {
		if err := validate(e.OriginalContent(), e.WorkingContent()); err != nil {
			return "", "", nil, err
		}
	}
	if err := sourceaccess.CheckCommitLockout(origin, e.previous, e.candidate); err != nil {
		return "", "", nil, err
	}
	e.committed = true
	return "", "v1", nil, nil
}
func (e *gnmiLockoutEditor) ClearCandidate() error             { return nil }
func (e *gnmiLockoutEditor) MarkCommittedContent(string) error { return nil }
func (e *gnmiLockoutEditor) Discard() error                    { return nil }
func (e *gnmiLockoutEditor) OriginalContent() string           { return "" }
func (e *gnmiLockoutEditor) WorkingContent() string            { return "" }
func (e *gnmiLockoutEditor) LockoutConfigMaps() (map[string]any, map[string]any, error) {
	return e.previous, e.candidate, nil
}

func gnmiPeerContext(ctx context.Context, addr string) context.Context {
	ctx = testWriteCallerContext(ctx)
	if addr != "" {
		tcpAddr, err := net.ResolveTCPAddr("tcp", addr)
		if err == nil {
			ctx = peer.NewContext(ctx, &peer.Peer{Addr: tcpAddr})
		}
	}
	return ctx
}

func gnmiDummySetRequest() *gpb.SetRequest {
	return &gpb.SetRequest{
		Update: []*gpb.Update{{
			Path: &gpb.Path{Elem: []*gpb.PathElem{
				{Name: "bgp"},
				{Name: "router-id"},
			}},
			Val: &gpb.TypedValue{Value: &gpb.TypedValue_StringVal{StringVal: "10.0.0.1"}},
		}},
	}
}

// VALIDATES: AC-19 -- gNMI Set passes peer.FromContext(ctx) into
// sessions.Commit before applying, refuses direct and group-only self-lockout
// pointing to a confirmed-capable session (since gNMI has no confirmed commit),
// and refuses missing peer identity on gNMI access changes while permitting
// unrelated updates.
// PREVENTS: gNMI Set locking out the committing peer or bypassing the guard.
func TestGNMISetLockoutGuard(t *testing.T) {
	t.Run("direct self-lockout refused with peer address", func(t *testing.T) {
		ed := &gnmiLockoutEditor{
			candidate: map[string]any{
				"environment": map[string]any{
					"gnmi": map[string]any{"allow-from": []any{"192.0.2.1"}},
				},
			},
		}
		sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) { return ed, nil })
		srv := NewServer(Config{AuthMode: zeconfig.GNMIAuthModeSecret, Secret: "test-secret"}, nil, sessions, nil, nil)

		_, err := srv.Set(gnmiPeerContext(t.Context(), "198.51.100.7:59000"), gnmiDummySetRequest())
		require.Error(t, err)
		assert.Equal(t, codes.Aborted, status.Code(err))
		assert.Contains(t, err.Error(), "198.51.100.7")
		assert.Contains(t, err.Error(), "gnmi")
		assert.Contains(t, err.Error(), "from an SSH or web session")
		assert.False(t, ed.committed)

		// Admitted peer succeeds.
		_, err = srv.Set(gnmiPeerContext(t.Context(), "192.0.2.1:59001"), gnmiDummySetRequest())
		require.NoError(t, err)
		assert.True(t, ed.committed)
	})

	t.Run("group-only edit locking out gNMI peer refuses", func(t *testing.T) {
		ed := &gnmiLockoutEditor{
			previous: map[string]any{
				"policy": map[string]any{
					"address-group": map[string]any{
						"ops": map[string]any{"cidr": []any{"198.51.100.0/24"}},
					},
				},
				"environment": map[string]any{
					"gnmi": map[string]any{"allow-from": []any{"@ops"}},
				},
			},
			candidate: map[string]any{
				"policy": map[string]any{
					"address-group": map[string]any{
						"ops": map[string]any{"cidr": []any{"192.0.2.0/24"}},
					},
				},
				"environment": map[string]any{
					"gnmi": map[string]any{"allow-from": []any{"@ops"}},
				},
			},
		}
		sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) { return ed, nil })
		srv := NewServer(Config{AuthMode: zeconfig.GNMIAuthModeSecret, Secret: "test-secret"}, nil, sessions, nil, nil)

		_, err := srv.Set(gnmiPeerContext(t.Context(), "198.51.100.7:59002"), gnmiDummySetRequest())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "198.51.100.7")
		assert.Contains(t, err.Error(), "gnmi")
		assert.False(t, ed.committed)
	})

	t.Run("missing peer identity refuses gNMI access edit and allows unrelated edit", func(t *testing.T) {
		unsafeEd := &gnmiLockoutEditor{
			candidate: map[string]any{
				"environment": map[string]any{
					"gnmi": map[string]any{"allow-from": []any{"192.0.2.1"}},
				},
			},
		}
		sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) { return unsafeEd, nil })
		srv := NewServer(Config{AuthMode: zeconfig.GNMIAuthModeSecret, Secret: "test-secret"}, nil, sessions, nil, nil)

		_, err := srv.Set(gnmiPeerContext(t.Context(), ""), gnmiDummySetRequest())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "gnmi")
		assert.False(t, unsafeEd.committed)

		safeEd := &gnmiLockoutEditor{
			candidate: map[string]any{"bgp": map[string]any{"router-id": "10.0.0.1"}},
		}
		safeSessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) { return safeEd, nil })
		safeSrv := NewServer(Config{AuthMode: zeconfig.GNMIAuthModeSecret, Secret: "test-secret"}, nil, safeSessions, nil, nil)

		_, err = safeSrv.Set(gnmiPeerContext(t.Context(), ""), gnmiDummySetRequest())
		require.NoError(t, err)
		assert.True(t, safeEd.committed)
	})
}
