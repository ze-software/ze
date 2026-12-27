//go:build docker

// Design: docs/architecture/aaa-tacacs.md -- the TACACS+ client against a server Ze did not write
// Related: authenticator.go -- the PAP login and session authorization this drives.
// Related: authorizer.go -- the per-command authorization this drives.
// Related: client.go -- the wire client every exchange here goes through.

package tacacs

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/interoplab/labtest"
)

const (
	// tacPlusNGImage is tac_plus-ng from Marc Huber's event-driven-servers,
	// built by this test from the upstream commit tacPlusNGDockerfile pins.
	// Upstream publishes no stable release, so the pin follows master and the
	// build refuses it once it is more than one month old.
	tacPlusNGImage = "ze-tacplusng:test"
	// tacPlusNGDockerfile builds tacPlusNGImage, from the module root.
	tacPlusNGDockerfile = "test/interop-tacacs/Dockerfile.tacplusng"
	// tacPlusNGConfigPath is where the container's shell writes the config.
	tacPlusNGConfigPath = "/tmp/ze-interop.cfg"
	// tacPlusNGKey is the shared secret the server's device block holds.
	tacPlusNGKey = "ze-interop-shared-secret-0123456789"
	// tacPlusNGUser and tacPlusNGPassword are the one account the server
	// knows, with a cleartext PAP password.
	tacPlusNGUser     = "alice"
	tacPlusNGPassword = "alice-correct-password"
	// tacPlusNGPrivLvl is the level the server's operator profile grants a
	// shell session; Ze maps it to tacPlusNGProfile.
	tacPlusNGPrivLvl = 15
	tacPlusNGProfile = "operator-profile"
	// tacPlusNGRemote is the remote address Ze names in every request.
	tacPlusNGRemote = "192.0.2.10"
)

// tacPlusNGConfig grants alice a shell session at level 15, permits commands
// starting with "show" and denies every other command. It holds no single
// quote, so the container's shell can write it inside one.
const tacPlusNGConfig = `id = spawnd {
	background = no
	listen { port = 49 }
	spawn { instances min = 1 instances max = 4 }
}
id = tac_plus-ng {
	log stderrlog { destination = ">&2" }
	access log = stderrlog
	authorization log = stderrlog
	accounting log = stderrlog
	device everywhere {
		address = 0.0.0.0/0
		address = ::/0
		key = "` + tacPlusNGKey + `"
	}
	profile operator {
		script {
			if (service == shell) {
				if (cmd == "") {
					set priv-lvl = 15
					permit
				}
				if (cmd =~ /^show( |$)/) permit
				if (cmd =~ /^reload( |$)/) {
					message = "Accès refusé"
					deny
				}
				deny
			}
			deny
		}
	}
	user ` + tacPlusNGUser + ` {
		password { pap = clear "` + tacPlusNGPassword + `" }
	}
	ruleset {
		rule everyone {
			script {
				if (user == ` + tacPlusNGUser + `) {
					profile = operator
					permit
				}
			}
		}
	}
}
`

// fixedAuthorizer is a local fallback that answers one way for every command,
// so a test can tell the server's verdict from the fallback's.
type fixedAuthorizer bool

func (f fixedAuthorizer) Authorize(string, string, string, bool) bool { return bool(f) }

// startTacPlusNG starts tac_plus-ng and answers the host address it serves
// TACACS+ at. Readiness is a TACACS+ answer, not an accepted TCP connection:
// Docker's published port accepts before the daemon listens.
func startTacPlusNG(t *testing.T) netip.AddrPort {
	t.Helper()
	script := "printf '%s' '" + tacPlusNGConfig + "' > " + tacPlusNGConfigPath +
		" && exec /usr/local/sbin/tac_plus-ng " + tacPlusNGConfigPath
	return labtest.Start(t, labtest.Spec{
		Name:         "tacacs-tac-plus-ng",
		Image:        tacPlusNGImage,
		Dockerfile:   tacPlusNGDockerfile,
		Command:      []string{"/bin/sh", "-c", script},
		Port:         interoplab.TCPPort(49),
		Ready:        tacPlusNGReady,
		ReadyTimeout: 60 * time.Second,
		LogLines:     200,
	})
}

// tacPlusNGReady answers nil once the server replies to a PAP START with any
// status, which only a listening daemon holding the shared secret can do.
func tacPlusNGReady(_ context.Context, address netip.AddrPort) error {
	client := newTacPlusNGClient(address, tacPlusNGKey, nil)
	defer client.Close()
	_, err := client.Authenticate("ze-ready-probe", "ze-ready-probe", defaultService, tacPlusNGRemote)
	return err
}

// newTacPlusNGClient builds Ze's client for the one server; a nil logger is
// the default logger.
func newTacPlusNGClient(address netip.AddrPort, key string, logger *slog.Logger) *TacacsClient {
	return NewTacacsClient(TacacsClientConfig{
		Servers: []TacacsServer{{Address: address.String(), Key: []byte(key), SourceAddress: "auto"}},
		Timeout: 5 * time.Second,
		Logger:  logger,
	})
}

func newTacPlusNGAuthenticator(t *testing.T, address netip.AddrPort, key string, logger *slog.Logger) *tacacsAuthenticator {
	t.Helper()
	client := newTacPlusNGClient(address, key, logger)
	t.Cleanup(client.Close)
	privLvlMap := map[int][]string{tacPlusNGPrivLvl: {tacPlusNGProfile}}
	return newTacacsAuthenticator(client, privLvlMap, nil, nil)
}

// TestTacPlusNGInterop drives Ze's TACACS+ client against tac_plus-ng, a
// server Ze did not write: a PAP login with its session authorization, a
// wrong password, a wrong shared secret, per-command authorization both ways,
// and an accounting START. Each case asserts the result Ze's AAA chain acts
// on. One container serves every case.
func TestTacPlusNGInterop(t *testing.T) {
	address := startTacPlusNG(t)

	// Correct secret and password: PASS, then the shell session authorization
	// returns priv-lvl=15, which Ze maps to its configured profile.
	t.Run("login accepted", func(t *testing.T) {
		auth := newTacPlusNGAuthenticator(t, address, tacPlusNGKey, nil)
		result, err := auth.Authenticate(aaa.AuthRequest{
			Username: tacPlusNGUser, Password: tacPlusNGPassword,
			RemoteAddr: tacPlusNGRemote, Service: "ssh",
		})
		require.NoError(t, err)
		assert.Equal(t, aaa.AuthResult{
			Authenticated: true, Profiles: []string{tacPlusNGProfile}, Source: backendName,
		}, result)
	})

	// Wrong password: the server's FAIL is a terminal rejection, so the chain
	// does not try the local backend.
	t.Run("wrong password rejected", func(t *testing.T) {
		auth := newTacPlusNGAuthenticator(t, address, tacPlusNGKey, nil)
		result, err := auth.Authenticate(aaa.AuthRequest{
			Username: tacPlusNGUser, Password: "alice-wrong-password",
			RemoteAddr: tacPlusNGRemote, Service: "ssh",
		})
		require.ErrorIs(t, err, aaa.ErrAuthRejected)
		assert.Equal(t, aaa.AuthResult{Source: backendName}, result)
	})

	// Wrong shared secret, correct password: the reply does not de-obfuscate,
	// which RFC 8907 Section 4.5 makes an ERROR ("If the sum is not identical
	// to the cleartext datalength value from the header, the packet MUST be
	// discarded and an ERROR signaled"), and Section 4.4 has the client behave
	// as if the server could not be connected to. So no login succeeds, and
	// the answer is an unreachable server rather than a rejection: the chain
	// goes on to the next backend. The error names the server, says its reply
	// does not decode with the configured key, and gives the config line that
	// sets the key, without echoing either secret (spec AC-6). The client's
	// log names the bad secret too, which is how the test knows the server
	// answered and was not merely absent.
	t.Run("shared secret mismatch", func(t *testing.T) {
		var clientLog bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&clientLog, nil))
		auth := newTacPlusNGAuthenticator(t, address, "not-the-servers-shared-secret-0123", logger)
		result, err := auth.Authenticate(aaa.AuthRequest{
			Username: tacPlusNGUser, Password: tacPlusNGPassword,
			RemoteAddr: tacPlusNGRemote, Service: "ssh",
		})
		require.EqualError(t, err, "tacacs: no TACACS+ server answered the authentication request\n"+
			"Ze tried each configured server in order, and each one failed: "+
			address.String()+" sent a reply that does not decode with the configured key\n"+
			"fix: set system authentication tacacs server "+address.Addr().String()+
			" key <the server's shared secret>")
		assert.NotContains(t, err.Error(), "not-the-servers-shared-secret-0123")
		assert.NotContains(t, err.Error(), tacPlusNGKey)
		assert.Equal(t, aaa.AuthResult{}, result)
		assert.Contains(t, clientLog.String(), ErrBadSecret.Error())
	})

	// A command the server's profile permits is allowed while the local
	// fallback denies everything, so the allow is the server's.
	t.Run("command permitted", func(t *testing.T) {
		client := newTacPlusNGClient(address, tacPlusNGKey, nil)
		t.Cleanup(client.Close)
		authorizer := newTacacsAuthorizer(client, fixedAuthorizer(false))
		assert.True(t, authorizer.Authorize(tacPlusNGUser, tacPlusNGRemote, "show version", true))
	})

	// A command the server's profile denies is refused while the local
	// fallback permits everything, so the refusal is the server's.
	t.Run("command denied", func(t *testing.T) {
		client := newTacPlusNGClient(address, tacPlusNGKey, nil)
		t.Cleanup(client.Close)
		authorizer := newTacacsAuthorizer(client, fixedAuthorizer(true))
		assert.False(t, authorizer.Authorize(tacPlusNGUser, tacPlusNGRemote, "configure terminal", false))
	})

	// A command the server denies with a non-ASCII message is still refused
	// while the local fallback permits everything. Ze drops the invalid text,
	// logs the refusal warning, and never writes the invalid bytes to the log.
	t.Run("refusal with a non-ASCII message", func(t *testing.T) {
		var clientLog bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&clientLog, nil))
		client := newTacPlusNGClient(address, tacPlusNGKey, logger)
		t.Cleanup(client.Close)
		authorizer := newTacacsAuthorizer(client, fixedAuthorizer(true))
		assert.False(t, authorizer.Authorize(tacPlusNGUser, tacPlusNGRemote, "reload", false))
		assert.Contains(t, clientLog.String(), "TACACS+ server refused the request; its message was dropped because it is not printable ASCII")
		assert.NotContains(t, clientLog.String(), "Accès refusé")
	})

	// An accounting START in the form TacacsAccountant sends is recorded.
	t.Run("accounting start recorded", func(t *testing.T) {
		client := newTacPlusNGClient(address, tacPlusNGKey, nil)
		t.Cleanup(client.Close)
		reply, err := client.SendAccounting(&AcctRequest{
			Flags: AcctFlagStart, AuthenMethod: AuthenMethodTACACS, PrivLvl: 1,
			AuthenType: 0x01, AuthenService: authenServiceLogin,
			User: tacPlusNGUser, Port: portSSH, RemAddr: tacPlusNGRemote,
			Args: accountingArguments("1", "start_time=1760000000", splitTacacsTokens(strings.Fields("show version"))),
		})
		require.NoError(t, err)
		assert.Equal(t, uint8(AcctStatusSuccess), reply.Status)
	})
}

// tacPlusNGDeviceConfig builds a tac_plus-ng configuration whose device block
// admits only allowedPrefix instead of 0.0.0.0/0.
func tacPlusNGDeviceConfig(allowedPrefix string) string {
	return strings.Replace(tacPlusNGConfig,
		"address = 0.0.0.0/0\n\t\taddress = ::/0",
		"address = "+allowedPrefix,
		1)
}

func startTacPlusNGWithConfig(t *testing.T, name, config string, ready func(context.Context, netip.AddrPort) error) netip.AddrPort {
	t.Helper()
	script := "printf '%s' '" + config + "' > " + tacPlusNGConfigPath +
		" && exec /usr/local/sbin/tac_plus-ng " + tacPlusNGConfigPath
	return labtest.Start(t, labtest.Spec{
		Name:         name,
		Image:        tacPlusNGImage,
		Dockerfile:   tacPlusNGDockerfile,
		Command:      []string{"/bin/sh", "-c", script},
		Port:         interoplab.TCPPort(49),
		Ready:        ready,
		ReadyTimeout: 60 * time.Second,
		LogLines:     200,
	})
}

// TestTacPlusNGInteropSourceAddress proves spec A-10 against tac_plus-ng:
// a device entry restricted to Ze's configured source accepts the login, and
// a device entry that excludes that source refuses the login.
func TestTacPlusNGInteropSourceAddress(t *testing.T) {
	probeAddr := startTacPlusNG(t)
	var dialer net.Dialer
	conn, err := dialer.DialContext(t.Context(), "tcp", probeAddr.String())
	require.NoError(t, err)
	localAddrPort, ok := conn.LocalAddr().(*net.TCPAddr)
	require.NoError(t, conn.Close())
	require.True(t, ok)
	localIP, ok := netip.AddrFromSlice(localAddrPort.IP)
	require.True(t, ok)
	localIP = localIP.Unmap()
	prefixLen := 32
	if localIP.Is6() {
		prefixLen = 128
	}
	allowedPrefix := netip.PrefixFrom(localIP, prefixLen).String()

	t.Run("configured source admitted", func(t *testing.T) {
		address := startTacPlusNGWithConfig(t, "tacacs-tac-plus-ng-source-allow",
			tacPlusNGDeviceConfig(allowedPrefix),
			func(_ context.Context, addr netip.AddrPort) error {
				client := NewTacacsClient(TacacsClientConfig{
					Servers: []TacacsServer{{Address: addr.String(), Key: []byte(tacPlusNGKey), SourceAddress: localIP.String()}},
					Timeout: 5 * time.Second,
				})
				defer client.Close()
				_, err := client.Authenticate("ze-ready-probe", "ze-ready-probe", defaultService, tacPlusNGRemote)
				return err
			})
		client := NewTacacsClient(TacacsClientConfig{
			Servers: []TacacsServer{{Address: address.String(), Key: []byte(tacPlusNGKey), SourceAddress: localIP.String()}},
			Timeout: 5 * time.Second,
		})
		t.Cleanup(client.Close)
		auth := newTacacsAuthenticator(client, map[int][]string{tacPlusNGPrivLvl: {tacPlusNGProfile}}, nil, nil)
		result, err := auth.Authenticate(aaa.AuthRequest{
			Username: tacPlusNGUser, Password: tacPlusNGPassword,
			RemoteAddr: tacPlusNGRemote, Service: "ssh",
		})
		require.NoError(t, err)
		assert.Equal(t, aaa.AuthResult{
			Authenticated: true, Profiles: []string{tacPlusNGProfile}, Source: backendName,
		}, result)
	})

	t.Run("unlisted source rejected", func(t *testing.T) {
		address := startTacPlusNGWithConfig(t, "tacacs-tac-plus-ng-source-deny",
			tacPlusNGDeviceConfig("192.0.2.254/32"),
			func(ctx context.Context, addr netip.AddrPort) error {
				var d net.Dialer
				c, err := d.DialContext(ctx, "tcp", addr.String())
				if err != nil {
					return err
				}
				return c.Close()
			})
		client := NewTacacsClient(TacacsClientConfig{
			Servers: []TacacsServer{{Address: address.String(), Key: []byte(tacPlusNGKey), SourceAddress: localIP.String()}},
			Timeout: 5 * time.Second,
		})
		t.Cleanup(client.Close)
		auth := newTacacsAuthenticator(client, map[int][]string{tacPlusNGPrivLvl: {tacPlusNGProfile}}, nil, nil)
		result, err := auth.Authenticate(aaa.AuthRequest{
			Username: tacPlusNGUser, Password: tacPlusNGPassword,
			RemoteAddr: tacPlusNGRemote, Service: "ssh",
		})
		require.Error(t, err)
		assert.False(t, result.Authenticated)
	})
}
