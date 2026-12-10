package webhook

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"factory-cli/internal/model"
)

func TestParseConfigAndHeaders(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	body := `
[[webhook]]
name = "grok"
url = "https://agent.example/factory-bot/v1/channels/factory/board"
token_header = "X-Agent-Alias-Token"
token_env = "GROK_ALIAS_TOKEN"
headers = ["X-Trace: ${TRACE_ID}"]
timeout = "3s"

[[webhook]]
url = "http://127.0.0.1:3000/hook"
token = "plain-token"
`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	eps, err := Load(path, true)
	if err != nil {
		t.Fatal(err)
	}
	eps = DedupeNames(eps)
	if len(eps) != 2 {
		t.Fatalf("got %d endpoints", len(eps))
	}
	if eps[0].Name != "grok" || eps[0].Timeout != 3*time.Second || eps[0].TokenEnv != "GROK_ALIAS_TOKEN" {
		t.Fatalf("grok endpoint: %+v", eps[0])
	}
	if eps[1].Name != "127.0.0.1:3000" {
		t.Fatalf("default name: %q", eps[1].Name)
	}

	getenv := func(k string) string {
		switch k {
		case "GROK_ALIAS_TOKEN":
			return "alias-secret"
		case "TRACE_ID":
			return "trace-1"
		default:
			return ""
		}
	}
	headers, err := eps[0].HeaderMap(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if headers["X-Agent-Alias-Token"] != "alias-secret" {
		t.Fatalf("alias header: %#v", headers)
	}
	if headers["X-Trace"] != "trace-1" {
		t.Fatalf("trace header: %#v", headers)
	}
	auth, err := eps[1].HeaderMap(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if auth["Authorization"] != "Bearer plain-token" {
		t.Fatalf("authorization: %#v", auth)
	}

	if _, err := eps[0].HeaderMap(func(string) string { return "" }); err == nil {
		t.Fatal("expected missing token env error")
	}
	if _, err := Parse([]byte("[[webhook]]\nurl = \"ftp://example.com/hook\"\n")); err == nil {
		t.Fatal("expected invalid scheme error")
	}
}

func TestDeliverPostsGrokPayload(t *testing.T) {
	var gotBody []byte
	var gotHeader http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method %s", r.Method)
		}
		gotHeader = r.Header.Clone()
		buf, _ := io.ReadAll(r.Body)
		gotBody = buf
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	t.Setenv("GROK_ALIAS_TOKEN", "alias-secret")
	ep, err := Parse([]byte(`
[[webhook]]
name = "grok"
url = "` + srv.URL + `"
token_header = "X-Agent-Alias-Token"
token_env = "GROK_ALIAS_TOKEN"
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(ep); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	n := 1
	prevItems := []model.Item{{
		Number: &n, Slug: "alpha", Folder: model.FolderReview, Name: "FT1-alpha.md", Label: "FT1", Title: "Alpha",
		Sections: []model.Section{{Who: "alex", Body: "build alpha"}},
	}}
	nextItems := []model.Item{{
		Number: &n, Slug: "alpha", Folder: model.FolderReady, Name: "FT1-alpha.md", Label: "FT1", Title: "Alpha",
		Sections: []model.Section{{Who: "factory", Kind: "review", Body: "verdict: pass"}},
	}}
	cfg := model.DefaultConfig()
	prev := model.BuildBoard("demo", "https://github.com/acme/demo", "acme/demo", "refs/remotes/origin/factory_board", "origin/factory_board", "aaa1111", cfg, time.UTC, prevItems, now)
	next := model.BuildBoard("demo", "https://github.com/acme/demo", "acme/demo", "refs/remotes/origin/factory_board", "origin/factory_board", "bbb2222", cfg, time.UTC, nextItems, now)
	changes := model.BoardChanges(prev, next)
	payload := NewPayload(next, changes, now)

	results := Deliver(context.Background(), ep, payload)
	if len(results) != 1 || results[0].Err != nil || results[0].Status != http.StatusAccepted {
		t.Fatalf("results: %+v", results)
	}
	note, failed := FormatResults(results)
	if failed || note != "webhook: grok 202" {
		t.Fatalf("note=%q failed=%v", note, failed)
	}
	if gotHeader.Get("X-Agent-Alias-Token") != "alias-secret" {
		t.Fatalf("token header %q", gotHeader.Get("X-Agent-Alias-Token"))
	}
	if gotHeader.Get("Content-Type") != "application/json" {
		t.Fatalf("content-type %q", gotHeader.Get("Content-Type"))
	}
	if gotHeader.Get("X-Factory-Event") != EventBoardChanged {
		t.Fatalf("event header %q", gotHeader.Get("X-Factory-Event"))
	}
	if gotHeader.Get("X-Factory-Commit") != "bbb2222" {
		t.Fatalf("commit header %q", gotHeader.Get("X-Factory-Commit"))
	}

	var decoded Payload
	if err := json.Unmarshal(gotBody, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Event != EventBoardChanged || decoded.Repo != "acme/demo" || decoded.Commit != "bbb2222" {
		t.Fatalf("payload meta: %+v", decoded)
	}
	if !strings.Contains(decoded.Message, "FT1 Alpha moved review → ready") {
		t.Fatalf("message: %s", decoded.Message)
	}
	if len(decoded.Changes) != 1 || decoded.Changes[0].Action != model.ChangeMoved || decoded.Changes[0].Excerpt != "verdict: pass" {
		t.Fatalf("changes: %+v", decoded.Changes)
	}
	if strings.Contains(string(gotBody), "alias-secret") {
		t.Fatal("token leaked into body")
	}
}

func TestDeliverContinuesAfterFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusUnauthorized)
	}))
	defer srv.Close()

	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer okSrv.Close()

	eps := DedupeNames([]Endpoint{
		{Name: "bad", URL: srv.URL, Timeout: time.Second},
		{Name: "ok", URL: okSrv.URL, Timeout: time.Second},
	})
	payload := NewPayload(nil, []model.BoardChange{{Action: model.ChangeUpdated, ID: "FT9", Folder: "new"}}, time.Unix(0, 0).UTC())
	results := Deliver(context.Background(), eps, payload)
	if results[0].Err == nil || results[0].Status != http.StatusUnauthorized {
		t.Fatalf("bad result: %+v", results[0])
	}
	if results[1].Err != nil || results[1].Status != http.StatusNoContent {
		t.Fatalf("ok result: %+v", results[1])
	}
	if _, failed := FormatResults(results); !failed {
		t.Fatal("expected failed summary")
	}
}
