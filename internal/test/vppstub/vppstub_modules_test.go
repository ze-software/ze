package vppstub

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.fd.io/govpp/binapi/vlib"
)

const realVPPAnswers = "../../component/vpp/testdata/vpp-26.06-amd64"

// stubStartupConf enables the plugins of the captured answers, in their order. One
// more plugin has an entry without enable, which VPP does not load.
const stubStartupConf = `unix {
  nodaemon
}

plugins {
  path /ze-memory/lib/vpp_plugins
  plugin default {
    disable
  }
  plugin acl_plugin.so {
    enable
  }
  plugin nat_plugin.so {
    enable
  }
  plugin tap_plugin.so {
    enable
  }
  plugin wireguard_plugin.so {
    enable
  }
  plugin dpdk_plugin.so {
    disable
  }
}
`

func stubModules(t *testing.T, missing ...string) *Modules {
	t.Helper()
	conf := filepath.Join(t.TempDir(), "startup.conf")
	if err := os.WriteFile(conf, []byte(stubStartupConf), 0o600); err != nil {
		t.Fatal(err)
	}
	return &Modules{
		StartupConf:   conf,
		CryptoEngines: []string{"openssl", "native", "ipsecmb"},
		Drivers:       []string{"ige", "iavf", "atlantic"},
		Missing:       missing,
	}
}

func loadModules(t *testing.T, modules *Modules) *loadedModules {
	t.Helper()
	loaded, err := modules.load()
	if err != nil {
		t.Fatal(err)
	}
	return &loaded
}

func askStub(t *testing.T, loaded *loadedModules, command string) (string, error) {
	t.Helper()
	body, err := (&vlib.CliInband{Cmd: command}).Marshal(nil)
	if err != nil {
		t.Fatal(err)
	}
	_, answer, err := loaded.answerCLI(body)
	if err != nil {
		return "", err
	}
	var reply vlib.CliInbandReply
	if err := reply.Unmarshal(answer); err != nil {
		t.Fatal(err)
	}
	return reply.Reply, nil
}

// VALIDATES: the stub gives the answers of real VPP v26.06, byte for byte apart
// from the carriage returns of the terminal they were captured on.
// PREVENTS: a check in Ze that fits the stub and no real VPP.
func TestModuleAnswersMatchRealVPP(t *testing.T) {
	loaded := loadModules(t, stubModules(t))
	for command, file := range map[string]string{
		"show plugins":        "show-plugins.txt",
		"show crypto engines": "show-crypto-engines.txt",
		"show device drivers": "show-device-drivers.txt",
	} {
		t.Run(command, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(realVPPAnswers, file))
			if err != nil {
				t.Fatal(err)
			}
			want := strings.ReplaceAll(string(data), "\r", "")
			got, err := askStub(t, loaded, command)
			if err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Fatalf("the stub answers\n%q\nand real VPP\n%q", got, want)
			}
		})
	}
}

// VALIDATES: --missing-module leaves one name out, and nothing else.
// PREVENTS: a test that hides one module and proves the absence of another.
func TestModuleAnswersLeaveOutTheMissingName(t *testing.T) {
	for missing, command := range map[string]string{
		"tap_plugin.so": "show plugins",
		"native":        "show crypto engines",
		"iavf":          "show device drivers",
	} {
		t.Run(missing, func(t *testing.T) {
			whole, err := askStub(t, loadModules(t, stubModules(t)), command)
			if err != nil {
				t.Fatal(err)
			}
			got, err := askStub(t, loadModules(t, stubModules(t, missing)), command)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(got, missing) {
				t.Fatalf("the answer still names %s:\n%s", missing, got)
			}
			if lines, want := strings.Count(got, "\n"), strings.Count(whole, "\n")-1; lines != want {
				t.Fatalf("the answer has %d lines, want %d:\n%s", lines, want, got)
			}
		})
	}
}

// VALIDATES: a stub without a startup.conf does not claim to know what it loaded,
// and no stub answers a command that it does not know.
// PREVENTS: an empty answer that reads as "VPP loaded nothing".
func TestModuleCommandsStayUnhandled(t *testing.T) {
	unknown := loadModules(t, &Modules{CryptoEngines: []string{"native"}})
	if _, err := askStub(t, unknown, "show crypto engines"); !errors.Is(err, errVPPStubUnhandled) {
		t.Fatalf("a stub without a startup.conf answered with %v, want it unhandled", err)
	}
	if _, err := askStub(t, loadModules(t, stubModules(t)), "show version"); !errors.Is(err, errVPPStubUnhandled) {
		t.Fatalf("show version answered with %v, want it unhandled", err)
	}
}

// VALIDATES: the stub reads the plugins of its startup.conf once, as VPP does, and
// loads only the enabled ones.
// PREVENTS: a running stub that reports the plugins of a later configuration.
func TestModulesAreFixedAtTheStart(t *testing.T) {
	modules := stubModules(t)
	loaded := loadModules(t, modules)
	if err := os.WriteFile(modules.StartupConf, []byte("plugins {\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := askStub(t, loaded, "show plugins")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "wireguard_plugin.so") {
		t.Fatalf("the stub no longer names the plugin it loaded:\n%s", got)
	}
	if strings.Contains(got, "dpdk_plugin.so") {
		t.Fatalf("the stub names a plugin that its startup.conf disables:\n%s", got)
	}
	modules.StartupConf += ".absent"
	if _, err := modules.load(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("an absent startup.conf gives %v, want that it does not exist", err)
	}
}
