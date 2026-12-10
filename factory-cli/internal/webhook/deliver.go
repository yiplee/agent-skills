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
// ${ENV} references inside token are expanded here.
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

// StatusLine is the interactive status for one delivery.
// Success is "webhook <name> delivered". Failure is "webhook <name> failed: <msg>".
func StatusLine(r Result) (string, bool) {
	if r.Err != nil {
		msg := strings.Join(strings.Fields(r.Err.Error()), " ")
		return fmt.Sprintf("webhook %s failed: %s", r.Name, msg), true
	}
	return fmt.Sprintf("webhook %s delivered", r.Name), false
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
	if strings.TrimSpace(e.Token) == "" {
		return "", "", false, nil
	}
	secret, err := expandEnv(e.Token, getenv)
	if err != nil {
		return "", "", false, err
	}
	if strings.TrimSpace(secret) == "" {
		return "", "", false, fmt.Errorf("token is empty")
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
