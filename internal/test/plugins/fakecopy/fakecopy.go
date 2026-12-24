// Design: docs/architecture/testing/runner-architecture.md -- a plugin that says which process answered

// Package fakecopy is a test-only plugin that answers one command with the
// network instance it serves and with the word of its configuration block. A
// test reads from the answer which process answered, and which configuration
// that process holds.
//
// Ze runs one process of it, for the default instance. The plugin has no block
// in another network instance, because no process would receive that block.
//
// The package uses pkg/plugin/sdk only. So the same code is compiled into a
// test ze (compiledin) and built as the program of a third party
// (cmd/ze-fakecopy).
package fakecopy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// Name is the registry name of the compiled-in plugin, and its block.
	Name = "fakecopy"

	// defaultInstance is the network instance of a section that names none.
	defaultInstance = "default"

	commandPrefix = "show "
	instanceKey   = "network-instance"
	// wordKey is the key of the word in the answer.
	wordKey = "word"
)

var (
	errUnknownCommand = errors.New("fakecopy: unknown command")
	errBadBlock       = errors.New("fakecopy: a block of another shape than { word <text>; }")
	errOtherInstance  = errors.New("fakecopy: this process serves the default network instance only")
)

// Commands answers the one command of the plugin whose block has the given
// name: `show <block>`. The registry entry and the Stage 1 declaration both
// call it, so they cannot differ.
func Commands(block string) []sdk.CommandDecl {
	return []sdk.CommandDecl{{Name: commandPrefix + block}}
}

// Declaration answers what the plugin whose block has the given name says at
// Stage 1. It has no YANG modules: the ze that runs the compiled-in plugin has
// them already. ProgramDeclaration adds them.
func Declaration(block string) *sdk.Registration {
	return &sdk.Registration{
		WantsConfig:  []string{block},
		VerifyBudget: 1,
		ApplyBudget:  1,
		Commands:     Commands(block),
	}
}

// Run serves one connection until ctx ends or Ze stops the plugin. declaration
// is the answer of Declaration or of ProgramDeclaration for the same block.
func Run(ctx context.Context, p *sdk.Plugin, block string, declaration *sdk.Registration) error {
	c := &wordCopy{block: block}
	p.OnConfigure(c.configure)
	p.OnConfigVerify(c.verify)
	p.OnConfigApply(c.apply)
	p.OnConfigRollback(c.rollback)
	p.OnExecuteCommand(c.execute)
	return p.Run(ctx, declaration)
}

// wordCopy is the state of one running process: the word it answers, and the
// words a commit can go to or back to. All of it is in the value, and none in
// a package variable, so two of them can run in one program. Safe for
// concurrent use.
type wordCopy struct {
	block string

	mu       sync.Mutex
	word     string
	previous string
	verified *string
}

func (c *wordCopy) configure(sections []sdk.ConfigSection) error {
	word, _, err := c.wordOf(sections)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.word = word
	return nil
}

func (c *wordCopy) verify(sections []sdk.ConfigSection) error {
	word, found, err := c.wordOf(sections)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.verified = nil
	if found {
		c.verified = &word
	}
	return nil
}

// apply takes the word that the last verify read. A commit that does not
// touch the block leaves the word as it is.
func (c *wordCopy) apply([]sdk.ConfigDiffSection) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.previous = c.word
	if c.verified != nil {
		c.word = *c.verified
		c.verified = nil
	}
	return nil
}

// rollback brings back the word from before the last apply. The SDK calls it
// only for an apply that still stands.
func (c *wordCopy) rollback(string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.word = c.previous
	return nil
}

func (c *wordCopy) execute(_, command string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
	if command != commandPrefix+c.block {
		return rpc.StatusError, nil, fmt.Errorf("%w: %s", errUnknownCommand, command)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return rpc.StatusDone, map[string]any{instanceKey: defaultInstance, wordKey: c.word}, nil
}

// wordOf reads the word of the plugin's own section, and whether there is such
// a section. It refuses a section of another network instance, so a block that
// this process does not serve is never taken as its own.
func (c *wordCopy) wordOf(sections []sdk.ConfigSection) (word string, found bool, err error) {
	for i := range sections {
		if sections[i].NetworkInstance != "" {
			return "", false, fmt.Errorf("%w: got a section of %q", errOtherInstance, sections[i].NetworkInstance)
		}
		if sections[i].Root != c.block {
			continue
		}
		word, err = c.parse(sections[i].Data)
		if err != nil {
			return "", false, err
		}
		found = true
	}
	return word, found, nil
}

// parse reads the word from the JSON of a section, {"<block>":{"word":"<text>"}}.
// A block with no word, and a section whose block is gone, have the empty word.
func (c *wordCopy) parse(data string) (string, error) {
	var root map[string]struct {
		Word string `json:"word"`
	}
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return "", fmt.Errorf("%w: %w", errBadBlock, err)
	}
	return root[c.block].Word, nil
}
