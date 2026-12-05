---
name: api-toolhub
description: Use the Gateway Central Tool Hub (/mcp) with 2-stage progressive discovery (hub_search -> hub_describe -> hub_call).
---

# Tool Hub Progressive Discovery

1. Call `hub_search` with a keyword or manual name to find available endpoints without bloating context.
2. Call `hub_describe` for the chosen `tool_name` to inspect path/query/body parameters.
3. Call `hub_call` with `tool_name` and `args`. Mutating HTTP methods (`POST`, `PUT`, `PATCH`, `DELETE`) wait for operator HITL approval.
