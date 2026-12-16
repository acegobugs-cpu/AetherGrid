package middleware

import (
	"net/http"

	"AetherGrid/controlPlane/internal/metrics"
)

// Metrics records HTTP request counts by method and status code.
func Metrics(counter *metrics.HTTPCounter, next http.Handler) http.Handler {
	if counter == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		counter.Inc(r.Method, recorder.status)
	})
}
