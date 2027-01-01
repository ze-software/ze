// Design: docs/architecture/core-design.md -- runtime state belongs in managed storage
//
// Package archfspersistence refuses raw runtime-state writes and live-store bypasses.
// The raw-write rule scans components, plugins and cmd/ze; core crash/audit
// infrastructure remains outside that rule. The live-zefs-open rule also scans
// internal/core: a credential reader is not allowed to bypass managed storage.
// Only the storage package and explicitly named artifact producers may use the
// pkg/zefs blob constructors, including rooted and acquired-descriptor forms.

package archfspersistence

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ze-software/ze/internal/le/population"
)

// scanRoots includes core and internal/test for the live-store rule only: a
// runner or fixture that seeds a live blob is refused, its raw scratch writes are not.
var scanRoots = []string{"internal/plugins", "internal/component", "cmd/ze", "internal/core", "internal/test"}

// blobArtifactAllowlist is separate from raw-write exemptions: exporting a file
// does not authorize opening the live store behind Storage.
var blobArtifactAllowlist = map[string]string{
	"internal/plugins/debug/profile.go": "debug.zefs profile artifact",
}

// dirAllowlist exempts whole subsystems whose every write is legitimately a
// non-state file. Prefixes are matched against the repo-relative slash path.
//
// It carries the reason as a value rather than a trailing comment. The
// exemption accounting then prints WHY beside a rule it asks about.
var dirAllowlist = map[string]string{
	"internal/component/config/storage/": "the storage abstraction itself",
}

// segmentAllowlist exempts a path SEGMENT wherever it appears. A test-helper
// package writes fixtures rather than daemon state.
// "/mock/" sat beside "/testing/" until 2026-09-02 and suppressed nothing: no
// mock directory exists under the scan roots, so the rule cannot fire. It
// comes back, with a reason written then, the day one does.
var segmentAllowlist = map[string]string{
	"/testing/": "test-helper package: writes fixtures, not daemon state",
}

// exemptionRules is every rule the three tables hold, under one key space. The
// accounting then asks which of them still suppress a write.
//
// The three key shapes cannot collide. A file key ends in .go. A directory key
// ends in "/" and starts with a root name. A segment key starts with "/".
func exemptionRules() map[string]string {
	rules := make(map[string]string, len(fileAllowlist)+len(dirAllowlist)+len(segmentAllowlist)+len(blobArtifactAllowlist))
	for _, table := range []map[string]string{fileAllowlist, dirAllowlist, segmentAllowlist} {
		maps.Copy(rules, table)
	}
	for path, reason := range blobArtifactAllowlist {
		rules["live-zefs-open:"+path] = reason
	}
	return rules
}

// fileAllowlist maps a repo-relative .go path to the reason its raw filesystem
// writes are legitimate (kernel knob, ephemeral scratch, external artifact, or
// config-storage machinery -- never daemon state that belongs in zefs). Add an
// entry ONLY after confirming the write does not persist runtime state.
//
// An entry is owed only where it SUPPRESSES a write. Four entries were removed
// on 2026-09-02 because their files no longer hold a write primitive at all:
// config/cli/cmd_fmt.go, config/cli/cmd_migrate.go, imageserver/handler.go and
// imageserver/register.go. Each still names a real file, so an existence check
// would have passed every one of them.
var fileAllowlist = map[string]string{
	// --- kernel / device control interfaces (must stay raw) ---
	"internal/plugins/ntp/clock_linux.go":                             "writes the /dev/rtc0 hardware clock",
	"internal/plugins/host-cmd/cmd/storage_grow_linux.go":             "opens the persistent storage's block device read-write to grow its GPT partition and ext4 file system (request host storage grow); a disk, not daemon state",
	"internal/component/host/tuning_linux.go":                         "sysfs cpu governor + procfs IRQ affinity",
	"internal/component/iface/offload_linux.go":                       "sysfs/ethtool offload knobs",
	"internal/component/sysctl/backend_linux.go":                      "/proc/sys sysctl writes",
	"internal/component/ike/dataplane/espform_tun_linux.go":           "ze-espform procfs disable_policy/rp_filter kernel controls; the conf/default write-access probe opens and closes without changing a value",
	"internal/plugins/vrrp/dataplane_linux.go":                        "/proc/sys/net/ipv4/conf arp_ignore/arp_filter/rp_filter knobs for the virtual-MAC dataplane; procfs scalars, no runtime state",
	"internal/plugins/iface/netlink/addr_primary.go":                  "/proc/sys/net/ipv4/conf promote_secondaries knob so deleting a primary IPv4 address does not flush its same-subnet secondaries; procfs scalar, no runtime state",
	"internal/plugins/flowexport/conntrack_setup_appliance_linux.go":  "procfs nf_conntrack_acct sysctl on the appliance (ze_appliance conntrack init)",
	"internal/plugins/fib/kernel/labelspace_linux.go":                 "writes /proc/sys/net/mpls/platform_labels (via writeFile test seam) to enable the kernel MPLS label table before programming the first label; procfs scalar, no runtime state",
	"internal/component/kernelcap/probe_linux.go":                     "writes /proc/sys/net/mpls/platform_labels (via writeFile test seam) inside a throwaway mount+network namespace to probe kernel MPLS support; procfs scalar, no runtime state",
	"internal/component/vpp/dpdk.go":                                  "sysfs PCI/VFIO/hugepage knobs",
	"internal/component/l2tp/ppp/kernel/created_channel_linux.go":     "opens the /dev/ppp kernel device for original PPP channel capture",
	"internal/component/l2tp/ppp/kernel/created_unit_linux.go":        "opens the /dev/ppp kernel device for original PPP unit creation",
	"internal/component/l2tp/ppp/kernel/original_attachment_linux.go": "opens the /dev/ppp kernel device to probe kernel PPP attachment support",
	"internal/component/cli/client/main.go":                           "opens /dev/tty (operator terminal)",
	"internal/component/cli/sshclient/terminal.go":                    "opens /dev/tty (operator terminal, moved from internal/core/ssh/client in the storage-1 cutover)",
	"internal/component/command/pipe_save.go":                         "`| save <path>` writes ONE answer to a path the operator typed, in the operator's own process. It is not daemon state and it never goes through the storage layer: the point of the operator is to put a rendering where the operator asked for it. It is refused where the daemon expands the chain, so a remote caller cannot reach this write (see the file header)",
	"internal/plugins/iface/vpp/host_netns_linux.go":                  "writes /proc/sys/net/ipv6/conf/<device>/<leaf> procfs scalars inside the host network namespace; procfs scalar, not daemon runtime state",
	// --- ephemeral scratch (pid/socket/probe/ready files, temp stores) ---
	"cmd/ze/hub/pidfile.go":     "runtime pidfile",
	"cmd/ze/hub/service_ssh.go": "ephemeral ssh listen-address handoff file",
	"cmd/ze/hub/main.go":        "test-readiness signal file (path from env)",
	"cmd/ze/pushed_inbox.go":    "renames or removes the configuration file an operator puts in the boot inbox; it writes no bytes, and the text itself goes to the store",
	// --- artifacts produced for external consumers (not our state) ---
	"internal/plugins/systemd/main.go":                       "systemd unit file consumed by systemd",
	"internal/plugins/skills/agent_hook.go":                  "local agent-skill setup edits external Claude/Codex settings owned by the operator; the daemon route returns a placement plan without writing",
	"internal/plugins/local/versions.go":                     "atomically renames an installed <zeHome>/<release> binary-version directory to a hidden dot-prefixed name before deleting it in ze uninstall version; manages release artifacts, not daemon runtime state",
	"internal/plugins/provision/staging.go":                  "netboot kernel/initrd/iPXE artifacts for PXE clients",
	"internal/component/support/support.go":                  "support bundle archive artifact",
	"internal/component/bgp/reactor/capture_replay.go":       "per-peer BGP protocol event capture: a JSONL diagnostic stream the operator hands to a developer, replayed by `le test replay` (internal/test/cli/cmd_replay.go). The daemon never reads it back, so it is not runtime state; statestore.Put takes a whole value and cannot carry a bounded, rotating, wire-rate stream",
	"internal/component/vpp/vpp.go":                          "/run/ze-vpp/cards consumed by the root card helper script",
	"internal/component/vpp/startfiles.go":                   "writes the files of one start of VPP in /run/ze-vpp (startup.conf, start-record, start-modules, start-check, start-refusal), which VPP, the start command, the daemon and ze doctor read; they name one process and are gone with the run folder at a reboot",
	"internal/component/vpp/vppoutput.go":                    "the log of what VPP prints without systemd, /run/ze-vpp/vpp-output: VPP holds the file open and appends, so Ze cuts it in place and keeps the one of the start before as vpp-output.before; Ze reads no state from it, and it is gone with the run folder at a reboot",
	"internal/component/cli/transcript.go":                   "operator CLI session transcript log",
	"internal/component/cli/schema_cache.go":                 "operator-local XDG schema bundle cache ($XDG_CACHE_HOME/ze/schemas/<hash>.json.gz) written by the remote CLI client, not daemon runtime state",
	"internal/component/config/system/resolv_linux.go":       "system /etc/resolv.conf for libc/other daemons",
	"internal/plugins/container/network/resolver.go":         "per-instance read-only /etc/resolv.conf mount under the container runtime tree",
	"internal/plugins/container/storeseam_zetest.go":         "zetest-only fixture image: writes the fixture's etc/passwd, never daemon state; no shipped build links it (//go:build zetest)",
	"internal/component/config/archive/archive.go":           "operator/external config backup artifact",
	"internal/component/config/system/selfupdate_archive.go": "unpacks verified release archive files into a staging directory under Ze home and atomically renames it to <zeHome>/<release>; installs executable release artifacts while update-history state stays in statestore",
	// --- config storage / editing machinery (the layer, not state) ---
	"internal/component/config/artifact/store.go":      "ephemeral private backup-workspace staging rename under MkdirTemp",
	"internal/component/config/artifact/transfer.go":   "ephemeral private backup-upload staging file under MkdirTemp (0700)",
	"internal/component/config/provider.go":            "config file save/serialize machinery",
	"internal/component/config/cli/cmd_edit.go":        "creates the config file / ephemeral ssh addr",
	"internal/component/config/cli/import_host_dns.go": "atomically renames temporary config file to the operator-selected local ze.conf path in one-shot ze config import-host-dns; config file write, not daemon runtime state",
	"internal/component/cli/editor.go":                 "generic atomic-write util (config editor)",
}

// zefsPkg names pkg/zefs in a Finding, and is its default import name.
const zefsPkg = "zefs"

// writeFileFunc is the WriteFile selector shared by os and io/ioutil.
const writeFileFunc = "WriteFile"

// zefsConstructors names every pkg/zefs entry point that opens a blob handle.
var zefsConstructors = map[string]bool{
	"Open": true, "OpenIn": true, "OpenFileIn": true, "Create": true, "CreateIn": true,
}

// osWriteFuncs are the os functions that indicate persistence. os.OpenFile is
// handled separately, and is flagged only with a write flag.
var osWriteFuncs = map[string]bool{
	writeFileFunc: true, "Create": true, "Rename": true, "Symlink": true, "Link": true,
}

// readSafeFlags are the os.OpenFile flag terms that cannot open a file for
// writing. A term outside this set is not provable, so the call is flagged.
var readSafeFlags = map[string]bool{
	"0": true, "O_RDONLY": true, "O_NONBLOCK": true, "O_CLOEXEC": true,
	"O_SYNC": true, "O_DSYNC": true, "O_NOCTTY": true, "O_NOFOLLOW": true,
	"O_DIRECTORY": true, "O_LARGEFILE": true,
}

// writeFlags are the os.OpenFile flag terms that prove the call opens for
// writing.
var writeFlags = []string{"O_WRONLY", "O_RDWR", "O_CREATE", "O_APPEND", "O_TRUNC"}

// scanFloor is the least non-test Go files the walk must read before the gate
// believes it saw the tree. This checkout carried 3152 on 2026-08-26, so the
// floor fires on a tree that was never read rather than on one that shrank.
const scanFloor = 500

// Check walks tree's runtime code and answers every raw filesystem write that
// is not allowlisted.
//
// floor is a parameter rather than a constant because a fixture tree holds a
// handful of files: le passes scanFloor and a test passes 0.
func Check(tree string, floor int) (Findings, error) {
	findings, _, err := check(tree, floor)
	return findings, err
}

// CheckCheckout is Check plus the accounting over the exemption rules
// themselves, for a caller that is judging the real repository.
//
// The two are separate for the reason floor is a parameter. Over a fixture, a
// rule that suppresses nothing means the tree does not hold that code. Over the
// checkout it means an exemption that has stopped doing anything. Only the
// caller knows which tree it handed over.
func CheckCheckout(tree string, floor int) (Findings, error) {
	findings, matched, err := check(tree, floor)
	if err != nil {
		return nil, err
	}
	coverage, err := population.Exemptions("fs-persistence allowlist", exemptionRules(), matched)
	if err != nil {
		return nil, err
	}
	if len(coverage.Unexcused) != 0 {
		return nil, fmt.Errorf("%w: %s -- delete the rule, or correct the path it was meant to name",
			ErrDeadAllowlistEntry, strings.Join(coverage.Unexcused, ", "))
	}
	return findings, nil
}

// ErrDeadAllowlistEntry names an exemption rule that suppressed no raw write in
// the tree the walk just read.
var ErrDeadAllowlistEntry = errors.New("an fs-persistence allowlist rule suppresses nothing")

func check(tree string, floor int) (Findings, map[string]bool, error) {
	var all Findings
	read := 0
	matched := make(map[string]bool, len(fileAllowlist))
	fset := token.NewFileSet()

	for _, root := range scanRoots {
		base := filepath.Join(tree, filepath.FromSlash(root))
		err := filepath.WalkDir(base, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			relPath, relErr := filepath.Rel(tree, path)
			if relErr != nil {
				return relErr
			}
			rel := filepath.ToSlash(relPath)
			read++
			// An exempt file is scanned rather than skipped, and its writes are
			// then dropped. Skipping would make "this rule did work" mean only
			// "a file exists under it", which stays true for a rule whose file
			// stopped making the raw write it was excused for.
			found, scanErr := ScanFile(fset, path, rel)
			if scanErr != nil {
				return scanErr
			}
			for _, finding := range found {
				if finding.Pkg == zefsPkg {
					if strings.HasPrefix(rel, "internal/component/config/storage/") {
						matched["internal/component/config/storage/"] = true
						continue
					}
					if _, exempt := blobArtifactAllowlist[rel]; exempt {
						matched["live-zefs-open:"+rel] = true
						continue
					}
					all = append(all, finding)
					continue
				}
				if strings.HasPrefix(rel, "internal/core/") {
					continue // The raw-write rule excludes core crash/audit machinery.
				}
				if strings.HasPrefix(rel, "internal/test/") {
					continue // Test harnesses write their own scratch; only the live-store rule reads them.
				}
				if rule, exempt := AllowlistedBy(rel); exempt {
					matched[rule] = true
					continue
				}
				all = append(all, finding)
			}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}

	if read < floor {
		return nil, nil, fmt.Errorf("the walk read %d non-test Go files under %s, below the floor of %d: this tree was not read", read, tree, floor)
	}

	sort.Slice(all, func(i, j int) bool {
		if all[i].File != all[j].File {
			return all[i].File < all[j].File
		}
		return all[i].Line < all[j].Line
	})
	return all, matched, nil
}

// Allowlisted reports whether a repo-relative path's raw writes are declared
// legitimate.
func Allowlisted(rel string) bool {
	_, exempt := AllowlistedBy(rel)
	return exempt
}

// AllowlistedBy answers the rule that exempts rel, and whether one does.
//
// It names WHICH rule because the rules are a population of their own. One that
// suppresses no write is an exemption nobody rechecked. It keeps declaring a raw
// write legitimate for whatever code arrives at that path next. The walk is the
// only producer that can tell.
func AllowlistedBy(rel string) (string, bool) {
	if _, ok := fileAllowlist[rel]; ok {
		return rel, true
	}
	for segment := range segmentAllowlist {
		if strings.Contains(rel, segment) {
			return segment, true
		}
	}
	for prefix := range dirAllowlist {
		if strings.HasPrefix(rel, prefix) {
			return prefix, true
		}
	}
	return "", false
}

// ScanFile answers raw filesystem writes and references to pkg/zefs blob
// constructors in one file. rel is the repo-relative name the finding carries.
func ScanFile(fset *token.FileSet, path, rel string) ([]Finding, error) {
	src, err := os.ReadFile(path) //nolint:gosec // repository path
	if err != nil {
		return nil, err
	}
	file, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", rel, err)
	}

	osNames, ioutilNames := importNames(file)
	zefsNames := make(map[string]bool)
	for _, imported := range file.Imports {
		if strings.Trim(imported.Path.Value, "\"") != "github.com/ze-software/ze/pkg/zefs" {
			continue
		}
		name := zefsPkg
		if imported.Name != nil {
			name = imported.Name.Name
		}
		zefsNames[name] = true
	}
	lines := strings.Split(string(src), "\n")

	handledSelectors := make(map[*ast.SelectorExpr]bool)
	var out []Finding
	ast.Inspect(file, func(node ast.Node) bool {
		// Inspect references as well as calls, so f := blob.OpenFileIn or
		// var writeFile = os.WriteFile cannot hide the bypass. Import aliases
		// resolve by their declared package path.
		var matchPos token.Pos
		var pkg, fn string
		if selector, ok := node.(*ast.SelectorExpr); ok {
			if zefsNames[identName(selector.X)] {
				if zefsConstructors[selector.Sel.Name] {
					line := fset.Position(selector.Pos()).Line
					out = append(out, Finding{File: rel, Line: line, Pkg: zefsPkg, Fn: selector.Sel.Name, Code: "live-zefs-open: " + strings.TrimSpace(lines[line-1])})
				}
			}
			if !handledSelectors[selector] {
				selPkg := identName(selector.X)
				selFn := selector.Sel.Name
				if osNames[selPkg] {
					if osWriteFuncs[selFn] {
						matchPos = selector.Pos()
						pkg = selPkg
						fn = selFn
					}
					if selFn == "OpenFile" {
						matchPos = selector.Pos()
						pkg = selPkg
						fn = selFn
					}
				}
				if ioutilNames[selPkg] {
					if selFn == writeFileFunc {
						matchPos = selector.Pos()
						pkg = selPkg
						fn = selFn
					}
				}
			}
		}
		if ident, ok := node.(*ast.Ident); ok {
			if zefsNames["."] {
				if ident.Obj == nil {
					if zefsConstructors[ident.Name] {
						line := fset.Position(ident.Pos()).Line
						out = append(out, Finding{File: rel, Line: line, Pkg: zefsPkg, Fn: ident.Name, Code: "live-zefs-open: " + strings.TrimSpace(lines[line-1])})
					}
				}
			}
		}
		if call, ok := node.(*ast.CallExpr); ok {
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			callPkg := identName(selector.X)
			callFn := selector.Sel.Name
			switch {
			case osNames[callPkg] && callFn == "OpenFile":
				handledSelectors[selector] = true
				// Flag unless the flag argument is provably read-only; a variable
				// or computed flag (os.OpenFile(p, mode, 0)) is treated
				// conservatively.
				if openFileIsReadOnly(src, fset, call) {
					return true
				}
				matchPos = call.Pos()
				pkg = callPkg
				fn = callFn
			case osNames[callPkg] && osWriteFuncs[callFn]:
				handledSelectors[selector] = true
				matchPos = call.Pos()
				pkg = callPkg
				fn = callFn
			case ioutilNames[callPkg] && callFn == writeFileFunc:
				handledSelectors[selector] = true
				matchPos = call.Pos()
				pkg = callPkg
				fn = callFn
			default:
				return true
			}
		}
		if !matchPos.IsValid() {
			return true
		}
		line := fset.Position(matchPos).Line
		code := ""
		if line >= 1 && line <= len(lines) {
			code = strings.TrimSpace(lines[line-1])
		}
		out = append(out, Finding{File: rel, Line: line, Pkg: pkg, Fn: fn, Code: code})
		return true
	})
	return out, nil
}

// importNames answers the local names of the os and io/ioutil imports, so an
// aliased import (import fsys "os") is not invisible to the selector match.
func importNames(file *ast.File) (osNames, ioutilNames map[string]bool) {
	osNames = map[string]bool{}
	ioutilNames = map[string]bool{}
	for _, imported := range file.Imports {
		path := strings.Trim(imported.Path.Value, `"`)
		name := ""
		if imported.Name != nil {
			name = imported.Name.Name
		}
		switch path {
		case "os":
			if name == "" {
				name = "os"
			}
			osNames[name] = true
		case "io/ioutil":
			if name == "" {
				name = "ioutil"
			}
			ioutilNames[name] = true
		}
	}
	return osNames, ioutilNames
}

// identName answers the name of an identifier expression, and the empty string
// for anything else.
func identName(expr ast.Expr) string {
	if ident, ok := expr.(*ast.Ident); ok {
		return ident.Name
	}
	return ""
}

// openFileIsReadOnly reports whether an os.OpenFile call's flag argument (the
// second) is PROVABLY read-only -- exactly os.O_RDONLY (any package alias) or
// the literal 0. Anything else (a write flag, a variable, a computed or numeric
// flag) is treated as a potential write and flagged, so a persister cannot hide
// behind a computed flag.
func openFileIsReadOnly(src []byte, fset *token.FileSet, call *ast.CallExpr) bool {
	if len(call.Args) < 2 {
		return false // unusual shape: not provably read-only, so it is flagged
	}
	arg := call.Args[1]
	start := fset.Position(arg.Pos()).Offset
	end := fset.Position(arg.End()).Offset
	if start < 0 || end > len(src) || start >= end {
		return false
	}
	flags := strings.TrimSpace(string(src[start:end]))

	// A write flag anywhere means it is definitely a write.
	for _, flag := range writeFlags {
		if strings.Contains(flags, flag) {
			return false
		}
	}
	// Provably read-only only if EVERY or-ed term is a known read-safe flag (or
	// 0); a variable or unrecognized term is not provable.
	for term := range strings.SplitSeq(flags, "|") {
		trimmed := strings.TrimSpace(term)
		if dot := strings.LastIndex(trimmed, "."); dot >= 0 {
			trimmed = trimmed[dot+1:] // strip package qualifier: os.O_RDONLY -> O_RDONLY
		}
		if !readSafeFlags[trimmed] {
			return false
		}
	}
	return true
}
