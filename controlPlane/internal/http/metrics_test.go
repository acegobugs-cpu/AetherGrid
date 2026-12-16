package http_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestMetricsEndpoint(t *testing.T) {
	app := newTestApp(t)

	// Unauthenticated requests must be rejected per Phase 10 policy.
	resp, err := http.Get(app.server.URL + "/metrics")
	if err != nil {
		t.Fatalf("GET /metrics unauth: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", resp.StatusCode)
	}

	// Viewer key is authorized to scrape /metrics.
	req, err := http.NewRequest(http.MethodGet, app.server.URL+"/metrics", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+testViewerKey)

	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /metrics auth: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/plain") {
		t.Fatalf("unexpected Content-Type: %q", ct)
	}
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	body := string(bodyBytes)
	for _, want := range []string{
		"aether_process_uptime_seconds",
		"aether_go_goroutines",
		"aether_http_requests_total",
		"aether_reconcile_nodes_total",
		"aether_recovery_node_failures_total",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected %q in /metrics output:\n%s", want, body)
		}
	}
}
