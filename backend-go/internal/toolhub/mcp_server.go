package toolhub

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/memory"
)

const mcpProtocolVersion = "2025-03-26"

type mcpRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// MCPMetaToolDefinitions returns the 3 progressive-discovery meta-tools (also usable by Ollama).
func MCPMetaToolDefinitions() []map[string]any {
	return []map[string]any{
		{
			"name":        "hub_search",
			"description": "Stage 1 discovery: search registered UTCP/REST tools by keyword or manual name without loading full schemas.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":  map[string]any{"type": "string", "description": "Optional search keyword"},
					"manual": map[string]any{"type": "string", "description": "Optional manual name filter"},
					"limit":  map[string]any{"type": "integer", "description": "Max results (default 30)"},
				},
			},
		},
		{
			"name":        "hub_describe",
			"description": "Stage 2 inspection: retrieve full HTTP method, path, query_params, body_schema, and approval policy for a tool.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"tool_name"},
				"properties": map[string]any{
					"tool_name": map[string]any{"type": "string", "description": "Exact tool name from hub_search"},
				},
			},
		},
		{
			"name":        "hub_call",
			"description": "Execute a registered tool with arguments. Mutating methods (POST/PUT/PATCH/DELETE) trigger HITL confirmation.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"tool_name"},
				"properties": map[string]any{
					"tool_name": map[string]any{"type": "string", "description": "Exact tool name"},
					"args":      map[string]any{"type": "object", "description": "Path, query, or JSON body arguments"},
				},
			},
		},
	}
}

// ServeHTTP implements MCP Streamable HTTP (2025-03-26) on /mcp.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodGet:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"detail": "Streamable HTTP SSE GET stream not required; send JSON-RPC requests via POST /mcp",
		})
		return
	case http.MethodPost:
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	var req mcpRPCRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&req); err != nil {
		writeMCPRPCError(w, nil, -32700, "JSON inválido")
		return
	}

	// JSON-RPC notification (no id)
	if len(req.ID) == 0 || string(req.ID) == "null" {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	switch req.Method {
	case "initialize":
		writeMCPRPCResult(w, req.ID, map[string]any{
			"protocolVersion": mcpProtocolVersion,
			"capabilities": map[string]any{
				"tools": map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    "agy-gateway-toolhub",
				"version": "1.2.0",
			},
		})
	case "ping":
		writeMCPRPCResult(w, req.ID, map[string]any{})
	case "tools/list":
		tools := MCPMetaToolDefinitions()
		if h.memStore != nil && (h.extMemActive == nil || !memory.ShouldDefer(h.extMemActive(r.Context()))) {
			tools = append(tools,
				map[string]any{
					"name":        "memory_search",
					"description": "Search zero-setup Gateway SQLite FTS5 memory notes (active when external ai-memory is absent).",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"query":   map[string]any{"type": "string"},
							"project": map[string]any{"type": "string"},
							"limit":   map[string]any{"type": "integer"},
						},
					},
				},
				map[string]any{
					"name":        "memory_save",
					"description": "Save a lightweight memory note in Gateway SQLite FTS5.",
					"inputSchema": map[string]any{
						"type":     "object",
						"required": []string{"title", "content"},
						"properties": map[string]any{
							"title":   map[string]any{"type": "string"},
							"content": map[string]any{"type": "string"},
							"project": map[string]any{"type": "string"},
							"tags":    map[string]any{"type": "string"},
							"pinned":  map[string]any{"type": "boolean"},
						},
					},
				},
			)
		}
		writeMCPRPCResult(w, req.ID, map[string]any{
			"tools": tools,
		})
	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			writeMCPRPCError(w, req.ID, -32602, "parâmetros inválidos em tools/call")
			return
		}
		text, isErr := h.ExecuteMetaTool(r, params.Name, params.Arguments, "mcp")
		writeMCPRPCResult(w, req.ID, map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": text},
			},
			"isError": isErr,
		})
	default:
		writeMCPRPCError(w, req.ID, -32601, fmt.Sprintf("método MCP não suportado: %s", req.Method))
	}
}

// ExecuteMetaTool runs hub_search, hub_describe, or hub_call and returns serialized text + isError.
func (h *Hub) ExecuteMetaTool(r *http.Request, name string, args map[string]any, source string) (string, bool) {
	return h.ExecuteMetaToolContext(r.Context(), name, args, source)
}

// ExecuteMetaToolContext runs hub_search, hub_describe, or hub_call with an explicit context.
func (h *Hub) ExecuteMetaToolContext(ctx context.Context, name string, args map[string]any, source string) (string, bool) {
	if args == nil {
		args = map[string]any{}
	}
	switch strings.TrimSpace(name) {
	case "hub_search":
		q, _ := args["query"].(string)
		manual, _ := args["manual"].(string)
		limit := 30
		if v, ok := args["limit"].(float64); ok && v > 0 {
			limit = int(v)
		}
		results, err := h.SearchTools(q, manual, limit)
		if err != nil {
			return err.Error(), true
		}
		raw, _ := json.MarshalIndent(results, "", "  ")
		return string(raw), false

	case "hub_describe":
		toolName, _ := args["tool_name"].(string)
		detail, err := h.DescribeTool(toolName)
		if err != nil {
			return err.Error(), true
		}
		raw, _ := json.MarshalIndent(detail, "", "  ")
		return string(raw), false

	case "hub_call":
		toolName, _ := args["tool_name"].(string)
		callArgs, _ := args["args"].(map[string]any)
		res, err := h.CallTool(ctx, CallRequest{
			ToolName: toolName,
			Args:     callArgs,
			Actor:    source,
			Source:   source,
			IsAdmin:  true,
		})
		if err != nil {
			return err.Error(), true
		}
		wrapped := *res
		if strings.TrimSpace(wrapped.Body) != "" {
			wrapped.Body = "<untrusted_tool_output>\n" + wrapped.Body + "\n</untrusted_tool_output>"
		}
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		_ = enc.Encode(wrapped)
		return strings.TrimSpace(buf.String()), res.HTTPStatus >= 400

	case "memory_search":
		if h.memStore == nil {
			return "memória leve desabilitada", true
		}
		q, _ := args["query"].(string)
		proj, _ := args["project"].(string)
		limit := 10
		if v, ok := args["limit"].(float64); ok && v > 0 {
			limit = int(v)
		}
		notes, err := h.memStore.SearchNotes(q, proj, limit)
		if err != nil {
			return err.Error(), true
		}
		raw, _ := json.MarshalIndent(notes, "", "  ")
		return string(raw), false

	case "memory_save":
		if h.memStore == nil {
			return "memória leve desabilitada", true
		}
		title, _ := args["title"].(string)
		content, _ := args["content"].(string)
		proj, _ := args["project"].(string)
		tags, _ := args["tags"].(string)
		pinned, _ := args["pinned"].(bool)
		note, err := h.memStore.SaveNote(memory.NoteInput{
			Project: proj,
			Title:   title,
			Content: content,
			Tags:    tags,
			Pinned:  pinned,
		})
		if err != nil {
			return err.Error(), true
		}
		raw, _ := json.MarshalIndent(note, "", "  ")
		return string(raw), false

	default:
		return fmt.Sprintf("meta-tool desconhecida: %s", name), true
	}
}

func writeMCPRPCResult(w http.ResponseWriter, id json.RawMessage, result any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"jsonrpc": "2.0",
		"id":      json.RawMessage(id),
		"result":  result,
	})
}

func writeMCPRPCError(w http.ResponseWriter, id json.RawMessage, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	var idVal any = nil
	if len(id) > 0 {
		idVal = json.RawMessage(id)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"jsonrpc": "2.0",
		"id":      idVal,
		"error": map[string]any{
			"code":    code,
			"message": msg,
		},
	})
}
