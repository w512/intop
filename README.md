# intop

A read-only terminal viewer for Nango logs and connections: a live list of operations, errors grouped by cause, operation details with search, and broken connections, without leaving the terminal for the web dashboard.

> Unofficial tool. Not affiliated with, endorsed by or supported by Nango; "Nango" is the name of the service it works with.

![intop demo](docs/demo.gif)

## Install

Prebuilt binaries for macOS, Linux and Windows are on the [Releases](https://github.com/w512/intop/releases) page. Or with Go 1.27+:

```bash
go install github.com/w512/intop/cmd/intop@latest
```

Try it without an account:

```bash
intop --demo
```

## Nango Cloud

You need an Environment API key (**Environment Settings → API Keys**) with these scopes:

| Scope | Purpose |
| --- | --- |
| `environment:logs:read` | operations and their messages — required |
| `environment:connections:list` | the Connections tab — optional |

No other permissions are needed. If the key allows more (for example `syncs_trigger` or `tools_call`), intop shows a warning. It only ever calls `logs_list_operations`, `logs_get_operation` and `connections_list`.

```bash
export INTOP_API_KEY=...        # or put it in .env in the current directory, see .env.example
intop
```

Without the variable, intop asks for the key in the terminal with hidden input. The key is never shown on screen or in errors. A key belongs to one environment; intop takes the environment name from the first operation it receives.

| Variable | Default | Purpose |
| --- | --- | --- |
| `INTOP_API_KEY` | — | Environment API key |
| `INTOP_MCP_URL` | `https://mcp.nango.dev/mcp` | Management MCP endpoint |
| `INTOP_DASHBOARD_URL` | `https://app.nango.dev` | dashboard opened by `O`, for self-hosted Nango |

## Demo

```bash
intop --demo
```

The demo is fully local: no account, key or network. Operations go through `waiting → running → final state` in real time, and new ones arrive every few seconds. All names, connections, tokens and URLs are fictional.

| Flag | Default | What it does |
| --- | --- | --- |
| `--demo` | — | local fictional data |
| `--interval` | `5s` | auto-refresh interval, at least `2s` |
| `--page-size` | `100` | operations per request, 1–500 |
| `--seed` | clock | the same seed gives the same history |
| `--flaky` | off | every fifth request fails, to show how stale data is handled |
| `--env-file` | `.env` | file with `INTOP_*` variables; a missing file is fine |

## Keys

Press `?` in intop for the keys of the current screen. `tab` and `shift+tab` move between the Operations, Errors and Connections tabs.

**Operations**

| Key | Action |
| --- | --- |
| `↑` `↓` / `j` `k`, `pgup` `pgdn`, `g` `G` | navigate |
| `enter` | messages of the selected operation |
| `e` | errors only (`failed`, `timeout`) |
| `s` | cycle states |
| `t` | cycle operation types |
| `p` | period: 15m, 1h, 24h, 7d |
| `/` | filter: `github`, `int:github,slack conn:acme-prod` |
| `c` | clear filters |
| `r` | refresh now |
| `a` | toggle auto-refresh |
| `+` `-` | refresh interval |
| `n` | load older operations (also automatic at the end of the list) |
| `y` / `Y` | copy the operation ID / the operation as JSON |
| `O` | open the operation in the Nango dashboard |
| `u` | show or hide end-user names and emails |
| `?` | help |
| `q` | quit |

**Errors** (`tab`): failed and timed-out operations grouped by error text, most frequent first. IDs, UUIDs and long numbers are ignored when grouping, so the same error from different runs lands in one row; short numbers such as HTTP status codes are kept.

| Key | Action |
| --- | --- |
| `enter` | operations in this group |
| `o` | details of the newest operation in the group |
| `y` | copy the error text |
| `O` | open the newest operation in the Nango dashboard |
| `p`, `/`, `c` | period and integration/connection filters, shared with Operations |

**Connections** (`tab`): connections with active errors come first.

| Key | Action |
| --- | --- |
| `enter` | operations of this connection (errors only if it is broken) |
| `o` | the operation that recorded the connection's error |
| `e` | only connections with errors |
| `/` | search by connection ID, end user or integration |
| `y` | copy the connection ID |
| `u` | show or hide the end user's name, email and organization |
| `n` | load more |

**Operation details:** scroll with `↑` `↓` `pgup` `pgdn`; `/` finds text in the operation and its messages, `n` `N` move between matches, `esc` clears the search and then goes back. `h` shows headers (secrets stay masked), `y` `Y` copy the ID or the operation with its messages as JSON, `O` opens it in the dashboard, `r` refreshes. While an operation is still running, its details refresh on their own.

## What the interface shows

- **Data freshness.** The header shows the time of the last successful refresh. When a refresh fails, the old data stays on screen marked `⚠ stale`, and a line under the header gives the reason and the time of the next try. After failures the interval doubles up to one minute, to respect rate limits. Only the visible tab is polled.
- **Operation errors.** Nango often records the error on a message rather than on the operation. In that case the details show the error from the newest such message, and the Errors tab reads the messages of failed operations, two requests at a time, to group them. A finished operation is read once.
- **Copying** uses the system clipboard, or the terminal (OSC 52) when there is none, for example over SSH. Copied JSON is masked like the screen, and personal data stays hidden unless shown with `u`.
- **Personal data.** End-user names, emails and organizations, and the same fields in `meta` and connection tags, stay hidden until you press `u`. IDs remain visible.
- **Missing fields** are shown as `—`, never guessed.
- **Masking.** `Authorization` headers, cookies, API keys, and tokens in URLs, request bodies and message text are replaced with `••••••`. Masking cannot be turned off.
- **`tool`, `function` and `agent_session` types** are not accepted by the Management MCP filter, so intop filters them locally. The interface says so: pages are incomplete and the counter only counts loaded operations.
- **Unknown fields** of an operation are listed under "Other fields" in the details, so new API fields show up without a client update.

## Layout

```text
cmd/intop/         entry point, flags
internal/logs/     operations and messages model, defensive parsing of MCP responses, deduplicating store
internal/source/   data source interface (a query mirrors the logs_list_operations arguments)
internal/live/     Nango Cloud through the Management MCP (official go-sdk), key scope check
internal/demo/     demo source: builds MCP-shaped JSON and reads it with the same parser
internal/redact/   secret masking and personal data hiding
internal/config/   .env loading
internal/ui/       interface built with Bubble Tea v2, Bubbles v2, Lip Gloss v2
```

The demo source builds responses as the JSON of `logs_list_operations`, `logs_get_operation` and `connections_list`, so the demo and live mode differ only in the source. The live source is tested against a fake MCP server (`internal/live/live_test.go`) and was checked by hand on Nango Cloud.

## Development

```bash
go run ./cmd/intop --demo
go test ./...          # parsing, store, masking, demo, MCP client, interface scenarios
go test -race ./...
vhs demo.tape          # re-record docs/demo.gif (needs vhs and a built ./intop)
```

`.env` is in `.gitignore`; the template is `.env.example`.

Releases: pushing a `vX.Y.Z` tag makes GitHub Actions build binaries with goreleaser (`.goreleaser.yaml`) and publish them to Releases.

## License

[MIT](LICENSE)
