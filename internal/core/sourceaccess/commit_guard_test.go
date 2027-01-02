package sourceaccess

import (
	"context"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/audit"
)

// VALIDATES: AC-19 -- parseRemoteAddr normalizes host:port, [ipv6]:port, bare
// IPs and IPv4-mapped IPv6 addresses, keeps the zone that names the interface of a
// link-local peer, and returns invalid for empty or malformed input.
// PREVENTS: malformed or empty peer addresses matching or bypassing the guard.
func TestParseRemoteAddr(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
		ok   bool
	}{
		{name: "ipv4 with port", raw: "198.51.100.7:54321", want: "198.51.100.7", ok: true},
		{name: "bare ipv4", raw: "198.51.100.7", want: "198.51.100.7", ok: true},
		{name: "ipv6 with port", raw: "[2001:db8::7]:443", want: "2001:db8::7", ok: true},
		{name: "ipv4-mapped ipv6 with port", raw: "[::ffff:198.51.100.7]:2222", want: "198.51.100.7", ok: true},
		{name: "ipv6 with zone", raw: "[fe80::1%eth0]:2222", want: "fe80::1%eth0", ok: true},
		{name: "empty", raw: "", ok: false},
		{name: "whitespace", raw: "   ", ok: false},
		{name: "malformed", raw: "not-an-ip", ok: false},
		{name: "hostname with port", raw: "ops.example.net:2222", ok: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := parseRemoteAddr(tc.raw)
			if !tc.ok {
				assert.False(t, got.IsValid())
				return
			}
			require.True(t, got.IsValid())
			assert.Equal(t, tc.want, got.String())
		})
	}
}

// VALIDATES: AC-19 -- SurfaceFromAudit maps every management audit surface and
// keeps unknown/empty strings unspecified so they never bypass the guard.
// PREVENTS: unknown or generic surface labels claiming local-console exemption.
func TestSurfaceFromAudit(t *testing.T) {
	assert.Equal(t, SurfaceSSH, SurfaceFromAudit(audit.SSH))
	assert.Equal(t, SurfaceWeb, SurfaceFromAudit(audit.Web))
	assert.Equal(t, SurfaceREST, SurfaceFromAudit(audit.REST))
	assert.Equal(t, SurfaceGRPC, SurfaceFromAudit(audit.GRPC))
	assert.Equal(t, SurfaceGNMI, SurfaceFromAudit(audit.GNMI))
	assert.Equal(t, SurfaceMCP, SurfaceFromAudit(audit.MCP))
	assert.Equal(t, SurfaceUnspecified, SurfaceFromAudit(""))
	assert.Equal(t, SurfaceUnspecified, SurfaceFromAudit("cli"))
	assert.Equal(t, SurfaceUnspecified, SurfaceFromAudit("local-console"))
}

// VALIDATES: AC-19 -- CommitOrigin round-trips through context.Context.
// PREVENTS: transport layers losing CommitOrigin across context propagation.
func TestCommitOriginContextRoundTrip(t *testing.T) {
	_, ok := CommitOriginFromContext(t.Context())
	assert.False(t, ok)

	origin := RemoteCommitOrigin(SurfaceSSH, "alice", "198.51.100.7:50000", false, true)
	ctx := WithCommitOrigin(t.Context(), origin)
	got, ok := CommitOriginFromContext(ctx)
	require.True(t, ok)
	assert.Equal(t, origin, got)

	_, ok = CommitOriginFromContext(context.TODO())
	assert.False(t, ok)
}

// VALIDATES: AC-19 -- CheckCommitLockout refuses plain remote commits whose
// direct allow-from, deny-from, longest-prefix, deny-wins-ties, none, or
// policy address-group edits would lock out the committing peer, while
// permitting confirmed commits and positively verified local console commits.
// PREVENTS: an operator locking out their own management session on plain commit.
func TestCheckCommitLockoutKnownRemoteSurface(t *testing.T) {
	sshOrigin := RemoteCommitOrigin(SurfaceSSH, "alice", "198.51.100.7:52000", false, true)
	sshMappedOrigin := RemoteCommitOrigin(SurfaceSSH, "alice", "[::ffff:198.51.100.7]:52000", false, true)

	t.Run("direct allow-from excluding own source refuses", func(t *testing.T) {
		cand := map[string]any{
			"environment": map[string]any{
				"ssh": map[string]any{
					"allow-from": []any{"192.0.2.1"},
				},
			},
		}
		err := CheckCommitLockout(sshOrigin, nil, cand)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "198.51.100.7")
		assert.Contains(t, err.Error(), "ssh")
		assert.Contains(t, err.Error(), "this session could not reconnect")
		assert.Contains(t, err.Error(), "environment ssh allow-from")
		assert.Contains(t, err.Error(), "commit confirmed")
	})

	t.Run("ipv4-mapped ipv6 peer unmaps before lookup", func(t *testing.T) {
		cand := map[string]any{
			"environment": map[string]any{
				"ssh": map[string]any{
					"allow-from": []any{"192.0.2.1"},
				},
			},
		}
		err := CheckCommitLockout(sshMappedOrigin, nil, cand)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "198.51.100.7")
	})

	t.Run("direct allow-from including own source permits", func(t *testing.T) {
		cand := map[string]any{
			"environment": map[string]any{
				"ssh": map[string]any{
					"allow-from": []any{"198.51.100.0/24"},
				},
			},
		}
		assert.NoError(t, CheckCommitLockout(sshOrigin, nil, cand))
	})

	t.Run("deny-from blocking own source refuses and names deny-from", func(t *testing.T) {
		cand := map[string]any{
			"environment": map[string]any{
				"ssh": map[string]any{
					"allow-from": []any{"198.51.100.0/24"},
					"deny-from":  []any{"198.51.100.7"},
				},
			},
		}
		err := CheckCommitLockout(sshOrigin, nil, cand)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "198.51.100.7")
		assert.Contains(t, err.Error(), "environment ssh deny-from")
	})

	t.Run("more specific allow beats wider deny", func(t *testing.T) {
		cand := map[string]any{
			"environment": map[string]any{
				"ssh": map[string]any{
					"allow-from": []any{"198.51.100.7/32"},
					"deny-from":  []any{"198.51.100.0/24"},
				},
			},
		}
		assert.NoError(t, CheckCommitLockout(sshOrigin, nil, cand))
	})

	t.Run("deny wins ties at equal specificity", func(t *testing.T) {
		cand := map[string]any{
			"environment": map[string]any{
				"ssh": map[string]any{
					"allow-from": []any{"198.51.100.0/24"},
					"deny-from":  []any{"198.51.100.0/24"},
				},
			},
		}
		err := CheckCommitLockout(sshOrigin, nil, cand)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "198.51.100.7")
	})

	t.Run("group-only edit excluding own source refuses", func(t *testing.T) {
		prev := map[string]any{
			"policy": map[string]any{
				"address-group": map[string]any{
					"ops": map[string]any{"cidr": []any{"198.51.100.0/24"}},
				},
			},
			"environment": map[string]any{
				"ssh": map[string]any{"allow-from": []any{"@ops"}},
			},
		}
		cand := map[string]any{
			"policy": map[string]any{
				"address-group": map[string]any{
					"ops": map[string]any{"cidr": []any{"192.0.2.0/24"}},
				},
			},
			"environment": map[string]any{
				"ssh": map[string]any{"allow-from": []any{"@ops"}},
			},
		}
		err := CheckCommitLockout(sshOrigin, prev, cand)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "198.51.100.7")
		assert.Contains(t, err.Error(), "ssh")
		assert.NoError(t, CheckCommitLockout(sshOrigin.WithConfirmed(true), prev, cand))
	})

	t.Run("inverted group excluding own source refuses", func(t *testing.T) {
		cand := map[string]any{
			"policy": map[string]any{
				"address-group": map[string]any{
					"not-ops": map[string]any{
						"cidr":   []any{"198.51.100.0/24"},
						"invert": true,
					},
				},
			},
			"environment": map[string]any{
				"web": map[string]any{"allow-from": []any{"@not-ops"}},
			},
		}
		webOrigin := RemoteCommitOrigin(SurfaceWeb, "alice", "198.51.100.7:44300", false, true)
		err := CheckCommitLockout(webOrigin, nil, cand)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "web")
		assert.Contains(t, err.Error(), "198.51.100.7")
	})

	t.Run("surface without confirmation points to SSH or web confirmed commit", func(t *testing.T) {
		restOrigin := RemoteCommitOrigin(SurfaceREST, "alice", "198.51.100.7:44000", false, false)
		cand := map[string]any{
			"environment": map[string]any{
				"api-server": map[string]any{
					"rest": map[string]any{"allow-from": []any{"192.0.2.1"}},
				},
			},
		}
		err := CheckCommitLockout(restOrigin, nil, cand)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "198.51.100.7")
		assert.Contains(t, err.Error(), "rest")
		assert.Contains(t, err.Error(), "environment api-server rest allow-from")
		assert.Contains(t, err.Error(), "from an SSH or web session")
	})

	t.Run("confirmed commit accepts self-lockout", func(t *testing.T) {
		cand := map[string]any{
			"environment": map[string]any{
				"ssh": map[string]any{"allow-from": []any{"none"}},
			},
		}
		assert.NoError(t, CheckCommitLockout(sshOrigin.WithConfirmed(true), nil, cand))
	})

	t.Run("verified local console accepts without remote address", func(t *testing.T) {
		cand := map[string]any{
			"environment": map[string]any{
				"ssh": map[string]any{"allow-from": []any{"none"}},
			},
		}
		assert.NoError(t, CheckCommitLockout(LocalCommitOrigin(), nil, cand))
	})
}

// VALIDATES: AC-19 -- Missing or malformed remote identity never bypasses the
// guard: changes to the surface's (or, for unknown surface, any management
// surface's) effective source access require confirmation, while unrelated
// edits remain allowed.
// PREVENTS: empty or unparseable RemoteAddr silently disabling lockout checks.
func TestCheckCommitLockoutMissingOrMalformedIdentity(t *testing.T) {
	sshMissing := RemoteCommitOrigin(SurfaceSSH, "alice", "", false, true)
	sshMalformed := RemoteCommitOrigin(SurfaceSSH, "alice", "not-an-ip", false, true)
	unknownMissing := CommitOrigin{Surface: SurfaceUnspecified, SupportsConfirm: false}

	unrelatedCand := map[string]any{
		"bgp": map[string]any{"router-id": "10.0.0.1"},
	}
	sshChangeCand := map[string]any{
		"environment": map[string]any{
			"ssh": map[string]any{"allow-from": []any{"192.0.2.1"}},
		},
	}
	webChangeCand := map[string]any{
		"environment": map[string]any{
			"web": map[string]any{"allow-from": []any{"192.0.2.1"}},
		},
	}

	// Unrelated edits succeed even with missing/malformed remote address.
	assert.NoError(t, CheckCommitLockout(sshMissing, nil, unrelatedCand))
	assert.NoError(t, CheckCommitLockout(sshMalformed, nil, unrelatedCand))
	assert.NoError(t, CheckCommitLockout(unknownMissing, nil, unrelatedCand))

	// Known surface (SSH) allows web-only access change when SSH policy is untouched.
	assert.NoError(t, CheckCommitLockout(sshMissing, nil, webChangeCand))

	// Known surface refuses SSH access change when identity is missing or malformed.
	err := CheckCommitLockout(sshMissing, nil, sshChangeCand)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ssh")
	assert.Contains(t, err.Error(), "commit confirmed")

	err = CheckCommitLockout(sshMalformed, nil, sshChangeCand)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ssh")

	// Confirmed commit accepts even when identity is missing.
	assert.NoError(t, CheckCommitLockout(sshMissing.WithConfirmed(true), nil, sshChangeCand))

	// Group-only edit changing SSH's effective policy also requires confirmation.
	prevGroup := map[string]any{
		"policy": map[string]any{
			"address-group": map[string]any{
				"ops": map[string]any{"cidr": []any{"198.51.100.0/24"}},
			},
		},
		"environment": map[string]any{
			"ssh": map[string]any{"allow-from": []any{"@ops"}},
		},
	}
	candGroup := map[string]any{
		"policy": map[string]any{
			"address-group": map[string]any{
				"ops": map[string]any{"cidr": []any{"192.0.2.0/24"}},
			},
		},
		"environment": map[string]any{
			"ssh": map[string]any{"allow-from": []any{"@ops"}},
		},
	}
	err = CheckCommitLockout(sshMissing, prevGroup, candGroup)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ssh")

	// Unknown surface refuses ANY management surface access change and points
	// to SSH/web when confirmation is not supported.
	err = CheckCommitLockout(unknownMissing, nil, webChangeCand)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "web")
	assert.Contains(t, err.Error(), "from an SSH or web session")

	// Invalid netip.Addr directly in CommitOrigin fails closed the same way.
	err = CheckCommitLockout(CommitOrigin{
		Surface:         SurfaceGNMI,
		RemoteAddr:      netip.Addr{},
		SupportsConfirm: false,
	}, nil, map[string]any{
		"environment": map[string]any{
			"gnmi": map[string]any{"deny-from": []any{"198.51.100.0/24"}},
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "gnmi")
	assert.Contains(t, err.Error(), "from an SSH or web session")
}

// VALIDATES: spec-fleet-2-config-templates AC-4 of umbrella -- RemoteCommitOrigin carries
// the authenticated account across every With helper, omits it from ToVerifyOrigin, and
// produces the same CheckCommitLockout verdict with and without it.
// PREVENTS: a With helper clearing Account, or CheckCommitLockout granting or denying by Account.
func TestRemoteCommitOriginAccount(t *testing.T) {
	t.Parallel()

	origin := RemoteCommitOrigin(SurfaceSSH, "alice", "198.51.100.7:50000", false, true)
	assert.Equal(t, "alice", origin.Account)
	assert.Empty(t, LocalCommitOrigin().Account)

	withoutAccount := RemoteCommitOrigin(SurfaceSSH, "", "198.51.100.7:50000", false, true)
	assert.Empty(t, withoutAccount.Account)

	preserved := origin.
		WithConfirmed(true).
		WithSupportsConfirm(false).
		WithForce(true).
		WithLocalAddr("10.255.0.1:22").
		WithNetworkInstance("mgmt").
		WithSessionRoute(nil)
	assert.Equal(t, "alice", preserved.Account)

	assert.Equal(t,
		withoutAccount.WithLocalAddr("10.255.0.1:22").WithNetworkInstance("mgmt").ToVerifyOrigin(),
		origin.WithLocalAddr("10.255.0.1:22").WithNetworkInstance("mgmt").ToVerifyOrigin(),
	)

	lockoutCand := map[string]any{
		"environment": map[string]any{
			"ssh": map[string]any{"allow-from": []any{"192.0.2.1"}},
		},
	}
	errWith := CheckCommitLockout(origin, nil, lockoutCand)
	errWithout := CheckCommitLockout(withoutAccount, nil, lockoutCand)
	require.Error(t, errWith)
	require.Error(t, errWithout)
	assert.Equal(t, errWithout.Error(), errWith.Error())

	allowedCand := map[string]any{
		"environment": map[string]any{
			"ssh": map[string]any{"allow-from": []any{"198.51.100.0/24"}},
		},
	}
	assert.NoError(t, CheckCommitLockout(origin, nil, allowedCand))
	assert.NoError(t, CheckCommitLockout(withoutAccount, nil, allowedCand))
}
