// Design: docs/architecture/config/environment.md -- system log subsystem validation and A-3 init catalog proof

package infra_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // Link all compiled-in schemas and registrations.
	"github.com/ze-software/ze/internal/core/slogutil"
)

// VALIDATES: AC-10, AC-12 -- system/log/subsystem and system/log/syslog/subsystem
// refuse removed bgp.reactor* names and typos with a closest-match suggestion,
// while accepting renamed canonical subsystems.
// PREVENTS: Silent acceptance of removed reactor names or misspelled subsystems.
func TestSystemLogSubsystemRejectsTypoAndRemovedReactorName(t *testing.T) {
	refused := []struct {
		name           string
		cfg            string
		wantSuggestion string
	}{
		{
			name:           "removed bgp.reactor",
			cfg:            "system { log { subsystem { bgp.reactor debug; } } }\n",
			wantSuggestion: `did you mean "bgp"?`,
		},
		{
			name:           "removed bgp.reactor.peer",
			cfg:            "system { log { subsystem { bgp.reactor.peer debug; } } }\n",
			wantSuggestion: `did you mean "bgp.peer"?`,
		},
		{
			name:           "typo bgp.reator",
			cfg:            "system { log { subsystem { bgp.reator debug; } } }\n",
			wantSuggestion: `did you mean "bgp`,
		},
		{
			name:           "syslog removed bgp.reactor",
			cfg:            "system { log { syslog { subsystem { bgp.reactor local7; } } } }\n",
			wantSuggestion: `did you mean "bgp"?`,
		},
		{
			name:           "syslog typo bgp.reator",
			cfg:            "system { log { syslog { subsystem { bgp.reator local7; } } } }\n",
			wantSuggestion: `did you mean "bgp`,
		},
	}

	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			_, err := config.ReadConfig(tc.cfg, "refused.conf", nil)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantSuggestion)
		})
	}

	accepted := `
system {
    log {
        subsystem {
            bgp info;
            bgp.session debug;
            bgp.peer debug;
            daemon.reload info;
            update.check info;
            dns.resolv debug;
        }
        syslog {
            subsystem {
                bgp local7;
                daemon.reload local6;
                dns.resolv local5;
            }
        }
    }
}
`
	_, err := config.ReadConfig(accepted, "accepted.conf", nil)
	require.NoError(t, err, "canonical renamed subsystems must be accepted")
}

// VALIDATES: Assumption A-3 -- every constant-literal slogutil.Logger,
// slogutil.LazyLogger, slogutil.LazyLoggerWithDesc, and slogutil.LoggerWithDesc
// call in non-test production Go files under internal/ and cmd/ze/ is present
// in slogutil.RegisteredSubsystems() before main() runs, with a non-empty
// description and zero stale bgp.reactor* / hub.* / update-check / self-update
// / resolv names.
// PREVENTS: Unregistered lazy loggers triggering false boot-time unknown-key
// warnings or being omitted from show log levels and config completion.
func TestEveryProductionLoggerIsRegisteredInStartupCatalog(t *testing.T) {
	root := findRepoRoot(t)

	registered := make(map[string]string)
	for _, info := range slogutil.RegisteredSubsystems() {
		registered[info.Name] = info.Description
	}
	require.NotEmpty(t, registered, "startup subsystem catalog must be populated at init()")

	fset := token.NewFileSet()
	scanned := 0
	foundCalls := 0
	var missing []string
	var undescribed []string
	var stale []string
	seenMissing := make(map[string]bool)
	seenUndescribed := make(map[string]bool)

	for _, relRoot := range []string{"internal", filepath.Join("cmd", "ze")} {
		absRoot := filepath.Join(root, relRoot)
		err := filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				rel, err := filepath.Rel(root, path)
				if err != nil {
					return err
				}
				relSlash := filepath.ToSlash(rel)
				if relSlash == "internal/test" || relSlash == "internal/le" || relSlash == "internal/chaos" {
					return filepath.SkipDir
				}
				return nil
			}
			name := d.Name()
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}

			file, parseErr := parser.ParseFile(fset, path, nil, 0)
			if parseErr != nil {
				return parseErr
			}
			scanned++

			relPath, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			relPath = filepath.ToSlash(relPath)

			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) == 0 {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				pkgIdent, ok := sel.X.(*ast.Ident)
				if !ok || pkgIdent.Name != "slogutil" {
					return true
				}
				switch sel.Sel.Name {
				case "Logger", "LazyLogger", "LazyLoggerWithDesc", "LoggerWithDesc":
				default:
					return true
				}
				lit, ok := call.Args[0].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				raw, unquoteErr := strconv.Unquote(lit.Value)
				if unquoteErr != nil || raw == "" {
					return true
				}
				foundCalls++

				if isStaleSubsystemLiteral(raw) {
					stale = append(stale, relPath+":"+strconv.Itoa(fset.Position(call.Pos()).Line)+" ("+raw+")")
				}

				canonical := slogutil.CanonicalSubsystemName(raw)
				desc, ok := registered[canonical]
				if !ok {
					if !seenMissing[canonical] {
						seenMissing[canonical] = true
						missing = append(missing, canonical+" at "+relPath+":"+strconv.Itoa(fset.Position(call.Pos()).Line))
					}
					return true
				}
				if strings.TrimSpace(desc) == "" && !seenUndescribed[canonical] {
					seenUndescribed[canonical] = true
					undescribed = append(undescribed, canonical+" at "+relPath+":"+strconv.Itoa(fset.Position(call.Pos()).Line))
				}
				return true
			})
			return nil
		})
		require.NoError(t, err)
	}

	require.Greater(t, scanned, 100, "AST walk must scan production Go files")
	require.Greater(t, foundCalls, 50, "AST walk must find production slogutil logger calls")
	assert.Empty(t, stale, "production Go files must not use renamed/stale subsystem literals")
	assert.Empty(t, missing, "every production logger subsystem must be registered in slogutil.RegisteredSubsystems() at init()")
	assert.Empty(t, undescribed, "every production logger subsystem must carry a non-empty operator description")
}

func isStaleSubsystemLiteral(name string) bool {
	if name == "bgp.reactor" || strings.HasPrefix(name, "bgp.reactor.") {
		return true
	}
	if name == "hub" || strings.HasPrefix(name, "hub.") {
		return true
	}
	switch name {
	case "update-check", "self-update", "resolv", "resolve":
		return true
	default:
		return false
	}
}

func findRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not locate repository root containing go.mod")
		}
		dir = parent
	}
}
