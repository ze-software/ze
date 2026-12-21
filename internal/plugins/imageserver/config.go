// Design: docs/architecture/provisioning/image-server.md -- image server config parsing

package imageserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"

	"golang.org/x/crypto/bcrypt"

	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/installarg"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/rescueauth"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const (
	defaultListenPort     = 80
	imageSourceAccessPath = "service image-server"
)

var openImagePolicy = sync.OnceValue(func() *sourceaccess.Policy {
	pol, err := sourceaccess.Build(imageSourceAccessPath, nil, nil, policygroup.Lookup{})
	if err != nil {
		panic("BUG: imageserver: open source access policy failed: " + err.Error())
	}
	return pol
})

type imageConfig struct {
	Enabled          bool
	ListenInterfaces []string
	ListenPort       int
	ImageDirectory   string
	BootDirectory    string
	SSHUsername      string
	SSHPasswordHash  string
	RescueAuth       string
	Reformat         string
	Access           *sourceaccess.Policy
}

func (c imageConfig) equalWithoutAccess(other imageConfig) bool {
	if c.Enabled != other.Enabled {
		return false
	}
	if c.ListenPort != other.ListenPort {
		return false
	}
	if c.ImageDirectory != other.ImageDirectory {
		return false
	}
	if c.BootDirectory != other.BootDirectory {
		return false
	}
	if c.SSHUsername != other.SSHUsername {
		return false
	}
	if c.SSHPasswordHash != other.SSHPasswordHash {
		return false
	}
	if c.RescueAuth != other.RescueAuth {
		return false
	}
	if c.Reformat != other.Reformat {
		return false
	}
	return slices.Equal(c.ListenInterfaces, other.ListenInterfaces)
}

func imagePolicy(cfg imageConfig) *sourceaccess.Policy {
	if cfg.Access != nil {
		return cfg.Access
	}
	return openImagePolicy()
}

func parseConfig(data string) (imageConfig, error) {
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return imageConfig{}, fmt.Errorf("image-server config: unmarshal: %w", err)
	}
	var groups policygroup.Lookup
	if policySec := configvalue.Section(policy.RootName, root); policySec != nil {
		groups = policygroup.FromSection(policySec)
	}
	return parseConfigMap(root, groups)
}

func parseConfigMap(root map[string]any, groups policygroup.Lookup) (imageConfig, error) {
	var cfg imageConfig

	svcMap, ok := root["service"].(map[string]any)
	if !ok {
		return cfg, nil
	}
	imgMap, ok := svcMap["image-server"].(map[string]any)
	if !ok {
		return cfg, nil
	}

	if v, ok := imgMap["enabled"].(string); ok {
		cfg.Enabled = v == "true"
	}

	switch v := imgMap["listen-interface"].(type) {
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				cfg.ListenInterfaces = append(cfg.ListenInterfaces, s)
			}
		}
	case string:
		if v != "" {
			cfg.ListenInterfaces = append(cfg.ListenInterfaces, v)
		}
	}

	cfg.ListenPort = defaultListenPort
	if v, ok := imgMap["listen-port"].(string); ok {
		n, err := strconv.Atoi(v)
		if err != nil {
			return cfg, fmt.Errorf("image-server listen-port: %w", err)
		}
		if n < 1 || n > 65535 {
			return cfg, fmt.Errorf("image-server listen-port: %d out of range 1..65535", n)
		}
		cfg.ListenPort = n
	}

	if v, ok := imgMap["image-directory"].(string); ok {
		cfg.ImageDirectory = v
	}
	if v, ok := imgMap["boot-directory"].(string); ok {
		cfg.BootDirectory = v
	}
	if v, ok := imgMap["ssh-username"].(string); ok {
		cfg.SSHUsername = v
	}
	if v, ok := imgMap["ssh-password-hash"].(string); ok {
		cfg.SSHPasswordHash = v
	}
	if v, ok := imgMap["rescue-auth"].(string); ok {
		cfg.RescueAuth = v
	}
	cfg.Reformat = installarg.DefaultPXE.String()
	if v, ok := imgMap["reformat"].(string); ok {
		if v != "" {
			cfg.Reformat = v
		}
	}

	allow := sourceaccess.Members(imgMap, "allow-from")
	deny := sourceaccess.Members(imgMap, "deny-from")
	access, err := sourceaccess.Build(imageSourceAccessPath, allow, deny, groups)
	if err != nil {
		return cfg, err
	}
	cfg.Access = access

	return cfg, nil
}

func verifyConfig(cfg imageConfig) error {
	if _, err := installarg.ParseFlag(cfg.Reformat, installarg.DefaultPXE); err != nil {
		return fmt.Errorf("image-server: reformat: %w", err)
	}
	if !cfg.Enabled {
		return nil
	}
	if cfg.ImageDirectory == "" && cfg.BootDirectory == "" {
		return errors.New("image-server: at least one of image-directory or boot-directory is required when enabled")
	}
	// SSH credentials drive the /install/database.zefs endpoint; requiring both
	// or neither prevents a half-configured state that silently 404s the
	// endpoint with no indication the credential pair is incomplete.
	if (cfg.SSHUsername == "") != (cfg.SSHPasswordHash == "") {
		return errors.New("image-server: ssh-username and ssh-password-hash must both be set or both empty")
	}
	if cfg.SSHPasswordHash != "" {
		if _, err := bcrypt.Cost([]byte(cfg.SSHPasswordHash)); err != nil {
			return fmt.Errorf("image-server: ssh-password-hash is not a valid bcrypt hash: %w", err)
		}
	}
	if cfg.RescueAuth != "" {
		if err := rescueauth.Validate(cfg.RescueAuth); err != nil {
			return fmt.Errorf("image-server: rescue-auth: %w", err)
		}
	}
	return nil
}
