// Design: docs/architecture/config/yang-config-design.md -- compiled YANG cache admission.

package yangglue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func hasCheckoutGenerator(root string) (bool, error) {
	_, err := os.Stat(filepath.Join(root, CompilerCacheMarker))
	// refuse-by-default: guards runCheckoutGenerator -- older trees and compiler fixtures lack the standalone cache producer.
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// runCheckoutGenerator compiles the host tool from the same checkout it reads.
// An older le executable can dispatch the operation without lending it its
// linked compiler or inheriting a target Go overlay or module workspace.
func runCheckoutGenerator(ctx context.Context, root, verb string) ([]byte, error) {
	command := exec.CommandContext(ctx, "go", "run", "./internal/le/yang/glue/gen", verb) //nolint:gosec // G204: callers provide only fixed standalone generator verbs.
	command.Dir = root
	command.Env = append(os.Environ(), "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH,
		"CGO_ENABLED=0", "GOFLAGS=-mod=vendor", "GOWORK=off")
	var stderr strings.Builder
	command.Stderr = &stderr
	out, err := command.Output()
	if err != nil {
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			return nil, fmt.Errorf("%w: %s", err, detail)
		}
		return nil, err
	}
	return out, nil
}

func checkoutGeneratorReport[R any](root, verb string, compileFixture func(string) (R, error)) (R, error) {
	var report R
	available, err := hasCheckoutGenerator(root)
	if err != nil {
		return report, err
	}
	if !available {
		return compileFixture(root)
	}
	out, err := runCheckoutGenerator(context.Background(), root, verb)
	if err != nil {
		return report, err
	}
	if err := json.Unmarshal(out, &report); err != nil {
		return report, fmt.Errorf("read built-in YANG generator report: %w", err)
	}
	return report, nil
}
