// Design: docs/architecture/vpp-direct-start.md -- the check of what VPP loaded, answered by the VPP stub.
// Overview: vppstub.go -- the GoVPP socket stub.

package vppstub

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"go.fd.io/govpp/binapi/vlib"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	terminalYellow = "\x1b[33m"
	terminalReset  = "\x1b[0m"

	// stubDescription stands where the stub does not know the text of real VPP.
	stubDescription = "VPP stub"
)

// Modules says what the stub loads, as real VPP finds it: the plugins in its
// startup.conf, the crypto engines and the drivers in the folders of its bundle.
// Without a StartupConf the stub does not know what it loaded, and the commands
// that ask for it stay unhandled.
type Modules struct {
	// StartupConf is the file that VPP was started with.
	StartupConf string
	// CryptoEngines and Drivers are the registered names, such as native and ige.
	CryptoEngines []string
	Drivers       []string
	// Missing leaves names out of every answer, a plugin by its file name.
	// Nothing in the log explains it, as when VPP never saw the file.
	Missing []string
}

func (m *Modules) registerFlags(flags *flag.FlagSet) {
	flags.StringVar(&m.StartupConf, "startup-conf", "", "the startup.conf of VPP, whose enabled plugins \"show plugins\" lists")
	appendTo := func(list *[]string) func(string) error {
		return func(value string) error {
			if value == "" {
				return errors.New("the name is empty")
			}
			*list = append(*list, value)
			return nil
		}
	}
	flags.Func("crypto-engine", "a name that \"show crypto engines\" lists (repeatable)", appendTo(&m.CryptoEngines))
	flags.Func("device-driver", "a name that \"show device drivers\" lists (repeatable)", appendTo(&m.Drivers))
	flags.Func("missing-module", "a plugin, engine or driver to leave out of the answers (repeatable)", appendTo(&m.Missing))
}

// loadedModules is what the stub loaded. Like real VPP it is fixed at the start,
// so a startup.conf that Ze writes later changes no answer.
type loadedModules struct {
	// known is false for a stub that was given no startup.conf.
	known      bool
	pluginPath string
	plugins    []string
	engines    []string
	drivers    []string
}

func (m *Modules) load() (loadedModules, error) {
	// refuse-by-default: guards loadedModules.answerCLI -- a stub that was not given its startup.conf cannot say what it loaded
	if m.StartupConf == "" {
		return loadedModules{}, nil
	}
	data, err := os.ReadFile(m.StartupConf)
	if err != nil {
		return loadedModules{}, fmt.Errorf("vpp stub: read --startup-conf: %w", err)
	}
	pluginPath, plugins := startupPlugins(string(data))
	return loadedModules{
		known:      true,
		pluginPath: pluginPath,
		plugins:    m.present(plugins),
		engines:    m.present(m.CryptoEngines),
		drivers:    m.present(m.Drivers),
	}, nil
}

func (m *Modules) present(names []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool {
		return slices.Contains(m.Missing, name)
	})
}

// startupPlugins reads the path line and the `plugin <name> { enable }` entries
// that GenerateStartupConf writes, each brace on the line where it writes it.
func startupPlugins(conf string) (path string, plugins []string) {
	current := ""
	for line := range strings.Lines(conf) {
		line = strings.TrimSpace(line)
		if name, isPlugin := strings.CutPrefix(line, "plugin "); isPlugin {
			current = strings.TrimSpace(strings.TrimSuffix(name, "{"))
			continue
		}
		if folder, isPath := strings.CutPrefix(line, "path "); isPath {
			path = strings.TrimSpace(folder)
			continue
		}
		switch line {
		case "enable":
			if current != "" {
				plugins = append(plugins, current)
			}
		case "}":
			current = ""
		}
	}
	return path, plugins
}

// answerCLI answers the commands of the check after the start. Every other
// command stays unhandled, so --strict still reports it.
func (m *loadedModules) answerCLI(body []byte) (map[string]any, []byte, error) {
	if !m.known {
		return nil, nil, errVPPStubUnhandled
	}
	var request vlib.CliInband
	if err := request.Unmarshal(body); err != nil {
		return nil, nil, fmt.Errorf("vpp stub: decode cli_inband: %w", err)
	}
	var text string
	switch request.Cmd {
	case "show plugins":
		text = m.pluginsText()
	case "show crypto engines":
		text = m.enginesText()
	case "show device drivers":
		text = m.driversText()
	case "show logging":
		text = m.loggingText()
	default: // Open set: a command line takes any text.
		return nil, nil, errVPPStubUnhandled
	}
	reply, err := (&vlib.CliInbandReply{Reply: text}).Marshal(nil)
	if err != nil {
		return nil, nil, fmt.Errorf("vpp stub: encode cli_inband_reply: %w", err)
	}
	return map[string]any{"cmd": request.Cmd}, reply, nil
}

// The next three answers have the layout of real VPP v26.06.
// TestModuleAnswersMatchRealVPP compares them with captured answers, in
// internal/component/vpp/testdata/vpp-26.06-amd64.

var pluginDescriptions = map[string]string{
	"acl_plugin.so":       "Access Control Lists (ACL)",
	"nat_plugin.so":       "Network Address Translation (NAT)",
	"tap_plugin.so":       "TAP/TUN device (virtio backend)",
	"wireguard_plugin.so": "Wireguard Protocol",
}

func (m *loadedModules) pluginsText() string {
	const numberWidth, nameWidth, versionWidth = 3, 41, 33
	var text textbuf.Buffer
	text.Str(" Plugin path is: ").Str(m.pluginPath).Str(", plugins shown in load order\n\n").
		Str("     ").Str(padded("Plugin", nameWidth)).Str(padded("Version", versionWidth)).Str("Description\n")
	for at, name := range m.plugins {
		number := strconv.Itoa(at + 1)
		text.Str(strings.Repeat(" ", max(0, numberWidth-len(number)))).Str(number).Str(". ").
			Str(padded(name, nameWidth)).Str(padded("26.06-release", versionWidth)).
			Str(described(pluginDescriptions, name)).Byte('\n')
	}
	return text.String()
}

// stubEngine is what a crypto engine registers beside its name.
type stubEngine struct{ priority, description string }

var stubEngines = map[string]stubEngine{
	"openssl": {priority: "50", description: "OpenSSL"},
	"native":  {priority: "100", description: "Native ISA Optimized Crypto"},
	"ipsecmb": {priority: "80", description: "Intel(R) Multi-Buffer Crypto for IPsec Library2.0.2"},
}

func (m *loadedModules) enginesText() string {
	const nameWidth, priorityWidth = 20, 8
	var text textbuf.Buffer
	text.Str(padded("Name", nameWidth)).Str(padded("Prio", priorityWidth)).Str("Description\n")
	for _, name := range m.engines {
		engine, ok := stubEngines[name]
		if !ok {
			engine = stubEngine{priority: "10", description: stubDescription}
		}
		text.Str(padded(name, nameWidth)).Str(padded(engine.priority, priorityWidth)).Str(engine.description).Byte('\n')
	}
	return text.String()
}

var driverDescriptions = map[string]string{
	"atlantic": "atlantic",
	"iavf":     "Intel Adaptive Virtual Function (X710, E810, E830 VFs)",
	"ige":      "Intel Gigabit Ethernet controllers (i210, i225, i226)",
}

// driversText is a table whose columns are as wide as their longest cell. VPP
// colors the cells.
func (m *loadedModules) driversText() string {
	rows := make([][]string, 0, 1+len(m.drivers))
	rows = append(rows, []string{"name", "bus", "priority", "shared object", "description"})
	for _, name := range m.drivers {
		rows = append(rows, []string{name, "pci", "   0", name + "_driver.so", described(driverDescriptions, name)})
	}
	widths := make([]int, len(rows[0]))
	for _, row := range rows {
		for column, cell := range row {
			widths[column] = max(widths[column], len(cell))
		}
	}
	var text textbuf.Buffer
	for at, row := range rows {
		for column, cell := range row {
			if column > 0 {
				text.Byte(' ')
			}
			if at == 0 {
				text.Str(terminalYellow)
			}
			text.Str(padded(cell, widths[column])).Str(terminalReset)
		}
		text.Byte('\n')
	}
	return text.String()
}

// loggingText names each loaded plugin. Nobody captured the answer of real VPP to
// "show logging", so this layout is no evidence about it. Ze reads the log only
// for the refusal of an engine, which the stub never logs.
func (m *loadedModules) loggingText() string {
	var text textbuf.Buffer
	for _, name := range m.plugins {
		text.Str("2026/12/31 00:00:00:000 notice     plugin/load    Loaded plugin: ").Str(name).Byte('\n')
	}
	return text.String()
}

func described(descriptions map[string]string, name string) string {
	if description, ok := descriptions[name]; ok {
		return description
	}
	return stubDescription
}

func padded(cell string, width int) string {
	return cell + strings.Repeat(" ", max(0, width-len(cell)))
}
