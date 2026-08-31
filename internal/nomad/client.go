// Package nomad is a minimal HTTP client for the Nomad API endpoints that
// nomad-dispatcher needs: reading a job (to verify it is parameterized) and
// dispatching it. It implements the timeout and transient-retry behaviour
// described in specs/nomad-connection/spec.md without pulling in the full Nomad
// SDK.
package nomad

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Params configures a Client.
type Params struct {
	Address       string
	Namespace     string
	Region        string
	Token         string
	CACert        string
	ClientCert    string
	ClientKey     string
	TLSSkipVerify bool
	Timeout       time.Duration
	RetryMax      int
	RetryCap      time.Duration
}

// Client talks to a single Nomad API endpoint.
type Client struct {
	http      *http.Client
	base      string
	namespace string
	region    string
	token     string
	timeout   time.Duration
	retryMax  int
	retryCap  time.Duration
}

// New builds a Client, loading any TLS material referenced by Params.
func New(p Params) (*Client, error) {
	if p.Address == "" {
		p.Address = "http://127.0.0.1:4646"
	}
	u, err := url.Parse(p.Address)
	if err != nil {
		return nil, fmt.Errorf("invalid address %q: %w", p.Address, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("address must be http:// or https://, got %q", p.Address)
	}

	tlsCfg := &tls.Config{InsecureSkipVerify: p.TLSSkipVerify} //nolint:gosec // opt-in via --tls-skip-verify
	if p.CACert != "" {
		pem, err := os.ReadFile(p.CACert)
		if err != nil {
			return nil, fmt.Errorf("ca-cert: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("ca-cert: no certificates found in %s", p.CACert)
		}
		tlsCfg.RootCAs = pool
	}
	if p.ClientCert != "" {
		cert, err := tls.LoadX509KeyPair(p.ClientCert, p.ClientKey)
		if err != nil {
			return nil, fmt.Errorf("client cert/key: %w", err)
		}
		tlsCfg.Certificates = []tls.Certificate{cert}
	}

	transport := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		TLSClientConfig:     tlsCfg,
		MaxIdleConns:        128,
		MaxIdleConnsPerHost: 128,
		IdleConnTimeout:     90 * time.Second,
		ForceAttemptHTTP2:   true,
	}

	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	retryMax := p.RetryMax
	if retryMax < 1 {
		retryMax = 1
	}
	retryCap := p.RetryCap
	if retryCap <= 0 {
		retryCap = 30 * time.Second
	}

	return &Client{
		http:      &http.Client{Transport: transport},
		base:      strings.TrimRight(p.Address, "/"),
		namespace: p.Namespace,
		region:    p.Region,
		token:     p.Token,
		timeout:   timeout,
		retryMax:  retryMax,
		retryCap:  retryCap,
	}, nil
}

// APIError is returned for any non-2xx HTTP response.
type APIError struct {
	Op         string
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	b := strings.TrimSpace(e.Body)
	if len(b) > 200 {
		b = b[:200] + "…"
	}
	if b == "" {
		return fmt.Sprintf("%s: unexpected response code %d", e.Op, e.StatusCode)
	}
	return fmt.Sprintf("%s: unexpected response code %d: %s", e.Op, e.StatusCode, b)
}

// DispatchRequest carries the inputs for a single dispatch.
type DispatchRequest struct {
	Meta             map[string]string
	Payload          []byte
	IdempotencyToken string
}

// DispatchResult is the useful part of a successful dispatch response.
type DispatchResult struct {
	DispatchedJobID string
	EvalID          string
}

// JobInfo is the subset of a job read that we care about.
type JobInfo struct {
	ID            string
	Parameterized bool
}

// JobInfo reads GET /v1/job/{id}. Transient failures are retried.
func (c *Client) JobInfo(ctx context.Context, jobID string) (*JobInfo, error) {
	var raw map[string]json.RawMessage
	path := "/v1/job/" + url.PathEscape(jobID)
	_, err := c.withRetry(ctx, func() error {
		raw = nil
		return c.doJSON(ctx, http.MethodGet, path, nil, nil, &raw)
	})
	if err != nil {
		return nil, err
	}
	info := &JobInfo{ID: jobID}
	if v, ok := raw["ID"]; ok {
		_ = json.Unmarshal(v, &info.ID)
	}
	if v, ok := raw["ParameterizedJob"]; ok && len(v) > 0 && string(v) != "null" {
		info.Parameterized = true
	}
	return info, nil
}

// DispatchJob issues POST /v1/job/{id}/dispatch. It returns the number of
// retries performed alongside the result or error.
func (c *Client) DispatchJob(ctx context.Context, jobID string, req DispatchRequest) (*DispatchResult, int, error) {
	body := map[string]any{}
	if len(req.Meta) > 0 {
		body["Meta"] = req.Meta
	}
	if len(req.Payload) > 0 {
		body["Payload"] = base64.StdEncoding.EncodeToString(req.Payload)
	}
	if req.IdempotencyToken != "" {
		body["IdempotencyToken"] = req.IdempotencyToken
	}

	type dispatchResp struct {
		DispatchedJobID string
		EvalID          string
	}
	var raw dispatchResp
	path := "/v1/job/" + url.PathEscape(jobID) + "/dispatch"
	retries, err := c.withRetry(ctx, func() error {
		raw = dispatchResp{}
		return c.doJSON(ctx, http.MethodPost, path, nil, body, &raw)
	})
	if err != nil {
		return nil, retries, err
	}
	return &DispatchResult{DispatchedJobID: raw.DispatchedJobID, EvalID: raw.EvalID}, retries, nil
}

// doJSON performs a single request bounded by the client timeout.
func (c *Client) doJSON(ctx context.Context, method, path string, query url.Values, body, out any) error {
	reqCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	var rdr io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
		rdr = bytes.NewReader(buf)
	}

	q := url.Values{}
	if c.namespace != "" {
		q.Set("namespace", c.namespace)
	}
	if c.region != "" {
		q.Set("region", c.region)
	}
	for k, vs := range query {
		for _, v := range vs {
			q.Add(k, v)
		}
	}
	u := c.base + path
	if enc := q.Encode(); enc != "" {
		u += "?" + enc
	}

	req, err := http.NewRequestWithContext(reqCtx, method, u, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("X-Nomad-Token", c.token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &APIError{Op: method + " " + path, StatusCode: resp.StatusCode, Body: string(data)}
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}

// withRetry runs fn up to retryMax times, backing off between attempts for
// transient failures only. It returns the number of retries actually performed.
func (c *Client) withRetry(ctx context.Context, fn func() error) (int, error) {
	var lastErr error
	for attempt := 0; attempt < c.retryMax; attempt++ {
		if attempt > 0 {
			t := time.NewTimer(backoff(attempt, c.retryCap))
			select {
			case <-ctx.Done():
				t.Stop()
				return attempt, ctx.Err()
			case <-t.C:
			}
		}
		lastErr = fn()
		if lastErr == nil {
			return attempt, nil
		}
		if ctx.Err() != nil || !retryable(lastErr) {
			return attempt, lastErr
		}
	}
	return c.retryMax - 1, lastErr
}

func backoff(attempt int, maxDelay time.Duration) time.Duration {
	base := 100 * time.Millisecond
	d := base << (attempt - 1) // attempt >= 1 here
	if d <= 0 || d > maxDelay {
		d = maxDelay
	}
	return time.Duration(rand.Int63n(int64(d) + 1)) // full jitter
}

func retryable(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode == http.StatusTooManyRequests || apiErr.StatusCode >= 500
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true // per-attempt timeout; another attempt may fit the budget
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	return true // unknown transport error: treat as transient
}

// ErrorClass maps an error to one of the failure classes used in run
// statistics: "timeout", "4xx", "5xx", "connection", "cancelled", "other".
func ErrorClass(err error) string {
	if err == nil {
		return ""
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		switch {
		case apiErr.StatusCode == http.StatusTooManyRequests, apiErr.StatusCode >= 500:
			return "5xx"
		case apiErr.StatusCode >= 400:
			return "4xx"
		default:
			return "other"
		}
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "timeout"
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return "connection"
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return "connection"
	}
	return "other"
}
