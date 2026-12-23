# API

A running panel serves its OpenAPI 3.1 document at `/api/v1/openapi.json`
([source](../../internal/httpapi/openapi.json)). A test fails if a route and the
document disagree.

Agents use `/api/v1/agent/connect`, a WebSocket described in the
[agent documentation](../architecture/agent.md) and not in OpenAPI.

AI applications use [MCP](../mcp/README.md) at `/mcp`.

The API is used by the web interface through a session cookie. API keys do not exist
yet, and the API may change without notice before version 1.0.
