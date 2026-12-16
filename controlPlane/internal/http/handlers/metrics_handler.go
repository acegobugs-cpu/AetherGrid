package handlers

import (
	"bytes"
	"net/http"
	"runtime"
	"sort"
	"time"

	"AetherGrid/controlPlane/internal/bootstrapper/k3s"
	"AetherGrid/controlPlane/internal/metrics"
	"AetherGrid/controlPlane/internal/provisioning"
	"AetherGrid/controlPlane/internal/service"
)

// MetricsHandlerDeps bundles the optional telemetry sources exposed on GET /metrics.
type MetricsHandlerDeps struct {
	Nodes       *service.NodeService
	Reconciler  *service.ReconciliationService
	Clusters    *service.ClusterService
	ProvMetrics *provisioning.Metrics
	K3sMetrics  *k3s.Metrics
	HTTP        *metrics.HTTPCounter
	StartedAt   time.Time
}

// MetricsHandler serves Prometheus text exposition metrics at GET /metrics.
type MetricsHandler struct {
	deps MetricsHandlerDeps
}

// NewMetricsHandler constructs a MetricsHandler.
func NewMetricsHandler(deps MetricsHandlerDeps) *MetricsHandler {
	if deps.StartedAt.IsZero() {
		deps.StartedAt = time.Now().UTC()
	}
	return &MetricsHandler{deps: deps}
}

// ServeHTTP writes all control-plane metrics in Prometheus text format.
func (h *MetricsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer

	// Process & runtime gauges.
	metrics.WriteHeader(&buf, "aether_process_uptime_seconds", "gauge", "Control plane process uptime in seconds.")
	metrics.WriteSample(&buf, "aether_process_uptime_seconds", time.Since(h.deps.StartedAt).Seconds())
	metrics.WriteHeader(&buf, "aether_go_goroutines", "gauge", "Number of goroutines that currently exist.")
	metrics.WriteSample(&buf, "aether_go_goroutines", runtime.NumGoroutine())

	// HTTP request counters.
	if h.deps.HTTP != nil {
		samples := h.deps.HTTP.Snapshot()
		if len(samples) > 0 {
			metrics.WriteHeader(&buf, "aether_http_requests_total", "counter", "Total HTTP requests processed by method and status.")
			for _, s := range samples {
				metrics.WriteSample(&buf, "aether_http_requests_total", s.Count,
					"method", s.Method,
					"status", metrics.StatusCodeString(s.Status),
				)
			}
		}
	}

	// Fleet node gauges.
	if h.deps.Nodes != nil {
		if nodes, err := h.deps.Nodes.List(r.Context()); err == nil {
			byStatus := make(map[string]int)
			var k8sEnabled, wgEnabled int
			for _, n := range nodes {
				byStatus[string(n.Status)]++
				if n.KubernetesEnabled {
					k8sEnabled++
				}
				if n.WireGuardEnabled {
					wgEnabled++
				}
			}
			metrics.WriteHeader(&buf, "aether_nodes_total", "gauge", "Number of registered edge nodes by lifecycle status.")
			statuses := make([]string, 0, len(byStatus))
			for s := range byStatus {
				statuses = append(statuses, s)
			}
			sort.Strings(statuses)
			for _, s := range statuses {
				metrics.WriteSample(&buf, "aether_nodes_total", byStatus[s], "status", s)
			}
			metrics.WriteHeader(&buf, "aether_nodes_kubernetes_enabled", "gauge", "Number of nodes with Kubernetes integration enabled.")
			metrics.WriteSample(&buf, "aether_nodes_kubernetes_enabled", k8sEnabled)
			metrics.WriteHeader(&buf, "aether_nodes_wireguard_enabled", "gauge", "Number of nodes with WireGuard enabled.")
			metrics.WriteSample(&buf, "aether_nodes_wireguard_enabled", wgEnabled)
		}
	}

	// Cluster gauges.
	if h.deps.Clusters != nil {
		if clusters, err := h.deps.Clusters.List(r.Context()); err == nil {
			byState := make(map[string]int)
			for _, c := range clusters {
				byState[string(c.Status.State)]++
			}
			metrics.WriteHeader(&buf, "aether_clusters_total", "gauge", "Number of managed Kubernetes clusters by state.")
			states := make([]string, 0, len(byState))
			for s := range byState {
				states = append(states, s)
			}
			sort.Strings(states)
			for _, s := range states {
				metrics.WriteSample(&buf, "aether_clusters_total", byState[s], "state", s)
			}
		}
	}

	// Reconciliation & recovery metrics (Phase 3 & Phase 9).
	if h.deps.Reconciler != nil {
		if m := h.deps.Reconciler.Metrics(); m != nil {
			metrics.WriteHeader(&buf, "aether_reconcile_nodes_total", "counter", "Total completed node reconciliation cycles.")
			metrics.WriteSample(&buf, "aether_reconcile_nodes_total", m.NodesReconciled.Load())

			metrics.WriteHeader(&buf, "aether_reconcile_cycles_total", "counter", "Reconciliation cycles by outcome.")
			metrics.WriteSample(&buf, "aether_reconcile_cycles_total", m.CyclesInSync.Load(), "result", "in_sync")
			metrics.WriteSample(&buf, "aether_reconcile_cycles_total", m.CyclesDrifted.Load(), "result", "drifted")
			metrics.WriteSample(&buf, "aether_reconcile_cycles_total", m.CyclesReconciled.Load(), "result", "reconciled")
			metrics.WriteSample(&buf, "aether_reconcile_cycles_total", m.CyclesFailed.Load(), "result", "failed")

			metrics.WriteHeader(&buf, "aether_reconcile_commands_dispatched_total", "counter", "Corrective commands dispatched by the reconciler.")
			metrics.WriteSample(&buf, "aether_reconcile_commands_dispatched_total", m.CommandsDispatched.Load())

			pending := 0
			if m.PendingWork != nil {
				pending = m.PendingWork()
			}
			metrics.WriteHeader(&buf, "aether_reconcile_pending_work", "gauge", "Number of nodes currently queued for reconciliation.")
			metrics.WriteSample(&buf, "aether_reconcile_pending_work", pending)

			metrics.WriteHeader(&buf, "aether_recovery_node_failures_total", "counter", "Confirmed node failures observed by recovery.")
			metrics.WriteSample(&buf, "aether_recovery_node_failures_total", m.NodeFailures.Load())
			metrics.WriteHeader(&buf, "aether_recovery_started_total", "counter", "Recovery workflows started.")
			metrics.WriteSample(&buf, "aether_recovery_started_total", m.RecoveriesStarted.Load())
			metrics.WriteHeader(&buf, "aether_recovery_attempts_total", "counter", "Individual recovery attempts executed.")
			metrics.WriteSample(&buf, "aether_recovery_attempts_total", m.RecoveryAttempts.Load())
			metrics.WriteHeader(&buf, "aether_recovery_succeeded_total", "counter", "Completed node recoveries.")
			metrics.WriteSample(&buf, "aether_recovery_succeeded_total", m.RecoveriesSucceeded.Load())
			metrics.WriteHeader(&buf, "aether_recovery_failed_total", "counter", "Exhausted node recoveries.")
			metrics.WriteSample(&buf, "aether_recovery_failed_total", m.RecoveriesFailed.Load())
			metrics.WriteHeader(&buf, "aether_recovery_blocked_total", "counter", "Circuit-breaker trips blocking recovery.")
			metrics.WriteSample(&buf, "aether_recovery_blocked_total", m.RecoveriesBlocked.Load())
			metrics.WriteHeader(&buf, "aether_recovery_nodes_suspected_total", "counter", "Nodes marked suspected.")
			metrics.WriteSample(&buf, "aether_recovery_nodes_suspected_total", m.NodesSuspected.Load())
			metrics.WriteHeader(&buf, "aether_recovery_nodes_recovered_from_suspicion_total", "counter", "Transient failures that healed before confirmation.")
			metrics.WriteSample(&buf, "aether_recovery_nodes_recovered_from_suspicion_total", m.NodesRecoveredFromSuspicion.Load())
		}
	}

	// Provisioning metrics (Phase 6).
	if h.deps.ProvMetrics != nil {
		metrics.WriteHeader(&buf, "aether_provisioning_operations_total", "counter", "Total infrastructure provisioning operations started.")
		metrics.WriteSample(&buf, "aether_provisioning_operations_total", h.deps.ProvMetrics.OperationsTotal.Load())
		metrics.WriteHeader(&buf, "aether_provisioning_operation_failures_total", "counter", "Failed or cancelled provisioning operations.")
		metrics.WriteSample(&buf, "aether_provisioning_operation_failures_total", h.deps.ProvMetrics.OperationFailures.Load())
		metrics.WriteHeader(&buf, "aether_provisioning_operations_running", "gauge", "In-flight provisioning operations.")
		metrics.WriteSample(&buf, "aether_provisioning_operations_running", h.deps.ProvMetrics.OperationsRunning.Load())
		metrics.WriteHeader(&buf, "aether_provisioning_last_operation_duration_seconds", "gauge", "Duration of the most recent completed provisioning operation.")
		metrics.WriteSample(&buf, "aether_provisioning_last_operation_duration_seconds", h.deps.ProvMetrics.LastOperationDuration().Seconds())
	}

	// k3s bootstrap metrics (Phase 8).
	if h.deps.K3sMetrics != nil {
		metrics.WriteHeader(&buf, "aether_k3s_install_server_total", "counter", "Total k3s server install operations.")
		metrics.WriteSample(&buf, "aether_k3s_install_server_total", h.deps.K3sMetrics.InstallServerCount)
		metrics.WriteHeader(&buf, "aether_k3s_join_worker_total", "counter", "Total k3s worker join operations.")
		metrics.WriteSample(&buf, "aether_k3s_join_worker_total", h.deps.K3sMetrics.JoinWorkerCount)
		metrics.WriteHeader(&buf, "aether_k3s_verify_cluster_total", "counter", "Total k3s cluster verification operations.")
		metrics.WriteSample(&buf, "aether_k3s_verify_cluster_total", h.deps.K3sMetrics.VerifyClusterCount)
		metrics.WriteHeader(&buf, "aether_k3s_failed_total", "counter", "Total failed k3s bootstrap operations.")
		metrics.WriteSample(&buf, "aether_k3s_failed_total", h.deps.K3sMetrics.FailedCount)
	}

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}
