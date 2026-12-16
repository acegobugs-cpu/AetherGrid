package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"runtime"
	"strings"
	"time"
)

// startLocalServer binds the local-only debug API (health and status) and
// serves it in a background goroutine. It returns an error when the address
// cannot be bound.
func (a *Agent) startLocalServer() error {
	listener, err := net.Listen("tcp", a.cfg.ListenAddr)
	if err != nil {
		return err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", a.handleHealth)
	mux.HandleFunc("GET /status", a.handleStatus)
	mux.HandleFunc("GET /metrics", a.handleMetrics)

	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	a.mu.Lock()
	a.localListener = listener
	a.localServer = server
	a.mu.Unlock()

	a.logger.Printf("local debug API listening on %s", listener.Addr().String())

	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			a.logger.Printf("local debug API stopped: %v", err)
		}
	}()

	return nil
}

// stopLocalServer gracefully shuts down the debug API and waits for it to
// stop.
func (a *Agent) stopLocalServer() {
	a.mu.RLock()
	listener := a.localListener
	server := a.localServer
	a.mu.RUnlock()
	if listener == nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if server != nil {
		if err := server.Shutdown(ctx); err != nil {
			a.logger.Printf("local debug API shutdown: %v", err)
		}
	}

	a.mu.Lock()
	a.localListener = nil
	a.localServer = nil
	a.mu.Unlock()
}

// handleHealth reports the agent's liveness. It returns 503 while the agent is
// not ready.
func (a *Agent) handleHealth(w http.ResponseWriter, _ *http.Request) {
	status := a.currentStatus()
	code := http.StatusOK
	if status != "READY" {
		code = http.StatusServiceUnavailable
	}
	writeLocalJSON(w, code, map[string]any{
		"status":  status,
		"node_id": a.currentNodeID(),
	})
}

// handleStatus reports the agent's full runtime status for local debugging.
func (a *Agent) handleStatus(w http.ResponseWriter, _ *http.Request) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	lastDesired := ""
	if a.lastDesired != nil {
		lastDesired = a.lastDesired.DesiredStatus
	}

	writeLocalJSON(w, http.StatusOK, map[string]any{
		"node_id":      a.nodeID,
		"status":       a.status,
		"name":         a.cfg.NodeName,
		"location":     a.cfg.NodeLocation,
		"version":      a.cfg.Version,
		"ip_address":   a.nodeIP,
		"last_sync":    formatTime(a.lastSync),
		"last_state":   a.lastState,
		"last_desired": lastDesired,
		"kubernetes": map[string]any{
			"available":       a.lastK8s.Available,
			"status":          a.lastK8s.Status,
			"version":         a.lastK8s.Version,
			"node_count":      a.lastK8s.NodeCount,
			"ready_nodes":     a.lastK8s.ReadyNodes,
			"not_ready_nodes": a.lastK8s.NotReadyNodes,
		},
	})
}

// handleMetrics exposes Prometheus text metrics on the local debug API.
func (a *Agent) handleMetrics(w http.ResponseWriter, _ *http.Request) {
	a.mu.RLock()
	nodeID := a.nodeID
	status := a.status
	name := a.cfg.NodeName
	location := a.cfg.NodeLocation
	version := a.cfg.Version
	lastSync := a.lastSync
	k8s := a.lastK8s
	a.mu.RUnlock()

	var buf bytes.Buffer
	ready := 0
	if status == "READY" {
		ready = 1
	}
	fmt.Fprintf(&buf, "# HELP aether_agent_ready Whether the edge agent is READY (1) or not (0).\n# TYPE aether_agent_ready gauge\naether_agent_ready %d\n", ready)
	fmt.Fprintf(&buf, "# HELP aether_agent_info Edge agent metadata.\n# TYPE aether_agent_info gauge\naether_agent_info{node_id=%q,name=%q,location=%q,version=%q,status=%q} 1\n",
		escapePromLabel(nodeID), escapePromLabel(name), escapePromLabel(location), escapePromLabel(version), escapePromLabel(string(status)))
	fmt.Fprintf(&buf, "# HELP aether_agent_go_goroutines Number of goroutines in the edge agent.\n# TYPE aether_agent_go_goroutines gauge\naether_agent_go_goroutines %d\n", runtime.NumGoroutine())

	if !lastSync.IsZero() {
		fmt.Fprintf(&buf, "# HELP aether_agent_last_sync_timestamp_seconds Unix timestamp of the last successful control-plane sync.\n# TYPE aether_agent_last_sync_timestamp_seconds gauge\naether_agent_last_sync_timestamp_seconds %d\n", lastSync.Unix())
	}

	k8sAvail := 0
	if k8s.Available {
		k8sAvail = 1
	}
	fmt.Fprintf(&buf, "# HELP aether_agent_kubernetes_available Whether the local Kubernetes API is reachable (1) or not (0).\n# TYPE aether_agent_kubernetes_available gauge\naether_agent_kubernetes_available %d\n", k8sAvail)
	fmt.Fprintf(&buf, "# HELP aether_agent_kubernetes_nodes_total Observed Kubernetes nodes.\n# TYPE aether_agent_kubernetes_nodes_total gauge\naether_agent_kubernetes_nodes_total %d\n", k8s.NodeCount)
	fmt.Fprintf(&buf, "# HELP aether_agent_kubernetes_nodes_ready Observed Ready Kubernetes nodes.\n# TYPE aether_agent_kubernetes_nodes_ready gauge\naether_agent_kubernetes_nodes_ready %d\n", k8s.ReadyNodes)
	fmt.Fprintf(&buf, "# HELP aether_agent_kubernetes_nodes_not_ready Observed NotReady Kubernetes nodes.\n# TYPE aether_agent_kubernetes_nodes_not_ready gauge\naether_agent_kubernetes_nodes_not_ready %d\n", k8s.NotReadyNodes)
	fmt.Fprintf(&buf, "# HELP aether_agent_kubernetes_pods_total Observed Kubernetes pods.\n# TYPE aether_agent_kubernetes_pods_total gauge\naether_agent_kubernetes_pods_total %d\n", k8s.Workload.TotalPods)
	fmt.Fprintf(&buf, "# HELP aether_agent_kubernetes_pods_running Observed running Kubernetes pods.\n# TYPE aether_agent_kubernetes_pods_running gauge\naether_agent_kubernetes_pods_running %d\n", k8s.Workload.RunningPods)
	fmt.Fprintf(&buf, "# HELP aether_agent_kubernetes_pods_failed Observed failed Kubernetes pods.\n# TYPE aether_agent_kubernetes_pods_failed gauge\naether_agent_kubernetes_pods_failed %d\n", k8s.Workload.FailedPods)

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

func escapePromLabel(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s)
}

func writeLocalJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
