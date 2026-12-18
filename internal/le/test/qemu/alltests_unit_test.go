// Design: docs/architecture/testing/qemu-integration.md -- what the guest's unit phase runs, and why only that

package testqemu

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/test/buildtag"
	testintegration "github.com/ze-software/ze/internal/le/test/integration"
)

// VALIDATES: the unit phase runs a package holding a Linux-only test, and
// leaves out one with none, one another phase runs, and one only a build host
// can run.
// PREVENTS: the phase compiling ./..., which filled the guest's /tmp and
// repeated the verify workflow in a system with no git and no GNU tar.
func TestGuestUnitPackagesFollowTheRule(t *testing.T) {
	root := t.TempDir()
	for path, text := range map[string]string{
		"internal/core/added/kernel_linux_test.go":           "package added\n",
		"internal/core/tagged/kernel_test.go":                "//go:build linux\n\npackage tagged\n",
		"internal/core/feature/kernel_test.go":               "//go:build linux && ze_bgp\n\npackage feature\n",
		"internal/core/portable/any_test.go":                 "package portable\n",
		"internal/core/everywhere/any_test.go":               "//go:build linux || darwin\n\npackage everywhere\n",
		"internal/core/docker/lab_linux_test.go":             "//go:build docker\n\npackage docker\n",
		"internal/core/network/dial_linux_test.go":           "package network\n",
		"internal/install/disk/disk_linux_test.go":           "package disk\n",
		"internal/le/tool/tool_linux_test.go":                "package tool\n",
		"internal/appliance/kernelbuilder/tar_linux_test.go": "package kernelbuilder\n",
		"cmd/ze/launcher_linux_test.go":                      "package main\n",
	} {
		file := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	got, err := guestUnitPackages(root, "ze_core ze_bgp")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"./internal/core/added", "./internal/core/feature", "./internal/core/tagged"}
	if !slices.Equal(got, want) {
		t.Errorf("the unit phase runs %v, want %v", got, want)
	}
}

// VALIDATES: over this tree the rule finds packages, every one exists, and
// every host exclusion hides a Linux-only test file and says why.
// PREVENTS: a derivation that silently answers nothing, and an exclusion kept
// after the package it names is gone.
func TestGuestUnitPackagesAreTheOnesTheGuestAddsTo(t *testing.T) {
	root := treeRoot(t)
	tags, err := testintegration.IntegrationTags(root)
	if err != nil {
		t.Fatal(err)
	}
	packages, err := guestUnitPackages(root, tags)
	if err != nil {
		t.Fatal(err)
	}
	if len(packages) == 0 {
		t.Fatal("the rule found no package, so the guest's unit phase would run nothing")
	}
	for _, pkg := range packages {
		if _, err := os.Stat(filepath.Join(root, pkg)); err != nil {
			t.Errorf("the unit phase names %s: %v", pkg, err)
		}
	}

	files, err := buildtag.TestFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	for pattern, reason := range hostTestPackages {
		if strings.TrimSpace(reason) == "" {
			t.Errorf("hostTestPackages gives no reason for %s", pattern)
		}
		hides := slices.ContainsFunc(files, func(file buildtag.TestFile) bool {
			return file.Needs(linuxTag) && covered(file.Dir, []string{pattern})
		})
		if !hides {
			t.Errorf("hostTestPackages names %s, which holds no Linux-only test file; delete the entry", pattern)
		}
	}
}
