// Design: docs/architecture/irr-owner.md -- seed a legacy meta/irr/{name} entry for AC-30 testing
// Related: register_irr_stale_list_doctor.go -- sister store-seeding fixture for IRR owner tests

package fixture

import (
	"context"
	"encoding/json"
	"net/netip"
	"os"
	"time"

	"github.com/ze-software/ze/internal/component/config/storage"
	irrstore "github.com/ze-software/ze/internal/component/resolve/irr/store"
)

func init() {
	Register("plugin/irr-old-record-without-server/seed", irrOldRecordSeed)
}

// irrOldRecordSeed writes a legacy meta/irr/AS-TEST entry into the daemon's
// disk store so the irr owner converts it on boot without a configured server.
func irrOldRecordSeed(_ context.Context, _ []string) error {
	learned := time.Now().Add(-30 * time.Minute).UTC().Truncate(time.Second)
	raw, err := json.Marshal(irrstore.CachedEntry{
		Name:        irrTestASSet,
		ASSet:       irrTestASSet,
		IPv4:        []netip.Prefix{netip.MustParsePrefix(irrListedPrefix)},
		IPv6:        []netip.Prefix{netip.MustParsePrefix("2001:db8::/32")},
		RefreshedAt: learned,
	})
	if err != nil {
		return err
	}
	store, err := createDaemonStorePopulated(os.Environ(), ".", func(seed storage.Storage) error {
		return seed.WriteKey("meta/irr/"+irrTestASSet, raw)
	})
	if err != nil {
		return err
	}
	return store.Close()
}
