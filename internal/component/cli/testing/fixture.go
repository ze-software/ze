// Design: docs/architecture/testing/ci-format.md -- API candidate fixtures.
// Related: runner.go -- fixture steps run in order with typed commands.
// Related: daemon.go -- fixture=commit publishes through the test's daemon window.

package testing

import (
	"errors"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
)

// fixtureKind is what a fixture= step does with its setting.
type fixtureKind uint8

const (
	fixtureKindUnspecified fixtureKind = iota
	// fixtureKindAPISet writes a candidate value into the selected editor.
	fixtureKindAPISet
	// fixtureKindCommit publishes a value into the active configuration
	// behind every session's back.
	fixtureKindCommit
)

// The fixture names, as an .et file spells them after `fixture=`.
const (
	fixtureAPISet = "api-set"
	fixtureCommit = "commit"
)

// errFixtureUndeclared refuses a fixture= line that names no known fixture or
// no setting path.
var errFixtureUndeclared = opererr.New("the editor test fixture is not declared correctly",
	"a fixture is api-set (a candidate value) or commit (a value committed behind the sessions), with an absolute setting path and a value",
	"fixture=api-set:path=<full setting path>:value=<value> or fixture=commit:path=<full setting path>:value=<value>")

// editorFixture retains the token boundaries of an absolute setting path.
// The editor API permits a leaf value until commit-time validation, so the
// api-set fixture can exercise a refused commit without weakening keystroke
// checks.
type editorFixture struct {
	kind  fixtureKind
	path  []string
	value string
}

// name answers the fixture as the .et file spells it, for the step trace.
func (f editorFixture) name() string {
	switch f.kind {
	case fixtureKindAPISet:
		return fixtureAPISet
	case fixtureKindCommit:
		return fixtureCommit
	case fixtureKindUnspecified:
	}
	panic("BUG: editor fixture carries no kind")
}

func (tc *testCase) parseFixture(rest string) error {
	name, path, found := strings.Cut(rest, ":path=")
	kind := fixtureKindUnspecified
	switch name {
	case fixtureAPISet:
		kind = fixtureKindAPISet
	case fixtureCommit:
		kind = fixtureKindCommit
	}
	if !found {
		return errFixtureUndeclared
	}
	if kind == fixtureKindUnspecified {
		return errFixtureUndeclared
	}
	fix := "fixture=" + name + ":path=<full setting path>:value=<value>"
	path, value, found := strings.Cut(path, ":value=")
	if !found {
		return opererr.New("the editor test fixture has no value",
			"the fixture needs the value after its setting path, including an empty value when testing length",
			fix)
	}
	words, err := config.ParseEditPath(path)
	if err != nil {
		return opererr.Wrap(err, "the editor test fixture has an unreadable setting path",
			"path uses the editor's quoted word syntax", fix)
	}
	if len(words) == 0 {
		return opererr.New("the editor test fixture has no setting path",
			"the fixture names the setting from the configuration root", fix)
	}
	tc.Fixtures = append(tc.Fixtures, editorFixture{kind: kind, path: words, value: value})
	tc.Steps = append(tc.Steps, Step{Type: StepFixture, FixtureIndex: len(tc.Fixtures) - 1})
	return nil
}

// applyFixture runs fixture: an api-set on the selected editor hm, a commit
// on the store the daemon serves.
func applyFixture(fixture editorFixture, hm *headlessModel, daemon *headlessDaemon) error {
	switch fixture.kind {
	case fixtureKindAPISet:
		return hm.applyAPISet(fixture)
	case fixtureKindCommit:
		return daemon.commitOutOfBand(fixture)
	case fixtureKindUnspecified:
	}
	panic("BUG: editor fixture carries no kind")
}

func (hm *headlessModel) applyAPISet(fixture editorFixture) error {
	if hm.editor == nil {
		return opererr.New("the editor test fixture has no configuration editor",
			"api-set prepares a candidate and cannot run in operational mode",
			"option=file:path=test.conf")
	}
	last := len(fixture.path) - 1
	return hm.editor.SetValue(fixture.path[:last], fixture.path[last], fixture.value)
}

// commitOutOfBand publishes fixture's value into the active configuration as
// a writer outside the editors does (an API config session, a managed push):
// on the daemon's window worker, refused while a confirmed commit is pending
// (confirm.WriteOutside), staged as a candidate over the active configuration
// and promoted, as the daemon promotes a candidate it accepted. It does not
// run the test's reload mock, so it publishes with or without option=reload.
// No session's change file or draft is touched: a session that changed the
// same leaf now meets a STALE conflict at its commit.
func (d *headlessDaemon) commitOutOfBand(fixture editorFixture) error {
	if d.configPath == "" {
		return opererr.New("the editor test fixture has no configuration to commit to",
			"commit publishes into the active configuration of the test's config file",
			"option=file:path=test.conf")
	}
	return confirm.WriteOutside(d.window, confirm.WriteChange, func() (err error) {
		ed, err := cli.NewEditorWithStorage(d.store, d.configPath)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, ed.Close()) }()
		last := len(fixture.path) - 1
		if err := ed.SetValue(fixture.path[:last], fixture.path[last], fixture.value); err != nil {
			return err
		}
		if _, _, _, err := ed.StageCandidate(time.Now()); err != nil {
			return err
		}
		return storage.PromoteCandidate(d.store, d.configPath)
	})
}
