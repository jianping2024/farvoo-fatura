package fiscalclient

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Reasons the settings page explains to the user; settings.html holds the wording per language.
var (
	ErrHostRequired     = errors.New("host_required")
	ErrHostInvalid      = errors.New("host_invalid")
	ErrPortInvalid      = errors.New("port_invalid")
	ErrAgentUnreachable = errors.New("unreachable")
	ErrAgentUnhealthy   = errors.New("unhealthy")
)

// SettingsErrorCode is the ONLY mapping from a settings failure to the code settings.html translates.
func SettingsErrorCode(err error) string {
	for _, known := range []error{ErrHostRequired, ErrHostInvalid, ErrPortInvalid, ErrAgentUnreachable, ErrAgentUnhealthy} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return "unknown"
}

// Config is the LAN Fiscal Client local settings file.
type Config struct {
	AgentBase string `json:"agent_base"`
}

// NormalizeAgentBase returns http://host:port without trailing slash.
func NormalizeAgentBase(host, port string) (string, error) {
	host = strings.TrimSpace(host)
	port = strings.TrimSpace(port)
	if host == "" {
		return "", ErrHostRequired
	}
	if strings.Contains(host, "://") || strings.Contains(host, "/") {
		return "", ErrHostInvalid
	}
	if port == "" {
		port = "17880"
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", ErrPortInvalid
	}
	return fmt.Sprintf("http://%s:%d", host, n), nil
}

// NormalizeAgentBaseURL trims and validates a stored agent_base URL.
func NormalizeAgentBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("agent_base required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if u.Scheme != "http" {
		return "", fmt.Errorf("agent_base must use http")
	}
	if strings.TrimSpace(u.Host) == "" {
		return "", fmt.Errorf("agent_base host required")
	}
	if strings.TrimSpace(u.Path) != "" && u.Path != "/" {
		return "", fmt.Errorf("agent_base must not include a path")
	}
	host, port, err := net.SplitHostPort(u.Host)
	if err != nil {
		host = u.Host
		port = "17880"
	}
	return NormalizeAgentBase(host, port)
}

// SplitAgentBase returns host and port from a normalized agent_base URL.
func SplitAgentBase(agentBase string) (host, port string, err error) {
	agentBase, err = NormalizeAgentBaseURL(agentBase)
	if err != nil {
		return "", "", err
	}
	u, err := url.Parse(agentBase)
	if err != nil {
		return "", "", err
	}
	host, port, err = net.SplitHostPort(u.Host)
	if err != nil {
		return u.Hostname(), "17880", nil
	}
	return host, port, nil
}

// ProbeHealth GET {agent_base}/local/v1/health — public route for connection test.
func ProbeHealth(agentBase string) error {
	agentBase, err := NormalizeAgentBaseURL(agentBase)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequest(http.MethodGet, agentBase+"/local/v1/health", nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrAgentUnreachable, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: HTTP %d", ErrAgentUnhealthy, res.StatusCode)
	}
	return nil
}
