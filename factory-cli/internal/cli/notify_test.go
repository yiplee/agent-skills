package cli

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"factory-cli/internal/model"
	"factory-cli/internal/webhook"
)

func TestRunNotifyPostsChangesOnce(t *testing.T) {
	var mu sync.Mutex
	var posts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		posts++
		mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	cfg := model.DefaultConfig()
	n := 1
	base := []model.Item{{
		Number: &n, Slug: "alpha", Folder: model.FolderNew, Name: "FT1-alpha.md", Label: "FT1", Title: "Alpha",
		Sections: []model.Section{{Who: "alex", Body: "start"}},
	}}
	moved := []model.Item{{
		Number: &n, Slug: "alpha", Folder: model.FolderReview, Name: "FT1-alpha.md", Label: "FT1", Title: "Alpha",
		Sections: []model.Section{{Who: "alex", Body: "start"}},
	}}
	b1 := model.BuildBoard("demo", "", "acme/demo", "refs/remotes/origin/factory_board", "origin/factory_board", "aaa1111", cfg, time.UTC, base, now)
	b2 := model.BuildBoard("demo", "", "acme/demo", "refs/remotes/origin/factory_board", "origin/factory_board", "bbb2222", cfg, time.UTC, moved, now)

	var loads int
	load := func(context.Context) (*model.Board, error) {
		loads++
		if loads == 1 {
			return b1, nil
		}
		return b2, nil
	}
	ep, err := webhook.EndpointFromURL(srv.URL)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			n := posts
			mu.Unlock()
			if n >= 1 {
				time.Sleep(40 * time.Millisecond)
				cancel()
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		cancel()
	}()

	var stdout, stderr strings.Builder
	err = RunNotify(ctx, 15*time.Millisecond, []webhook.Endpoint{ep}, load, &stdout, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	got := posts
	mu.Unlock()
	if got != 1 {
		t.Fatalf("posts=%d, want 1\nstdout:\n%s\nstderr:\n%s", got, stdout.String(), stderr.String())
	}
	out := stdout.String()
	if !strings.Contains(out, "watching origin/factory_board @ aaa1111") {
		t.Fatalf("stdout missing baseline: %s", out)
	}
	if !strings.Contains(out, "FT1 new → review") {
		t.Fatalf("stdout missing move: %s", out)
	}
	if !strings.Contains(out, "webhook "+ep.Name+": 202") {
		t.Fatalf("stdout missing delivery: %s", out)
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr: %s", stderr.String())
	}
}

func TestRunNotifyRequiresWebhook(t *testing.T) {
	err := RunNotify(context.Background(), time.Second, nil, func(context.Context) (*model.Board, error) {
		return nil, nil
	}, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "no webhooks") {
		t.Fatalf("err=%v", err)
	}
}
