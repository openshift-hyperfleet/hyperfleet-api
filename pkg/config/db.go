package config

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm/logger"
)

const (
	// RedactedValue is used to mask sensitive data in logs and JSON output
	// Must match pkg/middleware/masking.go RedactedValue for consistency
	RedactedValue = "***REDACTED***"
)

// simpleDSNValuePattern matches PostgreSQL DSN simple values that don't need quoting.
// Per libpq spec, simple values contain only: letters (a-z, A-Z), digits (0-9), hyphens (-), and dots (.)
var simpleDSNValuePattern = regexp.MustCompile(`^[a-zA-Z0-9.-]+$`)

// DatabaseConfig holds database connection configuration
// Follows HyperFleet Configuration Standard
type DatabaseConfig struct {
	Dialect string `mapstructure:"dialect" json:"dialect" validate:"required,oneof=postgres"`
	// Host accepts a hostname, an IP, or an absolute Unix socket path
	// (ADR-0033's proxy confinement accepts sockets, e.g.
	// /cloudsql/project/region/instance behind a same-pod proxy).
	Host         string     `mapstructure:"host" json:"host" validate:"required,hostname|ip|startswith=/"`
	HostFile     string     `mapstructure:"host_file" json:"host_file"`
	Name         string     `mapstructure:"name" json:"name" validate:"required"`
	NameFile     string     `mapstructure:"name_file" json:"name_file"`
	Username     string     `mapstructure:"username" json:"-" validate:"required"`
	UsernameFile string     `mapstructure:"username_file" json:"username_file"`
	Password     string     `mapstructure:"password" json:"-"`
	PasswordFile string     `mapstructure:"password_file" json:"password_file"`
	PortFile     string     `mapstructure:"port_file" json:"port_file"`
	SSL          SSLConfig  `mapstructure:"ssl" json:"ssl" validate:"required"`
	Pool         PoolConfig `mapstructure:"pool" json:"pool" validate:"required"`
	Port         int        `mapstructure:"port" json:"port" validate:"required,min=1,max=65535"`
	Debug        bool       `mapstructure:"debug" json:"debug"`
}

// SSLConfig holds SSL/TLS configuration
type SSLConfig struct {
	Mode         string `mapstructure:"mode" json:"mode" validate:"required,oneof=disable require verify-ca verify-full"`
	RootCertFile string `mapstructure:"root_cert_file" json:"root_cert_file"`
	// DevOptDown acknowledges a departure from ADR-0033's transport floor.
	// It exists for ephemeral local development only (kind's embedded
	// PostgreSQL, testcontainers) and permits sslmode=disable; production
	// deployments must not set it — the production departure is
	// ProxyException below.
	DevOptDown bool `mapstructure:"dev_opt_down" json:"dev_opt_down"`
	// ProxyException acknowledges ADR-0033's proxy-terminated TLS
	// departure: the application connects in plaintext to a same-pod proxy
	// (e.g. the Cloud SQL Auth Proxy on loopback), and that proxy verifies
	// PostgreSQL. It is valid only with sslmode=disable and only when the
	// configured host is verifiably confined to the pod — a loopback IP or
	// a Unix socket path. What the code cannot check (the proxy verifying
	// its own connection to PostgreSQL, and the deployment documenting the
	// boundary) remains the deployment's responsibility.
	ProxyException bool `mapstructure:"proxy_exception" json:"proxy_exception"`
}

// PoolConfig holds connection pool configuration
// Includes fields from HYPERFLEET-694 for connection lifecycle management
type PoolConfig struct {
	MaxConnections     int           `mapstructure:"max_connections" json:"max_connections" validate:"required,min=1,max=200"` //nolint:lll // gofmt alignment
	MaxIdleConnections int           `mapstructure:"max_idle_connections" json:"max_idle_connections" validate:"min=0"`
	ConnMaxLifetime    time.Duration `mapstructure:"conn_max_lifetime" json:"conn_max_lifetime"`
	ConnMaxIdleTime    time.Duration `mapstructure:"conn_max_idle_time" json:"conn_max_idle_time"`
	RequestTimeout     time.Duration `mapstructure:"request_timeout" json:"request_timeout"`
	ConnRetryAttempts  int           `mapstructure:"conn_retry_attempts" json:"conn_retry_attempts" validate:"min=1"`
	ConnRetryInterval  time.Duration `mapstructure:"conn_retry_interval" json:"conn_retry_interval"`
	// HYPERFLEET-618: prevents indefinite blocking during migrations
	AdvisoryLockTimeout time.Duration `mapstructure:"advisory_lock_timeout" json:"advisory_lock_timeout"`
}

// MarshalJSON implements custom JSON marshaling to redact sensitive fields
func (c DatabaseConfig) MarshalJSON() ([]byte, error) {
	type Alias DatabaseConfig
	return json.Marshal(&struct {
		*Alias
		Username string `json:"username"`
		Password string `json:"password"`
	}{
		Username: redactIfSet(c.Username),
		Password: redactIfSet(c.Password),
		Alias:    (*Alias)(&c),
	})
}

// redactIfSet returns "**REDACTED**" if value is non-empty, otherwise empty string
func redactIfSet(value string) string {
	if value == "" {
		return ""
	}
	return RedactedValue
}

// resolveFileValue reads filePath and trims whitespace
func resolveFileValue(envVar, filePath string) (string, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return "", fmt.Errorf("failed to read %s (%s): %w", envVar, filePath, err)
	}
	return strings.TrimSpace(string(data)), nil
}

// ResolveFileOverrides applies HYPERFLEET_DATABASE_*_FILE overrides
func (c *DatabaseConfig) ResolveFileOverrides() error {
	if c.HostFile != "" {
		value, err := resolveFileValue("HYPERFLEET_DATABASE_HOST_FILE", c.HostFile)
		if err != nil {
			return err
		}
		c.Host = value
	}
	if c.PortFile != "" {
		value, err := resolveFileValue("HYPERFLEET_DATABASE_PORT_FILE", c.PortFile)
		if err != nil {
			return err
		}
		port, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("HYPERFLEET_DATABASE_PORT_FILE (%s) does not contain a valid port number: %w",
				c.PortFile, err)
		}
		c.Port = port
	}
	if c.NameFile != "" {
		value, err := resolveFileValue("HYPERFLEET_DATABASE_NAME_FILE", c.NameFile)
		if err != nil {
			return err
		}
		c.Name = value
	}
	if c.UsernameFile != "" {
		value, err := resolveFileValue("HYPERFLEET_DATABASE_USERNAME_FILE", c.UsernameFile)
		if err != nil {
			return err
		}
		c.Username = value
	}
	if c.PasswordFile != "" {
		value, err := resolveFileValue("HYPERFLEET_DATABASE_PASSWORD_FILE", c.PasswordFile)
		if err != nil {
			return err
		}
		c.Password = value
	}
	return nil
}

// isLoopbackOrSocket reports whether the host confines a connection to the
// pod: a loopback IP address (any 127.0.0.0/8 or ::1) or a Unix socket path
// (PostgreSQL DSN hosts starting with '/'). "localhost" is deliberately not
// accepted: it is a name resolved at connect time, so the code cannot verify
// where it points.
func isLoopbackOrSocket(host string) bool {
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return strings.HasPrefix(host, "/")
}

// Validate enforces ADR-0033's transport-security floor as a flat mode
// dispatch: verify-full (the floor, checked by validateVerifyFull) or
// disable (whose two sanctioned departures — the dev opt-down and the
// proxy-terminated TLS exception — are checked by
// validateDisableDeparture). What the proxy exception cannot check here —
// the proxy verifying PostgreSQL, and the deployment documenting the
// boundary — stays the deployment's responsibility. Modes weaker than the
// floor — require and verify-ca — are never acceptable: require encrypts
// without authenticating the server, verify-ca skips the hostname check.
//
// Validation runs on the effective settings at config load, before any
// connection opens: serve and migrate share this path, so the runtime and
// the migration connections both fail closed.
func (c *DatabaseConfig) Validate() error {
	switch c.SSL.Mode {
	case sslModeVerifyFull:
		return c.validateVerifyFull()
	case sslModeDisable:
		return c.validateDisableDeparture()
	case sslModeRequire, sslModeVerifyCA:
		return fmt.Errorf(
			"database.ssl.mode=%s is weaker than ADR-0033's floor (%s): require"+
				" encrypts without verifying the server, verify-ca skips the hostname check;"+
				" use %s with database.ssl.root_cert_file",
			c.SSL.Mode, sslModeVerifyFull, sslModeVerifyFull)
	case "":
		return fmt.Errorf("database.ssl.mode is required (ADR-0033 floor: %s)", sslModeVerifyFull)
	default:
		return fmt.Errorf("database.ssl.mode=%q is not a supported sslmode", c.SSL.Mode)
	}
}

// validateVerifyFull enforces the floor mode's own requirements: a TCP
// destination (PostgreSQL offers no TLS on a Unix-domain socket, so there
// is nothing to verify — sockets belong to the proxy exception) and a CA
// bundle to verify against.
func (c *DatabaseConfig) validateVerifyFull() error {
	if strings.HasPrefix(c.Host, "/") {
		return fmt.Errorf(
			"database.ssl.mode=%s requires a TCP hostname or IP: Unix-socket"+
				" paths are valid only with %s and the proxy exception"+
				" (database.ssl.proxy_exception)",
			sslModeVerifyFull, sslModeDisable)
	}
	if c.SSL.RootCertFile == "" {
		return fmt.Errorf(
			"database.ssl.root_cert_file is required with sslmode=%s (ADR-0033):"+
				" the CA bundle comes from the connection Secret's ca.crt key",
			sslModeVerifyFull)
	}
	return nil
}

// validateDisableDeparture enforces the two departures ADR-0033 sanctions
// for sslmode=disable: the dev opt-down (explicitly acknowledged, ephemeral
// local development only) and the proxy-terminated TLS exception (confined
// to a loopback IP or Unix-socket host so the unverified hop cannot leave
// the pod). Anything else under disable fails closed against the floor.
func (c *DatabaseConfig) validateDisableDeparture() error {
	switch {
	case c.SSL.DevOptDown:
		return nil
	case c.SSL.ProxyException && isLoopbackOrSocket(c.Host):
		return nil
	case c.SSL.ProxyException:
		return fmt.Errorf(
			"database.ssl.proxy_exception requires the unverified hop to stay in"+
				" the pod: database.host must be a loopback IP or a Unix socket path,"+
				" got %q (ADR-0033 confinement)", c.Host)
	default:
		return fmt.Errorf(
			"database.ssl.mode=%s does not meet ADR-0033's transport floor"+
				" (%s with a trusted CA bundle); set database.ssl.dev_opt_down=true"+
				" only for ephemeral local development (kind's embedded PostgreSQL,"+
				" testcontainers), or database.ssl.proxy_exception=true with a"+
				" loopback/Unix-socket host for a same-pod proxy",
			sslModeDisable, sslModeVerifyFull)
	}
}

// NewDatabaseConfig returns default DatabaseConfig values
// These defaults can be overridden by config file, env vars, or CLI flags
// Includes defaults from HYPERFLEET-694 for connection pool management
func NewDatabaseConfig() *DatabaseConfig {
	return &DatabaseConfig{
		Dialect: "postgres",
		Host:    "localhost",
		Port:    5432,
		Name:    "hyperfleet",
		// Username has no default: it names a real database role, so it must be
		// supplied by the config file, HYPERFLEET_DATABASE_USERNAME, the
		// _FILE variant, or the --db-username flag.
		Password: "",
		Debug:    false,
		SSL: SSLConfig{
			// No default mode: an unset sslmode must fail validation
			// (ADR-0033 fail-closed) rather than silently default to
			// plaintext. Supply it via the config file,
			// HYPERFLEET_DATABASE_SSL_MODE, or the --db-ssl-mode flag.
			Mode:         "",
			RootCertFile: "",
		},
		Pool: PoolConfig{
			MaxConnections:      50,
			MaxIdleConnections:  10,
			ConnMaxLifetime:     5 * time.Minute,
			ConnMaxIdleTime:     1 * time.Minute,
			RequestTimeout:      30 * time.Second,
			ConnRetryAttempts:   10,
			ConnRetryInterval:   3 * time.Second,
			AdvisoryLockTimeout: 5 * time.Minute, // HYPERFLEET-618: prevents indefinite blocking during migrations
		},
	}
}

// ============================================================
// Connection String Generation
// ============================================================

// escapeDSNValue escapes a PostgreSQL DSN parameter value according to libpq rules.
//
// According to PostgreSQL libpq documentation:
//   - Simple values (containing only letters, digits, hyphens, dots) don't need quoting
//   - Values with special characters (spaces, =, ', \, etc.) must be quoted
//   - '\': escape character (must be escaped as \\)
//   - "'": quote character (must be escaped as \')
//
// This function follows the libpq specification: only quote when necessary.
func escapeDSNValue(value string) string {
	if value == "" {
		// Per libpq spec, empty values must be quoted; an unquoted empty value
		// causes lib/pq's parser to consume the next key=value pair as the value.
		return "''"
	}

	// Escape backslashes first (must be done before escaping quotes)
	escaped := strings.ReplaceAll(value, `\`, `\\`)
	// Escape single quotes
	escaped = strings.ReplaceAll(escaped, `'`, `\'`)

	// Quote if the value contains any non-simple characters
	// Per libpq spec, simple values match: ^[a-zA-Z0-9.-]+$
	if !simpleDSNValuePattern.MatchString(escaped) {
		return fmt.Sprintf("'%s'", escaped)
	}
	return escaped
}

// ConnectionString generates database connection string
// ssl parameter controls whether to include SSL settings
func (c *DatabaseConfig) ConnectionString(ssl bool) string {
	var params []string

	if ssl && c.SSL.Mode != sslModeDisable {
		params = append(params, fmt.Sprintf("sslmode=%s", c.SSL.Mode))

		if c.SSL.RootCertFile != "" {
			params = append(params, fmt.Sprintf("sslrootcert=%s", escapeDSNValue(c.SSL.RootCertFile)))
		}
	} else {
		params = append(params, "sslmode="+sslModeDisable)
	}

	return fmt.Sprintf(
		"host=%s port=%d dbname=%s user=%s password=%s %s",
		escapeDSNValue(c.Host),
		c.Port,
		escapeDSNValue(c.Name),
		escapeDSNValue(c.Username),
		escapeDSNValue(c.Password),
		strings.Join(params, " "),
	)
}

// LogSafeConnectionString returns connection string with username and password redacted
func (c *DatabaseConfig) LogSafeConnectionString(ssl bool) string {
	tempConfig := *c
	tempConfig.Username = RedactedValue
	tempConfig.Password = RedactedValue
	return tempConfig.ConnectionString(ssl)
}

// ConnectionStringWithName generates database connection string with custom database name
// This is useful for test databases. ssl parameter controls whether to include SSL settings.
func (c *DatabaseConfig) ConnectionStringWithName(name string, ssl bool) string {
	tempConfig := *c
	tempConfig.Name = name
	return tempConfig.ConnectionString(ssl)
}

// LogSafeConnectionStringWithName returns connection string with custom name and username/password redacted
// This is useful for test databases.
func (c *DatabaseConfig) LogSafeConnectionStringWithName(name string, ssl bool) string {
	tempConfig := *c
	tempConfig.Name = name
	tempConfig.Username = RedactedValue
	tempConfig.Password = RedactedValue
	return tempConfig.ConnectionString(ssl)
}

// PostgreSQL sslmode values, named so comparisons and error messages stay
// consistent (ADR-0033's floor is sslModeVerifyFull).
const (
	sslModeDisable    = "disable"
	sslModeRequire    = "require"
	sslModeVerifyCA   = "verify-ca"
	sslModeVerifyFull = "verify-full"
)

// SetLogLevel determines the GORM logger level based on database.debug flag and global logging level.
// Priority: database.debug > global logging level > default
//
// Behavior:
//   - database.debug=true → logger.Info (show all SQL queries)
//   - logging.level=debug → logger.Info (show all SQL queries)
//   - logging.level=error → logger.Silent (suppress all SQL logs)
//   - default → logger.Warn (show only slow queries and errors)
func (c *DatabaseConfig) SetLogLevel(globalLogLevel string) logger.LogLevel {
	// database.debug takes precedence for explicit database debugging
	if c.Debug {
		return logger.Info
	}

	// Fall back to global log level for production debugging
	switch globalLogLevel {
	case "debug":
		return logger.Info // Enable SQL query logging when global debug is on
	case "error":
		return logger.Silent // Suppress SQL logs in error-only mode
	default:
		return logger.Warn // Default: log slow queries and errors
	}
}
