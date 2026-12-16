package agent

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AetherGrid/nodeAgent/internal/config"
	"AetherGrid/nodeAgent/internal/kubernetes"
)

func TestLocalMetricsEndpoint(t *testing.T) {
	a := &Agent{
		cfg: config.Config{
			NodeName:     "edge-test-01",
			NodeLocation: "lab-01",
			Version:      "1.0.0",
		},
		nodeID: "node-123",
		status: "READY",
		lastK8s: kubernetes.KubernetesState{
			Available:     true,
			NodeCount:     2,
			ReadyNodes:    2,
			NotReadyNodes: 0,
			Workload: kubernetes.WorkloadSummary{
				TotalPods:   5,
				RunningPods: 5,
				FailedPods:  0,
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()
	a.handleMetrics(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	ct := rec.Header().Get("Content-Type")
	if !strings.Contains(ct, "text/plain") {
		t.Fatalf("unexpected Content-Type: %q", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"aether_agent_ready 1",
		`aether_agent_info{node_id="node-123"`,
		"aether_agent_kubernetes_available 1",
		"aether_agent_kubernetes_nodes_total 2",
		"aether_agent_kubernetes_pods_running 5",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected %q in metrics output:\n%s", want, body)
		}
	}
}
