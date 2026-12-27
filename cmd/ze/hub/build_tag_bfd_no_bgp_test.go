// Design: docs/architecture/plugin/feature-gates.md -- compound gate keeps BGP schema out of BFD-only builds
//
//go:build ze_bfd && !ze_bgp

package hub

// VALIDATES: AC-5 -- a build with ze_bfd and without ze_bgp loads its schema,
// parses a top-level `bfd { }` block, and its package dependency graph names
// no BGP schema package (`internal/component/bgp/yang`).
// PREVENTS: a BFD-owned BGP client schema package dragging BGP's schema back
// into a BFD-only build when ze_bgp is omitted.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	pluginreg "github.com/ze-software/ze/internal/component/plugin/registry"
)

func TestBuildTag_BFD_WithoutBGPLinksNoBGPSchema(t *testing.T) {
	if !pluginreg.Has("bfd") {
		t.Fatal("ze_bfd build: bfd plugin unexpectedly absent")
	}
	if pluginreg.Has("bgp") {
		t.Fatal("non-ze_bgp build: bgp plugin unexpectedly registered")
	}

	schema, err := configyang.DefaultLoader()
	if err != nil {
		t.Fatalf("load schema in ze_bfd && !ze_bgp build: %v", err)
	}
	modules := schema.ModuleNames()
	if !slices.Contains(modules, "ze-bfd-conf") {
		t.Fatal("ze_bfd build: ze-bfd-conf missing from loaded modules")
	}
	if slices.Contains(modules, "ze-bgp-conf") {
		t.Fatal("non-ze_bgp build: ze-bgp-conf unexpectedly present in loaded modules")
	}
	if slices.Contains(modules, "ze-bfd-bgp-conf") {
		t.Fatal("non-ze_bgp build: ze-bfd-bgp-conf unexpectedly present in loaded modules")
	}

	if _, err := zeconfig.ParseTreeWithYANG("bfd {\n}\n", nil); err != nil {
		t.Fatalf("parse top-level bfd block in ze_bfd && !ze_bgp build: %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()

	repoRoot := filepath.Join("..", "..", "..")
	cmd := exec.CommandContext(ctx, "go", "list", "-deps", "-tags", "ze_core,ze_bfd", "./cmd/ze")
	cmd.Dir = repoRoot
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps -tags ze_core,ze_bfd ./cmd/ze: %v\n%s", err, out)
	}

	deps := strings.Fields(string(out))
	const (
		bfdYangPkg    = "github.com/ze-software/ze/internal/component/bfd/yang"
		bgpYangPkg    = "github.com/ze-software/ze/internal/component/bgp/yang"
		bfdBGPYangPkg = "github.com/ze-software/ze/internal/component/bfd/client/bgp/yang"
	)
	if !slices.Contains(deps, bfdYangPkg) {
		t.Fatalf("ze_core,ze_bfd build missing sanity package %s", bfdYangPkg)
	}
	for _, forbidden := range []string{bgpYangPkg, bfdBGPYangPkg} {
		if slices.Contains(deps, forbidden) {
			t.Errorf("ze_core,ze_bfd build without ze_bgp unexpectedly depends on %s", forbidden)
		}
	}
}
