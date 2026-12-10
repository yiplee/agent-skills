package model

import (
	"fmt"
	"sort"
	"strings"
)

const (
	ChangeCreated = "created"
	ChangeMoved   = "moved"
	ChangeUpdated = "updated"
	ChangeRemoved = "removed"
)

// BoardChange is one task mutation between two board snapshots.
type BoardChange struct {
	Action  string `json:"action"`
	ID      string `json:"id"`
	Title   string `json:"title,omitempty"`
	Slug    string `json:"slug,omitempty"`
	From    string `json:"from,omitempty"`
	To      string `json:"to,omitempty"`
	Folder  string `json:"folder,omitempty"`
	Round   int    `json:"round,omitempty"`
	Turn    string `json:"turn,omitempty"`
	Branch  string `json:"branch,omitempty"`
	Link    string `json:"link,omitempty"`
	Excerpt string `json:"excerpt,omitempty"`
}

// Summary is the short toast line used by the TUI and notify output.
func (c BoardChange) Summary() string {
	switch c.Action {
	case ChangeCreated:
		return fmt.Sprintf("+%s %s", c.ID, c.Folder)
	case ChangeRemoved:
		return fmt.Sprintf("-%s %s", c.ID, c.Folder)
	case ChangeMoved:
		return fmt.Sprintf("%s %s → %s", c.ID, c.From, c.To)
	default:
		return fmt.Sprintf("%s updated", c.ID)
	}
}

// MessageLine is one human-readable bullet for webhook consumers.
func (c BoardChange) MessageLine() string {
	name := c.ID
	if c.Title != "" && !strings.EqualFold(c.Title, c.ID) {
		name = c.ID + " " + c.Title
	}
	switch c.Action {
	case ChangeCreated:
		return name + " added in " + c.Folder
	case ChangeRemoved:
		return name + " removed from " + c.Folder
	case ChangeMoved:
		return fmt.Sprintf("%s moved %s → %s", name, c.From, c.To)
	default:
		if c.Folder != "" {
			return name + " updated in " + c.Folder
		}
		return name + " updated"
	}
}

// SummarizeChanges returns toast lines in the same order as changes.
func SummarizeChanges(changes []BoardChange) []string {
	if len(changes) == 0 {
		return nil
	}
	out := make([]string, len(changes))
	for i, c := range changes {
		out[i] = c.Summary()
	}
	return out
}

// BoardChanges returns task creates, moves, content updates, and removals.
// Identical commit SHAs produce no changes. A new commit that leaves task
// content and folders unchanged also produces no changes.
func BoardChanges(prev, next *Board) []BoardChange {
	if prev == nil || next == nil || prev.CommitSHA == next.CommitSHA {
		return nil
	}

	prevMap := make(map[string]Item, len(prev.Items))
	for _, it := range prev.Items {
		prevMap[itemKey(it)] = it
	}
	nextMap := make(map[string]Item, len(next.Items))
	for _, it := range next.Items {
		nextMap[itemKey(it)] = it
	}

	var changes []BoardChange
	for k, nxt := range nextMap {
		prv, ok := prevMap[k]
		if !ok {
			changes = append(changes, changeFrom(ChangeCreated, nxt, "", ""))
			continue
		}
		if prv.Folder != nxt.Folder {
			changes = append(changes, changeFrom(ChangeMoved, nxt, prv.Folder, nxt.Folder))
			continue
		}
		if !sameItemContent(prv, nxt) {
			changes = append(changes, changeFrom(ChangeUpdated, nxt, "", ""))
		}
	}
	for k, prv := range prevMap {
		if _, ok := nextMap[k]; !ok {
			changes = append(changes, changeFrom(ChangeRemoved, prv, "", ""))
		}
	}
	sort.Slice(changes, func(i, j int) bool {
		return changes[i].Summary() < changes[j].Summary()
	})
	return changes
}

func itemKey(it Item) string {
	if it.Label != "" && it.Label != "new" {
		return it.Label + ":" + it.Slug
	}
	return it.Name
}

func displayName(it Item) string {
	if it.Label != "" && it.Label != "new" {
		return it.Label
	}
	return it.Slug
}

func changeFrom(action string, it Item, from, to string) BoardChange {
	folder := it.Folder
	if action == ChangeMoved {
		folder = to
	}
	return BoardChange{
		Action:  action,
		ID:      displayName(it),
		Title:   it.Title,
		Slug:    it.Slug,
		From:    from,
		To:      to,
		Folder:  folder,
		Round:   it.Round,
		Turn:    string(it.Turn),
		Branch:  it.Branch,
		Link:    it.Link,
		Excerpt: itemExcerpt(it),
	}
}

func sameItemContent(a, b Item) bool {
	if a.Title != b.Title || a.Round != b.Round || a.RawRound != b.RawRound ||
		a.Branch != b.Branch || a.Source != b.Source {
		return false
	}
	if len(a.Problems) != len(b.Problems) || len(a.Sections) != len(b.Sections) {
		return false
	}
	for i := range a.Problems {
		if a.Problems[i] != b.Problems[i] {
			return false
		}
	}
	for i := range a.Sections {
		if a.Sections[i] != b.Sections[i] {
			return false
		}
	}
	return true
}

func itemExcerpt(it Item) string {
	if len(it.Sections) == 0 {
		return ""
	}
	text := strings.Join(strings.Fields(SanitizeText(it.Sections[len(it.Sections)-1].Body)), " ")
	return truncateRunes(text, 160)
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return string(r[:n])
	}
	return string(r[:n-1]) + "…"
}
