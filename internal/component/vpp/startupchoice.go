// Design: docs/architecture/vpp-direct-start.md -- what the start command reads from startup.conf.
// Related: startupconf.go -- GenerateStartupConf writes the file
// Related: startcommand.go -- follows the path line and loads the enabled plugins
package vpp

import (
	"bytes"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/programbundle"
)

// The sections of startup.conf that Ze writes and that the start command reads.
const (
	startupDPDKSection    = "dpdk"
	startupPluginsSection = "plugins"
)

// startupChoice is what startup.conf says about where VPP comes from and what it
// loads. The daemon writes the file, and a person can write one for --config.
type startupChoice struct {
	// pluginDir is the value of the path line of the plugins section. It is empty
	// for a file without the line, which the daemon never writes.
	pluginDir string
	// plugins are the names with an enable entry, each once.
	plugins []string
	// cards says that the dpdk section names a network card.
	cards bool
}

// usesDPDK says that the DPDK plugin is loaded.
func (c startupChoice) usesDPDK() bool { return slices.Contains(c.plugins, pluginDPDK) }

// startupChoiceOf answers the choice of settings, from the text that Ze writes
// for them.
func startupChoiceOf(settings *VPPSettings) (startupChoice, error) {
	// The worker cores need the CPUs of a host, and say nothing about plugins.
	plain := *settings
	plain.CPU = CPUSettings{}
	var text bytes.Buffer
	if err := GenerateStartupConf(&text, &plain, CPUInventory{}); err != nil {
		return startupChoice{}, err
	}
	return parseStartupChoice(text.String())
}

// parseStartupChoice reads the sections of startup.conf. It knows the grammar as
// far as Ze needs it: words, a block in braces after a section's name or a
// plugin's name, and a comment from "#" to the end of the line.
func parseStartupChoice(text string) (startupChoice, error) {
	var choice startupChoice
	words := startupWords(text)
	for len(words) > 0 {
		open := slices.Index(words, "{")
		if open < 0 {
			return startupChoice{}, fmt.Errorf("%q stands outside a section", strings.Join(words, " "))
		}
		body, rest, err := startupBlock(words[open+1:])
		if err != nil {
			return startupChoice{}, fmt.Errorf("section %q: %w", strings.Join(words[:open], " "), err)
		}
		switch strings.Join(words[:open], " ") {
		case startupPluginsSection:
			if err := choice.readPlugins(body); err != nil {
				return startupChoice{}, err
			}
		case startupDPDKSection:
			choice.cards = choice.cards || namesDPDKCard(body)
		}
		words = rest
	}
	return choice, nil
}

func startupWords(text string) []string {
	var words []string
	for line := range strings.Lines(text) {
		line, _, _ = strings.Cut(line, "#")
		line = strings.NewReplacer("{", " { ", "}", " } ").Replace(line)
		words = append(words, strings.Fields(line)...)
	}
	return words
}

// startupBlock splits words, which start after an opening brace, at the brace
// that closes it.
func startupBlock(words []string) (body, rest []string, err error) {
	depth := 1
	for at, word := range words {
		switch word {
		case "{":
			depth++
		case "}":
			depth--
		}
		if depth == 0 {
			return words[:at], words[at+1:], nil
		}
	}
	return nil, nil, errors.New("a brace is not closed")
}

func (c *startupChoice) readPlugins(words []string) error {
	for len(words) > 0 {
		switch words[0] {
		case "path":
			if len(words) < 2 {
				return errors.New("the path line of the plugins section names no folder")
			}
			if c.pluginDir != "" {
				return errors.New("the plugins section has two path lines")
			}
			c.pluginDir, words = words[1], words[2:]
		case "plugin":
			if len(words) < 3 {
				return errors.New("a plugin entry of the plugins section has no name or no block")
			}
			if words[2] != "{" {
				return fmt.Errorf("the entry of the plugin %q has no block", words[1])
			}
			name := words[1]
			body, rest, err := startupBlock(words[3:])
			if err != nil {
				return fmt.Errorf("plugin %q: %w", name, err)
			}
			if name != "default" && slices.Contains(body, "enable") && !slices.Contains(c.plugins, name) {
				c.plugins = append(c.plugins, name)
			}
			words = rest
		default: // The set is open: VPP has more settings here, and Ze needs none of them.
			words = words[1:]
		}
	}
	return nil
}

func namesDPDKCard(words []string) bool {
	for at, word := range words {
		if word == "dev" && at+1 < len(words) && words[at+1] != "default" {
			return true
		}
	}
	return false
}

// startCommandBundle answers the VPP that the start command starts. A folder that
// a person typed comes first. Then the path line of startup.conf, which is the
// daemon's choice: the unit of VPP does not have the environment of the daemon, so
// the start command cannot ask there. Only a file without the line leaves the
// question to this process. Every error is a *bundleRefusalError.
func startCommandBundle(typedDir, confPath string, choice startupChoice) (vppBundle, error) {
	if typedDir != "" {
		return vppBundleInFolder(typedDir)
	}
	if choice.pluginDir == "" {
		return resolveVPPSource()
	}
	if choice.pluginDir == path.Join(programbundle.MemoryRoot, vppPluginDir) {
		bundle, carried, err := carriedVPPBundle()
		if err != nil {
			return vppBundle{}, err
		}
		if carried {
			return bundle, nil
		}
		return vppBundle{}, &bundleRefusalError{
			Code:    doctorVPPBundleMissingCode,
			Message: "this Ze binary carries no VPP bundle",
			Why:     confPath + " says that VPP starts from the bytes in ze.",
			Fix:     bundleMissingFixPackage,
		}
	}
	folder, ok := strings.CutSuffix(choice.pluginDir, "/"+vppPluginDir)
	if ok && filepath.IsAbs(folder) {
		return vppBundleInFolder(folder)
	}
	return vppBundle{}, &bundleRefusalError{
		Code:    doctorVPPBundleMismatchCode,
		Message: "VPP cannot start: the line \"path " + choice.pluginDir + "\" of " + confPath + " names no plugin folder of a VPP bundle",
		Why:     "Ze starts VPP from memory, where the folder is " + path.Join(programbundle.MemoryRoot, vppPluginDir) + ", or from a bundle folder, where it ends in " + vppPluginDir + ".",
		Fix:     "path " + path.Join(programbundle.MemoryRoot, vppPluginDir),
	}
}
