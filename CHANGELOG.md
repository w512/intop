# Changelog

## v0.3.0 — 2026-12-07

- Errors tab: failed and timed-out operations grouped by error text, with counts, integrations, affected connections and the latest occurrence. Errors recorded only on messages are read from them.
- Find in operation details: `/`, then `n` / `N`, with highlighted matches.
- Copy: `y` copies the operation or connection ID, `Y` the operation as masked JSON; `O` opens the operation in the Nango dashboard (`INTOP_DASHBOARD_URL` for self-hosted).
- Help screen on `?`.
- The operation summary shows the error text once the Errors tab has read it.
- Error text includes the HTTP status and code from the error payload, so a 404 and a 500 from the same action are told apart.
- Privacy: the client IP in request headers (`X-Forwarded-For` and similar) and person names and emails inside JSON kept as text (such as an action's `truncated_response`) are hidden until `u`.
- Retry lines are shown only for calls that were actually retried.
- Errors that carry only a type and a payload message, as failed syncs do, show that text instead of "—".
- Demo: auth and sync failures keep the error only on a message, as Nango does.

## v0.2.0 — 2026-12-07

First public release (preview).

- Nango Cloud through the Management MCP with an Environment API key; key scope check and a warning when the key allows more than needed.
- Operations: live list, errors-only mode, filters by state, type, period, integration and connection, loading of older pages.
- Operation details: messages, HTTP requests and responses, retries, and the error from a message when the operation itself has none.
- Connections: broken ones first, jump to their operations and to the operation that recorded the error.
- Secret masking; end-user names, emails and organizations hidden until `u`.
- Demo mode with fictional data.

Checked against real data only for connection-creation operations so far.
