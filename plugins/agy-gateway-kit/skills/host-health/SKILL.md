---
name: host-health
description: Check AGY CLI version, configured MCP servers, installed plugins, and local LLM availability on the host.
---

# Host Health Checklist

1. Run `agy --version`, `agy mcp list`, and `agy plugin list`.
2. Verify whether `ai-memory` or `agy-toolhub` is registered and reachable.
3. Report missing components concisely without exposing tokens or private network details.
