package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// ENT-MVP WP2: the CLI shows the URL the API returns.
func TestGetProject_PublicURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/projects/p1" || r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"id":"p1","slug":"neolab-app1","name":"App","url":"https://app1.neolab.sota.io"}}`))
	}))
	defer srv.Close()

	p, err := NewClient(srv.URL, "tok").GetProject("p1")
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	if got := p.PublicURL(); got != "https://app1.neolab.sota.io" {
		t.Errorf("PublicURL = %q, want the API's url", got)
	}
}

func TestPublicURL_FallbackForOlderAPI(t *testing.T) {
	p := Project{Slug: "shop"}
	if got := p.PublicURL(); got != "https://shop.sota.io" {
		t.Errorf("PublicURL = %q", got)
	}
}
