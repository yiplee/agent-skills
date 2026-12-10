package webhook

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
)

// Result is the outcome of one webhook POST.
type Result struct {
	Name   string
	Status int
	Err    error
}

var postClient = &http.Client{
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// HeaderMap resolves static headers and the auth token.
// Token values are read from the environment when TokenEnv is set.
func (e Endpoint) HeaderMap(getenv func(string) string) (map[string]string, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	headers := make(map[string]string, len(e.Headers)+1)
	for _, h := range e.Headers {
		value, err := expandEnv(h.Value, getenv)
		if err != nil {
			return nil, err
		}
		if !validHeaderText(h.Name) || !validHeaderText(value) {
			return nil, fmt.Errorf("header %s contains a newline", h.Name)
		}
		headers[http.CanonicalHeaderKey(h.Name)] = value
	}
	name, value, ok, err := e.authHeader(getenv)
	if err != nil {
		return nil, err
	}
	if ok {
		if !validHeaderText(value) {
			return nil, fmt.Errorf("token for %s contains a newline", e.Name)
		}
		headers[http.CanonicalHeaderKey(name)] = value
	}
	return headers, nil
}

// Validate resolves every endpoint's headers so missing tokens fail at startup.
func Validate(endpoints []Endpoint) error {
	for _, ep := range endpoints {
		if _, err := ep.HeaderMap(os.Getenv); err != nil {
			return fmt.Errorf("webhook %s: %w", ep.Name, err)
		}
	}
	return nil
}

// Deliver POSTs payload to each endpoint. One failure does not stop the others.
func Deliver(ctx context.Context, endpoints []Endpoint, payload Payload) []Result {
	body, err := json.Marshal(payload)
	if err != nil {
		results := make([]Result, len(endpoints))
		for i, ep := range endpoints {
			results[i] = Result{Name: ep.Name, Err: err}
		}
		return results
	}
	results := make([]Result, len(endpoints))
	for i, ep := range endpoints {
		results[i] = deliverOne(ctx, ep, payload.Commit, body)
	}
	return results
}

// FormatResults is a one-line TUI status for a delivery batch.
func FormatResults(results []Result) (string, bool) {
	if len(results) == 0 {
		return "", false
	}
	parts := make([]string, 0, len(results))
	failed := false
	for _, r := range results {
		if r.Err != nil {
			failed = true
		}
		if r.Status != 0 {
			parts = append(parts, fmt.Sprintf("%s %d", r.Name, r.Status))
			continue
		}
		if r.Err != nil {
			parts = append(parts, r.Name+" failed")
		}
	}
	return "webhook: " + strings.Join(parts, ", "), failed
}

func deliverOne(ctx context.Context, ep Endpoint, commit string, body []byte) Result {
	res := Result{Name: ep.Name}
	headers, err := ep.HeaderMap(os.Getenv)
	if err != nil {
		res.Err = err
		return res
	}
	timeout := ep.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, ep.URL, bytes.NewReader(body))
	if err != nil {
		res.Err = err
		return res
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "factory-cli")
	req.Header.Set("X-Factory-Event", EventBoardChanged)
	if commit != "" {
		req.Header.Set("X-Factory-Commit", commit)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := postClient.Do(req)
	if err != nil {
		res.Err = fmt.Errorf("POST %s: %w", safeURL(ep.URL), err)
		return res
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	res.Status = resp.StatusCode
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.Join(strings.Fields(string(respBody)), " ")
		if len([]rune(msg)) > 120 {
			msg = string([]rune(msg)[:120])
		}
		if msg == "" {
			res.Err = fmt.Errorf("POST %s: status %d", safeURL(ep.URL), resp.StatusCode)
		} else {
			res.Err = fmt.Errorf("POST %s: status %d: %s", safeURL(ep.URL), resp.StatusCode, msg)
		}
	}
	return res
}

func (e Endpoint) authHeader(getenv func(string) string) (name, value string, ok bool, err error) {
	secret := e.Token
	if e.TokenEnv != "" {
		secret = getenv(e.TokenEnv)
		if secret == "" {
			return "", "", false, fmt.Errorf("environment variable %s is unset", e.TokenEnv)
		}
	}
	if secret == "" {
		return "", "", false, nil
	}
	header := strings.TrimSpace(e.TokenHeader)
	if header == "" || strings.EqualFold(header, "Authorization") {
		if !strings.HasPrefix(strings.ToLower(secret), "bearer ") {
			secret = "Bearer " + secret
		}
		return "Authorization", secret, true, nil
	}
	return header, secret, true, nil
}

func safeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "webhook"
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}
