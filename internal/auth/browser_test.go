package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBrowserURLAllowed(t *testing.T) {
	cases := []struct {
		url, api string
		want     bool
	}{
		{"https://sota.io/auth/device", "https://api.sota.io", true},
		{"https://api.sota.io/auth/device", "https://api.sota.io", true},
		{"https://dev.sota.io/auth/device", "https://api.dev.sota.io", true},
		{"https://SOTA.IO/auth/device?x=1&y=2", "https://api.sota.io/", true},
		{"https://sota.io:443/auth/device", "https://api.sota.io", true},
		// Another scheme: the OS would start its handler.
		{"http://sota.io/auth/device", "https://api.sota.io", false},
		{"file:///C:/Windows/System32/calc.exe", "https://api.sota.io", false},
		{"ms-settings:privacy", "https://api.sota.io", false},
		{`C:\Windows\System32\calc.exe`, "https://api.sota.io", false},
		{"javascript:alert(1)", "https://api.sota.io", false},
		// Another host.
		{"https://evil.example/auth/device", "https://api.sota.io", false},
		{"https://sota.io.evil.example/", "https://api.sota.io", false},
		{"https://evilsota.io/", "https://api.sota.io", false},
		{"https://user@sota.io/", "https://api.sota.io", false},
		{"https://sota.io:8443/", "https://api.sota.io", false},
		{"https://dev.sota.io/auth/device", "https://api.sota.io", false},
		{"", "https://api.sota.io", false},
		{"https://sota.io/", "", false},
	}
	for _, c := range cases {
		if got := BrowserURLAllowed(c.url, c.api); got != c.want {
			t.Errorf("BrowserURLAllowed(%q, %q) = %v, want %v", c.url, c.api, got, c.want)
		}
	}
}

func TestOpenBrowserRefusesNonHTTPS(t *testing.T) {
	for _, u := range []string{"file:///etc/passwd", "ms-settings:", "http://sota.io/", `C:\x.exe`} {
		if OpenBrowser(u) {
			t.Errorf("OpenBrowser(%q) tried to open it", u)
		}
	}
}

// deviceStub answers the device flow with the given verification URL and
// approves at the first poll.
func deviceStub(t *testing.T, verificationURL string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/auth/device-code":
			json.NewEncoder(w).Encode(map[string]any{
				"device_code": "dc", "user_code": "ABCD-1234",
				"verification_url": verificationURL, "expires_in": 600, "interval": 1,
			})
		case "/v1/auth/device-token":
			json.NewEncoder(w).Encode(map[string]string{"api_key": "sota_test"})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestDeviceLoginOpensOnlySotaHTTPS(t *testing.T) {
	var opened []string
	old := openURL
	openURL = func(u string) bool { opened = append(opened, u); return true }
	t.Cleanup(func() { openURL = old })

	// The stub listens on 127.0.0.1: only https://127.0.0.1/... counts as
	// "the API's own host" here.
	for _, c := range []struct {
		url  string
		open bool
	}{
		{"file:///C:/Windows/System32/calc.exe", false},
		{"https://evil.example/auth/device", false},
		{"https://127.0.0.1/auth/device", true},
	} {
		opened = nil
		srv := deviceStub(t, c.url)
		key, err := DeviceLogin(srv.URL)
		if err != nil || key != "sota_test" {
			t.Fatalf("DeviceLogin with %q: key %q, err %v", c.url, key, err)
		}
		if got := len(opened) == 1; got != c.open {
			t.Errorf("verification URL %q: opened %v, want open=%v", c.url, opened, c.open)
		}
	}
}
