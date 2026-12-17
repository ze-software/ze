// Design: docs/architecture/api/commands.md -- command catalog, protocol provider operations

package help

import (
	"bytes"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// VALIDATES: the verbose `ze help command` text writes a protocol provider's
// operation on a line of its own, naming the protocol a line selects to reach
// it, beside the command's own operations.
// PREVENTS: the text catalog dropping a provider's operations, or listing one
// as if the bare command answered it.
func TestPrintOwnOperationsNamesTheProtocol(t *testing.T) {
	var out bytes.Buffer
	var tb textbuf.Buffer
	printOwnOperations(helpfmt.NewRenderWriter(&out), &tb, []command.PipeOperationEntry{
		{Name: "json", Source: command.PipeSourceGeneric, Argument: command.ArgOptional.String(), Description: "JSON output"},
		{Name: "limit", Source: command.PipeSourceCommand, Argument: command.ArgText.String(), Description: "Narrow the routes"},
		{Name: "extensive", Source: command.PipeSourceProvider, Protocol: "bgp", Argument: command.ArgNone.String(), Description: "Every path attribute of each route"},
		{Name: "limit", Source: command.PipeSourceProvider, Protocol: "ospf", Argument: command.ArgText.String(), Description: "Keys the protocol ospf adds to | limit"},
	})
	want := "    limit <value>  Narrow the routes\n" +
		"    extensive  Every path attribute of each route (protocol bgp)\n" +
		"    limit <value>  Keys the protocol ospf adds to | limit (protocol ospf)\n"
	if got := out.String(); got != want {
		t.Fatalf("printOwnOperations wrote\n%s\nwant\n%s", got, want)
	}
}
