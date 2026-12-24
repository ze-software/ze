// Design: ai/patterns/registration.md -- AAA registry (VFS-like)
// Overview: client.go -- TACACS+ TCP client and wire protocol
// Related: authenticator.go -- bridges client to aaa.Authenticator
// Related: authorizer.go -- bridges client to aaa.Authorizer
// Related: accounting.go -- bridges client to aaa.Accountant
// Related: doctor.go -- the reachability check registered here

package tacacs

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// backendName is this AAA backend's identifier, and the AuthResult.Source every
// result carries. It is not the config container of the same spelling.
const backendName = "tacacs"

// tacacsBackend is the AAA backend for TACACS+ (RFC 8907).
type tacacsBackend struct{}

// Name returns the backend identifier matching AuthResult.Source.
func (tacacsBackend) Name() string { return backendName }

// Priority 100 places tacacs before local (priority 200) in the chain.
func (tacacsBackend) Priority() int { return 100 }

// Build reads the tacacs config subtree and returns the AAA contributions.
// Returns an empty Contribution only when no TACACS+ capability is selected.
func (tacacsBackend) Build(params aaa.BuildParams) (aaa.Contribution, error) {
	cfg := ExtractConfig(params.ConfigTree)
	if !cfg.HasServers() {
		// RFC 8907 Section 8.3: "TACACS+ client devices MUST be configured
		// to send an accounting start packet for every command entered,
		// irrespective of how the commands were authorized."
		// Selecting accounting without a destination cannot produce a record.
		if cfg.Accounting {
			return aaa.Contribution{}, fmt.Errorf("tacacs accounting requires at least one server")
		}
		if cfg.Authorization {
			return aaa.Contribution{}, fmt.Errorf("tacacs authorization requires at least one server")
		}
		return aaa.Contribution{}, nil
	}

	// RFC 8907 Section 10.5.2: "There MUST always be a shared secret set on
	// the server for the client requesting the connection", and "TACACS+
	// clients MUST NOT set TAC_PLUS_UNENCRYPTED_FLAG". A server with no key
	// therefore has no packet Ze can conformantly send it, and MarshalInto
	// refuses one. Refusing here as well means the operator learns at load,
	// with the address named, rather than at the first login attempt.
	//
	// The YANG `mandatory true` on the leaf refuses the same absence at load
	// (RFC 7950 Section 7.6.5), so a config file never reaches this check with
	// a keyless server. It stays because Build is the boundary every caller
	// crosses, and a tree that skipped the schema check must still not send.
	for _, srv := range cfg.Servers {
		if len(srv.Key) == 0 {
			return aaa.Contribution{}, fmt.Errorf("tacacs server %s: %w", srv.Address, ErrNoSharedSecret)
		}
	}

	// Check each server's source-address without dropping unusable servers from
	// the list. At start, a closed leaf keeps an unusable server in memory and
	// Ze never contacts it; usable servers still serve. When zero servers are
	// usable, Build fails so the AAA chain drops TACACS+ and local accounts
	// plus local profiles remain usable even with strict-fallback true (AC-12).
	usable := 0
	var firstSrcErr error
	for _, srv := range cfg.Servers {
		if _, err := parseServerSource(srv); err != nil {
			if firstSrcErr == nil {
				firstSrcErr = fmt.Errorf("tacacs server %s: %w", srv.Address, err)
			}
			if params.Logger != nil {
				params.Logger.Warn("TACACS+ server has no usable source-address and will not be contacted",
					"code", codeDoctorServiceNotStarted,
					"server", srv.Address,
					"error", err,
					"fix", "set system authentication tacacs server "+serverHost(srv.Address)+" source-address auto")
			}
			continue
		}
		usable++
	}
	if usable == 0 {
		return aaa.Contribution{}, firstSrcErr
	}

	client := NewTacacsClient(TacacsClientConfig{
		Servers: cfg.Servers,
		Timeout: cfg.Timeout,
		Logger:  params.Logger,
	})

	privMap := cfg.PrivLvlMap
	if privMap == nil {
		privMap = map[int][]string{}
	}

	contrib := aaa.Contribution{
		Authenticator: newTacacsAuthenticator(client, privMap, cfg.PrivLvlLoginSet, params.Logger),
	}

	if cfg.Authorization {
		contrib.Authorizer = newTacacsAuthorizerWithFallback(client, params.LocalAuthorizer, params.Logger, cfg.StrictFallback)
	}

	var acct *TacacsAccountant
	if cfg.Accounting {
		acct = NewTacacsAccountant(client, params.Logger)
		acct.Start()
		contrib.Accountant = acct
	}

	// Close runs on every AAA bundle swap (config reload or clean shutdown).
	// Always stop the accountant worker (if any) AND drain the client's
	// single-connect pool -- without this, reloading with tacacs still
	// configured leaks pooled TCP connections into the next bundle's
	// replacement client.
	contrib.Close = func() error {
		if acct != nil {
			acct.Stop()
		}
		client.Close()
		return nil
	}
	contrib.Retire = client.StopServerChecks

	return contrib, nil
}

func init() {
	if err := aaa.Default.Register(tacacsBackend{}); err != nil {
		panic("BUG: tacacs: register TACACS+ AAA backend: " + err.Error())
	}

	// The servers this backend connects to travel with it, so removing tacacs
	// removes the readiness check that probes them (doctor.go). A refusal is
	// a programmer error in the declaration and stops the process rather than
	// leaving `ze doctor` quietly short of a check.
	if err := diagnostic.RegisterDoctorCheck(tacacsDoctorCheck); err != nil {
		panic("BUG: tacacs: doctor check registration refused: " + err.Error())
	}

	// The request guard's ze_task_panics_total series, published once a
	// metrics registry exists (panic_guard.go).
	registry.InjectPluginMetrics(metricsHookName, bindTacacsMetrics)
}
