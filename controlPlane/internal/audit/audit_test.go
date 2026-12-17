package audit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type fakeAuditRepo struct {
	events []Event
	err    error
}

func (f *fakeAuditRepo) Insert(_ context.Context, e Event) error {
	if f.err != nil {
		return f.err
	}
	f.events = append(f.events, e)
	return nil
}

func TestLoggerRecord(t *testing.T) {
	var buf bytes.Buffer
	std := log.New(&buf, "", 0)
	repo := &fakeAuditRepo{}
	l := NewLogger(std, repo)
	fixed := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	l.SetClock(func() time.Time { return fixed })

	l.Record(context.Background(), Event{
		Operation: OpNodeRegistered,
		Actor:     "node-1",
		ActorType: "agent",
		Resource:  "/nodes/node-1/register",
		RequestID: "req-123",
	})

	if len(repo.events) != 1 {
		t.Fatalf("expected 1 persisted event, got %d", len(repo.events))
	}
	got := repo.events[0]
	if got.Time != fixed || got.Result != ResultSuccess {
		t.Fatalf("unexpected defaults: %+v", got)
	}
	if !strings.Contains(buf.String(), "AUDIT") || !strings.Contains(buf.String(), OpNodeRegistered) {
		t.Fatalf("unexpected log output: %q", buf.String())
	}
}

func TestLoggerRecordHandlesRepoErrorAndNilRepo(t *testing.T) {
	var buf bytes.Buffer
	std := log.New(&buf, "", 0)

	// Best-effort persistence: repo error does not panic and still logs.
	l := NewLogger(std, &fakeAuditRepo{err: errors.New("db down")})
	l.Record(context.Background(), Event{Operation: OpAuthenticationFailed})
	if !strings.Contains(buf.String(), "db down") {
		t.Fatalf("expected persistence error to be logged, got %q", buf.String())
	}

	// Nil repo disables persistence cleanly.
	buf.Reset()
	lNil := NewLogger(std, nil)
	lNil.Record(context.Background(), Event{Operation: OpCredentialRevoked})
	if !strings.Contains(buf.String(), OpCredentialRevoked) {
		t.Fatalf("expected audit line with nil repo, got %q", buf.String())
	}
}

func TestLoggerRemoteWebhook(t *testing.T) {
	received := make(chan Event, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var ev Event
		if err := json.NewDecoder(r.Body).Decode(&ev); err == nil {
			received <- ev
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	l := NewLogger(log.New(&bytes.Buffer{}, "", 0), nil)
	l.SetWebhook(srv.URL)
	l.Record(context.Background(), Event{
		Operation: OpCredentialRotated,
		Actor:     "node-1",
		ActorType: "agent",
	})

	select {
	case ev := <-received:
		if ev.Operation != OpCredentialRotated || ev.Actor != "node-1" {
			t.Fatalf("unexpected shipped event: %+v", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for remote audit webhook event")
	}
}
