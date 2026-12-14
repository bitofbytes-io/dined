package config

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"time"
)

type Config struct {
	Port                 string
	MetricsAddr          string
	DataStore            string
	DatabaseURL          string
	GooglePlacesAPIKey   string
	LogLevel             string
	SecureCookies        bool
	GoogleClientID       string
	GoogleClientSecret   string
	GoogleRedirectURL    string
	GoogleAllowedDomains []string
	GoogleAllowedEmails  []string
	AuthSessionTTL       time.Duration
	TrustedProxies       []netip.Prefix
}

const (
	DataStoreMemory   = "memory"
	DataStorePostgres = "postgres"
)

// defaultTrustedProxies covers loopback and Docker Swarm's default overlay
// address pool (10.0.0.0/8). Traefik reaches Dined over the "proxy" overlay
// network, and Dined publishes no port of its own, so only containers on
// overlay networks can connect directly. LAN and Docker bridge ranges are not
// trusted.
const defaultTrustedProxies = "127.0.0.0/8,::1/128,10.0.0.0/8"

func Load() (*Config, error) {
	cfg := &Config{}
	var err error

	if cfg.Port, err = getEnv("PORT", "4600"); err != nil {
		return nil, err
	}
	// METRICS_ADDR=off disables the internal Prometheus listener.
	if cfg.MetricsAddr, err = getEnv("METRICS_ADDR", ":9464"); err != nil {
		return nil, err
	}
	if cfg.MetricsAddr, err = validateMetricsAddr(cfg.MetricsAddr); err != nil {
		return nil, err
	}
	if cfg.DataStore, err = getEnv("DATA_STORE", DataStorePostgres); err != nil {
		return nil, err
	}
	if cfg.DatabaseURL, err = LoadDatabaseURL(); err != nil {
		return nil, err
	}
	if cfg.GooglePlacesAPIKey, err = getEnvOrFile("GOOGLE_PLACES_API_KEY", "/run/secrets/dined_google_places_api_key"); err != nil {
		return nil, err
	}
	if cfg.GoogleClientID, err = getEnvOrFile("AUTH_GOOGLE_CLIENT_ID", "/run/secrets/dined_google_client_id"); err != nil {
		return nil, err
	}
	if cfg.GoogleClientSecret, err = getEnvOrFile("AUTH_GOOGLE_CLIENT_SECRET", "/run/secrets/dined_google_client_secret"); err != nil {
		return nil, err
	}
	if cfg.GoogleRedirectURL, err = getEnv("AUTH_GOOGLE_REDIRECT_URL", "http://localhost:4600/api/auth/google/callback"); err != nil {
		return nil, err
	}
	cfg.GoogleAllowedDomains = parseCSV(os.Getenv("AUTH_GOOGLE_ALLOWED_DOMAINS"))
	cfg.GoogleAllowedEmails = parseCSV(os.Getenv("AUTH_GOOGLE_ALLOWED_EMAILS"))
	if cfg.LogLevel, err = getEnv("LOG_LEVEL", "info"); err != nil {
		return nil, err
	}
	secure, err := getEnv("SECURE_COOKIES", "true")
	if err != nil {
		return nil, err
	}
	cfg.SecureCookies = secure != "false"
	ttlValue, err := getEnv("AUTH_SESSION_TTL", "2160h")
	if err != nil {
		return nil, err
	}
	cfg.AuthSessionTTL, err = time.ParseDuration(ttlValue)
	if err != nil {
		return nil, fmt.Errorf("AUTH_SESSION_TTL must be a Go duration like 2160h, got %q", ttlValue)
	}
	proxies, err := getEnv("TRUSTED_PROXY_CIDRS", defaultTrustedProxies)
	if err != nil {
		return nil, err
	}
	if cfg.TrustedProxies, err = parsePrefixes(proxies); err != nil {
		return nil, fmt.Errorf("TRUSTED_PROXY_CIDRS: %w", err)
	}

	if cfg.DataStore != DataStoreMemory && cfg.DataStore != DataStorePostgres {
		return nil, fmt.Errorf("DATA_STORE must be memory or postgres, got %q", cfg.DataStore)
	}
	if cfg.DataStore == DataStorePostgres && cfg.DatabaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}
	if cfg.DataStore == DataStorePostgres && cfg.GooglePlacesAPIKey == "" {
		return nil, fmt.Errorf("GOOGLE_PLACES_API_KEY is required")
	}
	if strings.TrimSpace(cfg.GoogleClientID) == "" {
		return nil, fmt.Errorf("AUTH_GOOGLE_CLIENT_ID is required")
	}
	if strings.TrimSpace(cfg.GoogleClientSecret) == "" {
		return nil, fmt.Errorf("AUTH_GOOGLE_CLIENT_SECRET is required")
	}
	if len(cfg.GoogleAllowedDomains) == 0 && len(cfg.GoogleAllowedEmails) == 0 {
		return nil, fmt.Errorf("AUTH_GOOGLE_ALLOWED_EMAILS or AUTH_GOOGLE_ALLOWED_DOMAINS is required")
	}
	return cfg, nil
}

func getEnv(key, defaultVal string) (string, error) {
	if filePath := os.Getenv(key + "_FILE"); filePath != "" {
		return readSecret(filePath, key+"_FILE")
	}
	if val := os.Getenv(key); val != "" {
		return val, nil
	}
	return defaultVal, nil
}

// LoadDatabaseURL uses the application's existing database configuration only:
// environment, explicit secret file, then the deployed Docker secret mount.
// Operator tools can use it without reading OAuth or Places credentials.
func LoadDatabaseURL() (string, error) {
	return getEnvOrFile("DATABASE_URL", "/run/secrets/dined_database_url")
}

func getEnvOrFile(key, defaultPath string) (string, error) {
	if val := os.Getenv(key); val != "" {
		return val, nil
	}
	if filePath := os.Getenv(key + "_FILE"); filePath != "" {
		return readSecret(filePath, key+"_FILE")
	}
	return readSecret(defaultPath, key)
}

func readSecret(path, name string) (string, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: path comes from operator-set configuration, not request input
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("config: reading %s (%s): %w", name, path, err)
	}
	value := strings.TrimSpace(string(data))
	if value == "" {
		return "", fmt.Errorf("config: %s (%s) is empty", name, path)
	}
	return value, nil
}

func parseCSV(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// parsePrefixes reads a comma-separated list of CIDRs; a bare IP counts as a
// single-address prefix. IPv4-mapped IPv6 entries become IPv4 prefixes, since
// peer addresses are unmapped before they are matched.
func parsePrefixes(value string) ([]netip.Prefix, error) {
	var prefixes []netip.Prefix
	for _, part := range parseCSV(value) {
		prefix, err := netip.ParsePrefix(part)
		if err != nil {
			addr, addrErr := netip.ParseAddr(part)
			if addrErr != nil {
				return nil, fmt.Errorf("%q is not a CIDR or IP address", part)
			}
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		}
		if prefix.Addr().Is4In6() {
			if prefix.Bits() < 96 {
				return nil, fmt.Errorf("%q is an IPv4-mapped prefix shorter than /96", part)
			}
			prefix = netip.PrefixFrom(prefix.Addr().Unmap(), prefix.Bits()-96)
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	return prefixes, nil
}
