package config

import (
	"strings"
	"testing"
	"time"
)

// TestValidateArchiveLocation_Valid verifies file://, https:// with a host,
// and loopback http:// locations are accepted.
//
// VALIDATES: file://, https:// and loopback http:// (127.0.0.1, ::1,
// localhost) locations pass.
// PREVENTS: a valid archive destination refused at commit.
func TestValidateArchiveLocation_Valid(t *testing.T) {
	for _, location := range []string{
		"file:///backups/configs",
		"http://127.0.0.1/archive",
		"http://127.0.0.1:8080/archive",
		"http://[::1]:8080/archive",
		"http://localhost/archive",
		"https://config-server.example.com/archive",
	} {
		if err := ValidateArchiveLocation(location); err != nil {
			t.Errorf("ValidateArchiveLocation(%q) = %v, want nil", location, err)
		}
	}
}

// TestValidateArchiveLocation_Invalid verifies every other form is refused
// with a message that names the value and the accepted forms.
//
// VALIDATES: scp, sftp and ftp schemes, an empty value and a value with no
// scheme are refused, and each message carries the accepted forms.
// PREVENTS: a location the uploader cannot dispatch committing clean.
func TestValidateArchiveLocation_Invalid(t *testing.T) {
	for _, location := range []string{
		"scp://user@host:/path",
		"sftp://user@host/path",
		"ftp://server/path",
		"",
		"just-a-path",
		"://bad",
	} {
		err := ValidateArchiveLocation(location)
		if err == nil {
			t.Errorf("ValidateArchiveLocation(%q) = nil, want an error", location)
			continue
		}
		if !strings.Contains(err.Error(), "file://, https:// or loopback http://") {
			t.Errorf("ValidateArchiveLocation(%q) = %q, want the accepted forms named", location, err)
		}
	}
}

// TestValidateArchiveLocation_RedactsCredentials verifies a refusal never
// carries the password of the URL it refuses.
//
// VALIDATES: the unsupported-scheme and missing-scheme refusals drop userinfo.
// PREVENTS: a password in a config error, a log line or a commit refusal.
func TestValidateArchiveLocation_RedactsCredentials(t *testing.T) {
	for _, location := range []string{
		"ftp://admin:s3cret@host.example.com/path",
		"//admin:s3cret@host/path",
	} {
		err := ValidateArchiveLocation(location)
		if err == nil {
			t.Fatalf("ValidateArchiveLocation(%q) = nil, want an error", location)
		}
		if strings.Contains(err.Error(), "s3cret") {
			t.Errorf("ValidateArchiveLocation(%q) leaks the password: %q", location, err)
		}
	}
}

// TestParseArchiveTimeout verifies a positive Go duration parses and every
// other value is an error naming the value.
//
// VALIDATES: 10s and 2m parse; "5 minutes", "0s", "-1s" and "" are refused.
// PREVENTS: an invalid timeout replaced by 30s in silence.
func TestParseArchiveTimeout(t *testing.T) {
	valid := map[string]time.Duration{"10s": 10 * time.Second, "2m": 2 * time.Minute}
	for value, want := range valid {
		got, err := ParseArchiveTimeout(value)
		if err != nil {
			t.Errorf("ParseArchiveTimeout(%q) error %v, want %v", value, err, want)
			continue
		}
		if got != want {
			t.Errorf("ParseArchiveTimeout(%q) = %v, want %v", value, got, want)
		}
	}
	for _, value := range []string{"5 minutes", "0s", "-1s", ""} {
		_, err := ParseArchiveTimeout(value)
		if err == nil {
			t.Errorf("ParseArchiveTimeout(%q) = nil error, want a refusal", value)
			continue
		}
		if !strings.Contains(err.Error(), "30s or 2m") {
			t.Errorf("ParseArchiveTimeout(%q) = %q, want the accepted form named", value, err)
		}
	}
}

const (
	archiveTestPath          = "system/archive[offsite]/location"
	archiveTestRedacted      = "<redacted>"
	archiveTestSecret        = "s3cret"
	archiveTestLoopbackHosts = "127.0.0.1, ::1 or localhost"
	archiveTestHTTPSPrefix   = "https://"
)

// TestValidateArchiveLocation_RefusesUserinfo verifies AC-3 across all four
// userinfo shapes, other schemes, combined remote plain HTTP, and empty-host
// URLs carrying userinfo.
//
// VALIDATES: every URL with userinfo is refused with <redacted>, never leaks
// the password or bare secret, names the userinfo shape, and ends with the
// shape-specific fix line naming the entry offsite.
// PREVENTS: credentials stored and shown in clear inside archive location URLs.
func TestValidateArchiveLocation_RefusesUserinfo(t *testing.T) {
	validator := ArchiveLocationValidator()

	cases := []struct {
		name          string
		location      string
		wantContains  []string
		wantNotInMsg  []string
		wantFixSuffix string
	}{
		{
			name:     "user_and_password_https",
			location: "https://backup:s3cret@archive.example.com/configs",
			wantContains: []string{
				archiveTestRedacted,
				"carries a username and a password in the URL",
			},
			wantNotInMsg:  []string{archiveTestSecret},
			wantFixSuffix: "fix: set system archive offsite location https://archive.example.com/configs and set system archive offsite username backup and set system archive offsite password <the password from the URL>",
		},
		{
			name:     "password_only_https",
			location: "https://:s3cret@archive.example.com/configs",
			wantContains: []string{
				archiveTestRedacted,
				"carries a password in the URL",
			},
			wantNotInMsg:  []string{archiveTestSecret, "set system archive offsite username"},
			wantFixSuffix: "fix: set system archive offsite location https://archive.example.com/configs and set system archive offsite password <the password from the URL>",
		},
		{
			name:     "user_empty_password_https",
			location: "https://backup:@archive.example.com/configs",
			wantContains: []string{
				archiveTestRedacted,
				"carries a username and an empty password in the URL",
			},
			wantNotInMsg:  []string{"set system archive offsite password"},
			wantFixSuffix: "fix: set system archive offsite location https://archive.example.com/configs and set system archive offsite username backup",
		},
		{
			name:     "bare_secret_or_user_https",
			location: "https://mysecret@archive.example.com/configs",
			wantContains: []string{
				archiveTestRedacted,
				"carries a username or a secret in the URL",
			},
			wantNotInMsg:  []string{"mysecret"},
			wantFixSuffix: "fix: set system archive offsite location https://archive.example.com/configs and set system archive offsite password <the secret from the URL>, or for a plain username set system archive offsite username <the username from the URL>",
		},
		{
			name:     "loopback_http_with_userinfo",
			location: "http://backup:s3cret@127.0.0.1/configs",
			wantContains: []string{
				archiveTestRedacted,
				"carries a username and a password in the URL",
			},
			wantNotInMsg:  []string{archiveTestSecret},
			wantFixSuffix: "fix: set system archive offsite location http://127.0.0.1/configs and set system archive offsite username backup and set system archive offsite password <the password from the URL>",
		},
		{
			name:     "file_scheme_with_userinfo",
			location: "file://backup:s3cret@/var/backups",
			wantContains: []string{
				archiveTestRedacted,
				"carries a username and a password in the URL",
			},
			wantNotInMsg:  []string{archiveTestSecret},
			wantFixSuffix: "fix: set system archive offsite location file:///var/backups and set system archive offsite username backup and set system archive offsite password <the password from the URL>",
		},
		{
			name:     "remote_http_with_userinfo_upgrades_to_https",
			location: "http://backup:s3cret@archive.example.com/configs",
			wantContains: []string{
				archiveTestRedacted,
				"carries a username and a password in the URL",
				archiveTestHTTPSPrefix,
				archiveTestLoopbackHosts,
			},
			wantNotInMsg:  []string{archiveTestSecret},
			wantFixSuffix: "fix: set system archive offsite location https://archive.example.com/configs and set system archive offsite username backup and set system archive offsite password <the password from the URL>",
		},
		{
			name:     "https_empty_host_with_userinfo",
			location: "https://backup:s3cret@/configs",
			wantContains: []string{
				archiveTestRedacted,
				"carries a username and a password in the URL",
			},
			wantNotInMsg:  []string{archiveTestSecret},
			wantFixSuffix: "fix: set system archive offsite location https://<archive server>/configs and set system archive offsite username backup and set system archive offsite password <the password from the URL>",
		},
		{
			name:     "http_empty_host_with_userinfo",
			location: "http://backup:s3cret@/configs",
			wantContains: []string{
				archiveTestRedacted,
				"carries a username and a password in the URL",
			},
			wantNotInMsg:  []string{archiveTestSecret},
			wantFixSuffix: "fix: set system archive offsite location https://<archive server>/configs and set system archive offsite username backup and set system archive offsite password <the password from the URL>",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if directErr := ValidateArchiveLocation(tc.location); directErr == nil {
				t.Errorf("ValidateArchiveLocation(%q) = nil, want refusal", tc.location)
			}
			err := validator.ValidateFn(archiveTestPath, tc.location)
			if err == nil {
				t.Fatalf("ArchiveLocationValidator(%q) = nil, want refusal", tc.location)
			}
			msg := err.Error()
			for _, want := range tc.wantContains {
				if !strings.Contains(msg, want) {
					t.Errorf("error for %q missing %q:\n%s", tc.location, want, msg)
				}
			}
			for _, forbidden := range tc.wantNotInMsg {
				if strings.Contains(msg, forbidden) {
					t.Errorf("error for %q must not contain %q:\n%s", tc.location, forbidden, msg)
				}
			}
			if !strings.HasSuffix(msg, tc.wantFixSuffix) {
				t.Errorf("error for %q must end with:\n  %s\ngot:\n  %s", tc.location, tc.wantFixSuffix, msg)
			}
		})
	}
}

// TestValidateArchiveLocation_RefusesRemoteHTTP verifies AC-4: plain http:// to
// any non-loopback host (including loopback lookalikes) and any HTTP/HTTPS URL
// with a missing host are refused with actionable https:// fixes.
//
// VALIDATES: remote http:// and empty-host http:///https:// archive locations
// are refused by ValidateArchiveLocation and ArchiveLocationValidator.
// PREVENTS: router configs with reversible $9$ secrets being posted in clear
// over remote HTTP or to a hostless URL.
func TestValidateArchiveLocation_RefusesRemoteHTTP(t *testing.T) {
	validator := ArchiveLocationValidator()

	remoteCases := []struct {
		name          string
		location      string
		wantContains  []string
		wantFixSuffix string
	}{
		{
			name:     "remote_domain",
			location: "http://archive.example.com/configs",
			wantContains: []string{
				"archive.example.com",
				archiveTestHTTPSPrefix,
				archiveTestLoopbackHosts,
			},
			wantFixSuffix: "fix: set system archive offsite location https://archive.example.com/configs",
		},
		{
			name:     "remote_ipv4",
			location: "http://192.0.2.1/configs",
			wantContains: []string{
				"192.0.2.1",
				archiveTestHTTPSPrefix,
				archiveTestLoopbackHosts,
			},
			wantFixSuffix: "fix: set system archive offsite location https://192.0.2.1/configs",
		},
		{
			name:     "loopback_lookalike_domain",
			location: "http://127.0.0.1.example.com/configs",
			wantContains: []string{
				"127.0.0.1.example.com",
				archiveTestHTTPSPrefix,
				archiveTestLoopbackHosts,
			},
			wantFixSuffix: "fix: set system archive offsite location https://127.0.0.1.example.com/configs",
		},
		{
			name:     "http_empty_host",
			location: "http:///configs",
			wantContains: []string{
				archiveTestHTTPSPrefix,
			},
			wantFixSuffix: "fix: set system archive offsite location https://<archive server>/configs",
		},
		{
			name:     "https_empty_host",
			location: "https:///configs",
			wantContains: []string{
				archiveTestHTTPSPrefix,
			},
			wantFixSuffix: "fix: set system archive offsite location https://<archive server>/configs",
		},
		{
			name:     "https_port_without_host",
			location: "https://:443/configs",
			wantContains: []string{
				archiveTestHTTPSPrefix,
			},
			wantFixSuffix: "fix: set system archive offsite location https://<archive server>/configs",
		},
	}

	for _, tc := range remoteCases {
		t.Run(tc.name, func(t *testing.T) {
			if directErr := ValidateArchiveLocation(tc.location); directErr == nil {
				t.Errorf("ValidateArchiveLocation(%q) = nil, want refusal", tc.location)
			}
			err := validator.ValidateFn(archiveTestPath, tc.location)
			if err == nil {
				t.Fatalf("ArchiveLocationValidator(%q) = nil, want refusal", tc.location)
			}
			msg := err.Error()
			for _, want := range tc.wantContains {
				if !strings.Contains(msg, want) {
					t.Errorf("error for %q missing %q:\n%s", tc.location, want, msg)
				}
			}
			if !strings.HasSuffix(msg, tc.wantFixSuffix) {
				t.Errorf("error for %q must end with:\n  %s\ngot:\n  %s", tc.location, tc.wantFixSuffix, msg)
			}
		})
	}
}
