// Design: docs/architecture/ai-assistant.md -- laptop ai.conf loader and CLI override tests
package client

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestAIConfigLoadAndValidate covers valid parsing, missing-file silence,
// permission enforcement, unknown keys/profiles, URL and model boundaries,
// dash-leading flags, and non-mutating session overrides.
//
// VALIDATES: AC-1, AC-2, AC-7 -- laptop ai.conf loading, validation, and
// ze cli flag overrides before dialing.
// PREVENTS: unsafe file permissions being ignored, unknown keys silently
// accepted, invalid URLs/models/flags reaching SSH dial, or overrides mutating
// ai.conf on disk.
func TestAIConfigLoadAndValidate(t *testing.T) {
	t.Run("missing file disables AI silently", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", tmp)
		t.Setenv("XDG_CONFIG_DIRS", tmp)

		cfg, enabled, err := loadAndResolveAI(aiCLIOptions{})
		if err != nil {
			t.Fatalf("unexpected error for missing ai.conf: %v", err)
		}
		if enabled || cfg != nil {
			t.Fatalf("got cfg %+v (enabled=%v), want disabled when ai.conf is absent", cfg, enabled)
		}
	})

	t.Run("valid config with comments and overrides", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", tmp)
		t.Setenv("XDG_CONFIG_DIRS", tmp)
		confPath := writeTestAIConf(t, tmp, 0o600, `
# Hash comment
ai {
    forward-by-default true;
    default-profile local;

    // Slash comment
    profile local {
        type openai-compatible;
        base-url "http://127.0.0.1:11434/v1";
        model "qwen2.5:32b";
    }

    profile corp {
        type openai-compatible
        base-url "https://llm.corp.example/v1"
        model "corp-router-model"
        api-key-env "CORP_LLM_KEY"
    }
}
`)
		before, err := os.ReadFile(confPath)
		if err != nil {
			t.Fatalf("read ai.conf: %v", err)
		}

		// Default profile activates when forward-by-default is true.
		cfg, enabled, err := loadAndResolveAI(aiCLIOptions{})
		if err != nil {
			t.Fatalf("load default profile: %v", err)
		}
		if !enabled || cfg == nil {
			t.Fatal("expected active AI config, got disabled")
		}
		if cfg.Provider != sshclient.AIProviderOpenAICompat {
			t.Errorf("provider = %q, want %q", cfg.Provider, sshclient.AIProviderOpenAICompat)
		}
		if cfg.BaseURL.String() != "http://127.0.0.1:11434/v1" {
			t.Errorf("base-url = %q, want http://127.0.0.1:11434/v1", cfg.BaseURL.String())
		}
		if cfg.Model != "qwen2.5:32b" {
			t.Errorf("model = %q, want qwen2.5:32b", cfg.Model)
		}

		// --no-ai suppresses forwarding completely.
		cfg, enabled, err = loadAndResolveAI(aiCLIOptions{NoAI: true})
		if err != nil {
			t.Fatalf("--no-ai error: %v", err)
		}
		if enabled || cfg != nil {
			t.Fatalf("--no-ai returned %+v (enabled=%v), want disabled", cfg, enabled)
		}

		// --ai-profile, --ai-endpoint, and --ai-model override for this session only.
		cfg, enabled, err = loadAndResolveAI(aiCLIOptions{
			Profile:  "corp",
			Endpoint: "https://override.corp.example/v1",
			Model:    "override-model",
		})
		if err != nil {
			t.Fatalf("override error: %v", err)
		}
		if !enabled || cfg == nil {
			t.Fatal("expected active override AI config, got disabled")
		}
		if cfg.BaseURL.String() != "https://override.corp.example/v1" {
			t.Errorf("override base-url = %q, want https://override.corp.example/v1", cfg.BaseURL.String())
		}
		if cfg.Model != "override-model" {
			t.Errorf("override model = %q, want override-model", cfg.Model)
		}
		if cfg.APIKeyEnv != "CORP_LLM_KEY" {
			t.Errorf("override api-key-env = %q, want CORP_LLM_KEY", cfg.APIKeyEnv)
		}

		after, err := os.ReadFile(confPath)
		if err != nil {
			t.Fatalf("re-read ai.conf: %v", err)
		}
		if !bytes.Equal(before, after) {
			t.Fatal("ai.conf was mutated by session override")
		}
	})

	t.Run("forward-by-default false returns nil without flags", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", tmp)
		t.Setenv("XDG_CONFIG_DIRS", tmp)
		writeTestAIConf(t, tmp, 0o600, `
ai {
    forward-by-default false;
    default-profile local;
    profile local {
        type openai-compatible;
        base-url "http://127.0.0.1:11434/v1";
        model "qwen2.5:32b";
    }
}
`)
		cfg, enabled, err := loadAndResolveAI(aiCLIOptions{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if enabled || cfg != nil {
			t.Fatalf("got cfg %+v (enabled=%v), want disabled when forward-by-default is false", cfg, enabled)
		}

		cfg, enabled, err = loadAndResolveAI(aiCLIOptions{Profile: "local"})
		if err != nil {
			t.Fatalf("explicit --ai-profile failed: %v", err)
		}
		if !enabled || cfg == nil || cfg.Model != "qwen2.5:32b" {
			t.Fatalf("explicit --ai-profile returned %+v (enabled=%v), want local model", cfg, enabled)
		}
	})

	t.Run("0644 permissions refused with chmod fix", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", tmp)
		t.Setenv("XDG_CONFIG_DIRS", tmp)
		confPath := writeTestAIConf(t, tmp, 0o644, `
ai {
    profile local {
        type openai-compatible;
        base-url "http://127.0.0.1:11434/v1";
        model "qwen2.5:32b";
    }
}
`)
		_, _, err := loadAndResolveAI(aiCLIOptions{})
		assertOperErrContains(t, err, "0644", "chmod 0600 "+confPath)

		// --no-ai bypasses forwarding even when ai.conf has loose permissions.
		cfg, enabled, err := loadAndResolveAI(aiCLIOptions{NoAI: true})
		if err != nil {
			t.Fatalf("--no-ai failed on 0644 ai.conf: %v", err)
		}
		if enabled || cfg != nil {
			t.Fatalf("--no-ai returned %+v (enabled=%v), want disabled", cfg, enabled)
		}
	})

	t.Run("anthropic and openai accept default and custom base-url", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", tmp)
		t.Setenv("XDG_CONFIG_DIRS", tmp)
		writeTestAIConf(t, tmp, 0o600, `
ai {
    profile claude-default {
        type anthropic;
        model "claude-sonnet-4-6";
        api-key-env "ANTHROPIC_API_KEY";
    }

    profile claude-proxy {
        type anthropic;
        base-url "https://anthropic.corp.example/gateway";
        model "claude-sonnet-4-6";
        api-key-env "ANTHROPIC_API_KEY";
    }

    profile openai-default {
        type openai;
        model "gpt-4.1";
        api-key-env "OPENAI_API_KEY";
    }

    profile openai-proxy {
        type openai;
        base-url "https://openai.corp.example/v1";
        model "gpt-4.1";
        api-key-env "OPENAI_API_KEY";
    }
}
`)
		cases := []struct {
			profile  string
			provider string
			baseURL  string
		}{
			{profile: "claude-default", provider: sshclient.AIProviderAnthropic, baseURL: aiDefaultAnthropicBaseURL},
			{profile: "claude-proxy", provider: sshclient.AIProviderAnthropic, baseURL: "https://anthropic.corp.example/gateway"},
			{profile: "openai-default", provider: sshclient.AIProviderOpenAI, baseURL: aiDefaultOpenAIBaseURL},
			{profile: "openai-proxy", provider: sshclient.AIProviderOpenAI, baseURL: "https://openai.corp.example/v1"},
		}
		for _, tc := range cases {
			t.Run(tc.profile, func(t *testing.T) {
				cfg, enabled, err := loadAndResolveAI(aiCLIOptions{Profile: tc.profile})
				if err != nil {
					t.Fatalf("load profile %q: %v", tc.profile, err)
				}
				if !enabled || cfg == nil {
					t.Fatalf("profile %q returned disabled", tc.profile)
				}
				if cfg.Provider != tc.provider {
					t.Errorf("provider = %q, want %q", cfg.Provider, tc.provider)
				}
				if cfg.BaseURL.String() != tc.baseURL {
					t.Errorf("base-url = %q, want %q", cfg.BaseURL.String(), tc.baseURL)
				}
			})
		}
	})

	t.Run("unknown profile and unknown keys refused", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", tmp)
		t.Setenv("XDG_CONFIG_DIRS", tmp)
		writeTestAIConf(t, tmp, 0o600, `
ai {
    profile local {
        type openai-compatible;
        base-url "http://127.0.0.1:11434/v1";
        model "qwen2.5:32b";
    }
}
`)
		_, _, err := loadAndResolveAI(aiCLIOptions{Profile: "missing"})
		assertOperErrContains(t, err, "missing", "local")

		_, err = parseAIConfig("ai.conf", `ai { bogus true; }`)
		assertOperErrContains(t, err, "bogus", "forward-by-default")

		_, err = parseAIConfig("ai.conf", `ai { profile p { type openai-compatible; base-url "http://127.0.0.1:1/v1"; model "m"; extra 1; } }`)
		assertOperErrContains(t, err, "extra", "api-key-env")

		_, err = parseAIConfig("ai.conf", `other { }`)
		assertOperErrContains(t, err, "other", "ai")

		_, err = parseAIConfig("ai.conf", `ai { profile p { type openai-compatible; model "m"; } }`)
		assertOperErrContains(t, err, "base-url", aiExampleEndpoint)

		_, err = parseAIConfig("ai.conf", `ai { profile p { type gemini; base-url "https://example.invalid"; model "m"; } }`)
		assertOperErrContains(t, err, "gemini", sshclient.AIProviderOpenAICompat, sshclient.AIProviderAnthropic, sshclient.AIProviderOpenAI)

		_, err = parseAIConfig("ai.conf", `ai { profile p { type openai-compatible; base-url "http://127.0.0.1:1/v1"; model "m"; api-key-env "123BAD"; } }`)
		assertOperErrContains(t, err, "123BAD", "OPENAI_API_KEY")
	})

	t.Run("non-http(s) and hostless URLs refused", func(t *testing.T) {
		badURLs := []string{
			"file:///etc/passwd",
			"ftp://llm.example/v1",
			"http:///v1",
			"https://",
			"http://127.0.0.1:11434/v1#frag",
		}
		for _, raw := range badURLs {
			_, _, err := loadAndResolveAI(aiCLIOptions{Endpoint: raw, Model: "m"})
			if err == nil {
				t.Errorf("endpoint %q: expected error, got nil", raw)
				continue
			}
			if _, ok := errors.AsType[*opererr.Error](err); !ok {
				t.Errorf("endpoint %q: expected *opererr.Error, got %T: %v", raw, err, err)
			}
		}
	})

	t.Run("dash-leading flags refused before dialing", func(t *testing.T) {
		cases := []struct {
			name string
			args []string
			want string
		}{
			{name: "ai-profile", args: []string{"--ai-profile", "--no-ai"}, want: "--ai-profile"},
			{name: "ai-endpoint", args: []string{"--ai-endpoint", "--user"}, want: "--ai-endpoint"},
			{name: "ai-model", args: []string{"--ai-model", "-c"}, want: "--ai-model"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, _, err := loadAndResolveAI(parseTestAIFlags(tc.args))
				assertOperErrContains(t, err, tc.want, "dash")

				// runBGP must refuse before attempting SSH credentials/dial.
				if code := runBGP(tc.args); code != 1 {
					t.Errorf("runBGP(%v) exit code = %d, want 1", tc.args, code)
				}
			})
		}
	})

	t.Run("model boundary lengths 0, 1, 128, 129 and control char", func(t *testing.T) {
		if err := validateAIModel("", "--ai-model", "fix"); err == nil {
			t.Error("model length 0: expected error, got nil")
		}
		if err := validateAIModel("a", "--ai-model", "fix"); err != nil {
			t.Errorf("model length 1: unexpected error: %v", err)
		}
		if err := validateAIModel(strings.Repeat("m", 128), "--ai-model", "fix"); err != nil {
			t.Errorf("model length 128: unexpected error: %v", err)
		}
		if err := validateAIModel(strings.Repeat("m", 129), "--ai-model", "fix"); err == nil {
			t.Error("model length 129: expected error, got nil")
		}
		if err := validateAIModel("bad\nmodel", "--ai-model", "fix"); err == nil {
			t.Error("model with newline: expected error, got nil")
		}
	})
}

func writeTestAIConf(t *testing.T, xdgHome string, perm os.FileMode, content string) string {
	t.Helper()
	dir := filepath.Join(xdgHome, "ze")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	confPath := filepath.Join(dir, "ai.conf")
	if err := os.WriteFile(confPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", confPath, err)
	}
	if err := os.Chmod(confPath, perm); err != nil {
		t.Fatalf("chmod %s: %v", confPath, err)
	}
	return confPath
}

func assertOperErrContains(t *testing.T, err error, subs ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected *opererr.Error containing %v, got nil", subs)
	}
	var oe *opererr.Error
	if !errors.As(err, &oe) {
		t.Fatalf("expected *opererr.Error, got %T: %v", err, err)
	}
	msg := oe.Error()
	for _, sub := range subs {
		if !strings.Contains(msg, sub) {
			t.Errorf("error %q missing expected substring %q", msg, sub)
		}
	}
}

func parseTestAIFlags(args []string) aiCLIOptions {
	var opts aiCLIOptions
	if len(args) >= 2 {
		switch args[0] {
		case "--ai-profile":
			opts.Profile = args[1]
		case "--ai-endpoint":
			opts.Endpoint = args[1]
		case "--ai-model":
			opts.Model = args[1]
		}
	}
	return opts
}
