// Package metrics provides lightweight, zero-dependency Prometheus text
// exposition helpers for AETHER-GRID.
package metrics

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// HTTPCounter records HTTP request counts keyed by method and status code.
type HTTPCounter struct {
	mu     sync.Mutex
	counts map[httpKey]*atomic.Int64
}

type httpKey struct {
	method string
	status int
}

// NewHTTPCounter constructs an HTTPCounter.
func NewHTTPCounter() *HTTPCounter {
	return &HTTPCounter{
		counts: make(map[httpKey]*atomic.Int64),
	}
}

// Inc increments the request count for method and status.
func (c *HTTPCounter) Inc(method string, status int) {
	key := httpKey{method: method, status: status}
	c.mu.Lock()
	counter, ok := c.counts[key]
	if !ok {
		counter = &atomic.Int64{}
		c.counts[key] = counter
	}
	c.mu.Unlock()
	counter.Add(1)
}

// Snapshot returns a deterministic sorted copy of recorded HTTP counts.
func (c *HTTPCounter) Snapshot() []HTTPMetric {
	c.mu.Lock()
	out := make([]HTTPMetric, 0, len(c.counts))
	for k, v := range c.counts {
		out = append(out, HTTPMetric{
			Method: k.method,
			Status: k.status,
			Count:  v.Load(),
		})
	}
	c.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Method != out[j].Method {
			return out[i].Method < out[j].Method
		}
		return out[i].Status < out[j].Status
	})
	return out
}

// HTTPMetric is a single method/status counter sample.
type HTTPMetric struct {
	Method string
	Status int
	Count  int64
}

// WriteHeader writes Prometheus HELP and TYPE lines for a metric.
func WriteHeader(w io.Writer, name, metricType, help string) {
	_, _ = fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, metricType)
}

// WriteSample writes a single Prometheus sample line with optional labels.
func WriteSample(w io.Writer, name string, value any, labels ...string) {
	if len(labels) == 0 {
		_, _ = fmt.Fprintf(w, "%s %v\n", name, value)
		return
	}
	var pairs []string
	for i := 0; i+1 < len(labels); i += 2 {
		pairs = append(pairs, labels[i]+`="`+escapeLabel(labels[i+1])+`"`)
	}
	_, _ = fmt.Fprintf(w, "%s{%s} %v\n", name, strings.Join(pairs, ","), value)
}

func escapeLabel(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	return r.Replace(s)
}

// StatusCodeString formats an HTTP status code as a label value.
func StatusCodeString(code int) string {
	return strconv.Itoa(code)
}
