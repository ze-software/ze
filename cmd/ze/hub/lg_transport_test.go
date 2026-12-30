// Design: docs/architecture/pki/tls-listeners.md -- each looking-glass entry chooses HTTPS or HTTP

package hub

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	zepki "github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/selfcert"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// lgEntriesTree builds a config whose looking-glass block holds the given
// server entries, keyed by entry name, and the given block leaves.
func lgEntriesTree(block, servers map[string]any) *zeconfig.Tree {
	lg := map[string]any{"server": servers}
	maps.Copy(lg, block)
	return treeFromMap(map[string]any{"environment": map[string]any{"looking-glass": lg}})
}

// lgListenerTLSByAddr indexes listeners by address. The list order of a tree
// built from a map is not fixed, so the tests compare by address.
func lgListenerTLSByAddr(listeners []lgListener) map[string]zeconfig.LGServerTLS {
	out := make(map[string]zeconfig.LGServerTLS, len(listeners))
	for _, listener := range listeners {
		out[listener.addr] = listener.tls
	}
	return out
}

func TestPlanLGTransports(t *testing.T) {
	// VALIDATES: the one rule that gives each looking-glass entry its protocol,
	// for every tls state against every certificate source: `tls false` is
	// HTTP; any other entry is HTTPS when a named certificate or the store
	// can supply one; with neither, an unset leaf is HTTP and reported, and a
	// written `tls true` is refused.
	// PREVENTS: one entry's leaf deciding another's protocol, a demanded TLS
	// approximated by HTTP, and a default that takes down a looking glass on a
	// daemon with no store.
	const (
		public = "0.0.0.0:80"
		secure = "0.0.0.0:8443"
	)
	off := lgListener{addr: public, tls: zeconfig.LGServerTLSOff}
	inherited := lgListener{addr: secure, tls: zeconfig.LGServerTLSInherited}
	required := lgListener{addr: secure, tls: zeconfig.LGServerTLSRequired}

	cases := []struct {
		name       string
		listeners  []lgListener
		certName   string
		hasStore   bool
		want       map[string]bool
		downgraded []string
	}{
		{"HTTP and demanded HTTPS on a named certificate, no store", []lgListener{off, required}, "lan", false,
			map[string]bool{public: false, secure: true}, nil},
		{"HTTP and demanded HTTPS on the store", []lgListener{off, required}, "", true,
			map[string]bool{public: false, secure: true}, nil},
		{"unset leaf with a store serves HTTPS", []lgListener{inherited}, "", true,
			map[string]bool{secure: true}, nil},
		{"unset leaf with a named certificate serves HTTPS", []lgListener{inherited}, "lan", false,
			map[string]bool{secure: true}, nil},
		{"unset leaf with nothing to present serves HTTP and is reported", []lgListener{off, inherited}, "", false,
			map[string]bool{public: false, secure: false}, []string{secure}},
		{"tls false stays HTTP whatever can be presented", []lgListener{off}, "lan", true,
			map[string]bool{public: false}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := planLGTransports(zeconfig.LGAuthModeOpen, tc.listeners, tc.certName, nil, tc.hasStore)
			require.NoError(t, err)
			require.Equal(t, tc.want, plan.tlsByAddr())
			require.Equal(t, tc.downgraded, plan.downgraded)
			require.Len(t, plan.bindings, len(tc.listeners), "every listener gets a binding, in order")
			for i, listener := range tc.listeners {
				require.Equal(t, listener.addr, plan.bindings[i].addr)
			}
		})
	}

	t.Run("a written tls true with nothing to present is refused", func(t *testing.T) {
		plan, err := planLGTransports(zeconfig.LGAuthModeOpen, []lgListener{off, required}, "", nil, false)
		require.Error(t, err)
		require.Empty(t, plan.bindings, "a refused config yields no plan")
		for _, want := range []string{secure, "looking glass", "tls true", "self-signed", "ze init", "tls false", "certificate"} {
			require.Contains(t, err.Error(), want, "the refusal says what, why and the fix")
		}
		require.NotContains(t, err.Error(), public, "the refusal names the entry that cannot be served, not its sibling")
	})
}

func TestResolveLGListeners(t *testing.T) {
	// VALIDATES: the listeners a config describes carry the tls leaf of their
	// own server entry, and an address with no entry (ze.looking-glass.listen)
	// takes the leaf's default.
	// PREVENTS: an environment variable or a block-wide setting choosing the
	// protocol of an entry, which the owner ruling removed.
	servers := map[string]any{
		"public": map[string]any{"ip": "127.0.0.1", "port": "3080", "tls": "false"},
		"secure": map[string]any{"ip": "127.0.0.1", "port": "3443"},
		"strict": map[string]any{"ip": "127.0.0.1", "port": "3444", "tls": "true"},
	}

	t.Run("an enabled block yields each entry with its own leaf", func(t *testing.T) {
		listeners, err := resolveLGListeners(lgEntriesTree(map[string]any{"enabled": "true"}, servers))
		require.NoError(t, err)
		require.Equal(t, map[string]zeconfig.LGServerTLS{
			"127.0.0.1:3080": zeconfig.LGServerTLSOff,
			"127.0.0.1:3443": zeconfig.LGServerTLSInherited,
			"127.0.0.1:3444": zeconfig.LGServerTLSRequired,
		}, lgListenerTLSByAddr(listeners))
	})

	t.Run("a block that does not say enabled starts nothing", func(t *testing.T) {
		listeners, err := resolveLGListeners(lgEntriesTree(nil, servers))
		require.NoError(t, err)
		require.Empty(t, listeners)

		listeners, err = resolveLGListeners(nil)
		require.NoError(t, err)
		require.Empty(t, listeners)
	})

	t.Run("ze.looking-glass.enabled starts the entries of a dormant block", func(t *testing.T) {
		require.NoError(t, env.Set("ze.looking-glass.enabled", "true"))
		t.Cleanup(func() { _ = env.Set("ze.looking-glass.enabled", "") })

		listeners, err := resolveLGListeners(lgEntriesTree(nil, servers))
		require.NoError(t, err)
		require.Equal(t, zeconfig.LGServerTLSOff, lgListenerTLSByAddr(listeners)["127.0.0.1:3080"],
			"an env-started looking glass still serves HTTP where the entry says tls false")

		listeners, err = resolveLGListeners(nil)
		require.NoError(t, err)
		wantDefault, epErr := vrfnet.NewEndpoint(networkinstance.DefaultScope(), lgDefaultListen)
		require.NoError(t, epErr)
		require.Equal(t, []lgListener{{addr: lgDefaultListen, endpoint: wantDefault, tls: zeconfig.LGServerTLSInherited}}, listeners,
			"with no block the default endpoint takes the default protocol")
	})

	t.Run("ze.looking-glass.listen addresses take the default protocol", func(t *testing.T) {
		require.NoError(t, env.Set("ze.looking-glass.listen", "127.0.0.1:3080"))
		t.Cleanup(func() { _ = env.Set("ze.looking-glass.listen", "") })

		listeners, err := resolveLGListeners(lgEntriesTree(map[string]any{"enabled": "true"}, servers))
		require.NoError(t, err)
		wantEnv, epErr := vrfnet.NewEndpoint(networkinstance.DefaultScope(), "127.0.0.1:3080")
		require.NoError(t, epErr)
		require.Equal(t, []lgListener{{addr: "127.0.0.1:3080", endpoint: wantEnv, tls: zeconfig.LGServerTLSInherited}}, listeners,
			"an address from the environment has no server entry, so no tls leaf")
	})
}

func TestLGListenerConfigKeepsAuthModeUnset(t *testing.T) {
	// VALIDATES: a looking glass started by ze.looking-glass.enabled whose
	// auth-mode nobody wrote keeps an empty mode, which the start refuses, with
	// no block and with a block that leaves the leaf out; and the environment
	// outranks the block for the mode, the secret and the certificate.
	// PREVENTS: a default of `open` filled in here, which serves a looking glass
	// to everybody because the operator forgot one leaf.
	set := func(key, value string) {
		require.NoError(t, env.Set(key, value))
		t.Cleanup(func() { _ = env.Set(key, "") })
	}
	server := map[string]any{"main": map[string]any{"ip": "127.0.0.1", "port": "3443"}}
	set("ze.looking-glass.enabled", "true")

	for name, tree := range map[string]*zeconfig.Tree{
		"no block":                nil,
		"a block with no setting": lgEntriesTree(nil, server),
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := lgListenerConfigFrom(tree)
			require.NoError(t, err)
			require.NotEmpty(t, cfg.listeners, "precondition: the environment starts the looking glass")
			require.Empty(t, cfg.authMode)
			require.Len(t, zeconfig.LGListenConfig{AuthMode: cfg.authMode}.ModeRefusals(), 1,
				"the start gate (runYANGConfig) refuses the mode as it is answered here")
		})
	}

	set("ze.looking-glass.auth-mode", zeconfig.LGAuthModeSecret)
	set("ze.looking-glass.secret", "from-env")
	set("ze.looking-glass.certificate", "env-cert")
	cfg, err := lgListenerConfigFrom(lgEntriesTree(map[string]any{
		"enabled": "true", "auth-mode": zeconfig.LGAuthModeUser, "certificate": "block-cert",
	}, server))
	require.NoError(t, err)
	require.Equal(t, zeconfig.LGAuthModeSecret, cfg.authMode)
	require.Equal(t, "from-env", cfg.secret)
	require.Equal(t, "env-cert", cfg.certName)
}

func TestUpdateLGTransportAppliesThePlan(t *testing.T) {
	// VALIDATES: a reload hands the running looking glass the protocol of each
	// described listener and, only when one presents a certificate, the
	// certificate; and refuses, before installing anything, the config a start
	// refuses.
	// PREVENTS: a certificate installed for a looking glass that serves none, a
	// reload that fails over the self-signed pair of an entry that left tls
	// unset, and a `tls true` entry quietly served over HTTP.
	loadTwoCertStore(t)
	const other = "127.0.0.1:3080"

	t.Run("no name, no store, unset leaf: HTTP, with a warning", func(t *testing.T) {
		var logged strings.Builder
		fake := &fakeTLSUpdatable{}
		lm := &listenerMigrator{logger: slog.New(slog.NewTextHandler(&logged, nil))}
		lm.setLGTransport(fake)

		cfg := lgListenerConfig{authMode: zeconfig.LGAuthModeOpen, listeners: []lgListener{{addr: fakeListenAddr, tls: zeconfig.LGServerTLSInherited}}}
		require.NoError(t, lm.checkLGTransport(cfg))
		require.NoError(t, lm.updateLGTransport(cfg))
		require.Zero(t, fake.calls, "a looking glass with no TLS listener is handed no certificate")
		require.Equal(t, map[string]bool{fakeListenAddr: false}, fake.requestedTLS)
		for _, want := range []string{"plain HTTP", fakeListenAddr, "ze init", "tls false"} {
			require.Contains(t, logged.String(), want, "the downgrade is reported with its fix")
		}
	})

	t.Run("no name, no store, written tls true: refused", func(t *testing.T) {
		fake := &fakeTLSUpdatable{}
		lm := &listenerMigrator{}
		lm.setLGTransport(fake)

		cfg := lgListenerConfig{authMode: zeconfig.LGAuthModeOpen, listeners: []lgListener{{addr: fakeListenAddr, tls: zeconfig.LGServerTLSRequired}}}
		checkErr := lm.checkLGTransport(cfg)
		require.Error(t, checkErr, "the reload gate refuses before anything is applied")
		err := lm.updateLGTransport(cfg)
		require.Error(t, err)
		require.Equal(t, checkErr.Error(), err.Error())
		require.Contains(t, err.Error(), "ze init")
		require.Zero(t, fake.calls)
		require.Nil(t, fake.requestedTLS, "a refused config changes no listener")
	})

	t.Run("HTTP and HTTPS entries on a named certificate", func(t *testing.T) {
		fake := &fakeTLSUpdatable{}
		lm := &listenerMigrator{}
		lm.setLGTransport(fake)

		require.NoError(t, lm.updateLGTransport(lgListenerConfig{
			authMode: zeconfig.LGAuthModeOpen,
			listeners: []lgListener{
				{addr: other, tls: zeconfig.LGServerTLSOff},
				{addr: fakeListenAddr, tls: zeconfig.LGServerTLSInherited},
			},
			certName: "lg-cert",
		}))
		require.Equal(t, 1, fake.calls)
		require.Equal(t, "lg leaf", installedLeafCN(t, fake))
		require.Equal(t, map[string]bool{other: false, fakeListenAddr: true}, fake.requestedTLS)
	})

	t.Run("every entry on HTTP installs no certificate", func(t *testing.T) {
		fake := &fakeTLSUpdatable{}
		lm := &listenerMigrator{}
		lm.setLGTransport(fake)

		require.NoError(t, lm.updateLGTransport(lgListenerConfig{
			authMode:  zeconfig.LGAuthModeOpen,
			listeners: []lgListener{{addr: fakeListenAddr, tls: zeconfig.LGServerTLSOff}},
			certName:  "typo-cert",
		}))
		require.Zero(t, fake.calls, "a name no listener presents is not resolved")
		require.Equal(t, map[string]bool{fakeListenAddr: false}, fake.requestedTLS)
	})

	t.Run("a config that describes no listener leaves an HTTP looking glass alone", func(t *testing.T) {
		fake := &fakeTLSUpdatable{listenerTLS: map[string]bool{fakeListenAddr: false}}
		lm := &listenerMigrator{}
		lm.setLGTransport(fake)

		require.NoError(t, lm.updateLGTransport(lgListenerConfig{authMode: zeconfig.LGAuthModeOpen, certName: "lg-cert"}))
		require.Zero(t, fake.calls, "no running listener presents a certificate")
		require.Empty(t, fake.requestedTLS, "the running listeners keep their protocol")
	})
}

// bindRecordingLG stands for the running looking glass through a whole reload:
// it is the listener mover (Reconfigurable) and the protocol seam
// (lgTransportUpdatable) at once, as lg.LGServer is, and it keeps the part of
// that server's contract the reload order depends on. UpdateListenerTLS records
// the protocol of an address, bound or not. Reconfigure binds each address it
// adds with the protocol recorded for it at that moment, which boundTLS keeps,
// and an address it binds with no record goes to boundUnrecorded.
type bindRecordingLG struct {
	addrs           []string
	recorded        map[string]bool
	boundTLS        map[string]bool
	boundUnrecorded []string
}

func (f *bindRecordingLG) Addresses() endpointList { return defaultEndpoints(f.addrs) }

func (f *bindRecordingLG) Reconfigure(_ context.Context, endpoints endpointList) error {
	newAddrs := endpointTexts(endpoints)
	for _, addr := range newAddrs {
		if slices.Contains(f.addrs, addr) {
			continue
		}
		serveTLS, recorded := f.recorded[addr]
		if !recorded {
			f.boundUnrecorded = append(f.boundUnrecorded, addr)
			continue
		}
		f.boundTLS[addr] = serveTLS
	}
	f.addrs = slices.Clone(newAddrs)
	return nil
}

func (f *bindRecordingLG) ListenerTLS() map[string]bool {
	out := make(map[string]bool, len(f.addrs))
	for _, addr := range f.addrs {
		out[addr] = f.recorded[addr]
	}
	return out
}

func (f *bindRecordingLG) UpdateListenerTLS(tlsByAddr map[string]bool) error {
	maps.Copy(f.recorded, tlsByAddr)
	return nil
}

func (f *bindRecordingLG) UpdateTLSCertificate([]byte, []byte) error { return nil }

func (f *bindRecordingLG) selfSignedSource() (certStore selfcert.CertStore, listenAddr string) {
	return nil, fakeListenAddr
}

func TestReloadBindsAnAddedHTTPEntryOnHTTP(t *testing.T) {
	// VALIDATES: a reload that adds a `tls false` server entry to a running
	// looking glass has the new listener bound on plain HTTP: the protocol the
	// reloaded config gives the address is recorded before the listeners move,
	// so the first connection the new socket accepts is answered in the clear.
	// PREVENTS: the reload order that moved the listeners first and named their
	// protocols after, which bound the new address with no protocol of its own.
	// The looking glass served TLS there until the reload named it HTTP, so the
	// new HTTP endpoint answered TLS for a moment.
	resetAAABundleForTest(t)
	t.Cleanup(func() { _ = zepki.Load(nil) })
	require.NoError(t, zepki.Load(nil))

	const public = "127.0.0.1:3080"
	tree := map[string]any{"environment": map[string]any{"looking-glass": map[string]any{
		"enabled":   "true",
		"auth-mode": "open",
		"server": map[string]any{
			"secure": map[string]any{"ip": "127.0.0.1", "port": "3443"},
			"public": map[string]any{"ip": "127.0.0.1", "port": "3080", "tls": "false"},
		},
	}}}
	srv, cp := reloadDriver(t, tree)

	running := &bindRecordingLG{
		addrs:    []string{fakeListenAddr},
		recorded: map[string]bool{fakeListenAddr: true},
		boundTLS: map[string]bool{},
	}
	lm := newListenerMigrator()
	lm.setLG(running)
	lm.setLGTransport(running)
	load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
		return tree, treeFromMap(tree), nil, nil
	}

	require.NoError(t, runReload(srv, cp, load, lm))
	require.Empty(t, running.boundUnrecorded,
		"an address the reload adds must have its protocol recorded before it is bound")
	require.Equal(t, map[string]bool{public: false}, running.boundTLS,
		"the added `tls false` entry must be bound on plain HTTP")
	require.Equal(t, []string{public, fakeListenAddr}, slices.Sorted(slices.Values(running.addrs)),
		"the reload moves the looking glass onto both entries")
}

// VALIDATES: AC-21 / D-5 -- PlanLGEndpoints refuses non-loopback plaintext
// (explicit tls false and inherited no-store fallback) in secret and user modes
// with config-lg-invalid naming the address, permits loopback plaintext in all
// modes, keeps named-cert failure fatal without self-signed or HTTP fallback,
// preserves open-mode behavior, and reportLGServerDown logs the refusal's own
// diagnostic code rather than hardcoding doctor-lg-tls-unservable.
// PREVENTS: credentials crossing the wire in plaintext on non-loopback LG
// endpoints, or AC-21 refusals being mislogged under certificate codes.
func TestPlanLGEndpointsRefusesPlaintextInCredentialMode(t *testing.T) {
	const (
		lo4  = "127.0.0.1:8443"
		lo6  = "[::1]:8443"
		any4 = "0.0.0.0:8443"
		any6 = "[::]:8443"
		wan4 = "192.0.2.1:8443"
	)

	mustDefaultBinding := func(addr string, tls bool) lgBinding {
		t.Helper()
		ep, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), addr)
		require.NoError(t, err)
		return lgBinding{addr: addr, endpoint: ep, tls: tls}
	}

	for _, mode := range []string{zeconfig.LGAuthModeSecret, zeconfig.LGAuthModeUser} {
		t.Run(mode+"/explicit tls false off loopback refused while loopback serves", func(t *testing.T) {
			listeners := []lgListener{
				{addr: lo4, tls: zeconfig.LGServerTLSOff},
				{addr: lo6, tls: zeconfig.LGServerTLSOff},
				{addr: any4, tls: zeconfig.LGServerTLSOff},
				{addr: any6, tls: zeconfig.LGServerTLSOff},
				{addr: wan4, tls: zeconfig.LGServerTLSOff},
			}
			plan := planLGEndpoints(mode, listeners, "", nil, true)
			require.Equal(t, []lgBinding{mustDefaultBinding(lo4, false), mustDefaultBinding(lo6, false)}, plan.bindings)
			require.Len(t, plan.unservable, 3)
			for i, wantAddr := range []string{any4, any6, wan4} {
				require.Equal(t, wantAddr, plan.unservable[i].addr)
				require.Equal(t, diagnostic.CodeConfigLGInvalid, plan.unservable[i].code)
				require.Contains(t, plan.unservable[i].problem.Error(), wantAddr)
			}
		})

		t.Run(mode+"/inherited TLS without store refused off loopback while loopback falls back with warning", func(t *testing.T) {
			listeners := []lgListener{
				{addr: lo4, tls: zeconfig.LGServerTLSInherited},
				{addr: any4, tls: zeconfig.LGServerTLSInherited},
			}
			plan := planLGEndpoints(mode, listeners, "", nil, false)
			require.Equal(t, []lgBinding{mustDefaultBinding(lo4, false)}, plan.bindings)
			require.Equal(t, []string{lo4}, plan.downgraded)
			require.Len(t, plan.unservable, 1)
			require.Equal(t, any4, plan.unservable[0].addr)
			require.Equal(t, diagnostic.CodeConfigLGInvalid, plan.unservable[0].code)
			require.Contains(t, plan.unservable[0].problem.Error(), any4)
		})

		t.Run(mode+"/inherited TLS with store or usable named cert serves HTTPS off loopback", func(t *testing.T) {
			listeners := []lgListener{{addr: any4, tls: zeconfig.LGServerTLSInherited}}
			withStore := planLGEndpoints(mode, listeners, "", nil, true)
			require.Empty(t, withStore.unservable)
			require.Equal(t, []lgBinding{mustDefaultBinding(any4, true)}, withStore.bindings)

			withCert := planLGEndpoints(mode, listeners, "lg-cert", nil, false)
			require.Empty(t, withCert.unservable)
			require.Equal(t, []lgBinding{mustDefaultBinding(any4, true)}, withCert.bindings)
		})

		t.Run(mode+"/unusable named cert never falls back to self-signed or HTTP", func(t *testing.T) {
			certErr := errors.New("certificate broken-cert has no private key")
			listeners := []lgListener{
				{addr: lo4, tls: zeconfig.LGServerTLSInherited},
				{addr: any4, tls: zeconfig.LGServerTLSInherited},
			}
			plan := planLGEndpoints(mode, listeners, "broken-cert", certErr, true)
			require.Empty(t, plan.bindings)
			require.Empty(t, plan.downgraded)
			require.Len(t, plan.unservable, 2)
			for _, down := range plan.unservable {
				require.Equal(t, codeDoctorLGTLSUnservable, down.code)
				require.ErrorIs(t, down.problem, certErr)
			}
		})
	}

	t.Run("open mode keeps plaintext and no-store HTTP downgrade off loopback", func(t *testing.T) {
		listeners := []lgListener{
			{addr: any4, tls: zeconfig.LGServerTLSOff},
			{addr: wan4, tls: zeconfig.LGServerTLSInherited},
		}
		plan := planLGEndpoints(zeconfig.LGAuthModeOpen, listeners, "", nil, false)
		require.Empty(t, plan.unservable)
		require.Equal(t, []string{wan4}, plan.downgraded)
		require.Equal(t, []lgBinding{mustDefaultBinding(any4, false), mustDefaultBinding(wan4, false)}, plan.bindings)
	})

	t.Run("reportLGServerDown logs the refusal's own code", func(t *testing.T) {
		var logged, console strings.Builder
		log := slog.New(slog.NewTextHandler(&logged, nil))
		plan := planLGEndpoints(zeconfig.LGAuthModeUser, []lgListener{{addr: any4, tls: zeconfig.LGServerTLSOff}}, "", nil, true)
		require.Len(t, plan.unservable, 1)

		reportLGServerDown(log, &console, plan.unservable[0])
		require.Contains(t, logged.String(), "code="+diagnostic.CodeConfigLGInvalid)
		require.NotContains(t, logged.String(), "code="+codeDoctorLGTLSUnservable)
		require.Contains(t, console.String(), any4)
	})
}
