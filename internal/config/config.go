// Package config reads Visitors' settings from the environment. On a host they
// live in /etc/visitors/config.env (root-owned, 0600) and reach the process
// through systemd's EnvironmentFile=.
package config

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
)

// Config is everything the server needs. ClientSecret and CookieKey are never
// logged; String prints only whether they are set.
type Config struct {
	// BaseURL is the public origin, e.g. https://logs.sstools.co. The sign-in
	// callback is BaseURL + "/auth/callback" and must be registered with the provider.
	BaseURL string // BASE_URL

	// Addr is the listen address. Behind Apache this is loopback only.
	Addr string // ADDR, default 127.0.0.1:$PORT or 127.0.0.1:8080

	// ReportsDir holds <site>/<report>.html, written by scripts/generate-reports.sh.
	ReportsDir string // REPORTS_DIR

	Issuer       string // PORTIKO_ISSUER, e.g. https://accounts.sstools.co
	ClientID     string // PORTIKO_CLIENT_ID
	ClientSecret string // PORTIKO_CLIENT_SECRET
	CookieKey    []byte // PORTIKO_CRYPTO_KEY, 64 hex characters

	// OwnerSub is the admin: the Portiko subject that reads every report and
	// invites readers. Signed in is not authorized: until this is set, nobody
	// sees a report, and a signed-in visitor is shown their own subject so it
	// can be copied here.
	OwnerSub string // OWNER_SUB

	// StateDir holds access.json: readers, their grants and pending invites.
	// Unset, Visitors is admin-only and invites are off.
	StateDir string // STATE_DIR

	// Insecure allows an http:// issuer and drops the Secure cookie flag.
	// Local development only.
	Insecure bool // INSECURE=1
}

// FromEnv reads and validates Config.
func FromEnv() (*Config, error) {
	get := func(k string) string { return strings.TrimSpace(os.Getenv(k)) }

	c := &Config{
		Addr:         get("ADDR"),
		ReportsDir:   get("REPORTS_DIR"),
		Issuer:       strings.TrimRight(get("PORTIKO_ISSUER"), "/"),
		ClientID:     get("PORTIKO_CLIENT_ID"),
		ClientSecret: get("PORTIKO_CLIENT_SECRET"),
		BaseURL:      strings.TrimRight(get("BASE_URL"), "/"),
		OwnerSub:     get("OWNER_SUB"),
		StateDir:     get("STATE_DIR"),
		Insecure:     get("INSECURE") == "1",
	}
	if c.Addr == "" {
		port := get("PORT")
		if port == "" {
			port = "8080"
		}
		c.Addr = "127.0.0.1:" + port
	}

	var errs []error
	for _, r := range []struct{ name, val string }{
		{"REPORTS_DIR", c.ReportsDir},
		{"PORTIKO_ISSUER", c.Issuer},
		{"PORTIKO_CLIENT_ID", c.ClientID},
		{"PORTIKO_CLIENT_SECRET", c.ClientSecret},
		{"BASE_URL", c.BaseURL},
	} {
		if r.val == "" {
			errs = append(errs, fmt.Errorf("%s is required", r.name))
		}
	}

	// hex.DecodeString's error quotes the offending byte, so it is not wrapped.
	key, err := hex.DecodeString(get("PORTIKO_CRYPTO_KEY"))
	switch {
	case err != nil:
		errs = append(errs, errors.New("PORTIKO_CRYPTO_KEY is not valid hex"))
	case len(key) < 32:
		errs = append(errs, errors.New("PORTIKO_CRYPTO_KEY must be 64 hex characters (32 bytes)"))
	default:
		c.CookieKey = key
	}

	for _, u := range []struct{ name, val string }{{"PORTIKO_ISSUER", c.Issuer}, {"BASE_URL", c.BaseURL}} {
		if u.val == "" {
			continue
		}
		p, err := url.Parse(u.val)
		if err != nil || p.Host == "" || (p.Scheme != "https" && !(c.Insecure && p.Scheme == "http")) {
			errs = append(errs, fmt.Errorf("%s must be an https URL", u.name))
		}
	}

	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return c, nil
}

// String renders the config for the startup log: values for public fields,
// presence only for secrets.
func (c *Config) String() string {
	set := func(b bool) string {
		if b {
			return "<set>"
		}
		return "<unset>"
	}
	return fmt.Sprintf("base_url=%s addr=%s reports_dir=%s issuer=%s client_id=%s client_secret=%s cookie_key=%s owner_sub=%s state_dir=%s insecure=%t",
		c.BaseURL, c.Addr, c.ReportsDir, c.Issuer, c.ClientID, set(c.ClientSecret != ""), set(len(c.CookieKey) > 0), set(c.OwnerSub != ""), c.StateDir, c.Insecure)
}
