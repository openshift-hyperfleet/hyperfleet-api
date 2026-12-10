package config

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"
)

// ==============================================================
// Configuration File Resolution Tests
// ==============================================================

// TestConfigLoader_ExplicitConfigFlag tests loading from config file
func TestConfigLoader_ExplicitConfigFlag(t *testing.T) {
	RegisterTestingT(t)

	// Create temporary config file
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test-config.yaml")
	configContent := `
server:
  host: "config-file-host"
  port: 9999
  jwt:
    enabled: false
database:
  host: "localhost"
  port: 5432
  name: "testdb"
  username: "testuser"
  password: "testpass"
  ssl:
    mode: verify-full
    root_cert_file: /tmp/test-ca.crt
logging:
  level: "debug"
metrics:
  host: "localhost"
  port: 9090
health:
  host: "localhost"
  port: 8080
`
	err := os.WriteFile(configPath, []byte(configContent), 0600)
	Expect(err).NotTo(HaveOccurred())

	// Set config path via environment variable (not flag, to avoid BindPFlags issue)
	t.Setenv("HYPERFLEET_CONFIG", configPath)

	loader := NewConfigLoader()
	cmd := &cobra.Command{}
	ctx := context.Background()

	cfg, err := loader.Load(ctx, cmd)

	Expect(err).NotTo(HaveOccurred())
	Expect(cfg.Server.Host).To(Equal("config-file-host"),
		"Config file value should be loaded")
	Expect(cfg.Server.Port).To(Equal(9999))
	Expect(cfg.Logging.Level).To(Equal("debug"))
}

// TestConfigLoader_ConfigFileNotFound tests error when explicit config is missing
func TestConfigLoader_ConfigFileNotFound(t *testing.T) {
	RegisterTestingT(t)

	loader := NewConfigLoader()
	cmd := &cobra.Command{}
	cmd.Flags().String("config", "", "config file path")
	_ = cmd.Flags().Set("config", "/nonexistent/config.yaml")
	ctx := context.Background()

	_, err := loader.Load(ctx, cmd)

	Expect(err).To(HaveOccurred())
	Expect(err.Error()).To(ContainSubstring("explicitly specified config file not found"))
}

// TestConfigLoader_NoConfigFile tests loading with only env vars
func TestConfigLoader_NoConfigFile(t *testing.T) {
	RegisterTestingT(t)

	cfg, err := LoadTestConfig(t)

	Expect(err).NotTo(HaveOccurred())
	Expect(cfg.Server.Host).To(Equal("localhost"))
	Expect(cfg.Server.Port).To(Equal(8000))
}

// ==============================================================
// Validation Tests
// ==============================================================

// TestConfigLoader_MissingRequiredField tests validation of required fields
// Note: Most fields have defaults, so we test by setting invalid value instead
func TestConfigLoader_MissingRequiredField(t *testing.T) {
	RegisterTestingT(t)

	SetMinimalTestEnv(t)

	// Set server port to invalid value (out of range) to trigger validation
	t.Setenv("HYPERFLEET_SERVER_PORT", "0") // Port must be min=1

	loader := NewConfigLoader()
	cmd := &cobra.Command{}
	ctx := context.Background()

	_, err := loader.Load(ctx, cmd)

	Expect(err).To(HaveOccurred())
	Expect(err.Error()).To(ContainSubstring("Configuration validation failed"))
	Expect(err.Error()).To(ContainSubstring("Port"))
}

// TestConfigLoader_MissingDatabaseUsername tests that the database username has
// no default and must be configured explicitly.
func TestConfigLoader_MissingDatabaseUsername(t *testing.T) {
	RegisterTestingT(t)

	SetMinimalTestEnv(t)
	t.Setenv("HYPERFLEET_DATABASE_USERNAME", "")

	loader := NewConfigLoader()
	cmd := &cobra.Command{}
	ctx := context.Background()

	_, err := loader.Load(ctx, cmd)

	Expect(err).To(HaveOccurred())
	Expect(err.Error()).To(ContainSubstring("Configuration validation failed"))
	Expect(err.Error()).To(ContainSubstring("Username"))
}

// TestConfigLoader_DatabaseUsernameFromFile tests that username_file alone
// satisfies the required username, because file overrides resolve before
// validation in Load().
func TestConfigLoader_DatabaseUsernameFromFile(t *testing.T) {
	RegisterTestingT(t)

	SetMinimalTestEnv(t)
	t.Setenv("HYPERFLEET_DATABASE_USERNAME", "")

	userFile := filepath.Join(t.TempDir(), "db-username")
	Expect(os.WriteFile(userFile, []byte("fileuser\n"), 0600)).To(Succeed())
	t.Setenv("HYPERFLEET_DATABASE_USERNAME_FILE", userFile)

	cfg, err := NewConfigLoader().Load(context.Background(), &cobra.Command{})

	Expect(err).NotTo(HaveOccurred())
	Expect(cfg.Database.Username).To(Equal("fileuser"))
}

// TestConfigLoader_ClaimsWithoutJWT tests the cross-section rule that claims
// mode requires JWT validation
func TestConfigLoader_ClaimsWithoutJWT(t *testing.T) {
	RegisterTestingT(t)

	SetMinimalTestEnv(t)

	t.Setenv("HYPERFLEET_SERVER_TENANT_ENABLED", "true")
	t.Setenv("HYPERFLEET_SERVER_TENANT_CLAIMS_ENABLED", "true")

	loader := NewConfigLoader()
	cmd := &cobra.Command{}
	ctx := context.Background()

	_, err := loader.Load(ctx, cmd)

	Expect(err).To(HaveOccurred())
	Expect(err.Error()).To(ContainSubstring("server tenant validation failed"))
	Expect(err.Error()).To(ContainSubstring("claims_enabled requires server.jwt.enabled"))
}

// TestConfigLoader_InvalidHostname tests hostname validation
func TestConfigLoader_InvalidHostname(t *testing.T) {
	RegisterTestingT(t)

	SetMinimalTestEnv(t)

	// Set invalid hostname
	t.Setenv("HYPERFLEET_DATABASE_HOST", "invalid!@#$%")

	loader := NewConfigLoader()
	cmd := &cobra.Command{}
	ctx := context.Background()

	_, err := loader.Load(ctx, cmd)

	Expect(err).To(HaveOccurred())
	Expect(err.Error()).To(ContainSubstring("validation failed"))
	Expect(err.Error()).To(ContainSubstring("hostname|ip"))
}

// TestConfigLoader_InvalidPortRange tests port validation
func TestConfigLoader_InvalidPortRange(t *testing.T) {
	RegisterTestingT(t)

	SetMinimalTestEnv(t)

	// Set invalid port (out of range)
	t.Setenv("HYPERFLEET_SERVER_PORT", "99999")

	loader := NewConfigLoader()
	cmd := &cobra.Command{}
	ctx := context.Background()

	_, err := loader.Load(ctx, cmd)

	Expect(err).To(HaveOccurred())
	Expect(err.Error()).To(ContainSubstring("validation failed"))
}

// TestConfigLoader_UnmarshalExactCatchesTyros tests that typos are caught
func TestConfigLoader_UnmarshalExactCatchesTyros(t *testing.T) {
	RegisterTestingT(t)

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "typo-config.yaml")
	configContent := `
server:
  host: "localhost"
  port: 8000
  typo_field: "this should fail"  # Unknown field
database:
  host: "localhost"
  port: 5432
  name: "test"
  username: "test"
  password: "test"
logging:
  level: "info"
metrics:
  host: "localhost"
  port: 9090
health:
  host: "localhost"
  port: 8080
`
	err := os.WriteFile(configPath, []byte(configContent), 0600)
	Expect(err).NotTo(HaveOccurred())

	loader := NewConfigLoader()
	cmd := &cobra.Command{}
	cmd.Flags().String("config", "", "config file path")
	_ = cmd.Flags().Set("config", configPath)
	ctx := context.Background()

	_, err = loader.Load(ctx, cmd)

	Expect(err).To(HaveOccurred())
	Expect(err.Error()).To(ContainSubstring("configuration unmarshal failed"))
	Expect(err.Error()).To(ContainSubstring("unknown/misspelled fields"))
}

// ==============================================================
// JSON Array Parsing Tests
// ==============================================================

// ==============================================================
// Configuration Priority Tests
// ==============================================================

// TestConfigLoader_CompletePriorityChain tests the complete priority chain:
// CLI Flag > Environment Variable > Config File > Default
//
// This test comprehensively validates all four priority levels in a single test:
// - Priority 1 (Highest): CLI flags override everything
// - Priority 2: Environment variables override file and defaults
// - Priority 3: Config file values override defaults
// - Priority 4 (Lowest): Default values from NewApplicationConfig()
func TestConfigLoader_CompletePriorityChain(t *testing.T) {
	RegisterTestingT(t)

	// Create config file
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")
	configContent := `
server:
  host: "file-host"
  port: 7000
  jwt:
    enabled: false
database:
  host: "file-db"
  port: 5432
  name: "filedb"
  username: "test"
  password: "test"
  ssl:
    mode: verify-full
    root_cert_file: /tmp/test-ca.crt
logging:
  level: "info"
  format: "file-format"
metrics:
  host: "localhost"
  port: 9090
health:
  host: "localhost"
  port: 8080
`
	err := os.WriteFile(configPath, []byte(configContent), 0600)
	Expect(err).NotTo(HaveOccurred())

	t.Setenv("HYPERFLEET_CONFIG", configPath)
	t.Setenv("HYPERFLEET_SERVER_PORT", "8000")     // Env overrides file for port
	t.Setenv("HYPERFLEET_DATABASE_NAME", "env-db") // Env overrides file for db name
	t.Setenv("HYPERFLEET_LOGGING_FORMAT", "text")  // Env overrides file for log format (must be "json" or "text")

	loader := NewConfigLoader()
	cmd := &cobra.Command{}
	AddAllConfigFlags(cmd)

	// Flag overrides everything for server host
	cmd.Flags().Set("server-host", "flag-host") //nolint:errcheck,gosec
	// Note: not setting other flags, so env and file values should be used

	ctx := context.Background()
	cfg, err := loader.Load(ctx, cmd)

	Expect(err).NotTo(HaveOccurred())

	// Priority 1: CLI Flag
	Expect(cfg.Server.Host).To(Equal("flag-host"), "Flag > Env > File > Default")

	// Priority 2: Env Var
	Expect(cfg.Server.Port).To(Equal(8000), "Env > File > Default")
	Expect(cfg.Database.Name).To(Equal("env-db"), "Env > File > Default")
	Expect(cfg.Logging.Format).To(Equal("text"), "Env > File > Default")

	// Priority 3: Config File
	Expect(cfg.Database.Host).To(Equal("file-db"), "File > Default (no flag or env)")
	Expect(cfg.Database.Port).To(Equal(5432), "File > Default (no flag or env)")
	Expect(cfg.Logging.Level).To(Equal("info"), "File > Default (no flag or env)")

	// Priority 4: Default (from NewApplicationConfig)
	// These fields are not set in file, env, or flags
	Expect(cfg.Server.Timeouts.Read.Seconds()).To(Equal(float64(5)), "Default value")
	Expect(cfg.Server.JWT.Enabled).To(BeFalse(), "Disabled by SetMinimalTestEnv")
}

// TestConfigLoader_DefaultValues tests that defaults work when nothing is set
func TestConfigLoader_DefaultValues(t *testing.T) {
	RegisterTestingT(t)

	cfg, err := LoadTestConfig(t)

	Expect(err).NotTo(HaveOccurred())

	// Verify default values from NewApplicationConfig
	Expect(cfg.Server.Host).To(Equal("localhost"), "Default server host")
	Expect(cfg.Server.Port).To(Equal(8000), "Default server port")
	Expect(cfg.Server.Timeouts.Read.Seconds()).To(Equal(float64(5)), "Default read timeout")
	Expect(cfg.Server.Timeouts.Write.Seconds()).To(Equal(float64(30)), "Default write timeout")
	Expect(cfg.Server.TLS.Enabled).To(BeFalse(), "Default TLS disabled")
	Expect(cfg.Server.JWT.Enabled).To(BeFalse(), "Disabled by SetMinimalTestEnv")
	Expect(cfg.Database.Dialect).To(Equal("postgres"), "Default database dialect")
	Expect(cfg.Database.Port).To(Equal(5432), "Default database port")
	Expect(cfg.Logging.Level).To(Equal("info"), "Default log level")
	Expect(cfg.Logging.Format).To(Equal("json"), "Default log format")
}

// TestConfigLoader_MultipleFlags tests setting multiple flags
func TestConfigLoader_MultipleFlags(t *testing.T) {
	RegisterTestingT(t)

	SetMinimalTestEnv(t)

	loader := NewConfigLoader()
	cmd := &cobra.Command{}
	AddAllConfigFlags(cmd)

	// Set multiple flags
	cmd.Flags().Set("server-host", "api.example.com") //nolint:errcheck,gosec
	cmd.Flags().Set("server-port", "9000")            //nolint:errcheck,gosec
	cmd.Flags().Set("db-host", "db.example.com")      //nolint:errcheck,gosec
	cmd.Flags().Set("db-port", "3306")                //nolint:errcheck,gosec
	cmd.Flags().Set("log-level", "warn")              //nolint:errcheck,gosec
	cmd.Flags().Set("log-format", "text")             //nolint:errcheck,gosec

	ctx := context.Background()
	cfg, err := loader.Load(ctx, cmd)

	Expect(err).NotTo(HaveOccurred())

	// All flags should be respected
	Expect(cfg.Server.Host).To(Equal("api.example.com"))
	Expect(cfg.Server.Port).To(Equal(9000))
	Expect(cfg.Database.Host).To(Equal("db.example.com"))
	Expect(cfg.Database.Port).To(Equal(3306))
	Expect(cfg.Logging.Level).To(Equal("warn"))
	Expect(cfg.Logging.Format).To(Equal("text"))
}

// TestConfigLoader_FlagParsing tests that flag values are correctly parsed
func TestConfigLoader_FlagParsing(t *testing.T) {
	RegisterTestingT(t)

	SetMinimalTestEnv(t)

	loader := NewConfigLoader()
	cmd := &cobra.Command{}
	AddAllConfigFlags(cmd)

	// Test different types
	cmd.Flags().Set("server-port", "9999")           //nolint:errcheck,gosec // int
	cmd.Flags().Set("server-read-timeout", "10s")    //nolint:errcheck,gosec // duration
	cmd.Flags().Set("server-jwt-enabled", "false")   //nolint:errcheck,gosec // bool
	cmd.Flags().Set("db-max-open-connections", "50") //nolint:errcheck,gosec // int

	ctx := context.Background()
	cfg, err := loader.Load(ctx, cmd)

	Expect(err).NotTo(HaveOccurred())

	// Verify types are correctly parsed
	Expect(cfg.Server.Port).To(Equal(9999), "int parsing")
	Expect(cfg.Server.Timeouts.Read.Seconds()).To(Equal(float64(10)), "duration parsing")
	Expect(cfg.Server.JWT.Enabled).To(BeFalse(), "bool parsing")
	Expect(cfg.Database.Pool.MaxConnections).To(Equal(50), "int parsing")
}

// TestConfigLoader_UnixSocketHostWithProxyException verifies the loader
// accepts ADR-0033's proxy-exception shape end to end: a Unix-socket host
// (which is neither a hostname nor an IP, so the Host struct tag must
// explicitly allow it) with sslmode=disable and the proxy acknowledgment.
// The DatabaseConfig.Validate unit tests bypass the struct-tag validation,
// so this is the only coverage of the two layers agreeing.
func TestConfigLoader_UnixSocketHostWithProxyException(t *testing.T) {
	RegisterTestingT(t)

	SetMinimalTestEnv(t)
	t.Setenv("HYPERFLEET_DATABASE_HOST", "/cloudsql/project/region/instance")
	t.Setenv("HYPERFLEET_DATABASE_SSL_MODE", "disable")
	t.Setenv("HYPERFLEET_DATABASE_SSL_ROOT_CERT_FILE", "")
	t.Setenv("HYPERFLEET_DATABASE_SSL_PROXY_EXCEPTION", "true")

	loader := NewConfigLoader()
	cmd := &cobra.Command{}
	ctx := context.Background()

	cfg, err := loader.Load(ctx, cmd)

	Expect(err).NotTo(HaveOccurred())
	Expect(cfg.Database.Host).To(Equal("/cloudsql/project/region/instance"))
	Expect(cfg.Database.SSL.ProxyException).To(BeTrue())
}

// TestConfigLoader_RejectsPlaintextWithoutDeparture pins the loader's
// wiring of DatabaseConfig.Validate (TEST-01): the unit tests cover
// Validate itself, but nothing else would fail if the call in
// validateConfig were dropped — every other loader test passes the floor.
// This is the startup-fail-closed path of HYPERFLEET-1902 end to end.
func TestConfigLoader_RejectsPlaintextWithoutDeparture(t *testing.T) {
	RegisterTestingT(t)

	SetMinimalTestEnv(t)
	t.Setenv("HYPERFLEET_DATABASE_SSL_MODE", "disable")
	t.Setenv("HYPERFLEET_DATABASE_SSL_ROOT_CERT_FILE", "")
	// Hermetic: an ambient DEV_OPT_DOWN/PROXY_EXCEPTION (e.g. exported by the
	// Makefile's dev targets) must not flip this into a pass case.
	t.Setenv("HYPERFLEET_DATABASE_SSL_DEV_OPT_DOWN", "false")
	t.Setenv("HYPERFLEET_DATABASE_SSL_PROXY_EXCEPTION", "false")

	_, err := NewConfigLoader().Load(context.Background(), &cobra.Command{})

	Expect(err).To(MatchError(ContainSubstring("database config validation failed")))
}
