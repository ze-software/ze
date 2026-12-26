// Design: docs/guide/config-archive.md -- the readiness check this component owns
// Detail: doctor.go -- checkArchiveDestinations and its registration
//
// The two destination cases arrived from internal/component/doctor with the
// check they drive, case for case.

package archive

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
)

// withDestinationProbe stands in the HTTP HEAD probe for one test and records
// every location it was asked about.
func withDestinationProbe(t *testing.T, err error) *[]string {
	t.Helper()
	previous := archiveHTTPHead
	var asked []string
	archiveHTTPHead = func(location string, _ network.SourceAddress, _ time.Duration) error {
		asked = append(asked, location)
		return err
	}
	t.Cleanup(func() { archiveHTTPHead = previous })
	return &asked
}

// archiveTree builds a config with one named archive block at location.
func archiveTree(name, location string) *config.Tree {
	tree := config.NewTree()
	block := config.NewTree()
	block.Set("location", location)
	if isHTTPArchiveLocation(location) {
		block.Set("source-address", "auto")
	}
	tree.GetOrCreateContainer("system").AddListEntry("archive", name, block)
	return tree
}

func TestDoctorArchiveDestinations_HTTPUnreachable(t *testing.T) {
	asked := withDestinationProbe(t, errors.New("connection refused"))

	diags := checkArchiveDestinations(diagnostic.DoctorCheckContext{Tree: archiveTree("remote-backup", "https://archive.example.invalid/configs")})
	require.Len(t, diags, 1)
	assert.Equal(t, codeArchiveUnreachable, diags[0].Code)
	assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
	assert.Contains(t, diags[0].Message, "remote-backup")
	assert.Equal(t, []string{"https://archive.example.invalid/configs"}, *asked)
}

// TestDoctorArchiveDestinations_Redirected drives the real probe against a
// destination that answers with a redirect, and against one that answers 200.
//
// VALIDATES: a destination that redirects is reported under
// codeArchiveRedirected, naming the Location it answered with, with the `set`
// command that configures that location as the fix, and the probe never
// reaches the target; a destination that answers 200 is reported nothing.
// PREVENTS: `ze doctor` reporting a destination healthy while ToHTTP, which
// follows no redirect, refuses every upload to it.
func TestDoctorArchiveDestinations_Redirected(t *testing.T) {
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", target.URL+"/configs")
		w.WriteHeader(http.StatusPermanentRedirect)
	}))
	defer origin.Close()

	diags := checkArchiveDestinations(diagnostic.DoctorCheckContext{Tree: archiveTree("remote-backup", origin.URL+"/configs")})
	require.Len(t, diags, 1)
	assert.Equal(t, codeArchiveRedirected, diags[0].Code)
	assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
	assert.Contains(t, diags[0].Message, "remote-backup")
	assert.Contains(t, diags[0].Message, "308")
	assert.Contains(t, diags[0].Message, target.URL+"/configs")
	assert.Equal(t, "set system archive remote-backup location "+target.URL+"/configs", diags[0].Fix)
	assert.Zero(t, targetHits.Load(), "the probe must not follow the redirect")

	assert.Empty(t, checkArchiveDestinations(diagnostic.DoctorCheckContext{Tree: archiveTree("direct", target.URL+"/configs")}),
		"a destination that answers 200 is healthy")
}

func TestDoctorArchiveDestinations_FileSkipped(t *testing.T) {
	asked := withDestinationProbe(t, errors.New("connection refused"))

	diags := checkArchiveDestinations(diagnostic.DoctorCheckContext{Tree: archiveTree("local", "file:///var/backup/configs")})
	assert.Empty(t, diags, "file:// archives should not be probed by HTTP")
	assert.Empty(t, *asked)
}

func TestDoctorArchiveDestinations_SilentWithoutArchives(t *testing.T) {
	asked := withDestinationProbe(t, errors.New("connection refused"))

	assert.Empty(t, checkArchiveDestinations(diagnostic.DoctorCheckContext{Tree: config.NewTree()}), "no block")
	assert.Empty(t, checkArchiveDestinations(diagnostic.DoctorCheckContext{}), "nil tree")
	assert.Empty(t, *asked)
}

// TestArchiveDoctorCheckRegistered asks the registry the doctor runner reads
// whether it holds this component's check, at the phase and order the
// declaration states, and whether the code it emits resolves for `ze show diagnostic`.
//
// VALIDATES: the init() in register.go installed the check and the registry
// accepted it.
// PREVENTS: a check that `ze doctor` stopped running while its unit tests
// stayed green.
func TestArchiveDoctorCheckRegistered(t *testing.T) {
	want := archiveDoctorCheck
	var found *diagnostic.DoctorCheck
	checks := diagnostic.DoctorChecksForPhase(want.Phase)
	for i := range checks {
		if checks[i].Name == want.Name {
			found = &checks[i]
			break
		}
	}
	require.NotNil(t, found, "doctor check %q is not registered for phase %q", want.Name, want.Phase)
	assert.Equal(t, want.Order, found.Order)
	assert.Equal(t, want.Component, found.Component)

	diagnostic.RegisterBuiltinCodes()
	assert.NotNil(t, diagnostic.Lookup(codeArchiveUnreachable), "diagnostic code %q is not registered", codeArchiveUnreachable)
	assert.NotNil(t, diagnostic.Lookup(codeArchiveRedirected), "diagnostic code %q is not registered", codeArchiveRedirected)
	assert.Contains(t, found.Codes, codeArchiveRedirected, "the check must declare the redirect code it emits")
}

// TestDoctorArchiveDestinations_InvalidLocation verifies invalid archive
// entries emit doctor-archive-invalid without being probed while valid HTTP(S)
// siblings are still probed.
//
// VALIDATES: AC-3, AC-4 -- remote plain http://, URL userinfo, and malformed
// timeout entries each emit doctor-archive-invalid with redacted cause and
// zero probes for the invalid entry, while healthy siblings before and after
// them are still probed.
// PREVENTS: One invalid archive entry suppressing doctor reachability checks
// for healthy sibling destinations or leaking credentials into findings.
func TestDoctorArchiveDestinations_InvalidLocation(t *testing.T) {
	t.Run("remote http alone runs zero probes", func(t *testing.T) {
		asked := withDestinationProbe(t, nil)

		diags := checkArchiveDestinations(diagnostic.DoctorCheckContext{
			Tree: archiveTree("clear-remote", "http://archive.example.com/configs"),
		})
		require.Len(t, diags, 1)
		assert.Equal(t, codeArchiveInvalid, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
		assert.Contains(t, diags[0].Message, "clear-remote")
		assert.Contains(t, diags[0].Message, "https://")
		assert.Empty(t, *asked, "invalid destination must not be probed")
	})

	t.Run("invalid entry between valid siblings keeps probing siblings", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			location string
			timeout  string
			secret   string
			wantText string
		}{
			{"userinfo location", "https://admin:s3cret99@archive.example.com/bad", "", "s3cret99", redact.Placeholder},
			{"remote http location", "http://archive.example.com/bad", "", "", "https://"},
			{"malformed timeout", "https://archive.example.com/bad-timeout", "5 minutes", "", "5 minutes"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				asked := withDestinationProbe(t, nil)

				tree := config.NewTree()
				sys := tree.GetOrCreateContainer("system")

				first := config.NewTree()
				first.Set("location", "https://first.example.invalid/configs")
				first.Set("source-address", "auto")
				sys.AddListEntry("archive", "first-valid", first)

				broken := config.NewTree()
				broken.Set("location", tc.location)
				broken.Set("source-address", "auto")
				if tc.timeout != "" {
					broken.Set("timeout", tc.timeout)
				}
				sys.AddListEntry("archive", "middle-broken", broken)

				second := config.NewTree()
				second.Set("location", "https://second.example.invalid/configs")
				second.Set("source-address", "auto")
				sys.AddListEntry("archive", "second-valid", second)

				diags := checkArchiveDestinations(diagnostic.DoctorCheckContext{Tree: tree})
				require.Len(t, diags, 1)
				assert.Equal(t, codeArchiveInvalid, diags[0].Code)
				assert.Contains(t, diags[0].Message, "middle-broken")
				assert.Contains(t, diags[0].Message, tc.wantText)
				if tc.secret != "" {
					assert.NotContains(t, diags[0].Message, tc.secret)
				}
				assert.Equal(t, []string{
					"https://first.example.invalid/configs",
					"https://second.example.invalid/configs",
				}, *asked, "both valid siblings must be probed and the invalid entry skipped")
			})
		}
	})
}

// TestArchiveRedirectTargetRedacted verifies doctor redirect findings and fixes
// strip both password and bare-token userinfo from server-supplied redirect
// targets.
//
// VALIDATES: core redact.URL removes all userinfo from redirect Location
// headers before doctor constructs its message or fix command.
// PREVENTS: Redirect Location credentials leaking into doctor findings or fixes.
func TestArchiveRedirectTargetRedacted(t *testing.T) {
	tests := []struct {
		name     string
		location string
		leaks    []string
	}{
		{"user and password", "https://alice:topsecret@target.example.com/configs", []string{"alice", "topsecret"}},
		{"bare secret", "https://baresecret@target.example.com/configs", []string{"baresecret"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var sawAuth atomic.Bool
			origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "" {
					sawAuth.Store(true)
				}
				w.Header().Set("Location", tt.location)
				w.WriteHeader(http.StatusPermanentRedirect)
			}))
			defer origin.Close()

			tree := archiveTree("remote-backup", origin.URL+"/configs")
			tree.GetContainer("system").GetList("archive")["remote-backup"].Set("username", "ops")
			tree.GetContainer("system").GetList("archive")["remote-backup"].Set("password", "localpass")

			diags := checkArchiveDestinations(diagnostic.DoctorCheckContext{Tree: tree})
			require.Len(t, diags, 1)
			assert.Equal(t, codeArchiveRedirected, diags[0].Code)
			assert.False(t, sawAuth.Load(), "passive HEAD probe must omit Authorization")

			wantRedacted := "https://" + redact.Placeholder + "@target.example.com/configs"
			assert.Contains(t, diags[0].Message, wantRedacted)
			assert.Equal(t, "set system archive remote-backup location "+wantRedacted, diags[0].Fix)
			for _, leak := range tt.leaks {
				assert.NotContains(t, diags[0].Message, leak)
				assert.NotContains(t, diags[0].Fix, leak)
				assert.NotContains(t, diags[0].Path, leak)
			}
		})
	}
}

// TestDoctorProbeSource proves AC-33 for config archive: HTTP(S) destinations
// lacking a usable source-address emit doctor-service-not-started without
// probing, while a configured loopback source IP binds the probe socket.
//
// VALIDATES: AC-33 -- checkArchiveDestinations skips missing/unspecified
// sources with no probe and binds 127.0.0.2 on live HEAD probes.
// PREVENTS: doctor archive probes falling back to OS-chosen source addresses or
// misreporting missing-source archives as unreachable.
func TestDoctorProbeSource(t *testing.T) {
	t.Run("missing and unspecified skip probe", func(t *testing.T) {
		var calls atomic.Int32
		prev := archiveHTTPHead
		archiveHTTPHead = func(string, network.SourceAddress, time.Duration) error {
			calls.Add(1)
			return nil
		}
		t.Cleanup(func() { archiveHTTPHead = prev })

		for _, rawSrc := range []string{"", "0.0.0.0"} {
			tree := config.NewTree()
			block := config.NewTree()
			block.Set("location", "https://archive.example.invalid/configs")
			if rawSrc != "" {
				block.Set("source-address", rawSrc)
			}
			tree.GetOrCreateContainer("system").AddListEntry("archive", "offsite", block)

			diags := checkArchiveDestinations(diagnostic.DoctorCheckContext{Tree: tree})
			require.Len(t, diags, 1)
			assert.Equal(t, codeDoctorServiceNotStarted, diags[0].Code)
			assert.Contains(t, diags[0].Fix, "set system archive offsite source-address auto")
		}
		assert.Zero(t, calls.Load())
	})

	t.Run("probe binds configured source", func(t *testing.T) {
		var seen atomic.Value
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen.Store(r.RemoteAddr)
			w.WriteHeader(http.StatusOK)
		}))
		t.Cleanup(srv.Close)

		tree := config.NewTree()
		block := config.NewTree()
		block.Set("location", srv.URL+"/configs")
		block.Set("source-address", "127.0.0.2")
		tree.GetOrCreateContainer("system").AddListEntry("archive", "offsite", block)

		diags := checkArchiveDestinations(diagnostic.DoctorCheckContext{Tree: tree})
		assert.Empty(t, diags)
		remote, _ := seen.Load().(string)
		assert.Contains(t, remote, "127.0.0.2:")
	})
}

// TestDoctorArchiveDestinations_NoDNSServerNotChecked verifies AC-17: when an
// archive URL names a host and Ze has no usable DNS server, checkArchiveDestinations
// reports "not checked, no DNS server in the configuration" (or the sourceless
// server cause) rather than reporting the destination as unreachable.
//
// VALIDATES: AC-17 -- offline archive probe reports "not checked, ..." instead
// of "unreachable" when DNS resolution refuses due to no usable DNS server.
// PREVENTS: offline ze doctor falsely reporting archive targets as unreachable
// when no DNS server is configured or configured servers state no source-address.
func TestDoctorArchiveDestinations_NoDNSServerNotChecked(t *testing.T) {
	t.Cleanup(network.SetHostsFilePath(filepath.Join(t.TempDir(), "no-hosts")))
	t.Cleanup(network.EnforceNoResolvConf())

	t.Run("no dns server configured", func(t *testing.T) {
		t.Cleanup(network.RegisterDNSClient(nil))
		t.Cleanup(network.RegisterNoServerRefusal(nil))

		diags := checkArchiveDestinations(diagnostic.DoctorCheckContext{
			Tree: archiveTree("offsite", "https://archive.ze-unit.invalid/configs"),
		})
		require.Len(t, diags, 1)
		assert.Equal(t, codeArchiveUnreachable, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
		assert.Contains(t, diags[0].Message, "not checked, no DNS server in the configuration")
		assert.NotContains(t, diags[0].Message, "unreachable")
		assert.Equal(t, "set system name-server 192.0.2.53 source-address auto", diags[0].Fix)
	})

	t.Run("sourceless configured name server", func(t *testing.T) {
		t.Cleanup(network.RegisterDNSClient(nil))
		t.Cleanup(network.RegisterNoServerRefusal(func(target string) *opererr.Error {
			return network.NoServerError(target, network.NoServerSpec{
				Reason:                network.NoServerConfiguredSourceless,
				FirstSourcelessServer: "198.51.100.53",
			})
		}))

		diags := checkArchiveDestinations(diagnostic.DoctorCheckContext{
			Tree: archiveTree("offsite", "https://archive.ze-unit.invalid/configs"),
		})
		require.Len(t, diags, 1)
		assert.Equal(t, codeArchiveUnreachable, diags[0].Code)
		assert.Contains(t, diags[0].Message, "not checked, system name-server 198.51.100.53 states no source-address")
		assert.NotContains(t, diags[0].Message, "unreachable")
		assert.Equal(t, "set system name-server 198.51.100.53 source-address auto", diags[0].Fix)
	})
}
