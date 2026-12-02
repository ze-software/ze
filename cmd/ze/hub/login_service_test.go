// Design: ai/patterns/registration.md -- gNMI and looking-glass login-service registration
//
//go:build ze_gnmi && ze_lg

package hub

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/config/loginservice"
)

// TestBothSurfacesRegisterTheirLoginName verifies that linking the hub with
// ze_gnmi and ze_lg registers both "gnmi" and "looking-glass" in
// config/loginservice at init(), so aaa.CheckLoginSet recognizes both services.
//
// VALIDATES: AC-10 -- "gnmi" and "looking-glass" self-register in
// config/loginservice via init() when their components are linked.
// PREVENTS: aaa.CheckLoginService failing closed on "gnmi" or "looking-glass"
// because either surface omitted its loginservice.MustRegister call.
func TestBothSurfacesRegisterTheirLoginName(t *testing.T) {
	t.Cleanup(func() { aaa.SetAcceptedLoginSets(nil) })

	cases := []struct {
		service string
		owner   string
	}{
		{service: "gnmi", owner: "internal/component/gnmi"},
		{service: "looking-glass", owner: "internal/component/lg"},
	}

	names := loginservice.Names()
	for _, tc := range cases {
		assert.True(t, loginservice.Registered(tc.service), "%s must be registered in loginservice at init", tc.service)
		assert.True(t, slices.Contains(names, tc.service), "loginservice.Names must include %s", tc.service)

		entry, ok := loginservice.Lookup(tc.service)
		require.True(t, ok, "loginservice.Lookup(%q) must succeed", tc.service)
		assert.Equal(t, tc.owner, entry.Owner)
		assert.NotEmpty(t, entry.Description)
	}

	aaa.SetAcceptedLoginSets(map[string][]string{
		"ops": {"gnmi", "looking-glass"},
	})
	assert.NoError(t, aaa.CheckLoginSet("alice", "ops", "gnmi"))
	assert.NoError(t, aaa.CheckLoginSet("alice", "ops", "looking-glass"))
}
