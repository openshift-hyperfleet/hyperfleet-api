package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm/logger"
)

// Credential fixtures reused across cases. Kept in constants so a
// credential-looking value is declared once instead of at every call site.
const (
	testUsername         = "testuser"
	testPassword         = "testpass"
	testSimplePassword   = "pass"
	testSecretPassword   = "secret"
	testRedactedPassword = "secretpassword"
	testFilePassword     = "plainpass"
)

func TestEscapeDSNValue(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "simple alphabetic value doesn't need quotes",
			input:    "simple",
			expected: "simple",
		},
		{
			name:     "value with spaces is quoted",
			input:    "pass word",
			expected: "'pass word'",
		},
		{
			name:     "single quotes are escaped and quoted",
			input:    "it's",
			expected: "'it\\'s'",
		},
		{
			name:     "backslashes are escaped and quoted",
			input:    "back\\slash",
			expected: "'back\\\\slash'",
		},
		{
			name:     "value with tab is quoted",
			input:    "has\ttab",
			expected: "'has\ttab'",
		},
		{
			name:     "value with newline is quoted",
			input:    "has\nnewline",
			expected: "'has\nnewline'",
		},
		{
			name:     "value with carriage return is quoted",
			input:    "has\rcarriage",
			expected: "'has\rcarriage'",
		},
		{
			name:     "empty string becomes quoted empty",
			input:    "",
			expected: "''",
		},
		{
			name:     "value with both backslash and quote is escaped and quoted",
			input:    "path\\to\\'file",
			expected: "'path\\\\to\\\\\\'file'",
		},
		{
			name:     "value with multiple spaces is quoted",
			input:    "multiple  spaces  here",
			expected: "'multiple  spaces  here'",
		},
		{
			name:     "numeric value doesn't need quotes",
			input:    "12345",
			expected: "12345",
		},
		{
			name:     "hostname with dots doesn't need quotes",
			input:    "db.example.com",
			expected: "db.example.com",
		},
		{
			name:     "path with spaces is quoted",
			input:    "/path/to/my file.pem",
			expected: "'/path/to/my file.pem'",
		},
		{
			name:     "password with special characters is quoted",
			input:    "p@ss!word#123",
			expected: "'p@ss!word#123'",
		},
		{
			name:     "password with equals sign is quoted",
			input:    "pass=word",
			expected: "'pass=word'",
		},
		{
			name:     "password with multiple special chars",
			input:    "p@ss'w=rd\\123",
			expected: "'p@ss\\'w=rd\\\\123'",
		},
		{
			name:     "hyphen is allowed without quotes",
			input:    "my-database",
			expected: "my-database",
		},
		{
			name:     "underscore requires quotes",
			input:    "my_database",
			expected: "'my_database'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := escapeDSNValue(tt.input)
			assert.Equal(t, tt.expected, result)
		})
	}
}

// TestConnectionString verifies DSN string assembly and integration between components.
// Character escaping is thoroughly tested in TestEscapeDSNValue - this test focuses on:
// - Correct DSN format and parameter ordering
// - SSL configuration integration
// - Integration validation with one representative special character test case
func TestConnectionString(t *testing.T) {
	tests := []struct {
		config   *DatabaseConfig
		name     string
		expected string
		ssl      bool
	}{
		{
			name: "basic connection without SSL",
			config: &DatabaseConfig{
				Host:     "localhost",
				Port:     5432,
				Name:     "testdb",
				Username: testUsername,
				Password: testPassword,
				SSL: SSLConfig{
					Mode: "disable",
				},
			},
			ssl: false,
			expected: "host=localhost port=5432 dbname=testdb user=" + testUsername +
				" password=" + testPassword + " sslmode=disable",
		},
		{
			name: "connection with SSL enabled",
			config: &DatabaseConfig{
				Host:     "db.example.com",
				Port:     5432,
				Name:     "proddb",
				Username: "admin",
				Password: testSecretPassword,
				SSL: SSLConfig{
					Mode: "require",
				},
			},
			ssl:      true,
			expected: "host=db.example.com port=5432 dbname=proddb user=admin password=secret sslmode=require",
		},
		{
			name: "connection with SSL cert file",
			config: &DatabaseConfig{
				Host:     "secure.db.com",
				Port:     5432,
				Name:     "securedb",
				Username: "secureuser",
				Password: "securepass",
				SSL: SSLConfig{
					Mode:         "verify-full",
					RootCertFile: "/etc/ssl/certs/ca.pem",
				},
			},
			ssl: true,
			expected: "host=secure.db.com port=5432 dbname=securedb user=secureuser password=securepass " +
				"sslmode=verify-full sslrootcert='/etc/ssl/certs/ca.pem'",
		},
		{
			name: "SSL mode disable even when ssl=true",
			config: &DatabaseConfig{
				Host:     "localhost",
				Port:     5432,
				Name:     "testdb",
				Username: "user",
				Password: testSimplePassword,
				SSL: SSLConfig{
					Mode: "disable",
				},
			},
			ssl:      true,
			expected: "host=localhost port=5432 dbname=testdb user=user password=pass sslmode=disable",
		},
		{
			name: "SSL cert file with spaces requires quoting",
			config: &DatabaseConfig{
				Host:     "localhost",
				Port:     5432,
				Name:     "testdb",
				Username: "user",
				Password: testSimplePassword,
				SSL: SSLConfig{
					Mode:         "verify-full",
					RootCertFile: "/path/to/my cert.pem",
				},
			},
			ssl: true,
			expected: "host=localhost port=5432 dbname=testdb user=user password=pass " +
				"sslmode=verify-full sslrootcert='/path/to/my cert.pem'",
		},
		{
			name: "hostname with hyphens and dots (simple values, no quotes)",
			config: &DatabaseConfig{
				Host:     "db-host.example.com",
				Port:     5432,
				Name:     "my-database",
				Username: "my-user",
				Password: "my-pass",
			},
			ssl:      false,
			expected: "host=db-host.example.com port=5432 dbname=my-database user=my-user password=my-pass sslmode=disable",
		},
		{
			// Regression: empty password must be quoted so subsequent parameters (e.g. sslmode) are not swallowed
			name: "empty password is quoted preserving subsequent parameters",
			config: &DatabaseConfig{
				Host:     "127.0.0.1",
				Port:     5432,
				Name:     "hyperfleet",
				Username: "user@project.iam",
				Password: "",
				SSL:      SSLConfig{Mode: "disable"},
			},
			ssl:      false,
			expected: "host=127.0.0.1 port=5432 dbname=hyperfleet user='user@project.iam' password='' sslmode=disable",
		},
		{
			// Integration test: verifies that escapeDSNValue integrates correctly with ConnectionString
			// for all special characters mentioned in code review (', \, =, spaces, #, @)
			// Detailed character escaping is tested in TestEscapeDSNValue
			name: "integration test with special characters in username and password",
			config: &DatabaseConfig{
				Host:     "localhost",
				Port:     5432,
				Name:     "testdb",
				Username: "admin@example.com",
				Password: "p@ss w'rd=test\\path#123",
			},
			ssl: false,
			expected: "host=localhost port=5432 dbname=testdb user='admin@example.com' " +
				"password='p@ss w\\'rd=test\\\\path#123' sslmode=disable",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.config.ConnectionString(tt.ssl)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestLogSafeConnectionString(t *testing.T) {
	tests := []struct {
		config   *DatabaseConfig
		name     string
		expected string
		ssl      bool
	}{
		{
			name: "credentials are redacted",
			config: &DatabaseConfig{
				Host:     "localhost",
				Port:     5432,
				Name:     "testdb",
				Username: testUsername,
				Password: testRedactedPassword,
				SSL: SSLConfig{
					Mode: "disable",
				},
			},
			ssl: false,
			expected: "host=localhost port=5432 dbname=testdb user='" + RedactedValue +
				"' password='" + RedactedValue + "' sslmode=disable",
		},
		{
			name: "credentials with special characters are redacted",
			config: &DatabaseConfig{
				Host:     "localhost",
				Port:     5432,
				Name:     "testdb",
				Username: "user with space",
				Password: "pass'word",
			},
			ssl: false,
			expected: "host=localhost port=5432 dbname=testdb user='" + RedactedValue +
				"' password='" + RedactedValue + "' sslmode=disable",
		},
		{
			name: "empty credentials are redacted",
			config: &DatabaseConfig{
				Host:     "localhost",
				Port:     5432,
				Name:     "testdb",
				Username: "",
				Password: "",
			},
			ssl: false,
			expected: "host=localhost port=5432 dbname=testdb user='" + RedactedValue +
				"' password='" + RedactedValue + "' sslmode=disable",
		},
		{
			name: "with SSL and cert file",
			config: &DatabaseConfig{
				Host:     "secure.db.com",
				Port:     5432,
				Name:     "securedb",
				Username: "admin",
				Password: "topsecret",
				SSL: SSLConfig{
					Mode:         "verify-full",
					RootCertFile: "/etc/ssl/certs/ca.pem",
				},
			},
			ssl: true,
			expected: "host=secure.db.com port=5432 dbname=securedb user='" + RedactedValue +
				"' password='" + RedactedValue + "' sslmode=verify-full sslrootcert='/etc/ssl/certs/ca.pem'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.config.LogSafeConnectionString(tt.ssl)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestConnectionStringWithName(t *testing.T) {
	config := &DatabaseConfig{
		Host:     "localhost",
		Port:     5432,
		Name:     "originaldb",
		Username: "user",
		Password: testSimplePassword,
		SSL: SSLConfig{
			Mode: "disable",
		},
	}

	result := config.ConnectionStringWithName("customdb", false)
	expected := "host=localhost port=5432 dbname=customdb user=user password=pass sslmode=disable"

	assert.Equal(t, expected, result)
	// Verify original config is unchanged
	assert.Equal(t, "originaldb", config.Name)
}

func TestLogSafeConnectionStringWithName(t *testing.T) {
	config := &DatabaseConfig{
		Host:     "localhost",
		Port:     5432,
		Name:     "originaldb",
		Username: "user",
		Password: testSecretPassword,
		SSL: SSLConfig{
			Mode: "disable",
		},
	}

	result := config.LogSafeConnectionStringWithName("testdb", false)
	expected := "host=localhost port=5432 dbname=testdb user='" + RedactedValue +
		"' password='" + RedactedValue + "' sslmode=disable"

	assert.Equal(t, expected, result)
	// Verify original config is unchanged
	assert.Equal(t, "originaldb", config.Name)
}

func TestDatabaseConfigMarshalJSON(t *testing.T) {
	config := &DatabaseConfig{
		Dialect:  "postgres",
		Host:     "localhost",
		Port:     5432,
		Name:     "testdb",
		Username: testUsername,
		Password: testRedactedPassword,
		Debug:    true,
		SSL: SSLConfig{
			Mode:         "verify-full",
			RootCertFile: "/etc/ssl/ca.pem",
		},
		Pool: PoolConfig{
			MaxConnections: 50,
		},
	}

	jsonBytes, err := config.MarshalJSON()
	assert.NoError(t, err)

	jsonStr := string(jsonBytes)

	// Verify username and password are redacted
	assert.Contains(t, jsonStr, `"username":"`+RedactedValue+`"`)
	assert.Contains(t, jsonStr, `"password":"`+RedactedValue+`"`)

	// Verify non-sensitive fields are present
	assert.Contains(t, jsonStr, `"dialect":"postgres"`)
	assert.Contains(t, jsonStr, `"host":"localhost"`)
	assert.Contains(t, jsonStr, `"port":5432`)
	assert.Contains(t, jsonStr, `"name":"testdb"`)
	assert.Contains(t, jsonStr, `"debug":true`)

	// Verify password is not in plain text
	assert.NotContains(t, jsonStr, "secretpassword")
}

func TestDatabaseConfigMarshalJSON_EmptyCredentials(t *testing.T) {
	config := &DatabaseConfig{
		Dialect:  "postgres",
		Host:     "localhost",
		Port:     5432,
		Name:     "testdb",
		Username: "",
		Password: "",
	}

	jsonBytes, err := config.MarshalJSON()
	assert.NoError(t, err)

	jsonStr := string(jsonBytes)

	// Verify empty credentials show as empty strings, not redacted
	assert.Contains(t, jsonStr, `"username":""`)
	assert.Contains(t, jsonStr, `"password":""`)
}

func TestDatabaseConfigResolveFileOverrides(t *testing.T) {
	tests := []struct {
		setup           func(t *testing.T) *DatabaseConfig
		checkConfig     func(t *testing.T, config *DatabaseConfig)
		name            string
		wantErrContains []string
	}{
		{
			name: "file set takes precedence over plain value",
			setup: func(t *testing.T) *DatabaseConfig {
				dir := t.TempDir()
				hostFile := filepath.Join(dir, "host")
				portFile := filepath.Join(dir, "port")
				nameFile := filepath.Join(dir, "name")
				userFile := filepath.Join(dir, "username")
				passFile := filepath.Join(dir, "password")

				require.NoError(t, os.WriteFile(hostFile, []byte("db.from-file.example.com\n"), 0o600))
				require.NoError(t, os.WriteFile(portFile, []byte("5433\n"), 0o600))
				require.NoError(t, os.WriteFile(nameFile, []byte("filedb\n"), 0o600))
				require.NoError(t, os.WriteFile(userFile, []byte("fileuser\n"), 0o600))
				require.NoError(t, os.WriteFile(passFile, []byte("filepass"), 0o600))

				return &DatabaseConfig{
					Host:         "plainhost",
					HostFile:     hostFile,
					Port:         5432,
					PortFile:     portFile,
					Name:         "plaindb",
					NameFile:     nameFile,
					Username:     "plainuser",
					UsernameFile: userFile,
					Password:     testFilePassword,
					PasswordFile: passFile,
				}
			},
			checkConfig: func(t *testing.T, config *DatabaseConfig) {
				assert.Equal(t, "db.from-file.example.com", config.Host)
				assert.Equal(t, 5433, config.Port)
				assert.Equal(t, "filedb", config.Name)
				assert.Equal(t, "fileuser", config.Username)
				assert.Equal(t, "filepass", config.Password)
			},
		},
		{
			name: "missing file fails with a clear error naming the variable",
			setup: func(t *testing.T) *DatabaseConfig {
				return &DatabaseConfig{
					Password:     testFilePassword,
					PasswordFile: "/nonexistent/path/to/password",
				}
			},
			wantErrContains: []string{"HYPERFLEET_DATABASE_PASSWORD_FILE", "/nonexistent/path/to/password"},
		},
		{
			name: "only plain value set",
			setup: func(t *testing.T) *DatabaseConfig {
				return &DatabaseConfig{
					Host:     "plainhost",
					Port:     5432,
					Name:     "plaindb",
					Username: "plainuser",
					Password: testFilePassword,
				}
			},
			checkConfig: func(t *testing.T, config *DatabaseConfig) {
				assert.Equal(t, "plainhost", config.Host)
				assert.Equal(t, 5432, config.Port)
				assert.Equal(t, "plaindb", config.Name)
				assert.Equal(t, "plainuser", config.Username)
				assert.Equal(t, testFilePassword, config.Password)
			},
		},
		{
			name: "only file value set",
			setup: func(t *testing.T) *DatabaseConfig {
				dir := t.TempDir()
				hostFile := filepath.Join(dir, "host")
				portFile := filepath.Join(dir, "port")
				nameFile := filepath.Join(dir, "name")
				userFile := filepath.Join(dir, "username")
				passFile := filepath.Join(dir, "password")

				require.NoError(t, os.WriteFile(hostFile, []byte("db.from-file.example.com"), 0o600))
				require.NoError(t, os.WriteFile(portFile, []byte("5433"), 0o600))
				require.NoError(t, os.WriteFile(nameFile, []byte("filedb"), 0o600))
				require.NoError(t, os.WriteFile(userFile, []byte("fileuser"), 0o600))
				require.NoError(t, os.WriteFile(passFile, []byte("filepass"), 0o600))

				return &DatabaseConfig{
					HostFile:     hostFile,
					PortFile:     portFile,
					NameFile:     nameFile,
					UsernameFile: userFile,
					PasswordFile: passFile,
				}
			},
			checkConfig: func(t *testing.T, config *DatabaseConfig) {
				assert.Equal(t, "db.from-file.example.com", config.Host)
				assert.Equal(t, 5433, config.Port)
				assert.Equal(t, "filedb", config.Name)
				assert.Equal(t, "fileuser", config.Username)
				assert.Equal(t, "filepass", config.Password)
			},
		},
		{
			name: "password file trailing newline is stripped",
			setup: func(t *testing.T) *DatabaseConfig {
				dir := t.TempDir()
				passFile := filepath.Join(dir, "password")
				require.NoError(t, os.WriteFile(passFile, []byte("filepass\n"), 0o600))

				return &DatabaseConfig{PasswordFile: passFile}
			},
			checkConfig: func(t *testing.T, config *DatabaseConfig) {
				assert.Equal(t, "filepass", config.Password)
			},
		},
		{
			name: "password file leading/trailing whitespace is trimmed but internal spaces are preserved",
			setup: func(t *testing.T) *DatabaseConfig {
				dir := t.TempDir()
				passFile := filepath.Join(dir, "password")
				require.NoError(t, os.WriteFile(passFile, []byte(" \tpass with spaces\n"), 0o600))

				return &DatabaseConfig{PasswordFile: passFile}
			},
			checkConfig: func(t *testing.T, config *DatabaseConfig) {
				assert.Equal(t, "pass with spaces", config.Password)
			},
		},
		{
			name: "host/name/username file whitespace is trimmed",
			setup: func(t *testing.T) *DatabaseConfig {
				dir := t.TempDir()
				hostFile := filepath.Join(dir, "host")
				nameFile := filepath.Join(dir, "name")
				userFile := filepath.Join(dir, "username")

				require.NoError(t, os.WriteFile(hostFile, []byte("  db.example.com  \n"), 0o600))
				require.NoError(t, os.WriteFile(nameFile, []byte("  filedb  \n"), 0o600))
				require.NoError(t, os.WriteFile(userFile, []byte("  fileuser  \n"), 0o600))

				return &DatabaseConfig{
					HostFile:     hostFile,
					NameFile:     nameFile,
					UsernameFile: userFile,
				}
			},
			checkConfig: func(t *testing.T, config *DatabaseConfig) {
				assert.Equal(t, "db.example.com", config.Host)
				assert.Equal(t, "filedb", config.Name)
				assert.Equal(t, "fileuser", config.Username)
			},
		},
		{
			name: "port file with invalid content fails with a clear error",
			setup: func(t *testing.T) *DatabaseConfig {
				dir := t.TempDir()
				portFile := filepath.Join(dir, "port")
				require.NoError(t, os.WriteFile(portFile, []byte("not-a-port"), 0o600))

				return &DatabaseConfig{Port: 5432, PortFile: portFile}
			},
			wantErrContains: []string{"HYPERFLEET_DATABASE_PORT_FILE"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := tt.setup(t)
			err := config.ResolveFileOverrides()

			if len(tt.wantErrContains) > 0 {
				require.Error(t, err)
				for _, substr := range tt.wantErrContains {
					assert.Contains(t, err.Error(), substr)
				}
				return
			}

			require.NoError(t, err)
			if tt.checkConfig != nil {
				tt.checkConfig(t, config)
			}
		})
	}
}

func TestSetLogLevel(t *testing.T) {
	tests := []struct {
		name           string
		globalLogLevel string
		expected       logger.LogLevel
		debug          bool
	}{
		{
			name:           "database.debug=true takes precedence over global log level (info)",
			debug:          true,
			globalLogLevel: "info",
			expected:       logger.Info,
		},
		{
			name:           "database.debug=true takes precedence over global log level (error)",
			debug:          true,
			globalLogLevel: "error",
			expected:       logger.Info,
		},
		{
			name:           "global log level debug enables SQL query logging",
			debug:          false,
			globalLogLevel: "debug",
			expected:       logger.Info,
		},
		{
			name:           "global log level error suppresses SQL logs",
			debug:          false,
			globalLogLevel: "error",
			expected:       logger.Silent,
		},
		{
			name:           "global log level info defaults to Warn",
			debug:          false,
			globalLogLevel: "info",
			expected:       logger.Warn,
		},
		{
			name:           "global log level warn defaults to Warn",
			debug:          false,
			globalLogLevel: "warn",
			expected:       logger.Warn,
		},
		{
			name:           "empty global log level defaults to Warn",
			debug:          false,
			globalLogLevel: "",
			expected:       logger.Warn,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := &DatabaseConfig{
				Debug: tt.debug,
			}
			result := config.SetLogLevel(tt.globalLogLevel)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestDatabaseConfigValidate(t *testing.T) {
	tests := []struct {
		name        string
		mode        string
		rootCert    string
		expectMsg   string
		devOptDown  bool
		expectError bool
	}{
		{
			name:        "verify-full with CA bundle passes",
			mode:        "verify-full",
			rootCert:    "/etc/hyperfleet/db-ca/ca.crt",
			expectError: false,
		},
		{
			name:        "verify-full without CA bundle fails",
			mode:        "verify-full",
			rootCert:    "",
			expectError: true,
			expectMsg:   "root_cert_file is required",
		},
		{
			name:        "disable without dev opt-down fails",
			mode:        "disable",
			expectError: true,
			expectMsg:   "does not meet ADR-0033's transport floor",
		},
		{
			name:        "disable with dev opt-down passes",
			mode:        "disable",
			devOptDown:  true,
			expectError: false,
		},
		{
			name:        "require fails even with dev opt-down",
			mode:        "require",
			devOptDown:  true,
			expectError: true,
			expectMsg:   "weaker than ADR-0033's floor",
		},
		{
			name:        "verify-ca fails even with dev opt-down",
			mode:        "verify-ca",
			devOptDown:  true,
			expectError: true,
			expectMsg:   "weaker than ADR-0033's floor",
		},
		{
			name:        "empty mode fails",
			mode:        "",
			expectError: true,
			expectMsg:   "ssl.mode is required",
		},
		{
			name:        "unsupported mode fails",
			mode:        "prefer",
			expectError: true,
			expectMsg:   "not a supported sslmode",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := &DatabaseConfig{
				SSL: SSLConfig{
					Mode:         tt.mode,
					RootCertFile: tt.rootCert,
					DevOptDown:   tt.devOptDown,
				},
			}
			err := config.Validate()
			if tt.expectError {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.expectMsg)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestIsLoopbackOrSocket(t *testing.T) {
	tests := []struct {
		name     string
		host     string
		expected bool
	}{
		{name: "IPv4 loopback", host: "127.0.0.1", expected: true},
		{name: "IPv4 loopback any octet", host: "127.8.8.4", expected: true},
		{name: "IPv6 loopback", host: "::1", expected: true},
		{name: "unix socket path", host: "/cloudsql/project/region/instance", expected: true},
		{name: "cluster DNS name", host: "my-postgresql.default.svc", expected: false},
		{name: "pod IP", host: "10.0.1.5", expected: false},
		{name: "localhost name not accepted", host: "localhost", expected: false},
		{name: "empty", host: "", expected: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, isLoopbackOrSocket(tt.host))
		})
	}
}

func TestDatabaseConfigValidateProxyException(t *testing.T) {
	tests := []struct {
		name        string
		host        string
		expectMsg   string
		proxyExcept bool
		expectError bool
	}{
		{
			name:        "proxy exception with loopback host passes",
			host:        "127.0.0.1",
			proxyExcept: true,
		},
		{
			name:        "proxy exception with unix socket passes",
			host:        "/cloudsql/proj/region/inst",
			proxyExcept: true,
		},
		{
			name:        "proxy exception with non-loopback host fails",
			host:        "10.0.1.5",
			proxyExcept: true,
			expectError: true,
			expectMsg:   "requires the unverified hop to stay in the pod",
		},
		{
			name:        "proxy exception with localhost name fails",
			host:        "localhost",
			proxyExcept: true,
			expectError: true,
			expectMsg:   "requires the unverified hop to stay in the pod",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := &DatabaseConfig{
				Host: tt.host,
				SSL: SSLConfig{
					Mode:           "disable",
					ProxyException: tt.proxyExcept,
				},
			}
			err := config.Validate()
			if tt.expectError {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.expectMsg)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestDatabaseConfigValidateVerifyFullRejectsSocket(t *testing.T) {
	config := &DatabaseConfig{
		Host: "/cloudsql/project/region/instance",
		SSL:  SSLConfig{Mode: "verify-full", RootCertFile: "/etc/hyperfleet/db-ca/ca.crt"},
	}
	err := config.Validate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "requires a TCP hostname or IP")

	// The same socket host remains valid on the disable path.
	config.SSL.Mode = "disable"
	config.SSL.ProxyException = true
	require.NoError(t, config.Validate())
}
