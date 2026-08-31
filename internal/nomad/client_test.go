package nomad

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func testClient(t *testing.T, url string) *Client {
	t.Helper()
	c, err := New(Params{
		Address:  url,
		Timeout:  500 * time.Millisecond,
		RetryMax: 4,
		RetryCap: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestDispatchSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/job/example/dispatch" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		w.Write([]byte(`{"DispatchedJobID":"example/dispatch-123","EvalID":"eval-9"}`))
	}))
	defer srv.Close()

	res, retries, err := testClient(t, srv.URL).DispatchJob(context.Background(), "example", DispatchRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if retries != 0 {
		t.Fatalf("retries = %d, want 0", retries)
	}
	if res.DispatchedJobID != "example/dispatch-123" || res.EvalID != "eval-9" {
		t.Fatalf("unexpected result %+v", res)
	}
}

func TestDispatchRetriesThenSucceeds(t *testing.T) {
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&n, 1) == 1 {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(`{"DispatchedJobID":"example/dispatch-1"}`))
	}))
	defer srv.Close()

	res, retries, err := testClient(t, srv.URL).DispatchJob(context.Background(), "example", DispatchRequest{})
	if err != nil {
		t.Fatalf("expected eventual success, got %v", err)
	}
	if retries != 1 {
		t.Fatalf("retries = %d, want 1", retries)
	}
	if res.DispatchedJobID == "" {
		t.Fatal("expected a dispatched job id")
	}
}

func TestDispatchRetriesExhausted5xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	_, _, err := testClient(t, srv.URL).DispatchJob(context.Background(), "example", DispatchRequest{})
	if err == nil {
		t.Fatal("expected failure after retries exhausted")
	}
	if got := ErrorClass(err); got != "5xx" {
		t.Fatalf("ErrorClass = %q, want 5xx", got)
	}
}

func TestDispatchClientErrorNotRetried(t *testing.T) {
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&n, 1)
		http.Error(w, "bad meta", http.StatusBadRequest)
	}))
	defer srv.Close()

	_, retries, err := testClient(t, srv.URL).DispatchJob(context.Background(), "example", DispatchRequest{})
	if err == nil {
		t.Fatal("expected error for HTTP 400")
	}
	if retries != 0 {
		t.Fatalf("retries = %d, want 0 (4xx must not be retried)", retries)
	}
	if got := ErrorClass(err); got != "4xx" {
		t.Fatalf("ErrorClass = %q, want 4xx", got)
	}
	if atomic.LoadInt32(&n) != 1 {
		t.Fatalf("server hit %d times, want exactly 1", n)
	}
}

func TestJobInfoParameterizedDetection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"ID":"example","ParameterizedJob":{"Payload":"optional"}}`))
	}))
	defer srv.Close()

	info, err := testClient(t, srv.URL).JobInfo(context.Background(), "example")
	if err != nil {
		t.Fatal(err)
	}
	if !info.Parameterized {
		t.Fatal("expected Parameterized = true")
	}
}

func TestJobInfoNotParameterized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"ID":"example","ParameterizedJob":null}`))
	}))
	defer srv.Close()

	info, err := testClient(t, srv.URL).JobInfo(context.Background(), "example")
	if err != nil {
		t.Fatal(err)
	}
	if info.Parameterized {
		t.Fatal("expected Parameterized = false when ParameterizedJob is null")
	}
}

func TestJobInfoNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "job not found", http.StatusNotFound)
	}))
	defer srv.Close()

	_, err := testClient(t, srv.URL).JobInfo(context.Background(), "missing")
	if err == nil {
		t.Fatal("expected error for 404")
	}
	if got := ErrorClass(err); got != "4xx" {
		t.Fatalf("ErrorClass = %q, want 4xx", got)
	}
}

func TestPerRequestTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	c, err := New(Params{Address: srv.URL, Timeout: 40 * time.Millisecond, RetryMax: 2, RetryCap: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = c.DispatchJob(context.Background(), "example", DispatchRequest{})
	if err == nil {
		t.Fatal("expected a timeout error")
	}
	if got := ErrorClass(err); got != "timeout" {
		t.Fatalf("ErrorClass = %q, want timeout", got)
	}
}

func TestDispatchEncodesPayloadAndMeta(t *testing.T) {
	type body struct {
		Meta             map[string]string
		Payload          string
		IdempotencyToken string
	}
	got := make(chan body, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b body
		json.NewDecoder(r.Body).Decode(&b)
		got <- b
		w.Write([]byte(`{"DispatchedJobID":"x"}`))
	}))
	defer srv.Close()

	_, _, err := testClient(t, srv.URL).DispatchJob(context.Background(), "example", DispatchRequest{
		Meta:             map[string]string{"env": "load"},
		Payload:          []byte("hello"),
		IdempotencyToken: "soak-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	b := <-got
	if b.Meta["env"] != "load" {
		t.Fatalf("meta not forwarded: %+v", b.Meta)
	}
	if b.Payload != "aGVsbG8=" { // base64("hello")
		t.Fatalf("payload not base64-encoded: %q", b.Payload)
	}
	if b.IdempotencyToken != "soak-1" {
		t.Fatalf("idempotency token = %q", b.IdempotencyToken)
	}
}
