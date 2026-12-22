// Design: docs/contributing/gh-pages.md -- external plugin examples before publication.
package site

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// PREVENTS: counting an entire batch as checked when a command stopped it before Ze ran.
func TestSiteBusRefusalStopsBatch(t *testing.T) {
	for _, kind := range []string{"ze", "ze-bus-external"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			page := `<code class="language-ze">bgp { router-id 192.0.2.1; }</code>
<code class="language-` + kind + `">bus { endpoint watcher { external { run "./watcher --other"; } } }</code>`
			writeFixtureFile(t, filepath.Join(root, "lab.html"), page)
			run := func(context.Context, string, []string, []string) ([]string, error) {
				t.Fatal("an unknown command reached the validator")
				return nil, nil
			}
			count, bad, err := checkSiteExamples(t.Context(), Paths{Output: root}, nil, run)
			if err != nil || count != 0 || len(bad) != 1 {
				t.Fatalf("count %d, refusals %v, error %v", count, bad, err)
			}
			if !strings.Contains(bad[0].Problem, "lab.html, Ze example 2 ("+kind+")") ||
				!strings.Contains(bad[0].Why, "./watcher --other") {
				t.Fatal(bad)
			}
		})
	}
}

// PREVENTS: accepting an external example after its endpoint disappears or a second one sneaks in.
func TestSiteBusRequiresOneExternalEndpoint(t *testing.T) {
	for _, body := range []string{
		"bus { endpoint rib { internal bgp-rib; } }",
		"bus { endpoint a { external { run ./watcher; } } endpoint b { external { run ./collector.py; } } }",
	} {
		err := checkSiteBusPrograms("ze-bus-external", body)
		if err == nil || !strings.Contains(err.Error(), "one external bus endpoint") {
			t.Fatalf("expected an endpoint count refusal for %q, got %v", body, err)
		}
	}
}

// VALIDATES: only the path the reader is told to replace changes before Ze reads the example.
// PREVENTS: accepting another command, or an excerpt that no longer names that path once.
func TestSiteBusScriptPlaceholder(t *testing.T) {
	const run = `run "/usr/local/bin/my-script";`
	const body = "bus {\n    endpoint rib { stale; }\n    endpoint my-script { external { " + run + " } }\n}\n"
	got, err := siteExampleInput("ze-bus-script", body)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(body, run, `run "./my-plugin";`, 1); got != want {
		t.Fatalf("script input %q, want %q", got, want)
	}
	valid := strings.Replace(got, "stale;", "internal bgp-rib;", 1)
	if err := checkSiteBusPrograms("ze-bus-script", valid); err != nil {
		t.Fatal(err)
	}
	if err := checkSiteBusPrograms("ze-bus-script", strings.Replace(valid, "./my-plugin", "./other", 1)); err == nil {
		t.Fatal("accepted an undeclared command")
	}
	for _, bad := range []string{
		strings.Replace(body, "my-script\";", "other\";", 1),
		body + body,
	} {
		if _, err := siteExampleInput("ze-bus-script", bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

// VALIDATES: the two migration examples can still query Ze's own bridge declaration.
func TestSiteBusMigrationCommands(t *testing.T) {
	for _, tc := range []struct{ kind, command string }{
		{"ze", "ze exabgp plugin --family ipv4/unicast --encoder json /path/to/my-plugin.py"},
		{"ze-exabgp", "ze exabgp plugin --family ipv4/unicast --encoder json python3 /opt/scripts/inject.py"},
	} {
		body := `bus { endpoint inject-routes { external { run "` + tc.command + `"; } } }`
		input, err := siteExampleInput(tc.kind, body)
		if err != nil {
			t.Fatal(err)
		}
		if err := checkSiteBusPrograms(tc.kind, input); err != nil {
			t.Fatal(err)
		}
	}
}

// PREVENTS: deriving a declaration from a typo in the published grants or omitting
// the program from the actual archive sent to Docker.
func TestSiteBusArchiveDeclarations(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "ze")
	writeFixtureFile(t, binary, "binary")
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	go streamExampleArchive(writer, binary, nil, done)
	data, err := io.ReadAll(reader)
	if streamErr := <-done; err != nil || streamErr != nil {
		t.Fatalf("read %v, stream %v", err, streamErr)
	}
	archive := tar.NewReader(bytes.NewReader(data))
	programs := make(map[string]string)
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Name == "ze" {
			continue
		}
		if header.Mode != 0o500 {
			t.Fatalf("%s mode = %o", header.Name, header.Mode)
		}
		script, err := io.ReadAll(archive)
		if err != nil {
			t.Fatal(err)
		}
		programs[header.Name] = string(script)
	}
	for _, name := range []string{"collector.py", "watcher", "looking-glass.py", "my-plugin", "my-plugin.py", "my-consumer", "configured-plugin"} {
		body := "bus { endpoint sample { external { run ./" + name + "; } } }"
		if err := checkSiteBusPrograms("ze-bus-external", body); err != nil {
			t.Fatal(err)
		}
		want := rpc.DeclareRegistrationInput{ProtocolVersion: rpc.ProtocolVersion}
		want.Receives = []rpc.MessageReceiveDecl{{Message: "bgp:update"}, {Message: "bgp:state"}}
		switch name {
		case "my-plugin.py":
			want.Sends = []rpc.MessageSendDecl{{Message: "bgp:update"}}
		case "my-consumer":
			want.Receives = []rpc.MessageReceiveDecl{{Message: "bgp:update-rpki"}}
		case "configured-plugin":
			// It owns the my-plugin section and permits the restart the page asks for.
			want.Receives = nil
			want.WantsConfig = []string{"my-plugin"}
			want.Schemas = []rpc.SchemaDecl{{Module: "my-plugin-conf", Namespace: "urn:example:my-plugin", YANGText: siteConfiguredPluginModule}}
			want.FailurePolicy = rpc.FailureRestart
		}
		var line strings.Builder
		if err := rpc.WriteDeclaration(&line, &want); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(programs[name], line.String()) || !strings.Contains(programs[name], `"$ZE_PLUGIN_MODE" = declare`) {
			t.Errorf("%s missing its declaration or mode guard in %q", name, programs[name])
		}
		delete(programs, name)
	}
	if len(programs) != 0 {
		t.Fatalf("unexpected programs in validator archive: %v", programs)
	}
}
