// Design: docs/architecture/cli/command-namespacing.md -- a named network instance set over gNMI
// Related: service_gnmi.go -- buildGNMISessionManager, the commit check of a gNMI Set
// Related: network_instance_import_test.go -- the cases, and the same ones through an import
//
//go:build ze_gnmi

package hub

import (
	"context"
	"testing"
	"time"

	gpb "github.com/openconfig/gnmi/proto/gnmi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	yangloader "github.com/ze-software/ze/internal/component/config/yang"
	zegnmi "github.com/ze-software/ze/internal/component/gnmi"
)

// TestGNMISetJudgesNetworkInstance adds a network instance with a gNMI Set.
//
// VALIDATES: spec-vrf-3-linux-instances AC-10 and AC-17 at a gNMI Set: a correct
// instance is accepted. A wrong one, and one whose member a feature of the default
// instance uses, are refused, and the client reads the reason and the fix.
// PREVENTS: a gNMI client that commits an instance the daemon refuses at its next start.
// MUTATION: remove the SetValidationHook call in buildGNMISessionManager, and the
// refused cases reach the reload.
//
// Method: a client of the shipped server and the shipped session manager. The reload
// after the commit stops at its loader, as in TestConfigImportJudgesNetworkInstance.
func TestGNMISetJudgesNetworkInstance(t *testing.T) {
	const secret = "gnmi-s3cret"
	cases := instanceDoorCases()
	for i := range cases {
		tc := &cases[i]
		t.Run(tc.name, func(t *testing.T) {
			judgeAsLinuxRouter(t)
			store, path, load := runningInstanceStore(t, tc.running)
			reloads := 0
			sessions := buildGNMISessionManager(store, path, func() error {
				reloads++
				return load()
			})
			srv := zegnmi.NewServer(zegnmi.Config{
				ListenAddr: "127.0.0.1:0",
				AuthMode:   zeconfig.GNMIAuthModeSecret,
				Secret:     secret,
			}, func() *zeconfig.Tree { return zeconfig.NewTree() }, sessions, yangloader.DefaultLoader, nil)
			failed := make(chan error, 1)
			go func() { failed <- srv.Serve(t.Context()) }()
			bindCtx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			require.NoError(t, waitForGNMIBind(bindCtx, srv, failed))

			conn, err := grpc.NewClient(srv.Address(), grpc.WithTransportCredentials(insecure.NewCredentials()))
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, conn.Close()) })
			ctx := metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer "+secret)
			_, err = gpb.NewGNMIClient(conn).Set(ctx, instanceSetRequest(tc))

			if tc.problem == "" {
				require.NoError(t, err)
				assert.Equal(t, 1, reloads, "the accepted commit reached the reload")
				return
			}
			assert.Equal(t, codes.Aborted, status.Code(err))
			assert.ErrorContains(t, err, tc.problem)
			assert.ErrorContains(t, err, tc.why)
			assert.ErrorContains(t, err, tc.fix)
			assert.Zero(t, reloads, "the check of the commit answers, not the reload")
		})
	}
}

// instanceSetRequest answers the Set that adds the instance of tc.
func instanceSetRequest(tc *instanceDoorCase) *gpb.SetRequest {
	update := func(leaf, value string) *gpb.Update {
		return &gpb.Update{
			Path: &gpb.Path{Elem: []*gpb.PathElem{
				{Name: "network"},
				{Name: "instance", Key: map[string]string{"name": tc.instance}},
				{Name: leaf},
			}},
			Val: &gpb.TypedValue{Value: &gpb.TypedValue_StringVal{StringVal: value}},
		}
	}
	request := &gpb.SetRequest{Update: []*gpb.Update{update("table", "1001")}}
	if tc.member != "" {
		request.Update = append(request.Update, update("interface", tc.member))
	}
	return request
}
