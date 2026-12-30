// Design: docs/guide/configuration.md -- Port Conflict Detection for empty server lists

package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// VALIDATES: AC-25 -- `ze config validate` and `LoadReloadConfig` detect
// listener port conflicts against the default endpoint of every service that
// listens with an empty server list (including as112 and geodns), report
// config-listener-conflict stating the address comes from an empty server list,
// and daemon start (`ReadConfigForStart` / `CollectListeners`) does not refuse
// to start on that conflict.
// PREVENTS: conflict detection reading only explicitly written server entries
// and missing empty-list default collisions, or refusing daemon startup.
func TestValidateSeesListenerOfEmptyList(t *testing.T) {
	cases := []struct {
		name      string
		configTxt string
		wantAddr  string
	}{
		{
			name: "ssh_empty_list",
			configTxt: `
environment {
    ssh {
        enabled true;
    }
    looking-glass {
        enabled true;
        auth-mode open;
        server clash {
            ip 127.0.0.1;
            port 2222;
        }
    }
}
`,
			wantAddr: "127.0.0.1:2222",
		},
		{
			name: "web_empty_list",
			configTxt: `
environment {
    web {
        enabled true;
    }
    looking-glass {
        enabled true;
        auth-mode open;
        server clash {
            ip 0.0.0.0;
            port 3443;
        }
    }
}
`,
			wantAddr: "0.0.0.0:3443",
		},
		{
			name: "looking_glass_empty_list",
			configTxt: `
environment {
    looking-glass {
        enabled true;
        auth-mode open;
    }
    ssh {
        enabled true;
        server clash {
            ip 0.0.0.0;
            port 8443;
        }
    }
}
`,
			wantAddr: "0.0.0.0:8443",
		},
		{
			name: "gnmi_empty_list",
			configTxt: `
environment {
    gnmi {
        enabled true;
        auth-mode secret;
        secret "test-gnmi-secret-value";
        tls {
            cert /tmp/test-gnmi.crt;
            key /tmp/test-gnmi.key;
        }
    }
    looking-glass {
        enabled true;
        auth-mode open;
        server clash {
            ip 0.0.0.0;
            port 9339;
        }
    }
}
`,
			wantAddr: "0.0.0.0:9339",
		},
		{
			name: "mcp_empty_list",
			configTxt: `
environment {
    mcp {
        enabled true;
        auth-mode secret;
        secret "test-mcp-secret-value";
    }
    looking-glass {
        enabled true;
        auth-mode open;
        server clash {
            ip 127.0.0.1;
            port 8080;
        }
    }
}
`,
			wantAddr: "127.0.0.1:8080",
		},
		{
			name: "api_server_rest_empty_list",
			configTxt: `
environment {
    api-server {
        token "test-api-token-value";
        rest {
            enabled true;
        }
    }
    looking-glass {
        enabled true;
        auth-mode open;
        server clash {
            ip 127.0.0.1;
            port 8081;
        }
    }
}
`,
			wantAddr: "127.0.0.1:8081",
		},
		{
			name: "api_server_grpc_empty_list",
			configTxt: `
environment {
    api-server {
        token "test-api-token-value";
        grpc {
            enabled true;
        }
    }
    looking-glass {
        enabled true;
        auth-mode open;
        server clash {
            ip 127.0.0.1;
            port 50051;
        }
    }
}
`,
			wantAddr: "127.0.0.1:50051",
		},
		{
			name: "prometheus_empty_list",
			configTxt: `
telemetry {
    prometheus {
        enabled true;
    }
}
environment {
    looking-glass {
        enabled true;
        auth-mode open;
        server clash {
            ip 127.0.0.1;
            port 9273;
        }
    }
}
`,
			wantAddr: "127.0.0.1:9273",
		},
		{
			name: "as112_ipv4_empty_list",
			configTxt: `
service {
    as112 {
        enabled true;
    }
}
environment {
    looking-glass {
        enabled true;
        auth-mode open;
        server clash {
            ip 192.175.48.1;
            port 53;
        }
    }
}
`,
			wantAddr: "192.175.48.1:53",
		},
		{
			name: "as112_ipv6_empty_list",
			configTxt: `
service {
    as112 {
        enabled true;
    }
}
environment {
    looking-glass {
        enabled true;
        auth-mode open;
        server clash {
            ip 2620:4f:8000::1;
            port 53;
        }
    }
}
`,
			wantAddr: "2620:4f:8000::1",
		},
		{
			name: "geodns_empty_list",
			configTxt: `
service {
    geodns {
        enabled true;
    }
}
environment {
    looking-glass {
        enabled true;
        auth-mode open;
        server clash {
            ip 127.0.0.1;
            port 5300;
        }
    }
}
`,
			wantAddr: "127.0.0.1:5300",
		},
	}

	schema, err := config.YANGSchema()
	require.NoError(t, err)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := runValidation(tc.configTxt, "test.conf")
			require.False(t, result.Valid, "ze config validate must refuse empty-list listener conflict")
			hasConflictCode := false
			for _, d := range result.Diagnostics {
				if d.Code == config.CodeConfigListenerConflict {
					hasConflictCode = true
					assert.Contains(t, d.Message, "from an empty server list")
					assert.True(t, strings.Contains(d.Message, tc.wantAddr),
						"expected %q in %q", tc.wantAddr, d.Message)
				}
			}
			assert.True(t, hasConflictCode, "expected diagnostic code %q, got %+v", config.CodeConfigListenerConflict, result.Diagnostics)

			validateErr := ValidateContent(tc.configTxt, "test.conf")
			require.Error(t, validateErr, "ze config validate must refuse empty-list listener conflict")
			assert.Contains(t, validateErr.Error(), "listener conflict:")
			assert.Contains(t, validateErr.Error(), "from an empty server list")
			assert.True(t, strings.Contains(validateErr.Error(), tc.wantAddr),
				"expected %q in %q", tc.wantAddr, validateErr.Error())

			// Commit / reload loader refuses with the same code and explanation.
			_, reloadErr := config.LoadReloadConfig(tc.configTxt, "test.conf", nil, nil)
			require.Error(t, reloadErr, "LoadReloadConfig must refuse empty-list listener conflict")
			reloadCoded, isReloadCoded := errors.AsType[*config.CodedError](reloadErr)
			require.True(t, isReloadCoded, "expected *config.CodedError, got %T: %v", reloadErr, reloadErr)
			assert.Equal(t, config.CodeConfigListenerConflict, reloadCoded.Code)
			assert.Contains(t, reloadErr.Error(), "from an empty server list")

			// Daemon start must NOT refuse an empty-list default listener conflict.
			startRes, startErr := config.ReadConfigForStart(tc.configTxt, "test.conf", nil)
			require.NoError(t, startErr, "start must not be refused on an empty-list conflict")
			require.NotNil(t, startRes)
			assert.Nil(t, config.FindListenerConflict(config.CollectListeners(startRes.Tree, schema)),
				"CollectListeners (start path) must omit empty-list endpoints")
		})
	}
}
