// VALIDATES: native preview answers stay useful with a large input population.
// PREVENTS: recursively printing the full manifest during preparation or check.
package buildpreview

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

// VALIDATES: the JSON answer of `le build preview run` and `check`, and its
// table, keep the bundle's identity and stay bounded over 10000 inputs.
// PREVENTS: either form expanding the source manifest.
// Method: the line is read and rendered by the two calls leroot.Run makes,
// command.ReadLocalLine and LocalLine.Render, after leroot.ActionsOf has
// recorded the action verbs as command paths, as it has in every le process.
func TestPreviewCommandAnswersSummarizeInsteadOfDumpingInputs(t *testing.T) {
	root, deps := fixture(t)
	initial, err := deps.source(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	initial.Inputs = make([]Input, 10000)
	for index := range initial.Inputs {
		initial.Inputs[index] = Input{Path: fmt.Sprintf("runtime-population/file-%05d.go", index), SHA256: strings.Repeat("a", 64)}
	}
	initial.Inputs = append(initial.Inputs, fixtureModuleInput(t, root), fixtureLicense(t, root), fixturePinInput(t, root))
	initial.Digest = sourceDigest(inputDigest(initial.Inputs), initial.Toolchain, initial.Tags)
	deps.source = func(context.Context, string) (Source, error) { return initial, nil }
	output := filepath.Join(t.TempDir(), "preview")
	answers := []struct {
		name string
		run  func() (any, int)
	}{
		{"run", func() (any, int) { return runPreview(t.Context(), root, output, false, 0, deps) }},
		{"check", func() (any, int) { return checkPreview(output, deps.inspect) }},
	}
	if _, declared := leroot.ActionsOf(area); !declared {
		t.Fatalf("le %s registers no action table", area)
	}
	var original []byte
	for _, action := range answers {
		t.Run(action.name, func(t *testing.T) {
			answer, code := action.run()
			if code != 0 {
				t.Fatalf("%s command exited %d", action.name, code)
			}
			if _, full := answer.(Manifest); full {
				t.Fatal("command returned the full source manifest")
			}
			body, err := json.Marshal(answer)
			if err != nil {
				t.Fatal(err)
			}
			var data map[string]any
			if err := json.Unmarshal(body, &data); err != nil {
				t.Fatal(err)
			}
			if data["directory"] != output || data["manifest"] != filepath.Join(output, "manifest.json") || data["checksums"] != filepath.Join(output, "SHA256SUMS") {
				t.Fatalf("command omitted usable output paths: %s", body)
			}
			if data["version"] != versionOf(t, initial) || data["channel"] != "preview" || data["published"] != false {
				t.Fatalf("command omitted preview identity: %s", body)
			}
			source, ok := data["source"].(map[string]any)
			if !ok || source["commit"] != initial.Commit || source["digest"] != initial.Digest || source["dirty"] != initial.Dirty || source["input-count"] != float64(len(initial.Inputs)) {
				t.Fatalf("command omitted bounded source identity: %s", body)
			}
			artifacts, ok := data["artifacts"].([]any)
			if !ok {
				t.Fatalf("command omitted artifact inventory: %s", body)
			}
			if len(artifacts) != fixtureArtifacts {
				t.Fatalf("command returned %d artifacts, want %d", len(artifacts), fixtureArtifacts)
			}
			names := make(map[string]bool)
			for _, raw := range artifacts {
				artifact, ok := raw.(map[string]any)
				if !ok {
					t.Fatalf("invalid command artifact %v", raw)
				}
				name, ok := artifact["file"].(string)
				if !ok {
					t.Fatalf("command artifact omitted file name: %v", raw)
				}
				names[name] = true
			}
			for _, arch := range []string{"amd64", "arm64"} {
				for _, extension := range []string{"", ".tar.gz", ".deb"} {
					name := "ze-" + versionOf(t, initial) + "-linux-" + arch + extension
					if !names[name] {
						t.Errorf("command omitted %s from its inventory", name)
					}
				}
			}
			for _, name := range []string{"ze-" + versionOf(t, initial) + "-linux-arm64-lab", "vpp-bundle.json", fixtureSourceName} {
				if !names[name] {
					t.Errorf("command omitted %s from its inventory", name)
				}
			}
			if source["vpp"] != fixtureVPPVersion {
				t.Errorf("command names VPP %v, want %s", source["vpp"], fixtureVPPVersion)
			}
			line, message := command.ReadLocalLine(leroot.CommandPath(area)+" "+action.name, "table")
			if message != "" {
				t.Fatal(message)
			}
			rendered := line.Render(string(body))
			if command.IsPipeError(rendered) {
				t.Fatal(rendered)
			}
			for _, text := range []string{string(body), rendered} {
				if len(text) > 32768 || strings.Count(text, "\n") > 120 || strings.Contains(text, "runtime-population/") {
					t.Fatalf("command expanded source population: bytes=%d lines=%d", len(text), strings.Count(text, "\n"))
				}
				if !strings.Contains(text, versionOf(t, initial)) || !strings.Contains(text, "manifest.json") {
					t.Fatal("rendered summary lost version or manifest location")
				}
			}
			stored, err := os.ReadFile(filepath.Join(output, "manifest.json"))
			if err != nil {
				t.Fatal(err)
			}
			var manifest Manifest
			if err := json.Unmarshal(stored, &manifest); err != nil {
				t.Fatal(err)
			}
			if len(manifest.Source.Inputs) != len(initial.Inputs) {
				t.Fatal("concise answer discarded the full retained provenance")
			}
			if action.name == "run" {
				original = stored
			} else if !bytes.Equal(stored, original) {
				t.Fatal("checking rewrote the full manifest")
			}
		})
	}
}
