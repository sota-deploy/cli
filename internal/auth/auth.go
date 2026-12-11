package auth

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/sota-io/sota-cli/internal/config"
)

// Credentials holds the authentication tokens.
type Credentials struct {
	AccessToken  string `json:"access_token,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	ExpiresAt    int64  `json:"expires_at,omitempty"`
	APIKey       string `json:"api_key,omitempty"`
}

// CredentialsPath returns the path to the credentials file.
func CredentialsPath() string {
	return filepath.Join(config.ConfigDir(), "credentials.json")
}

// LoadCredentials reads stored credentials from disk.
func LoadCredentials() (*Credentials, error) {
	data, err := os.ReadFile(CredentialsPath())
	if err != nil {
		return nil, fmt.Errorf("not logged in (run 'sota login')")
	}

	var creds Credentials
	if err := json.Unmarshal(data, &creds); err != nil {
		return nil, fmt.Errorf("invalid credentials file: %w", err)
	}

	return &creds, nil
}

// SaveCredentials writes credentials to disk.
func SaveCredentials(creds *Credentials) error {
	if err := config.EnsureConfigDir(); err != nil {
		return err
	}

	data, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(CredentialsPath(), data, 0o600)
}

// ClearCredentials removes stored credentials.
func ClearCredentials() error {
	err := os.Remove(CredentialsPath())
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// SaveAPIKey persists an API key to the credentials file.
// This clears any existing JWT credentials (API key takes priority).
func SaveAPIKey(apiKey string) error {
	if err := config.EnsureConfigDir(); err != nil {
		return err
	}
	creds := &Credentials{APIKey: apiKey}
	data, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(CredentialsPath(), data, 0o600)
}

// LoadAPIKey reads a stored API key from the credentials file.
func LoadAPIKey() (string, error) {
	creds, err := LoadCredentials()
	if err != nil {
		return "", err
	}
	if creds.APIKey == "" {
		return "", fmt.Errorf("no API key stored")
	}
	return creds.APIKey, nil
}

// GetToken resolves authentication using the priority chain:
// 1. SOTA_API_KEY environment variable
// 2. Stored API key in credentials file
func GetToken() (token string, method string, err error) {
	// Priority 1: Environment variable
	if envKey := os.Getenv("SOTA_API_KEY"); envKey != "" {
		return envKey, "env:SOTA_API_KEY", nil
	}

	// Priority 2: Stored API key
	if apiKey, loadErr := LoadAPIKey(); loadErr == nil && apiKey != "" {
		return apiKey, "stored:api-key", nil
	}

	return "", "", fmt.Errorf("not authenticated. Run 'sota login' or 'sota auth set-key <key>'")
}

// BrowserURLAllowed reports whether the CLI may hand rawURL to the OS to
// open. The URL comes from the API's answer, and the OS opener (open,
// xdg-open, rundll32 url.dll) starts whatever handler the scheme names
// (file:, ms-settings:, a local program), so only https URLs on the API's
// own host or on its sign-in host (the API host without "api.", for example
// sota.io for api.sota.io) are opened; anything else is only printed.
func BrowserURLAllowed(rawURL, apiBaseURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Opaque != "" {
		return false
	}
	if p := u.Port(); p != "" && p != "443" {
		return false
	}
	api, err := url.Parse(apiBaseURL)
	if err != nil || api.Hostname() == "" {
		return false
	}
	apiHost := strings.ToLower(api.Hostname())
	host := strings.ToLower(u.Hostname())
	return host == apiHost || host == strings.TrimPrefix(apiHost, "api.")
}

// openCommand is the OS command that opens a URL (nil: unsupported OS).
func openCommand(goos, rawURL string) *exec.Cmd {
	switch goos {
	case "darwin":
		return exec.Command("open", rawURL)
	case "linux":
		return exec.Command("xdg-open", rawURL)
	case "windows":
		// Not "cmd /c start": cmd.exe would split the URL at "&".
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL)
	}
	return nil
}

// OpenBrowser opens an https URL in the default browser and reports whether
// it tried; a URL with any other scheme is never handed to the OS.
func OpenBrowser(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" {
		return false
	}
	cmd := openCommand(runtime.GOOS, rawURL)
	if cmd == nil {
		return false
	}
	return cmd.Start() == nil
}
