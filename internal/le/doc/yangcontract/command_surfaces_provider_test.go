// Design: docs/architecture/api/commands.md -- the published pipe-operations list, protocol provider entries

package docyangcontract

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

// providerCatalogCommand is a command opened to two protocol providers, as
// `show rib` publishes it: its own `limit` (keyed) and the generic `count`,
// then each provider's `limit` keys and views under its protocol.
func providerCatalogCommand() publishedCommand {
	return publishedCommand{
		Path:      "show rib",
		Mode:      "read-only",
		ShortHelp: "The routing table",
		PipeOperations: []publishedPipeOperation{
			{Name: "json", Source: pipeSourceGeneric, Argument: "optional", Class: "global", Available: "always", Description: "JSON output"},
			{Name: "count", Source: pipeSourceGeneric, Argument: "none", Class: "data", Available: "with-rows", Description: "Count the rows"},
			{Name: "limit", Source: pipeSourceCommand, Argument: "text", Keys: []string{"prefix", "protocol"}, Available: "always", Description: "Narrow the routes"},
			{Name: "limit", Source: pipeSourceProvider, Protocol: "bgp", Argument: "text", Keys: []string{"peer"}, Available: "always", Description: "Keys the protocol bgp adds to | limit"},
			{Name: "count", Source: pipeSourceProvider, Protocol: "bgp", Argument: "none", Available: "always", Description: "Count the BGP routes"},
			{Name: "extensive", Source: pipeSourceProvider, Protocol: "bgp", Argument: "none", Available: "always", Description: "Every path attribute of each route"},
			{Name: "limit", Source: pipeSourceProvider, Protocol: "ospf", Argument: "text", Keys: []string{"area"}, Available: "always", Description: "Keys the protocol ospf adds to | limit"},
		},
	}
}

// parseProviderCatalog parses one catalog holding command as the live parser
// reads `ze help command | json`.
func parseProviderCatalog(t *testing.T, command *publishedCommand) error {
	t.Helper()
	raw, err := json.Marshal([]publishedCommand{*command})
	if err != nil {
		t.Fatalf("marshal command catalog: %v", err)
	}
	_, err = parseCommandCatalog("provider fixture", raw)
	return err
}

// VALIDATES: the catalog parser accepts a command's own operations followed by
// each protocol provider's, identified by protocol and name, so `limit`
// appears once for the command and once per provider, and a provider view may
// share a generic's name (`count`).
// PREVENTS: the parser refusing the live catalog of `show rib` as a duplicate
// `limit`, which kept every provider operation off the generated surfaces.
func TestParseCommandCatalogKeysProviderOperationsOnProtocol(t *testing.T) {
	command := providerCatalogCommand()
	if err := parseProviderCatalog(t, &command); err != nil {
		t.Fatalf("the parser refused a command with provider operations: %v", err)
	}
}

// VALIDATES: the catalog parser refuses, by name, a provider operation that
// repeats within its protocol, names no protocol, or clashes with the
// command's own set as the provider registry refuses it at registration, and
// a protocol on an entry that is not a provider's.
// PREVENTS: keying on protocol and name letting a real duplicate or clash
// through.
func TestParseCommandCatalogRefusesProviderOperationFaults(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*publishedCommand)
		want   string
	}{
		{
			name: "a name repeated within one protocol",
			mutate: func(command *publishedCommand) {
				command.PipeOperations = append(command.PipeOperations, publishedPipeOperation{
					Name: "extensive", Source: pipeSourceProvider, Protocol: "bgp", Argument: "none",
					Available: "always", Description: "Every path attribute again",
				})
			},
			want: `duplicate identity "extensive" in its pipe-operations of protocol bgp list`,
		},
		{
			name: "a provider operation with no protocol",
			mutate: func(command *publishedCommand) {
				command.PipeOperations[5].Protocol = ""
			},
			want: `provider pipe operation "extensive" names no protocol`,
		},
		{
			name: "a protocol on the command's own operation",
			mutate: func(command *publishedCommand) {
				command.PipeOperations[2].Protocol = "bgp"
			},
			want: `pipe operation "limit" of source "command" names the protocol "bgp"`,
		},
		{
			name: "a provider key the command's own limit declares",
			mutate: func(command *publishedCommand) {
				command.PipeOperations[3].Keys = []string{"peer", "prefix"}
			},
			want: `protocol "bgp" adds the key "prefix" to "limit", which the command declares as its own`,
		},
		{
			name: "a provider view named like the command's own operation",
			mutate: func(command *publishedCommand) {
				command.PipeOperations = append(command.PipeOperations, publishedPipeOperation{
					Name: "received", Source: pipeSourceCommand, Argument: "none",
					Available: "always", Description: "The received routes",
				}, publishedPipeOperation{
					Name: "received", Source: pipeSourceProvider, Protocol: "ospf", Argument: "none",
					Available: "always", Description: "The OSPF received routes",
				})
			},
			want: `protocol "ospf" declares the view "received", which the command declares as its own command`,
		},
		{
			name: "a provider view named like the command's own alias",
			mutate: func(command *publishedCommand) {
				command.PipeOperations = append(command.PipeOperations, publishedPipeOperation{
					Name: "best", Source: pipeSourceAlias, Argument: "none",
					Available: "always", Description: "The best routes", Expansion: "where best == true",
				}, publishedPipeOperation{
					Name: "best", Source: pipeSourceProvider, Protocol: "bgp", Argument: "none",
					Available: "always", Description: "The BGP best routes",
				})
			},
			want: `protocol "bgp" declares the view "best", which the command declares as its own alias`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			command := providerCatalogCommand()
			test.mutate(&command)
			err := parseProviderCatalog(t, &command)
			if err == nil {
				t.Fatalf("the parser accepted %s", test.name)
			}
			if !strings.Contains(err.Error(), `"show rib"`) || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want it to name %q", err, test.want)
			}
		})
	}
}

// VALIDATES: the clash rule lets a provider's view share a name with a generic
// alone, and refuses, naming it, a source of the command's own entry that no
// rule covers: an unknown word, none at all, and a provider's.
// METHOD: publishedProviderClash called directly, because the parser refuses an
// unknown source before the clash rule reads it.
// PREVENTS: a source added to the catalog later reading as no clash because the
// rule never heard of it.
func TestPublishedProviderClashRefusesASourceItDoesNotKnow(t *testing.T) {
	view := &publishedPipeOperation{Name: "count", Source: pipeSourceProvider, Protocol: "bgp"}
	generic := &publishedPipeOperation{Name: "count", Source: pipeSourceGeneric}
	if err := publishedProviderClash("provider fixture", "show rib", view, generic); err != nil {
		t.Fatalf("a view named like a generic was refused: %v", err)
	}
	for _, source := range []string{"invented", "", pipeSourceProvider} {
		own := &publishedPipeOperation{Name: "count", Source: source}
		err := publishedProviderClash("provider fixture", "show rib", view, own)
		if err == nil {
			t.Errorf("the source %q was answered as no clash", source)
			continue
		}
		for _, want := range []string{`"show rib"`, `"count"`, "the source " + strconv.Quote(source)} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("the refusal of the source %q does not name %s: %v", source, want, err)
			}
		}
	}
}

// VALIDATES: the wiki catalog renderer (internal/le/cli/catalog) writes each
// protocol provider's operation under "Protocol-specific:" with its protocol,
// and the wiki validator reads the same bullets back.
// PREVENTS: the wiki dropping the operations a line reaches by selecting a
// protocol, or publishing one without the protocol that reaches it.
func TestWikiValidatorRoundTripsProviderOperations(t *testing.T) {
	live := []publishedCommand{providerCatalogCommand()}
	raw, err := json.Marshal(live)
	if err != nil {
		t.Fatalf("marshal command catalog: %v", err)
	}
	rendered, err := renderExpectedWikiCommandSurface("", "", raw)
	if err != nil {
		t.Fatalf("render wiki command catalog: %v", err)
	}
	if issues := validateGeneratedWikiCommandSurface(rendered, live); len(issues) != 0 {
		t.Fatalf("validator rejected the rendered provider operations: %#v\n%s", issues, rendered)
	}
	content := string(rendered)
	for _, want := range []string{
		"Protocol-specific:",
		"- `extensive` (protocol `bgp`) -- Every path attribute of each route",
		"- `limit` `peer` `<value>` (protocol `bgp`) -- ",
		"- `limit` `area` `<value>` (protocol `ospf`) -- ",
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("the rendered wiki lacks %q:\n%s", want, content)
		}
	}

	const dropped = "- `extensive` (protocol `bgp`) -- Every path attribute of each route\n"
	mutated := strings.Replace(content, dropped, "", 1)
	if mutated == content {
		t.Fatalf("mutation %q did not apply", dropped)
	}
	if issues := validateGeneratedWikiCommandSurface([]byte(mutated), live); len(issues) == 0 {
		t.Fatalf("validator accepted a wiki that drops a provider operation:\n%s", mutated)
	}
}

// VALIDATES: llms.txt identifies a provider operation by both protocol and name.
// PREVENTS: rejecting the live show rib row or accepting a changed provider list.
func TestLLMSProviderPipes(t *testing.T) {
	command := providerCatalogCommand()
	page := string(renderCommandLLMS([]publishedCommand{command}))
	identity, meta, description, count, valid :=
		llmsCommandMetadata(llmsCommandSurfaceContent(page), command.Path)
	const segment = "protocol-pipes bgp:`limit` bgp:`count` bgp:`extensive` ospf:`limit`"
	if count != 1 || !valid || !strings.Contains(meta, segment) {
		t.Fatalf("missing provider operations in %q", page)
	}
	check := func(metadata string) []Issue {
		return validateLLMSCommandContract("llms.txt", identity, metadata, description, &command)
	}
	if issues := check(meta); len(issues) != 0 {
		t.Fatalf("rejected the provider list: %#v", issues)
	}
	for _, changed := range []string{
		strings.Replace(meta, "; "+segment, "", 1),
		strings.Replace(meta, " bgp:`limit`", "", 1),
		strings.Replace(meta, "ospf:`limit`", "isis:`limit`", 1),
		meta + " bgp:`unknown`",
		meta + "; " + segment,
	} {
		if len(check(changed)) == 0 {
			t.Errorf("accepted changed provider operations in %q", changed)
		}
	}
}
