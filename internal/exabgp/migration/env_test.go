package migration

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestParseExaBGPEnv verifies INI file parsed into section/key/value triples.
// VALIDATES: AC-5 -- ExaBGP env file parsed correctly.
// PREVENTS: Malformed INI lines silently dropped or mis-parsed.
func TestParseExaBGPEnv(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    []ExaEnvEntry
		wantErr bool
	}{
		{
			"basic section and key",
			"[exabgp.daemon]\nuser = nobody\n",
			[]ExaEnvEntry{{Section: "daemon", Key: "user", Value: "nobody"}},
			false,
		},
		{
			"multiple keys",
			"[exabgp.log]\npackets = true\nrib = false\n",
			[]ExaEnvEntry{
				{Section: "log", Key: "packets", Value: "true"},
				{Section: "log", Key: "rib", Value: "false"},
			},
			false,
		},
		{
			"blank lines and comments",
			"# comment\n\n[exabgp.daemon]\n; another comment\nuser = nobody\n",
			[]ExaEnvEntry{{Section: "daemon", Key: "user", Value: "nobody"}},
			false,
		},
		{
			"value with spaces",
			"[exabgp.log]\ndestination = /var/log/exabgp.log\n",
			[]ExaEnvEntry{{Section: "log", Key: "destination", Value: "/var/log/exabgp.log"}},
			false,
		},
		{
			"non-exabgp section ignored",
			"[other]\nfoo = bar\n[exabgp.daemon]\nuser = root\n",
			[]ExaEnvEntry{{Section: "daemon", Key: "user", Value: "root"}},
			false,
		},
		{
			"empty input",
			"",
			nil,
			false,
		},
		{
			"key without section",
			"user = nobody\n",
			nil,
			true,
		},
		{
			"nested section",
			"[exabgp.tcp]\nbind = 0.0.0.0\nport = 179\n",
			[]ExaEnvEntry{
				{Section: "tcp", Key: "bind", Value: "0.0.0.0"},
				{Section: "tcp", Key: "port", Value: "179"},
			},
			false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entries, err := ParseExaBGPEnv(tt.input)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, entries)
		})
	}
}

// TestEnvListenerMapping verifies tcp.bind/port produce "no longer supported"
// comments after spec-env-cleanup.
//
// VALIDATES: Listener keys emit drop comments (migrator does not translate).
// PREVENTS: Listener keys silently converted to invalid Ze config.
func TestEnvListenerMapping(t *testing.T) {
	entries := []ExaEnvEntry{
		{Section: "tcp", Key: "bind", Value: "0.0.0.0"},
		{Section: "tcp", Key: "port", Value: "179"},
	}

	output := MapEnvToZe(entries)
	assert.Contains(t, output, "# tcp.bind")
	assert.Contains(t, output, "# tcp.port")
	assert.Contains(t, output, "no longer supported")
}

// TestEnvLogMapping verifies ExaBGP log topic booleans emit unsupported drop
// comments rather than environment/log or system/log config blocks (AC-14).
func TestEnvLogMapping(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
	}{
		{"packets true", "packets", "true"},
		{"packets false", "packets", "false"},
		{"bgp rib true", "rib", "true"},
		{"configuration true", "configuration", "true"},
		{"daemon true", "daemon", "true"},
		{"processes true", "processes", "true"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entries := []ExaEnvEntry{
				{Section: "log", Key: tt.key, Value: tt.value},
			}
			output := MapEnvToZe(entries)
			assert.Contains(t, output, "# log."+tt.key+" = "+tt.value+" -- no longer supported")
			assert.NotContains(t, output, "environment {")
			assert.NotContains(t, output, "system {")
		})
	}
}

// TestEnvCommentOnly verifies unsupported keys produce "no longer supported"
// drop comments.
//
// VALIDATES: AC-23 `debug.pdb = true` -> output contains the drop comment.
// PREVENTS: Unsupported keys silently dropped without user notice.
func TestEnvCommentOnly(t *testing.T) {
	tests := []struct {
		name    string
		section string
		key     string
		value   string
	}{
		{"debug.pdb", "debug", "pdb", "true"},
		{"bgp.connect", "bgp", "connect", "true"},
		{"bgp.accept", "bgp", "accept", "true"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entries := []ExaEnvEntry{
				{Section: tt.section, Key: tt.key, Value: tt.value},
			}
			output := MapEnvToZe(entries)
			assert.Contains(t, output, "#")
			assert.Contains(t, output, "no longer supported")
		})
	}
}

// TestEnvDroppedComment verifies dropped ExaBGP keys emit the
// "no longer supported" comment rather than disappearing silently.
//
// VALIDATES: AC-23/AC-24 drop-comment format.
// PREVENTS: Operators unaware that their config line is ignored.
func TestEnvDroppedComment(t *testing.T) {
	tests := []struct {
		name    string
		section string
		key     string
		value   string
	}{
		{"daemon.drop", "daemon", "drop", "true"},
		{"daemon.daemonize", "daemon", "daemonize", "true"},
		{"daemon.umask", "daemon", "umask", "0137"},
		{"cache.attributes", "cache", "attributes", "true"},
		{"cache.nexthops", "cache", "nexthops", "true"},
		{"api.encoder", "api", "encoder", "json"},
		{"api.respawn", "api", "respawn", "true"},
		{"tcp.attempts", "tcp", "attempts", "3"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entries := []ExaEnvEntry{
				{Section: tt.section, Key: tt.key, Value: tt.value},
			}
			output := MapEnvToZe(entries)
			assert.Contains(t, output, "# "+tt.section+"."+tt.key)
			assert.Contains(t, output, "no longer supported")
		})
	}
}

// TestEnvSurvivingKey verifies surviving keys produce YANG config blocks.
//
// VALIDATES: AC-20 `bgp.openwait` -> YANG `environment { bgp { openwait ...; } }`.
// VALIDATES: AC-21 `tcp.delay` -> `environment { bgp { announce-delay ...m; } }`.
// VALIDATES: AC-22 `daemon.user` -> YANG `environment { daemon { user ...; } }`.
func TestEnvSurvivingKey(t *testing.T) {
	tests := []struct {
		name    string
		section string
		key     string
		value   string
		wantAll []string
	}{
		{"daemon.user", "daemon", "user", "nobody", []string{"environment", "daemon", "user", "nobody"}},
		{"daemon.pid", "daemon", "pid", "/var/run/ze.pid", []string{"environment", "daemon", "pid", "/var/run/ze.pid"}},
		{"bgp.openwait", "bgp", "openwait", "60", []string{"environment", "bgp", "openwait", "60"}},
		{"tcp.delay converts to minutes", "tcp", "delay", "5", []string{"environment", "bgp", "announce-delay", "5m"}},
		{"debug.pprof", "debug", "pprof", ":6060", []string{"environment", "pprof", ":6060"}},
		{"api.ack", "api", "ack", "false", []string{"environment", "exabgp", "api", "ack", "false"}},
		// AC-10: ExaBGP's api.version, auto, 4 or 6; its 0 is auto.
		{"api.version", "api", "version", "4", []string{"environment", "exabgp", "api", "version 4;"}},
		{"api.version 0 is auto", "api", "version", "0", []string{"environment", "exabgp", "api", "version auto;"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entries := []ExaEnvEntry{
				{Section: tt.section, Key: tt.key, Value: tt.value},
			}
			output := MapEnvToZe(entries)
			for _, want := range tt.wantAll {
				assert.Contains(t, output, want,
					"output for %s.%s should contain %q", tt.section, tt.key, want)
			}
		})
	}
}

// TestEnvUnknownKey verifies unknown keys produce a comment for user review.
// VALIDATES: Unrecognized env keys emit "unknown ExaBGP setting" comment.
// PREVENTS: Unknown keys silently dropped without user notice.
func TestEnvUnknownKey(t *testing.T) {
	entries := []ExaEnvEntry{
		{Section: "custom", Key: "thing", Value: "x"},
	}
	output := MapEnvToZe(entries)
	assert.Contains(t, output, "unknown ExaBGP setting")
	assert.Contains(t, output, "custom.thing")
}

// TestEnvDaemonUser verifies daemon.user maps to Ze config.
// VALIDATES: daemon.user produces environment { daemon { user ... } } output.
// PREVENTS: daemon.user entry lost or mapped to wrong config path.
func TestEnvDaemonUser(t *testing.T) {
	entries := []ExaEnvEntry{
		{Section: "daemon", Key: "user", Value: "nobody"},
	}
	output := MapEnvToZe(entries)
	assert.Contains(t, output, "daemon")
	assert.Contains(t, output, "user")
	assert.Contains(t, output, "nobody")
}

// TestEnvLogLevel verifies log.level emits an unsupported drop comment (AC-14).
func TestEnvLogLevel(t *testing.T) {
	entries := []ExaEnvEntry{
		{Section: "log", Key: "level", Value: "DEBUG"},
	}
	output := MapEnvToZe(entries)
	assert.Contains(t, output, "# log.level = DEBUG -- no longer supported")
	assert.NotContains(t, output, "environment {")
	assert.NotContains(t, output, "system {")
}

// TestEnvLogDestination verifies log.destination emits an unsupported drop comment (AC-14).
func TestEnvLogDestination(t *testing.T) {
	entries := []ExaEnvEntry{
		{Section: "log", Key: "destination", Value: "syslog"},
	}
	output := MapEnvToZe(entries)
	assert.Contains(t, output, "# log.destination = syslog -- no longer supported")
	assert.NotContains(t, output, "environment {")
	assert.NotContains(t, output, "system {")
}

// TestEnvFullFile verifies a complete env file migrates surviving keys and
// emits unsupported drop comments for dropped keys including [exabgp.log] (AC-14).
func TestEnvFullFile(t *testing.T) {
	input := strings.Join([]string{
		"[exabgp.daemon]",
		"user = nobody",
		"",
		"[exabgp.log]",
		"level = INFO",
		"packets = true",
		"rib = false",
		"destination = syslog",
		"",
		"[exabgp.tcp]",
		"bind = 0.0.0.0",
		"port = 179",
		"",
		"[exabgp.debug]",
		"pdb = true",
		"",
	}, "\n")

	entries, err := ParseExaBGPEnv(input)
	require.NoError(t, err)
	assert.Len(t, entries, 8)

	output := MapEnvToZe(entries)
	// Should preserve surviving daemon.user mapping.
	assert.Contains(t, output, "user nobody")
	// Should have drop comments for tcp.bind, tcp.port, debug.pdb, and all log.* keys.
	assert.Contains(t, output, "# tcp.bind")
	assert.Contains(t, output, "# tcp.port")
	assert.Contains(t, output, "# debug.pdb")
	assert.Contains(t, output, "# log.level = INFO -- no longer supported")
	assert.Contains(t, output, "# log.packets = true -- no longer supported")
	assert.Contains(t, output, "# log.rib = false -- no longer supported")
	assert.Contains(t, output, "# log.destination = syslog -- no longer supported")
	assert.NotContains(t, output, "bgp.wire debug")
	assert.NotContains(t, output, "plugin.bgp-rib disabled")
}

// TestEnvPortBoundary verifies port values are validated.
// VALIDATES: Boundary test for tcp.port 1-65535.
// PREVENTS: Invalid port values silently accepted.
func TestEnvPortBoundary(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{"valid port 1", "1", false},
		{"valid port 179", "179", false},
		{"valid port 65535", "65535", false},
		{"invalid port 0", "0", true},
		{"invalid port 65536", "65536", true},
		{"invalid port negative", "-1", true},
		{"invalid port text", "abc", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entries := []ExaEnvEntry{
				{Section: "tcp", Key: "port", Value: tt.value},
			}
			err := ValidateEnvEntries(entries)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}
