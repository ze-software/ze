package redact

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// VALIDATES: AC-5 of spec-show-system-kernel — KernelCmdline redacts
// key-based secrets (password, passwd, token, secret, passphrase, psk, md5,
// *-password, *-secret, *-passphrase, *-token, *-key, cryptkey, luks.*,
// rd.luks.*, systemd.credential*, systemd.set_credential*, sshkey), quoted
// values with spaces, URL userinfo, bcrypt/SHA-crypt hashes, and PEM private
// key blocks while preserving normal Linux boot parameters untouched.
// PREVENTS: sensitive boot parameters leaking through `show system kernel` or
// `show host | kernel`.
func TestKernelCmdlineRedactsSecrets(t *testing.T) {
	const (
		bcryptHash   = "$2a$10$abcdefghijklmnopqrstuuABCDEFGHIJKLMNOPQRSTUVWXYZ01234"
		shaCryptHash = "$6$rounds=5000$saltsalt$0123456789abcdefABCDEF./"
		sha256Hash   = "$5$saltsalt$0123456789abcdefABCDEF./"
		pemBody      = "MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwPRIVATEKEYDATA"
	)

	t.Run("preserves non-sensitive boot parameters untouched", func(t *testing.T) {
		cases := []struct {
			name string
			raw  string
		}{
			{
				name: "typical linux boot cmdline",
				raw:  "BOOT_IMAGE=/boot/vmlinuz-7.4.0-ze root=PARTUUID=12345678-02 console=ttyS0,115200n8 panic=10 oops=panic init=/sbin/init ro quiet loglevel=4 net.ifnames=0 biosdevname=0 mitigations=auto nokaslr crashkernel=256M@48M isolcpus=2,3 keymap=us vconsole.keymap=us ip=192.0.2.1::192.0.2.254:255.255.255.0::eth0:off",
			},
			{
				name: "empty string",
				raw:  "",
			},
			{
				name: "whitespace only",
				raw:  "   \t\n",
			},
			{
				name: "quoted non-sensitive value with spaces",
				raw:  `root=/dev/sda1 acpi_osi="Windows 2020" quiet`,
			},
			{
				name: "unterminated non-sensitive quote does not panic",
				raw:  `root=/dev/sda1 foo="bar baz`,
			},
			{
				name: "url without userinfo",
				raw:  "root=/dev/sda1 inst.ks=https://mirror.example.net/ks.cfg?release=1 quiet",
			},
			{
				name: "non-key PEM certificate block",
				raw:  "root=/dev/sda1 cert=\"-----BEGIN CERTIFICATE-----\nCERTBODY\n-----END CERTIFICATE-----\" quiet",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got, redacted := KernelCmdline(tc.raw)
				assert.False(t, redacted, "expected no redaction for %q", tc.raw)
				assert.Equal(t, tc.raw, got)
			})
		}
	})

	t.Run("redacts secret key parameters", func(t *testing.T) {
		cases := []struct {
			name       string
			raw        string
			want       string
			forbidden  []string
			mustRemain []string
		}{
			{
				name:       "password and passwd",
				raw:        "root=/dev/sda1 password=hunter2 passwd=letmein quiet",
				want:       "root=/dev/sda1 password=" + Placeholder + " passwd=" + Placeholder + " quiet",
				forbidden:  []string{"hunter2", "letmein"},
				mustRemain: []string{"root=/dev/sda1", "quiet"},
			},
			{
				name:       "token secret passphrase psk md5",
				raw:        "console=ttyS0 token=tok1 secret=sec1 passphrase=pp1 psk=psk1 md5=md51 panic=10",
				want:       "console=ttyS0 token=" + Placeholder + " secret=" + Placeholder + " passphrase=" + Placeholder + " psk=" + Placeholder + " md5=" + Placeholder + " panic=10",
				forbidden:  []string{"tok1", "sec1", "pp1", "psk1", "md51"},
				mustRemain: []string{"console=ttyS0", "panic=10"},
			},
			{
				name:       "hyphen underscore and dot secret suffixes",
				raw:        "ro foo-password=p1 root_password=p2 foo-secret=s1 foo_secret=s2 foo-passphrase=pp1 foo_passphrase=pp2 auth-token=t1 auth_token=t2 foo-key=k1 ssh_key=k2 api.key=k3 oops=panic",
				want:       "ro foo-password=" + Placeholder + " root_password=" + Placeholder + " foo-secret=" + Placeholder + " foo_secret=" + Placeholder + " foo-passphrase=" + Placeholder + " foo_passphrase=" + Placeholder + " auth-token=" + Placeholder + " auth_token=" + Placeholder + " foo-key=" + Placeholder + " ssh_key=" + Placeholder + " api.key=" + Placeholder + " oops=panic",
				forbidden:  []string{"p1", "p2", "s1", "s2", "pp1", "pp2", "t1", "t2", "k1", "k2", "k3"},
				mustRemain: []string{"ro", "oops=panic"},
			},
			{
				name:       "cryptkey luks and rd.luks parameters",
				raw:        "root=/dev/sda1 cryptkey=UUID=1234:ext4:/keyfile luks.key=/etc/key luks.keyfile=/dev/sdb1 luks.passphrase=lukspass rd.luks.key=/etc/rdkey:UUID=9999 quiet",
				want:       "root=/dev/sda1 cryptkey=" + Placeholder + " luks.key=" + Placeholder + " luks.keyfile=" + Placeholder + " luks.passphrase=" + Placeholder + " rd.luks.key=" + Placeholder + " quiet",
				forbidden:  []string{"/keyfile", "/etc/key", "/dev/sdb1", "lukspass", "/etc/rdkey"},
				mustRemain: []string{"root=/dev/sda1", "quiet"},
			},
			{
				name:       "systemd credentials and sshkey",
				raw:        "ro systemd.credential=root.pw:s3cr3t systemd.credential_binary=k:YmFzZTY0 systemd.set_credential=a:b1 systemd.set_credential_binary=a:YmFzZTY1 sshkey=ssh-ed25519-secret panic=10",
				want:       "ro systemd.credential=" + Placeholder + " systemd.credential_binary=" + Placeholder + " systemd.set_credential=" + Placeholder + " systemd.set_credential_binary=" + Placeholder + " sshkey=" + Placeholder + " panic=10",
				forbidden:  []string{"s3cr3t", "YmFzZTY0", "b1", "YmFzZTY1", "ssh-ed25519-secret"},
				mustRemain: []string{"ro", "panic=10"},
			},
			{
				name:       "case insensitive keys and plaintext prefix",
				raw:        "ro PASSWORD=uppersecret plaintext-password=plainsecret quiet",
				want:       "ro PASSWORD=" + Placeholder + " plaintext-password=" + Placeholder + " quiet",
				forbidden:  []string{"uppersecret", "plainsecret"},
				mustRemain: []string{"ro", "quiet"},
			},
			{
				name:       "double-quoted secret value with spaces",
				raw:        `root=/dev/sda1 secret="my super secret" console=ttyS0`,
				want:       "root=/dev/sda1 secret=" + Placeholder + " console=ttyS0",
				forbidden:  []string{"my", "super"},
				mustRemain: []string{"root=/dev/sda1", "console=ttyS0"},
			},
			{
				name:       "whole token double-quoted secret",
				raw:        `root=/dev/sda1 "password=whole token secret" quiet`,
				want:       "root=/dev/sda1 password=" + Placeholder + " quiet",
				forbidden:  []string{"whole", "token"},
				mustRemain: []string{"root=/dev/sda1", "quiet"},
			},
			{
				name:       "unterminated quote on secret fails closed",
				raw:        `root=/dev/sda1 password="unterminated secret value`,
				want:       "root=/dev/sda1 password=" + Placeholder,
				forbidden:  []string{"unterminated", "secret", "value"},
				mustRemain: []string{"root=/dev/sda1"},
			},
			{
				name:       "empty secret value fails closed",
				raw:        "root=/dev/sda1 password= quiet",
				want:       "root=/dev/sda1 password=" + Placeholder + " quiet",
				mustRemain: []string{"root=/dev/sda1", "quiet"},
			},
			{
				name:       "nested systemd.setenv secret assignment",
				raw:        "ro systemd.setenv=DB_PASSWORD=nestedpass systemd.setenv=API_TOKEN=nestedtok quiet",
				want:       "ro systemd.setenv=DB_PASSWORD=" + Placeholder + " systemd.setenv=API_TOKEN=" + Placeholder + " quiet",
				forbidden:  []string{"nestedpass", "nestedtok"},
				mustRemain: []string{"ro", "quiet"},
			},
			{
				name:       "NUL separator cannot smuggle secret into previous parameter",
				raw:        "root=/dev/sda1\x00password=smuggled quiet",
				want:       "root=/dev/sda1\x00password=" + Placeholder + " quiet",
				forbidden:  []string{"smuggled"},
				mustRemain: []string{"root=/dev/sda1", "quiet"},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got, redacted := KernelCmdline(tc.raw)
				assert.True(t, redacted, "expected redaction for %q", tc.raw)
				assert.Equal(t, tc.want, got)
				for _, secret := range tc.forbidden {
					assert.NotContains(t, got, secret)
				}
				for _, keep := range tc.mustRemain {
					assert.Contains(t, got, keep)
				}
			})
		}
	})

	t.Run("redacts URL userinfo under non-secret keys and bare tokens", func(t *testing.T) {
		cases := []struct {
			name      string
			raw       string
			want      string
			forbidden []string
		}{
			{
				name:      "key value URL with user and password",
				raw:       "root=/dev/sda1 inst.ks=https://admin:s3cr3t@10.0.0.5/ks.cfg?a=1 quiet",
				want:      "root=/dev/sda1 inst.ks=https://" + Placeholder + "@10.0.0.5/ks.cfg?a=1 quiet",
				forbidden: []string{"admin", "s3cr3t"},
			},
			{
				name:      "key value URL with bare token userinfo",
				raw:       "inst.ks=http://baretoken@10.0.0.5/ks.cfg",
				want:      "inst.ks=http://" + Placeholder + "@10.0.0.5/ks.cfg",
				forbidden: []string{"baretoken"},
			},
			{
				name:      "bare URL with userinfo and query string",
				raw:       "ro https://admin:s3cr3t@10.0.0.5/ks.cfg?a=1 quiet",
				want:      "ro https://" + Placeholder + "@10.0.0.5/ks.cfg?a=1 quiet",
				forbidden: []string{"admin", "s3cr3t"},
			},
			{
				name:      "quoted URL with userinfo",
				raw:       `ro inst.ks="https://admin:s3cr3t@10.0.0.5/ks.cfg" quiet`,
				want:      "ro inst.ks=https://" + Placeholder + "@10.0.0.5/ks.cfg quiet",
				forbidden: []string{"admin", "s3cr3t"},
			},
			{
				name:      "malformed URL with control char fails closed",
				raw:       "ro inst.ks=\"https://admin:s3cr3t@bad host/\x7f\" quiet",
				want:      "ro inst.ks=" + Placeholder + " quiet",
				forbidden: []string{"admin", "s3cr3t"},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got, redacted := KernelCmdline(tc.raw)
				assert.True(t, redacted)
				assert.Equal(t, tc.want, got)
				for _, secret := range tc.forbidden {
					assert.NotContains(t, got, secret)
				}
			})
		}
	})

	t.Run("redacts bcrypt and SHA-crypt password hashes under non-secret keys and bare", func(t *testing.T) {
		cases := []struct {
			name   string
			raw    string
			want   string
			secret string
		}{
			{
				name:   "bcrypt under non-secret key",
				raw:    "ro custom=" + bcryptHash + " quiet",
				want:   "ro custom=" + Placeholder + " quiet",
				secret: bcryptHash,
			},
			{
				name:   "bare bcrypt token",
				raw:    "ro " + bcryptHash + " quiet",
				want:   "ro " + Placeholder + " quiet",
				secret: bcryptHash,
			},
			{
				name:   "SHA-512 crypt with rounds= under non-secret key",
				raw:    "ro custom=" + shaCryptHash + " quiet",
				want:   "ro custom=" + Placeholder + " quiet",
				secret: shaCryptHash,
			},
			{
				name:   "bare SHA-512 crypt with rounds=",
				raw:    "ro " + shaCryptHash + " quiet",
				want:   "ro " + Placeholder + " quiet",
				secret: shaCryptHash,
			},
			{
				name:   "quoted SHA-256 crypt under non-secret key",
				raw:    `ro custom="` + sha256Hash + `" quiet`,
				want:   "ro custom=" + Placeholder + " quiet",
				secret: sha256Hash,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got, redacted := KernelCmdline(tc.raw)
				assert.True(t, redacted)
				assert.Equal(t, tc.want, got)
				assert.NotContains(t, got, tc.secret)
			})
		}
	})

	t.Run("redacts PEM private key blocks", func(t *testing.T) {
		cases := []struct {
			name string
			raw  string
		}{
			{
				name: "inline space-separated PEM private key",
				raw:  "root=/dev/sda1 -----BEGIN PRIVATE KEY----- " + pemBody + " -----END PRIVATE KEY----- quiet", // secret-scan: allow
			},
			{
				name: "quoted multi-line RSA private key under non-secret key",
				raw:  "root=/dev/sda1 custom=\"-----BEGIN RSA PRIVATE KEY-----\n" + pemBody + "\n-----END RSA PRIVATE KEY-----\" quiet", // secret-scan: allow
			},
			{
				name: "truncated unclosed PEM private key fails closed",
				raw:  "root=/dev/sda1 custom=\"-----BEGIN OPENSSH PRIVATE KEY----- " + pemBody, // secret-scan: allow
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got, redacted := KernelCmdline(tc.raw)
				assert.True(t, redacted)
				assert.Contains(t, got, "root=/dev/sda1")
				assert.Contains(t, got, Placeholder)
				assert.NotContains(t, got, pemBody)
				assert.NotContains(t, got, "PRIVATE KEY")
			})
		}
	})
}
