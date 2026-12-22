// Design: docs/architecture/irr-owner.md -- the doctor finding of a stale list BGP enforces
// Related: irr_owner_fixture.go -- irrStoredRow, irrBGPEnforcesStored and the IRR test constants
// Related: daemon_store.go -- createDaemonStorePopulated, the store the daemon starts on
package fixture

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/config/storage"
	irrstore "github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// irrListStaleCode is the code of the finding (internal/plugins/irr/doctor.go,
	// codeIRRListStale). The fixture cannot import the plugin, so it is copied.
	irrListStaleCode = "doctor-irr-list-stale"
	// irrSeedAge is how long ago the seeded copy was confirmed when the test names no
	// age: over the default refresh interval of an hour, so it is due when the daemon
	// starts.
	irrSeedAge = 2 * time.Hour
)

func init() {
	const name = "plugin/irr-stale-list-doctor"
	Register(name+"/seed", irrStaleListSeed)
	Register(name, func(ctx context.Context, _ []string) error {
		return Observe(ctx, name, &sdk.Registration{}, irrStaleListDoctor)
	}, StopsDaemon)
}

// irrStaleListSeed writes the store the daemon starts on: AS-TEST as `le mock
// irr` answers it, learned from the mock on the port in args. A second argument is
// the age of the copy, a Go duration in place of irrSeedAge: 0s is a copy that is
// not due.
func irrStaleListSeed(_ context.Context, args []string) error {
	if len(args) != 1 && len(args) != 2 {
		return fmt.Errorf("plugin/irr-stale-list-doctor/seed takes the IRR server's port and optionally the copy's age, got %d arguments", len(args))
	}
	age := irrSeedAge
	if len(args) == 2 {
		var err error
		if age, err = time.ParseDuration(args[1]); err != nil {
			return fmt.Errorf("the age of the copy: %w", err)
		}
	}
	learned := time.Now().Add(-age)
	dataset, err := irrstore.NewDataset(irrstore.DatasetInput{
		ASSet: irrTestASSet, Server: "127.0.0.1:" + args[0],
		IPv4: []netip.Prefix{
			netip.MustParsePrefix(irrListedPrefix),
			netip.MustParsePrefix("10.0.1.0/24"),
			netip.MustParsePrefix("172.16.0.0/16"),
		},
		IPv6:        []netip.Prefix{netip.MustParsePrefix("2001:db8::/32")},
		RefreshedAt: learned, CheckedAt: learned,
	})
	if err != nil {
		return err
	}
	value := make([]byte, dataset.EncodedLen())
	dataset.WriteTo(value, 0)
	digest := irrstore.DatasetDigest(value)
	pointer := irrstore.Pointer{Server: dataset.Server(), Generation: 1, Digest: hex.EncodeToString(digest[:])}
	encoded, err := irrstore.EncodePointer(pointer)
	if err != nil {
		return err
	}
	store, err := createDaemonStorePopulated(os.Environ(), ".", func(seed storage.Storage) error {
		return errors.Join(
			seed.WriteKey(pointer.DatasetKey(irrTestASSet), value),
			seed.WriteKey(irrstore.GenerationKey(), binary.BigEndian.AppendUint32(nil, pointer.Generation)),
			seed.WriteKey(irrstore.PointerKey(irrTestASSet), encoded),
		)
	})
	if err != nil {
		return err
	}
	return store.Close()
}

// irrStaleListDoctor observes test/plugin/irr-stale-list-doctor.ci. Its goal
// is that an operator who runs `show doctor` learns that BGP enforces a list
// nobody confirms. The daemon starts on a list that is due, and the server's
// first answer names no prefix: the finding must name AS-TEST and the time
// `show irr` gives as stale-since, while BGP still enforces the list. Then
// `update irr as-set AS-TEST`, the finding's own fix, gets a good answer, and
// the finding must be gone.
func irrStaleListDoctor(ctx context.Context, p *sdk.Plugin) error {
	finding, err := irrAwaitStaleFinding(ctx, p, true)
	if err != nil {
		return err
	}
	row, err := irrStoredRow(ctx, p, irrTestASSet)
	if err != nil {
		return err
	}
	since, _ := row["stale-since"].(string)
	if since == "" {
		return fmt.Errorf("show irr gives %s no stale-since beside the finding: %s", irrTestASSet, text07(row))
	}
	message, _ := finding["message"].(string)
	for _, want := range []string{irrTestASSet, since} {
		if !strings.Contains(message, want) {
			return fmt.Errorf("%s says %q, which does not name %s", irrListStaleCode, message, want)
		}
	}
	if err := irrBGPEnforcesStored(ctx, p); err != nil {
		return fmt.Errorf("while the list is stale: %w", err)
	}

	fix := "update irr as-set " + irrTestASSet
	if finding["fix"] != fix {
		return fmt.Errorf("%s names fix %v, want %q", irrListStaleCode, finding["fix"], fix)
	}
	if result := done07(ctx, p, fix); result.status != statusDone {
		return fmt.Errorf("%s: status=%s error=%w", fix, result.status, result.err)
	}
	if _, err := irrAwaitStaleFinding(ctx, p, false); err != nil {
		return err
	}
	var tb textbuf.Buffer
	_ = tb.Str("OK: show doctor reported the stale ").Str(irrTestASSet).Str(" and cleared it after a good answer\n").StdErr() //nolint:errcheck // stderr is the report channel; the verdict is already decided
	return nil
}

// irrAwaitStaleFinding polls `show doctor` for up to twenty seconds until it
// reports the stale list, or no longer reports it when present is false. It
// answers the finding, nil when it is absent.
func irrAwaitStaleFinding(ctx context.Context, p *sdk.Plugin, present bool) (map[string]any, error) {
	var finding map[string]any
	var last error
	settled := Poll(ctx, 80, 250*time.Millisecond, func() bool {
		var data map[string]any
		data, last = fixture06DispatchObject(ctx, p, "show doctor")
		if last != nil {
			return false
		}
		var found bool
		finding, found = doctorRowWithCode(data, irrListStaleCode)
		return found == present
	})
	if last != nil {
		return nil, last
	}
	if settled {
		return finding, nil
	}
	if present {
		return nil, fmt.Errorf("show doctor never reported %s for %s", irrListStaleCode, irrTestASSet)
	}
	return nil, fmt.Errorf("show doctor still reports %s after a good answer: %s", irrListStaleCode, text07(finding))
}
