package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"factory-cli/internal/model"
	"factory-cli/internal/webhook"
)

// RunNotify polls load until ctx is cancelled. The first successful snapshot
// is a baseline and is not delivered. Later task moves and content updates
// are printed and POSTed to endpoints.
func RunNotify(ctx context.Context, interval time.Duration, endpoints []webhook.Endpoint, load func(context.Context) (*model.Board, error), stdout, stderr io.Writer) error {
	if len(endpoints) == 0 {
		return fmt.Errorf("no webhooks configured (use --webhook or ~/.config/factory-cli/config.toml)")
	}
	if interval <= 0 {
		return fmt.Errorf("notify requires a positive --interval")
	}

	var prev *model.Board
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return nil
		}
		board, err := load(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			fmt.Fprintf(stderr, "load: %v\n", err)
		} else if board != nil {
			if prev == nil {
				prev = board
				fmt.Fprintf(stdout, "watching %s @ %s every %s (%d webhooks)\n", board.ShortRef, shortSHA(board.CommitSHA), interval, len(endpoints))
			} else {
				changes := model.BoardChanges(prev, board)
				if len(changes) > 0 {
					for _, c := range changes {
						fmt.Fprintln(stdout, c.Summary())
					}
					payload := webhook.NewPayload(board, changes, time.Now())
					results := webhook.Deliver(ctx, endpoints, payload)
					if ctx.Err() != nil {
						return nil
					}
					for _, r := range results {
						if r.Err != nil {
							fmt.Fprintf(stderr, "webhook %s: %v\n", r.Name, r.Err)
						} else {
							fmt.Fprintf(stdout, "webhook %s: %d\n", r.Name, r.Status)
						}
					}
				}
				prev = board
			}
		}

		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}
