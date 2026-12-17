package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRotateCredentialUpdatesToken(t *testing.T) {
	var seenAuth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = append(seenAuth, r.Header.Get("Authorization"))
		if r.URL.Path == "/nodes/node-1/credentials/rotate" && r.Method == http.MethodPost {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"node_id":"node-1","credential":"agr_rotated_token"}`))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	c := New(srv.URL, WithToken("agr_initial_token"))
	res, err := c.RotateCredential(context.Background(), "node-1")
	if err != nil {
		t.Fatalf("RotateCredential: %v", err)
	}
	if res.Credential != "agr_rotated_token" {
		t.Fatalf("unexpected rotated credential: %+v", res)
	}

	if err := c.Heartbeat(context.Background(), "node-1"); err != nil {
		t.Fatalf("Heartbeat after rotate: %v", err)
	}
	if len(seenAuth) != 2 || seenAuth[0] != "Bearer agr_initial_token" || seenAuth[1] != "Bearer agr_rotated_token" {
		t.Fatalf("unexpected Authorization headers: %v", seenAuth)
	}
}
