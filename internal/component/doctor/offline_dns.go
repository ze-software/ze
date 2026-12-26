// Design: docs/architecture/resolve.md -- offline ze doctor DNS client registration
// Related: doctor.go -- runChecksWithDaemon, which installs this client before post-config checks
// Related: internal/component/resolve/cli/offline_dns.go -- CLI > env > config precedence

package doctor

import (
	"sync"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	resolvecli "github.com/ze-software/ze/internal/component/resolve/cli"
	resolveDNS "github.com/ze-software/ze/internal/component/resolve/dns"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
)

// installOfflineDoctorDNS registers a temporary DNS client (and no-server
// refusal hook) for offline `ze doctor` post-config checks under
// CLI (--system-name-server) > env (ze.system.name-server / ZE_SYSTEM_NAME_SERVER)
// > the checked configuration's usable system name-server entries.
//
// When no usable DNS server exists, it clears any inherited process DNS client
// and registers the refusal matching the checked config (either sourceless
// system name-server or no DNS server configured) so probes fail closed and
// diagnostic.DoctorNoDNSServerReason classifies them as "not checked, ..."
// (AC-17). The returned cleanup restores the prior registrations and closes
// any temporary resolver.
func installOfflineDoctorDNS(tree *config.Tree, store storage.Storage) func() {
	res, err := resolvecli.ResolveOfflineNameServers(resolvecli.OfflineDNSOptions{
		ConfigTree: tree,
		Store:      store,
	})
	// refuse-by-default: guards runChecksWithDaemon -- an invalid CLI/env DNS override fails closed with no DNS client
	if err != nil {
		restoreRefusal := network.RegisterNoServerRefusal(nil)
		restoreClient := network.RegisterDNSClient(nil)
		return restoreOfflineDoctorDNS(restoreClient, restoreRefusal, nil)
	}

	refuseFn := offlineDoctorNoServerRefusal(res.FirstSourcelessConfigured)
	restoreRefusal := network.RegisterNoServerRefusal(refuseFn)

	if len(res.Servers) == 0 {
		restoreClient := network.RegisterDNSClient(nil)
		return restoreOfflineDoctorDNS(restoreClient, restoreRefusal, nil)
	}

	resolver := resolveDNS.NewResolver(resolveDNS.ResolverConfig{})
	resolver.SetServerEntries(res.Servers)
	restoreClient := network.RegisterDNSClient(resolvecli.DNSClientAdapter(resolver, refuseFn))
	return restoreOfflineDoctorDNS(restoreClient, restoreRefusal, resolver)
}

func offlineDoctorNoServerRefusal(firstSourceless string) network.NoServerRefusalFunc {
	return func(target string) *opererr.Error {
		if firstSourceless != "" {
			return network.NoServerError(target, network.NoServerSpec{
				Reason:                network.NoServerConfiguredSourceless,
				FirstSourcelessServer: firstSourceless,
			})
		}
		return network.NoServerError(target, network.NoServerSpec{
			Reason: network.NoServerNoneConfiguredOrLearned,
		})
	}
}

func restoreOfflineDoctorDNS(restoreClient, restoreRefusal func(), resolver *resolveDNS.Resolver) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			restoreClient()
			restoreRefusal()
			if resolver != nil {
				resolver.Close()
			}
		})
	}
}
