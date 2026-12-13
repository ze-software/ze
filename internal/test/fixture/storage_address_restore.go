// Design: docs/architecture/storage-backends.md -- live config restore.
// Related: storage_live_fixture.go -- source construction and SSH requests.

package fixture

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/pkg/zefs"
)

// storageAddressRestore promotes each authored source through the live daemon.
// The .ci checks what reached the external process at each transition.
func storageAddressRestore(ctx context.Context, args []string) error {
	env, err := storageLiveClient(ctx, args)
	if err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	for _, name := range []string{"group.conf", "both.conf", "other.conf", "clear.conf"} {
		data, err := os.ReadFile(name) //nolint:gosec // The four fixed filenames above belong to this fixture.
		if err != nil {
			return err
		}
		source := filepath.Join(cwd, name+".zefs")
		if err := storageLiveSource(source, map[string][]byte{zefs.KeyFileActive.Key(name): data}); err != nil {
			return err
		}
		answer, err := storageLiveRequest(ctx, env, "request data restore path "+source+" config")
		if err != nil {
			return fmt.Errorf("restore %s: %w", name, err)
		}
		for _, want := range []string{name, "access.conf"} {
			if !strings.Contains(answer, want) {
				return fmt.Errorf("restore %s did not name %s in its answer: %s", name, want, answer)
			}
		}
	}
	return storageLiveOK("address-restore-live")
}
