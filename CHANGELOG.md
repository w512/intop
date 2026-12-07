# Changelog

## v0.2.0 — 2026-12-07

First public release (preview).

- Nango Cloud through the Management MCP with an Environment API key; key scope check and a warning when the key allows more than needed.
- Operations: live list, errors-only mode, filters by state, type, period, integration and connection, loading of older pages.
- Operation details: messages, HTTP requests and responses, retries, and the error from a message when the operation itself has none.
- Connections: broken ones first, jump to their operations and to the operation that recorded the error.
- Secret masking; end-user names, emails and organizations hidden until `u`.
- Demo mode with fictional data.

Checked against real data only for connection-creation operations so far.
