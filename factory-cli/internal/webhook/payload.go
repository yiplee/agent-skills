package webhook

import (
	"fmt"
	"strings"
	"time"

	"factory-cli/internal/model"
)

const EventBoardChanged = "factory.board.changed"

// Payload is the JSON body posted to every configured webhook.
// Message is the text a Grok bot channel can pass to send().
type Payload struct {
	Event   string              `json:"event"`
	Repo    string              `json:"repo"`
	Ref     string              `json:"ref"`
	Commit  string              `json:"commit"`
	URL     string              `json:"url,omitempty"`
	At      string              `json:"at"`
	Message string              `json:"message"`
	Changes []model.BoardChange `json:"changes"`
}

// NewPayload builds one notification for the changes on board.
func NewPayload(board *model.Board, changes []model.BoardChange, at time.Time) Payload {
	repo := ""
	ref := ""
	sha := ""
	gh := ""
	if board != nil {
		repo = board.GitHubSlug
		if repo == "" {
			repo = board.RepoName
		}
		ref = board.ShortRef
		sha = board.CommitSHA
		gh = board.GitHubURL
	}
	if at.IsZero() {
		at = time.Now()
	}
	return Payload{
		Event:   EventBoardChanged,
		Repo:    repo,
		Ref:     ref,
		Commit:  sha,
		URL:     gh,
		At:      at.UTC().Format(time.RFC3339),
		Message: formatMessage(repo, ref, sha, changes),
		Changes: changes,
	}
}

func formatMessage(repo, ref, sha string, changes []model.BoardChange) string {
	short := sha
	if len(short) > 7 {
		short = short[:7]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Factory board %s changed on %s (%s).", repo, ref, short)
	for _, c := range changes {
		b.WriteString("\n- ")
		b.WriteString(c.MessageLine())
	}
	return b.String()
}
