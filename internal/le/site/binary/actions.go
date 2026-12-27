// Design: docs/architecture/site-facts.md -- the binary map is recorded by a command and committed
//
// actions.go is the command surface: `le site binary update` measures one
// built binary, Ze or le, and writes the map the homepage draws of it.
//
// Related: binarymap.go -- the measurement and the file format.
package sitebinary

import (
	"path/filepath"

	"github.com/ze-software/ze/internal/core/opererr"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// commandName is the name this command is typed as.
const commandName = "site binary"

const keywordBinary = "binary"

// actions is the whole command surface.
var actions = leaction.New(commandName,
	leaction.Action{Verb: "update", Summary: "write a binary map of the homepage",
		Why: "measure how much compiled code each source file put into one Linux binary, and write the file the homepage draws as a map: " +
			dataDirectory + DataFile + " for ze, " + dataDirectory + LeDataFile + " for le. The build tag " + leTag + " tells which one it is. The file records the binary's commit and whether its tree was modified, so build the binary from a clean commit before publishing the map",
		Writes: true,
		Parameters: []leaction.Parameter{{Keyword: keywordBinary, Kind: leaction.KindPath, Help: "the Linux ze or le binary to measure",
			Value: "linux-binary", Requirement: leaction.Required}},
		AnswerArgs: runUpdate},
)

// Actions answers the command surface as data, so the listing, the Subs line
// help renders, and the test that checks them all read one table.
func Actions() leaction.List { return actions.Actions() }

// Subs is the one-line hint help renders under the command.
func Subs() string { return actions.Subs() }

// Answer is the `le site binary` command.
func Answer(args []string) (any, int) { return actions.Answer(args) }

// written is what the update answers: the file it wrote and what it measured.
type written struct {
	Arch     string `json:"arch"`
	File     string `json:"file"`
	Files    int    `json:"files"`
	Modified bool   `json:"modified"`
	Octets   uint64 `json:"octets"`
	Revision string `json:"revision"`
}

// notUpdated is the error of every update that wrote nothing.
func notUpdated(cause error) error {
	return opererr.New("no binary map was updated, and the committed files are unchanged", cause.Error(), updateCommand)
}

func runUpdate(arguments leaction.Arguments) (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(notUpdated(err))
		return nil, 1
	}
	answer, err := update(filepath.Join(root, "website"), arguments.One(keywordBinary))
	if err != nil {
		leaction.ReportError(notUpdated(err))
		return nil, 1
	}
	return answer, 0
}

// update is runUpdate with the website source named, which is what a test can
// call against a fixture. A failure leaves the committed file as it was.
func update(website, binary string) (written, error) {
	info, err := buildRecord(binary)
	if err != nil {
		return written{}, err
	}
	of, err := programOf(info)
	if err != nil {
		return written{}, err
	}
	areas, err := readAreas(website, of)
	if err != nil {
		return written{}, err
	}
	file, err := measure(binary, info, of, areas)
	if err != nil {
		return written{}, err
	}
	if err := write(website, of.data, &file); err != nil {
		return written{}, err
	}
	return written{Arch: file.Arch, File: dataDirectory + of.data, Files: file.Tree.Files(), Modified: file.Modified,
		Octets: file.Tree.Total(), Revision: file.Revision}, nil
}
