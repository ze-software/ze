// Design: docs/contributing/gh-pages.md -- external plugin declarations for published configuration examples.
package site

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	siteBusExampleKind = "ze-bus-external"
	siteBusScriptKind  = "ze-bus-script"
)

// The weekly update tells the reader to replace this path with an installed
// plugin before validation. Do the same with a declared program, and refuse
// an excerpt that no longer shows the path exactly once.
func siteBusScriptExample(body string) (string, error) {
	const placeholder = `run "/usr/local/bin/my-script";`
	if strings.Count(body, placeholder) != 1 {
		return "", fmt.Errorf("expected %q once in the example", placeholder)
	}
	return strings.Replace(body, placeholder, `run "./my-plugin";`, 1), nil
}

// Offline validation starts external commands through a shell. Inspect every
// input, including ordinary ze fences, before sending the batch to Docker.
// The ExaBGP migration examples use Ze's own declaration mode, which exits
// before the bridge starts the script.
func checkSiteBusPrograms(kind, input string) error {
	first, err := config.FirstPass(input, "-", nil)
	if err != nil {
		return err
	}
	if kind == siteContainerRootKind {
		if len(first.External) != 0 {
			return errors.New("a container example running as root cannot declare external programs")
		}
		for line := range strings.Lines(input) {
			if strings.HasPrefix(strings.TrimSpace(line), "set container ") {
				return nil
			}
		}
		return errors.New("expected a set container command in the root example")
	}
	switch kind {
	case siteBusExampleKind, siteBusScriptKind:
		if len(first.External) != 1 {
			return errors.New("expected one external bus endpoint in the example")
		}
		run := first.External[0].Run
		if !slices.ContainsFunc(siteBusPrograms(), func(p siteBusProgram) bool { return p.run == run }) {
			return fmt.Errorf("the website checker has no declaration for external command %q", run)
		}
		return nil
	}
	for i := range first.External {
		run := first.External[i].Run
		switch run {
		case "ze exabgp plugin --family ipv4/unicast --encoder json /path/to/my-plugin.py",
			"ze exabgp plugin --family ipv4/unicast --encoder json python3 /opt/scripts/inject.py",
			// The wiki's migration pages show these four.
			"ze exabgp plugin --family ipv4/unicast --encoder json --form receive-parsed /opt/scripts/inject.py",
			"ze exabgp plugin --family ipv4/unicast --encoder json /opt/scripts/my-plugin.py",
			"ze exabgp plugin --family ipv4/unicast ./run/public.py",
			"ze exabgp plugin --family ipv4/unicast ./run/private.py":
			continue
		default:
			return fmt.Errorf("external command %q needs a ze-bus-external example with a known declaration", run)
		}
	}
	return nil
}

type siteBusProgram struct {
	run         string
	declaration *rpc.DeclareRegistrationInput
}

// The architecture page shows a plugin that owns a configuration section.
// Ze refuses that section unless the program declares the module defining it.
const siteConfiguredPluginModule = `module my-plugin-conf {
    namespace "urn:example:my-plugin";
    prefix mp;
    container my-plugin {
        leaf enabled { type boolean; }
    }
}`

// The grants belong to the example program. Deriving them from the example's
// allow lists would also grant any misspelled or unsupported message.
func siteBusPrograms() []siteBusProgram {
	watcher := &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Receives: []rpc.MessageReceiveDecl{
			{Message: bgpevents.Namespace + ":" + bgpevents.EventUpdate},
			{Message: bgpevents.Namespace + ":" + bgpevents.EventState},
		},
	}
	sender := *watcher
	sender.Sends = []rpc.MessageSendDecl{{Message: bgpevents.Namespace + ":" + bgpevents.SendUpdate}}
	consumer := &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Receives:        []rpc.MessageReceiveDecl{{Message: "bgp:update-rpki"}},
	}
	configured := &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		WantsConfig:     []string{"my-plugin"},
		Schemas: []rpc.SchemaDecl{{
			Module:    "my-plugin-conf",
			Namespace: "urn:example:my-plugin",
			YANGText:  siteConfiguredPluginModule,
		}},
		FailurePolicy: rpc.FailureRestart,
	}
	return []siteBusProgram{
		{"./collector.py", watcher},
		{"./configured-plugin", configured},
		{"./watcher", watcher},
		{"./looking-glass.py", watcher},
		{"./my-plugin", watcher},
		{"./my-plugin.py", &sender},
		{"./my-consumer", consumer},
	}
}

// Only the fixed declarations above enter the quoted here-document.
// The example never supplies shell code or the contents of the answer.
func writeSiteBusProgram(archive *tar.Writer, program siteBusProgram) error {
	var script bytes.Buffer
	script.WriteString("#!/bin/sh\n[ \"$ZE_PLUGIN_MODE\" = declare ] || exit 1\ncat <<'END_DECLARATION'\n")
	if err := rpc.WriteDeclaration(&script, program.declaration); err != nil {
		return err
	}
	script.WriteString("END_DECLARATION\n")
	header := tar.Header{Name: strings.TrimPrefix(program.run, "./"), Mode: 0o500, Size: int64(script.Len())}
	if err := archive.WriteHeader(&header); err != nil {
		return err
	}
	_, err := script.WriteTo(archive)
	return err
}
