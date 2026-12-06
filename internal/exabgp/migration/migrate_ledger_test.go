// Design: docs/exabgp/exabgp-migration.md -- consumption ledger corpus proof and explicit bridge families
// Related: migrate_ledger.go -- runtime consumption ledger
// Related: migrate_bus.go -- wrapper run line family expansion

package migration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// wantAllFamilyFlags returns the `--family <f>` flag sequence emitted when an
// ExaBGP neighbor omits `family` or writes `family { all; }`.
func wantAllFamilyFlags() string {
	var tb textbuf.Buffer
	for i, fam := range sortedRegisteredFamilies() {
		if i > 0 {
			tb.Byte(' ')
		}
		tb.Str("--family ").Str(fam)
	}
	return tb.String()
}

// TestMigrateCorpusConsumesOrRefusesEveryNode verifies that every ExaBGP
// configuration shipped in the compatibility corpus (`test/exabgp-compat/etc`,
// `old-4.2/etc`, `old-5.0/etc`) is fully consumed by the migration ledger
// without false rejections, and that any untranslated node (top-level,
// neighbor-level, capability-level, inherited template, or parsed freeform
// `api > receive` entry) is refused with its ExaBGP path, why, and fix.
//
// VALIDATES: AC-1, AC-2 (Wiring Test).
// PREVENTS: migration silently dropping an ExaBGP leaf, container, or list
// entry, or falsely rejecting valid ExaBGP compatibility configs.
func TestMigrateCorpusConsumesOrRefusesEveryNode(t *testing.T) {
	t.Run("compat-corpus-fully-consumed", func(t *testing.T) {
		corpusDirs := []string{
			filepath.Join("..", "..", "..", "test", "exabgp-compat", "etc"),
			filepath.Join("..", "..", "..", "test", "exabgp-compat", "old-4.2", "etc"),
			filepath.Join("..", "..", "..", "test", "exabgp-compat", "old-5.0", "etc"),
		}
		knownMalformedOld := map[string]string{
			"old-5.0/conf-extended-attributes.conf": "closes no section",
			"old-5.0/conf-generic-attribute.conf":   "clear the Optional bit",
			"old-5.0/conf-split.conf":               "unexpected EOF",
		}
		total := 0
		for _, dir := range corpusDirs {
			dirLabel := filepath.Base(filepath.Dir(dir))
			entries, err := os.ReadDir(dir)
			if err != nil {
				if os.IsNotExist(err) {
					continue
				}
				t.Fatalf("read corpus dir %s: %v", dir, err)
			}
			for _, entry := range entries {
				if entry.IsDir() {
					continue
				}
				if !strings.HasSuffix(entry.Name(), ".conf") {
					continue
				}
				total++
				path := filepath.Join(dir, entry.Name())
				key := dirLabel + "/" + entry.Name()
				data, err := os.ReadFile(path) //nolint:gosec // Test corpus fixture path.
				if err != nil {
					t.Errorf("read %s: %v", path, err)
					continue
				}

				tree, err := ParseExaBGPConfig(string(data))
				if err != nil {
					if wantErr, known := knownMalformedOld[key]; known {
						assert.Contains(t, err.Error(), wantErr, "parse %s", path)
						continue
					}
					t.Errorf("parse %s: %v", path, err)
					continue
				}

				_, err = MigrateFromExaBGPWithOptions(tree, MigrateOptions{IgnoreProcessEnv: true})
				if err != nil {
					if wantErr, known := knownMalformedOld[key]; known {
						assert.Contains(t, err.Error(), wantErr, "migrate %s", path)
						continue
					}
					t.Errorf("migrate %s: every node in valid compat corpus must be consumed: %v", path, err)
				}
			}
		}
		require.Positive(t, total, "expected at least one ExaBGP compat config in corpus")
	})

	t.Run("parsed-untranslated-api-receive-entry-refused", func(t *testing.T) {
		const input = `
process p1 {
	run ./p1.py;
}
neighbor 10.0.0.1 {
	local-as 65001;
	peer-as 65002;
	api {
		processes [ p1 ];
		receive {
			update;
			unknown-exabgp-event;
		}
	}
}
`
		tree, err := ParseExaBGPConfig(input)
		require.NoError(t, err, "parse")

		_, err = MigrateFromExaBGP(tree)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "neighbor 10.0.0.1")
		assert.Contains(t, err.Error(), "unknown-exabgp-event")
		assert.Contains(t, err.Error(), "docs/exabgp/exabgp-migration.md")
	})

	t.Run("injected-untranslated-nodes-refused-with-path-and-fix", func(t *testing.T) {
		cases := []struct {
			name     string
			mutate   func(tree *config.Tree)
			wantPath string
		}{
			{
				name: "top-level-leaf",
				mutate: func(tree *config.Tree) {
					tree.Set("untranslated-global", "1")
				},
				wantPath: "untranslated-global",
			},
			{
				name: "neighbor-leaf",
				mutate: func(tree *config.Tree) {
					tree.GetList("neighbor")["10.0.0.1"].Set("mystery-knob", "on")
				},
				wantPath: "neighbor 10.0.0.1 > mystery-knob",
			},
			{
				name: "capability-unknown-keyword",
				mutate: func(tree *config.Tree) {
					capTree := tree.GetList("neighbor")["10.0.0.1"].GetOrCreateContainer("capability")
					capTree.Set("future-cap", "enable")
				},
				wantPath: "neighbor 10.0.0.1 > capability > future-cap",
			},
			{
				name: "inherited-template-untranslated-leaf",
				mutate: func(tree *config.Tree) {
					tmpl := config.NewTree()
					tmpl.Set("local-as", "65001")
					tmpl.Set("template-only-unknown", "yes")
					tree.GetOrCreateContainer("template").AddListEntry("neighbor", "base", tmpl)
					tree.GetList("neighbor")["10.0.0.1"].SetSlice("inherit", []string{"base"})
				},
				wantPath: "neighbor 10.0.0.1 > template-only-unknown",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				tree, err := ParseExaBGPConfig(`
neighbor 10.0.0.1 {
	local-as 65001;
	peer-as 65002;
}
`)
				require.NoError(t, err)
				tc.mutate(tree)

				_, err = MigrateFromExaBGP(tree)
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantPath)
				assert.Contains(t, err.Error(), "cannot be migrated")
				assert.Contains(t, err.Error(), "docs/exabgp/exabgp-migration.md")
			})
		}
	})
}

// TestMigrateWritesBridgeFamilies verifies that `ze exabgp migrate` always
// emits explicit `--family` flags on the `ze exabgp plugin` wrapper run line:
// explicit neighbor families, `family { minimal; }`, `family { all; }`, and
// omitted `family` blocks all expand to explicit `--family` flags matching the
// peer's negotiated families.
//
// VALIDATES: AC-3.
// PREVENTS: extractNeighborCaps leaving Families empty for omitted or `all`
// family blocks so the wrapper narrows silently to ipv4/unicast alone.
func TestMigrateWritesBridgeFamilies(t *testing.T) {
	t.Run("explicit-families", func(t *testing.T) {
		const input = `
process helper {
	run ./helper.py;
}
neighbor 10.0.0.1 {
	local-as 65001;
	peer-as 65002;
	family {
		ipv6 unicast;
		ipv4 mpls-vpn;
	}
	api {
		processes [ helper ];
	}
}
`
		out := migrateSource(t, input)
		assert.Contains(t, out, `run "ze exabgp plugin --family ipv4/mpls-vpn --family ipv6/unicast --api-endpoint helper=helper ./helper.py"`)
	})

	t.Run("family-all-expands-explicit-flags", func(t *testing.T) {
		const input = `
process helper {
	run ./helper.py;
	encoder json;
}
neighbor 10.0.0.1 {
	local-as 65001;
	peer-as 65002;
	family {
		all;
	}
	api {
		processes [ helper ];
	}
}
`
		out := migrateSource(t, input)
		wantRun := `run "ze exabgp plugin ` + wantAllFamilyFlags() + ` --encoder json --api-endpoint helper=helper ./helper.py"`
		assert.Contains(t, out, wantRun)
	})

	t.Run("omitted-family-expands-explicit-flags", func(t *testing.T) {
		const input = `
process helper {
	run ./helper.py;
}
neighbor 10.0.0.1 {
	local-as 65001;
	peer-as 65002;
	api {
		processes [ helper ];
	}
}
`
		out := migrateSource(t, input)
		wantRun := `run "ze exabgp plugin ` + wantAllFamilyFlags() + ` --api-endpoint helper=helper ./helper.py"`
		assert.Contains(t, out, wantRun)
	})

	t.Run("ipv6-minimal-expands-ipv6-unicast", func(t *testing.T) {
		const input = `
process helper {
	run ./helper.py;
}
neighbor 2001:db8::1 {
	local-as 65001;
	peer-as 65002;
	family {
		minimal;
	}
	api {
		processes [ helper ];
	}
}
`
		out := migrateSource(t, input)
		assert.Contains(t, out, `run "ze exabgp plugin --family ipv6/unicast --api-endpoint helper=helper ./helper.py"`)
	})
}
