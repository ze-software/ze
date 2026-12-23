package provision

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/installarg"
)

func TestWithInstallLogDefaults(t *testing.T) {
	tests := []struct {
		name     string
		environ  []string
		wantAdd  []string // keys (assignments) expected to be appended
		wantSame bool     // true => returned slice must equal input (no change)
	}{
		{
			name:    "no log set adds all three subsystems",
			environ: []string{"PATH=/bin", "HOME=/root"},
			wantAdd: []string{"ze.log.dhcpserver=info", "ze.log.tftpserver=info", "ze.log.imageserver=info"},
		},
		{
			name:     "explicit global ze.log is respected",
			environ:  []string{"PATH=/bin", "ze.log=debug"},
			wantSame: true,
		},
		{
			name:     "global ZE_LOG (uppercase underscore form) is respected",
			environ:  []string{"PATH=/bin", "ZE_LOG=warn"},
			wantSame: true,
		},
		{
			name:    "one subsystem already set: only the others are added",
			environ: []string{"ze.log.dhcpserver=debug"},
			wantAdd: []string{"ze.log.tftpserver=info", "ze.log.imageserver=info"},
		},
		{
			name:    "underscore form of a subsystem is recognized",
			environ: []string{"ze_log_imageserver=debug"},
			wantAdd: []string{"ze.log.dhcpserver=info", "ze.log.tftpserver=info"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := withInstallLogDefaults(tt.environ)

			if tt.wantSame {
				if !slices.Equal(got, tt.environ) {
					t.Fatalf("expected unchanged environ, got %v", got)
				}
				return
			}

			// Original entries must be preserved.
			for _, e := range tt.environ {
				if !slices.Contains(got, e) {
					t.Errorf("original entry %q dropped", e)
				}
			}
			// Expected additions must be present.
			for _, want := range tt.wantAdd {
				if !slices.Contains(got, want) {
					t.Errorf("expected %q to be added, got %v", want, got)
				}
			}
			// No subsystem we did not intend to add should appear.
			added := got[len(tt.environ):]
			if len(added) != len(tt.wantAdd) {
				t.Errorf("added %v, want exactly %v", added, tt.wantAdd)
			}
		})
	}
}

func TestHasEnvKeyNormalization(t *testing.T) {
	env := []string{"ZE_LOG=info", "PATH=/bin"}
	for _, form := range []string{"ze.log", "ze_log", "ZE.LOG", "ZE_LOG", "ze-log"} {
		if !hasEnvKey(env, form) {
			t.Errorf("hasEnvKey did not match %q against ZE_LOG", form)
		}
	}
	if hasEnvKey(env, "ze.log.dhcpserver") {
		t.Error("ze.log.dhcpserver must not match the global ze.log entry")
	}
}

// TestReformatFlagReachesTheGeneratedConfig parses a whole command line and
// generates the configuration from it.
//
// VALIDATES: the answer given with --reformat, and refuse when it is absent, is
// the one in the image-server block; any other word is an error that names the
// flag and the three answers.
// PREVENTS: a flag that parses and is then dropped before the configuration.
func TestReformatFlagReachesTheGeneratedConfig(t *testing.T) {
	base := []string{
		"--interface", "eth0", "--network", "192.0.2.0/24", "--image", "/images/ze.img",
		"--ssh-username", "admin", "--ssh-password", "secret",
	}
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{name: "absent", want: installarg.ValueRefuse},
		{name: "accept", args: []string{"--reformat", "accept"}, want: installarg.ValueAccept},
		{name: "ask", args: []string{"--reformat", "ask"}, want: installarg.ValueAsk},
		{name: "refuse", args: []string{"--reformat", "refuse"}, want: installarg.ValueRefuse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flags, err := parseFlags(slices.Concat(base, tc.args))
			if err != nil {
				t.Fatal(err)
			}
			params, err := flags.params()
			if err != nil {
				t.Fatal(err)
			}
			params.serverIP = "192.0.2.1"
			_, imageServer, found := strings.Cut(generateConfig(params), "image-server {")
			if !found {
				t.Fatal("no image-server block in the generated configuration")
			}
			if !strings.Contains(imageServer, "        reformat "+tc.want+";\n") {
				t.Fatalf("image-server block does not carry %s:\n%s", tc.want, imageServer)
			}
		})
	}

	flags, err := parseFlags(slices.Concat(base, []string{"--reformat", "maybe"}))
	if err != nil {
		t.Fatal(err)
	}
	_, err = flags.params()
	if err == nil {
		t.Fatal("--reformat maybe was accepted")
	}
	for _, want := range []string{"--reformat", installarg.ValueAccept, installarg.ValueRefuse, installarg.ValueAsk} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want it to name %q", err, want)
		}
	}
}

// TestGenerateConfigCarriesTheReformatAnswer reads the answer out of the
// configuration the provisioning server starts with.
//
// VALIDATES: --reformat reaches service image-server reformat, which puts it on
// the installer's kernel command line.
// PREVENTS: an operator of ze-host install remote with no way to accept the
// erase of a disk that holds other data.
func TestGenerateConfigCarriesTheReformatAnswer(t *testing.T) {
	for _, mode := range []installarg.Mode{installarg.ModeAccept, installarg.ModeRefuse, installarg.ModeAsk} {
		t.Run(mode.String(), func(t *testing.T) {
			got := generateConfig(configParams{
				iface: "eth0", network: "192.0.2.0/24", image: "/images/ze.img", serverIP: "192.0.2.1",
				sshUsername: "admin", sshPassHash: "hash", rescueAuth: "auth", reformat: mode,
			})
			_, imageServer, found := strings.Cut(got, "image-server {")
			if !found {
				t.Fatalf("no image-server block in:\n%s", got)
			}
			if !strings.Contains(imageServer, "        reformat "+mode.String()+";\n") {
				t.Fatalf("image-server block does not carry %s:\n%s", mode, imageServer)
			}
		})
	}
}
