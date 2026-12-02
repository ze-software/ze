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

	"github.com/ze-software/ze/internal/core/env"
)

// HostGeneratorEnv strips cross-target and ambient Go override variables before
// pinning host CGO_ENABLED=0, GOOS, and GOARCH for the standalone YANG
// generator.
func HostGeneratorEnv(environ []string) []string {
	host := env.Without(environ,
		"GOOS", "GOARCH", "GOARM", "GOARM64", "GOAMD64",
		"GO386", "GOMIPS", "GOMIPS64", "GOPPC64", "GORISCV64", "GOWASM",
		"CGO_ENABLED", "GOFLAGS", "GOWORK", "GOENV",
	)
	return append(host, "CGO_ENABLED=0", "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH)
}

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
// linked compiler or inheriting a target Go overlay, flags, or module workspace.
func runCheckoutGenerator(ctx context.Context, root, verb string) ([]byte, error) {
	command := exec.CommandContext(ctx, "go", "run", "./internal/le/yang/glue/gen", verb) //nolint:gosec // G204: callers provide only fixed standalone generator verbs.
	command.Dir = root
	command.Env = append(HostGeneratorEnv(os.Environ()), "GOWORK=off", "GOENV=off")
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
