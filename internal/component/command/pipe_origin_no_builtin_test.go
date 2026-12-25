// Design: docs/architecture/api/commands.md -- | origin refuses when AS lookup is not configured
// Related: pipe_origin.go -- OriginAvailabilityChecker, originUnavailableRefusal

package command

import (
	"context"
	"encoding/json"
	"iter"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type unconfiguredOriginResolver struct {
	err error
}

func (u unconfiguredOriginResolver) CheckOrigin() error {
	return u.err
}

func (u unconfiguredOriginResolver) LookupOrigin(_ context.Context, _ string) (OriginResult, error) {
	return OriginResult{}, u.err
}

// VALIDATES: spec-no-built-in-servers AC-22 -- when the installed
// OriginResolver reports AS lookup is not configured, `| origin` refuses both
// one-shot ApplyPipes and streaming applyPipesRecords with the operator error
// and performs zero origin lookups.
// PREVENTS: `| origin` silently passing through unenriched output or querying
// Team Cymru when system asn-lookup zone is absent.
func TestPipeOriginRefusesWhenUnconfigured(t *testing.T) {
	refusal := opererr.New(
		"origin: system asn-lookup zone is not set",
		"Ze contacts no AS name lookup service that the configuration does not name",
		"set system asn-lookup zone asn.example.test",
	)
	SetOriginResolver(unconfiguredOriginResolver{err: refusal})
	t.Cleanup(func() { SetOriginResolver(nil) })

	t.Run("one-shot ApplyPipes refuses with fix", func(t *testing.T) {
		payload := `[{"address":"192.0.2.1"}]`
		ops := []pipeOp{{kind: pipeOrigin, addressFields: []string{"address"}}}
		out, msg := ApplyPipes(payload, ops, nil, nil)
		assert.Empty(t, out)
		require.NotEmpty(t, msg)
		assert.Contains(t, msg, "system asn-lookup zone is not set")
		assert.Contains(t, msg, "set system asn-lookup zone asn.example.test")
	})

	t.Run("streaming applyPipesRecords refuses before pulling records", func(t *testing.T) {
		ResetShapesForTest()
		ResetAddressFieldsForTest()
		t.Cleanup(ResetShapesForTest)
		t.Cleanup(ResetAddressFieldsForTest)
		RegisterShape([]string{"show test"}, ShapeTab)
		RegisterAddressFields([]string{"show test"}, "address")

		pulled := false
		rows := iter.Seq[rpc.Record](func(yield func(rpc.Record) bool) {
			pulled = true
			yield(rpc.Record{Item: json.RawMessage(`{"address":"192.0.2.1"}`)})
		})
		records, _, msg := applyPipesRecords("show test | origin", []string{"address"}, rows)
		assert.Nil(t, records)
		assert.False(t, pulled, "unconfigured | origin must refuse before pulling any record")
		require.NotEmpty(t, msg)
		assert.Contains(t, msg, "system asn-lookup zone is not set")
		assert.Contains(t, msg, "set system asn-lookup zone asn.example.test")
	})
}
