// Design: docs/contributing/gh-pages.md -- check the rendered examples before upload
// Related: examplevalidator.go -- the offline Linux validation batch
package site

import (
	"archive/tar"
	"bytes"
	"encoding/base64"
	"io"
	"path/filepath"
	"slices"
	"testing"
)

// PREVENTS: a diagnostic quoted by Ze from being mistaken for another result.
func TestSiteExampleResultsPreserveOrder(t *testing.T) {
	const diagnostic = "unknown leaf\n2:0:"
	output := "0:0:\n1:1:" + base64.StdEncoding.EncodeToString([]byte(diagnostic+"\n")) + "\n2:0:\n"
	got, err := readExampleResults(output, 3)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"", diagnostic, ""}) {
		t.Fatalf("validation results = %q", got)
	}
}

// PREVENTS: a truncated batch, crash or timeout from clearing a page for publication.
func TestSiteExampleResultsRefuseBrokenBatches(t *testing.T) {
	for _, output := range []string{
		"",
		"0:0:\n",
		"0:0:\n1:0:",
		"0:0:\n0:0:\n",
		"1:0:\n0:0:\n",
		"0:0:\n1:0:\n2:0:\n",
		"0:0:\n1:0\n",
		"0:0:\n1:0:eA==\n",
		"0:0:\n1:1:\n",
		"0:0:\n1:1:invalid!\n",
		"0:0:\n1:137:eA==\n",
	} {
		if _, err := readExampleResults(output, 2); err == nil {
			t.Errorf("accepted incomplete or invalid batch %q", output)
		}
	}
}

// VALIDATES: the archive carries only the executable and literal, numbered
// inputs, including whitespace and text with a meaning to a shell.
func TestSiteExampleArchivePreservesBytes(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "test-ze")
	writeFixtureFile(t, binary, "binary")
	samples := []string{"# $(echo test)\n", "  # café"}
	var data bytes.Buffer
	if err := writeExampleArchive(&data, binary, samples); err != nil {
		t.Fatal(err)
	}
	archive := tar.NewReader(&data)
	for _, want := range []struct {
		name string
		mode int64
		body string
	}{
		{"ze", 0o500, "binary"},
		{"0.conf", 0o400, samples[0]},
		{"1.conf", 0o400, samples[1]},
	} {
		header, err := archive.Next()
		if err != nil {
			t.Fatal(err)
		}
		if header.Name != want.name {
			t.Fatalf("entry = %q, want %q", header.Name, want.name)
		}
		if header.Mode != want.mode {
			t.Errorf("%s mode = %o, want %o", want.name, header.Mode, want.mode)
		}
		body, err := io.ReadAll(archive)
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != want.body {
			t.Errorf("%s = %q, want %q", want.name, body, want.body)
		}
	}
	if _, err := archive.Next(); err != io.EOF {
		t.Fatalf("expected end of archive, got %v", err)
	}
}

// PREVENTS: validating a plugin declaration with network access or host mounts.
func TestSiteExampleContainerIsOffline(t *testing.T) {
	spec := exampleContainer(nil, "arm64", 3, false)
	if spec.Network != "none" {
		t.Errorf("network = %q", spec.Network)
	}
	if len(spec.Mounts) != 0 {
		t.Errorf("unexpected host mounts %v", spec.Mounts)
	}
	for _, flag := range []string{
		"--pull=never", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges",
		"--user=65534:65534", "--tmpfs=/work:exec,size=256m,mode=1777",
	} {
		if !slices.Contains(spec.Arguments, flag) {
			t.Errorf("missing container argument %q", flag)
		}
	}
	if spec.Timeout <= 0 {
		t.Errorf("unbounded validation batch")
	}
}
