# factory-cli

Go CLI and interactive TUI for inspecting a repository's `factory_board` branch without touching or switching the active git working tree. Configured webhooks receive a POST when a task moves or its content changes.

## Features

1. **Automatic factory branch discovery**
   - Scans remote and local refs for `.factory/factory.toml` via `git for-each-ref` and `git cat-file --batch-check`.
   - Prioritizes `<remote>/factory_board` (default `origin/factory_board`), falling back to local `factory_board` or any branch containing `.factory/factory.toml`.
   - Reads board config, item Markdown files, and move history directly from git objects (`git ls-tree`, `git cat-file --batch`, `git log`).
2. **Task status & full detail inspection**
   - Aligns parsing, numbering, turn detection (`you` / `agent`), waiting age, stage trail, average stay, and terminal control-character sanitization with `../factory/scripts/board.py`.
   - Detects active `build` and `review` locks under `<ROOT>/<OWNER>/<REPO>/` (within the 10-minute lease) and displays per-item running indicators (`[● building]` / `[● reviewing]`) in list, detail, and CLI outputs.
   - Interactive TUI with stage tabs, gate highlights (`[!]`), `mine` filter, `stop/` toggle, live search (`/`), and full thread viewer with review verdict / `[P0]`–`[P3]` highlighting.
   - Non-interactive `status`, `show <ID>`, and `branches` commands (with `--json`).
3. **Webhook notifications**
   - Configure one or more webhooks per repository in `~/.config/factory-cli/config.toml` (`--config` overrides the path), including a Grok bot channel URL.
   - When a refresh sees a task move or content change, POST every webhook configured for that repository. The header shows `webhook <name> delivered` or `webhook <name> failed: <message>`.
4. **Automatic branch refresh & safe local fast-forward**
   - Background `git fetch <remote> <branch>` on a configurable interval (default `30s`) with commit-SHA change detection, cursor preservation across folder moves, and offline fallback warnings.
   - When a matching local factory branch exists and is strictly behind remote:
     - Not checked out in any worktree: atomically fast-forwards `refs/heads/<branch>` via `git update-ref`.
     - Checked out in a clean worktree: runs `git merge --ff-only` in that worktree.
     - Dirty, busy, ahead, or diverged local branches are never modified and show a status notice (pass `--no-pull` to disable auto fast-forward).

## Build & Install

```bash
cd factory-cli
go install ./cmd/factory-cli
```

Or build a standalone binary:

```bash
cd factory-cli
go build -o factory-cli ./cmd/factory-cli
```

## Usage

```bash
# Launch interactive TUI (auto-discovers factory branch and refreshes every 30s)
factory-cli

# Track a specific repo, branch, or custom refresh interval
factory-cli -C /path/to/repo -i 15s
factory-cli -b custom_board --no-fetch

# Non-interactive status and item detail
factory-cli status
factory-cli status --mine --stage review
factory-cli status --json
factory-cli show FT16
factory-cli branches

# Use a config other than ~/.config/factory-cli/config.toml
factory-cli --config ./factory-cli.toml
```

## TUI Keybindings

| Key | Action |
| --- | --- |
| `j` / `k` / `↑` / `↓` | Move cursor or scroll detail |
| `h` / `l` / `Tab` / `1`-`6` | Switch stage tab |
| `Enter` | Open selected item detail |
| `n` / `p` | Jump to next / previous section in detail |
| `/` | Search by ID, title, slug, or branch |
| `m` | Toggle filter for items waiting on you |
| `s` | Toggle `stop/` stage visibility |
| `b` | Cycle discovered factory branch candidates |
| `r` | Fetch and refresh immediately |
| `?` | Toggle help |
| `Esc` / `Backspace` / `q` | Back / quit |

## Webhooks

Webhooks are optional and run inside the interactive board. On each refresh that contains task changes, factory-cli POSTs every webhook whose `repo` matches the current `owner/name`. The header keeps one line per webhook: `webhook grok delivered`, or `webhook grok failed: <message>`.

A task change is a move between folders (`new` → `review`) or a content update (title, round, branch, source, problems, or section text). Lock indicators and an unchanged commit do not send a webhook.

### Config

`--config` selects the file. The default is `~/.config/factory-cli/config.toml`. A missing default file leaves webhooks off. An explicit `--config` path must exist. Each webhook names one repository, and one repository can have several webhooks.

```toml
[[webhook]]
repo = "coinpost/agent-skills"
name = "grok"
url = "https://agent.example/factory-bot/v1/channels/factory/board"
token_header = "X-Agent-Alias-Token"
token = "${GROK_ALIAS_TOKEN}"
timeout = "10s"

[[webhook]]
repo = "coinpost/agent-skills"
name = "local"
url = "http://127.0.0.1:3000/factory-bot/v1/channels/factory/board"
token = "Bearer ${GROK_WEBHOOK_TOKEN}"
headers = ["X-Trace: ${TRACE_ID}"]
```

`repo` is `owner/name`, matched to the GitHub remote of the repository you opened. `token` is sent as written, or expanded when it contains `${ENV_NAME}`. `token = "${GROK_WEBHOOK_TOKEN}"` and `token = "Bearer ${GROK_WEBHOOK_TOKEN}"` are both expanded when the webhook is sent. A missing variable or HTTP error is shown as `failed:` for that webhook, and the other matching webhooks are still called. When `token_header` is omitted or `Authorization`, a value that does not already start with `Bearer ` is sent as `Authorization: Bearer <token>`. Any other header name, such as `X-Agent-Alias-Token`, receives the expanded token as-is. Header values may also reference `${ENV_NAME}`.

### Payload

Each POST is `application/json` with `User-Agent: factory-cli`, `X-Factory-Event: factory.board.changed`, and `X-Factory-Commit` set to the new commit. Redirects are not followed. A `2xx` response, including `202`, counts as delivered. One request carries every change since the previous snapshot.

```json
{
  "event": "factory.board.changed",
  "repo": "acme/demo",
  "ref": "origin/factory_board",
  "commit": "bbb2222",
  "message": "Factory board acme/demo changed on origin/factory_board (bbb2222).\n- FT16 Search box moved review → ready",
  "changes": [
    {
      "action": "moved",
      "id": "FT16",
      "title": "Search box",
      "from": "review",
      "to": "ready",
      "folder": "ready"
    }
  ]
}
```

`action` is `created`, `moved`, `updated`, or `removed`. A Grok channel can accept this body with a non-strict schema that requires `message`, then pass `message` to `send()`:

```ts
POST("/board", {
  bodySchema: z.object({ message: z.string() }).passthrough(),
  handler: async (_request, { send, waitUntil, body }) => {
    waitUntil(send(body.message));
    return new Response(null, { status: 202 });
  },
});
```

Hosted Grok routes still need the alias token. Call the stable alias URL with `X-Agent-Alias-Token`.
