// Design: docs/architecture/resolve.md -- offline ze doctor DNS client registration and AC-17
// Related: offline_dns.go -- installOfflineDoctorDNS
// Related: doctor.go -- runChecksWithDaemon

package doctor

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	mdns "github.com/miekg/dns"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	resolvecli "github.com/ze-software/ze/internal/component/resolve/cli"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
)

func startOfflineDoctorTestDNS(t *testing.T, answerIP string) (addr string, hits *atomic.Int64) {
	t.Helper()
	pc, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = pc.Close() })

	var count atomic.Int64
	mux := mdns.NewServeMux()
	mux.HandleFunc(".", func(w mdns.ResponseWriter, r *mdns.Msg) {
		count.Add(1)
		resp := new(mdns.Msg)
		resp.SetReply(r)
		for _, q := range r.Question {
			if q.Qtype == mdns.TypeA && strings.EqualFold(q.Name, "archive.ze-unit.invalid.") {
				rr, rrErr := mdns.NewRR(fmt.Sprintf("%s 60 IN A %s", q.Name, answerIP))
				if rrErr == nil {
					resp.Answer = append(resp.Answer, rr)
				}
			}
		}
		_ = w.WriteMsg(resp)
	})

	started := make(chan struct{})
	srv := &mdns.Server{
		PacketConn:        pc,
		Handler:           mux,
		NotifyStartedFunc: func() { close(started) },
	}
	go func() { _ = srv.ActivateAndServe() }()
	<-started
	t.Cleanup(func() { _ = srv.Shutdown() })

	return pc.LocalAddr().String(), &count
}

func startOfflineDoctorTestArchiveTLS(t *testing.T) (port string, connHits *atomic.Int64) {
	t.Helper()
	var count atomic.Int64
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			count.Add(1)
		}
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)

	_, p, err := net.SplitHostPort(srv.Listener.Addr().String())
	require.NoError(t, err)
	return p, &count
}

func findDoctorDiagsByCode(diags []diagnostic.Diagnostic, code string) []diagnostic.Diagnostic {
	var matched []diagnostic.Diagnostic
	for i := range diags {
		if diags[i].Code == code {
			matched = append(matched, diags[i])
		}
	}
	return matched
}

func unsetEnvForTest(t *testing.T, key string) {
	t.Helper()
	t.Setenv(key, "")
	require.NoError(t, os.Unsetenv(key))
}

func isolateOfflineDoctorDNSEnv(t *testing.T) {
	t.Helper()
	t.Cleanup(env.ClearCLI)
	t.Cleanup(env.ResetCache)
	t.Cleanup(network.SetHostsFilePath(filepath.Join(t.TempDir(), "no-hosts")))
	t.Cleanup(network.EnforceNoResolvConf())
	t.Cleanup(network.RegisterDNSClient(nil))
	t.Cleanup(network.RegisterNoServerRefusal(nil))
	t.Setenv("ze.config.dir", t.TempDir())
	unsetEnvForTest(t, "ze.config.file")
	unsetEnvForTest(t, "ze.system.name-server")
	unsetEnvForTest(t, "ZE_SYSTEM_NAME_SERVER")
	t.Setenv(diagnostic.DoctorProbeTimeoutEnv, "2s")
	env.ClearCLI()
	env.ResetCache()
}

// TestOfflineDoctorDNSResolutionAndNotChecked proves AC-17 for offline
// `ze doctor` (`runChecks`):
//   - With no DNS server configured, archive URL hostname probes report
//     "location not checked, no DNS server in the configuration" without
//     touching /etc/resolv.conf.
//   - With a configured system name-server lacking source-address, archive URL
//     probes report "location not checked, system name-server <ip> states no
//     source-address".
//   - With --system-name-server (CLI) or ze.system.name-server (env), offline
//     `ze doctor` resolves the archive URL hostname through that DNS server,
//     dials the resolved target, and restores the prior process DNS client on
//     return.
//   - With a usable system name-server in the checked configuration tree,
//     installOfflineDoctorDNS selects it directly from the checked tree and
//     cleans up on return.
//
// VALIDATES: AC-17 -- offline ze doctor wires CLI > env > checked-config DNS
// resolution and reports "not checked, ..." when no usable DNS server exists.
// PREVENTS: offline ze doctor leaving network.CurrentDNSClient() nil even when
// --system-name-server or system name-server is configured, or leaking the
// temporary DNS client after runChecks returns.
func TestOfflineDoctorDNSResolutionAndNotChecked(t *testing.T) {
	dnsAddr, dnsHits := startOfflineDoctorTestDNS(t, "127.0.0.1")
	tlsPort, connHits := startOfflineDoctorTestArchiveTLS(t)
	archiveURL := fmt.Sprintf("https://archive.ze-unit.invalid:%s/configs", tlsPort)

	writeCfg := func(t *testing.T, body string) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), "ze.conf")
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
		return p
	}

	t.Run("no_dns_server_reports_not_checked", func(t *testing.T) {
		isolateOfflineDoctorDNSEnv(t)
		dnsHits.Store(0)
		connHits.Store(0)

		cfgPath := writeCfg(t, fmt.Sprintf(`system {
    archive offsite {
        location "%s";
        source-address auto;
    }
}
`, archiveURL))

		diags, _ := runChecks(cfgPath)
		archDiags := findDoctorDiagsByCode(diags, "doctor-archive-unreachable")
		require.Len(t, archDiags, 1)
		assert.Contains(t, archDiags[0].Message, "location not checked, no DNS server in the configuration")
		assert.Equal(t, "set system name-server 192.0.2.53 source-address auto", archDiags[0].Fix)
		assert.Zero(t, dnsHits.Load())
		assert.Zero(t, connHits.Load())
		assert.Nil(t, network.CurrentDNSClient())
	})

	t.Run("sourceless_configured_name_server_reports_not_checked_sourceless", func(t *testing.T) {
		isolateOfflineDoctorDNSEnv(t)
		dnsHits.Store(0)
		connHits.Store(0)

		cfgBody := fmt.Sprintf(`system {
    name-server 198.51.100.53 {
    }
    archive offsite {
        location "%s";
        source-address auto;
    }
}
`, archiveURL)
		cfgPath := writeCfg(t, cfgBody)

		// Full runChecks rejects sourceless system name-server at config load
		// time with the exact source-address fix before post-config probes run.
		diags, _ := runChecks(cfgPath)
		parseDiags := findDoctorDiagsByCode(diags, doctorConfigParse)
		require.Len(t, parseDiags, 1)
		assert.Contains(t, parseDiags[0].Message, "system name-server 198.51.100.53")
		assert.Equal(t, "set system name-server 198.51.100.53 source-address auto", parseDiags[0].Fix)
		assert.Zero(t, dnsHits.Load())
		assert.Zero(t, connHits.Load())

		// On a pre-upgrade parsed tree, installOfflineDoctorDNS registers no
		// DNS client and classifies lookups as sourceless "not checked, ...".
		tree, err := config.ParseTreeForValidation(cfgBody)
		require.NoError(t, err)
		restore := installOfflineDoctorDNS(tree, nil)
		defer restore()

		assert.Nil(t, network.CurrentDNSClient())
		_, lookupErr := network.LookupHost(t.Context(), "archive.ze-unit.invalid")
		require.Error(t, lookupErr)
		reason, fix, ok := diagnostic.DoctorNoDNSServerReason(lookupErr)
		require.True(t, ok)
		assert.Equal(t, "not checked, system name-server 198.51.100.53 states no source-address", reason)
		assert.Equal(t, "set system name-server 198.51.100.53 source-address auto", fix)
		assert.Zero(t, dnsHits.Load())
		assert.Zero(t, connHits.Load())
	})

	t.Run("cli_system_name_server_resolves_archive_url_and_restores_client", func(t *testing.T) {
		isolateOfflineDoctorDNSEnv(t)
		dnsHits.Store(0)
		connHits.Store(0)
		env.SetCLI("ze.system.name-server", dnsAddr+" source-address auto")

		cfgPath := writeCfg(t, fmt.Sprintf(`system {
    archive offsite {
        location "%s";
        source-address auto;
    }
}
`, archiveURL))

		diags, _ := runChecks(cfgPath)
		assert.Positive(t, dnsHits.Load(), "offline ze doctor must query --system-name-server")
		assert.Positive(t, connHits.Load(), "offline ze doctor must dial the resolved archive address")
		archDiags := findDoctorDiagsByCode(diags, "doctor-archive-unreachable")
		for i := range archDiags {
			assert.NotContains(t, archDiags[i].Message, "not checked")
		}
		assert.Nil(t, network.CurrentDNSClient(), "offline ze doctor must restore DNS client on return")
	})

	t.Run("env_system_name_server_resolves_archive_url_and_restores_client", func(t *testing.T) {
		isolateOfflineDoctorDNSEnv(t)
		dnsHits.Store(0)
		connHits.Store(0)
		t.Setenv("ze.system.name-server", dnsAddr+" source-address auto")
		env.ResetCache()

		cfgPath := writeCfg(t, fmt.Sprintf(`system {
    archive offsite {
        location "%s";
        source-address auto;
    }
}
`, archiveURL))

		diags, _ := runChecks(cfgPath)
		assert.Positive(t, dnsHits.Load(), "offline ze doctor must query ze.system.name-server")
		assert.Positive(t, connHits.Load(), "offline ze doctor must dial the resolved archive address")
		archDiags := findDoctorDiagsByCode(diags, "doctor-archive-unreachable")
		for i := range archDiags {
			assert.NotContains(t, archDiags[i].Message, "not checked")
		}
		assert.Nil(t, network.CurrentDNSClient(), "offline ze doctor must restore DNS client on return")
	})

	t.Run("checked_config_usable_name_server_installs_and_restores_client", func(t *testing.T) {
		isolateOfflineDoctorDNSEnv(t)

		tree, err := config.ParseTreeForValidation(`system {
    name-server 198.51.100.53 {
        source-address auto;
    }
}
`)
		require.NoError(t, err)

		res, err := resolvecli.ResolveOfflineNameServers(resolvecli.OfflineDNSOptions{
			ConfigTree: tree,
		})
		require.NoError(t, err)
		assert.Equal(t, "config", res.Source)
		require.Len(t, res.Servers, 1)
		assert.Equal(t, "198.51.100.53", res.Servers[0].Address)
		assert.Equal(t, network.SourceAddressAuto(), res.Servers[0].Source)

		restore := installOfflineDoctorDNS(tree, nil)
		assert.NotNil(t, network.CurrentDNSClient())
		restore()
		assert.Nil(t, network.CurrentDNSClient())
	})
}
