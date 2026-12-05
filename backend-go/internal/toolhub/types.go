package toolhub

import "strings"

// AuthConfig describes authentication settings for a UTCP manual (compatible with aegys-bot).
type AuthConfig struct {
	Type   string `json:"type"` // "bearer" | "header" | "api_key" | "none"
	Header string `json:"header,omitempty"`
	Token  string `json:"token,omitempty"`
	Value  string `json:"value,omitempty"`
}

// ToolDef describes a single callable HTTP endpoint in a UTCP manual.
type ToolDef struct {
	Name             string         `json:"name"`
	Description      string         `json:"description"`
	Method           string         `json:"method"`
	Path             string         `json:"path"`
	QueryParams      []string       `json:"query_params,omitempty"`
	BodySchema       map[string]any `json:"body_schema,omitempty"`
	AdminOnly        bool           `json:"admin_only,omitempty"`
	RequiresApproval *bool          `json:"requires_approval,omitempty"`
}

// Manual represents a declarative UTCP manual (compatible with aegys-bot/internal/utcp).
type Manual struct {
	ManualVersion string            `json:"manual_version"`
	UTCPVersion   string            `json:"utcp_version"`
	Name          string            `json:"name"`
	Description   string            `json:"description"`
	BaseURL       string            `json:"base_url"`
	Auth          AuthConfig        `json:"auth"`
	Headers       map[string]string `json:"headers,omitempty"`
	OpenAPISpec   string            `json:"openapi_spec,omitempty"`
	Tools         []ToolDef         `json:"tools"`
}

// StoredManual is a persisted UTCP manual record in SQLite or read-only disk manuals.
type StoredManual struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Description string `json:"description"`
	Enabled    bool    `json:"enabled"`
	Source     string  `json:"source"` // "ui" | "openapi" | "template" | "file"
	Manual     Manual  `json:"manual"`
	Configured bool    `json:"configured"`
	MissingEnv []string `json:"missing_env,omitempty"`
	ToolCount  int     `json:"tool_count"`
	CreatedAt  string  `json:"created_at"`
	UpdatedAt  string  `json:"updated_at"`
}

// SecretMeta describes a stored secret key without exposing its plaintext value.
type SecretMeta struct {
	KeyName   string `json:"key_name"`
	UpdatedAt string `json:"updated_at"`
}

// MCPServerEntry represents an external MCP server registered in the Gateway registry.
type MCPServerEntry struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Transport string            `json:"transport"` // "http" | "stdio"
	URL       string            `json:"url,omitempty"`
	Command   string            `json:"command,omitempty"`
	Args      []string          `json:"args,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	Enabled   bool              `json:"enabled"`
	Notes     string            `json:"notes,omitempty"`
	CreatedAt string            `json:"created_at"`
	UpdatedAt string            `json:"updated_at"`
}

// AuditEntry captures one Tool Hub execution or guardrail block.
type AuditEntry struct {
	ID         int64  `json:"id"`
	ToolName   string `json:"tool_name"`
	ManualName string `json:"manual_name"`
	Method     string `json:"method"`
	TargetURL  string `json:"target_url"`
	Actor      string `json:"actor"`
	Source     string `json:"source"` // "mcp" | "rest" | "ollama" | "ui"
	Status     string `json:"status"` // "ok" | "error" | "blocked" | "denied" | "timeout"
	HTTPStatus int    `json:"http_status"`
	DurationMs int64  `json:"duration_ms"`
	ApprovedBy string `json:"approved_by,omitempty"`
	ErrorMsg   string `json:"error_msg,omitempty"`
	CreatedAt  string `json:"created_at"`
}

// PendingApproval represents an in-flight HITL confirmation for a mutating tool call.
type PendingApproval struct {
	ID         string         `json:"id"`
	ToolName   string         `json:"tool_name"`
	ManualName string         `json:"manual_name"`
	Method     string         `json:"method"`
	TargetURL  string         `json:"target_url"`
	Actor      string         `json:"actor"`
	Source     string         `json:"source"`
	Args       map[string]any `json:"args,omitempty"`
	CreatedAt  string         `json:"created_at"`
	ExpiresAt  string         `json:"expires_at"`
	TimeoutSec int            `json:"timeout_sec"`
}

// ToolSearchResult is a compact metadata entry returned by Stage-1 discovery (hub_search).
type ToolSearchResult struct {
	Name             string `json:"name"`
	Manual           string `json:"manual"`
	Method           string `json:"method"`
	Path             string `json:"path"`
	Description      string `json:"description"`
	RequiresApproval bool   `json:"requires_approval"`
	AdminOnly        bool   `json:"admin_only"`
	Configured       bool   `json:"configured"`
}

// ToolDetail is the full schema returned by Stage-2 inspection (hub_describe).
type ToolDetail struct {
	Name             string         `json:"name"`
	Manual           string         `json:"manual"`
	BaseURL          string         `json:"base_url"`
	Method           string         `json:"method"`
	Path             string         `json:"path"`
	Description      string         `json:"description"`
	QueryParams      []string       `json:"query_params,omitempty"`
	BodySchema       map[string]any `json:"body_schema,omitempty"`
	RequiresApproval bool           `json:"requires_approval"`
	AdminOnly        bool           `json:"admin_only"`
	Configured       bool           `json:"configured"`
	MissingEnv       []string       `json:"missing_env,omitempty"`
}

// CallRequest defines an invocation of a registered Tool Hub tool.
type CallRequest struct {
	ToolName    string         `json:"tool_name"`
	Args        map[string]any `json:"args"`
	Actor       string         `json:"actor"`
	Source      string         `json:"source"`
	IsAdmin     bool           `json:"is_admin"`
	PreApproved bool           `json:"pre_approved"`
}

// CallResult is the sanitized output returned from CallTool.
type CallResult struct {
	ToolName   string `json:"tool_name"`
	ManualName string `json:"manual_name"`
	Method     string `json:"method"`
	TargetURL  string `json:"target_url"`
	HTTPStatus int    `json:"http_status"`
	DurationMs int64  `json:"duration_ms"`
	Body       string `json:"body"`
	Truncated  bool   `json:"truncated,omitempty"`
}

// HubSummary provides overview metrics and MCP setup instructions for the PWA.
type HubSummary struct {
	Enabled           bool     `json:"enabled"`
	ManualCount       int      `json:"manual_count"`
	ToolCount         int      `json:"tool_count"`
	MCPServerCount    int      `json:"mcp_server_count"`
	PendingApprovals  int      `json:"pending_approvals"`
	VaultEnabled      bool     `json:"vault_enabled"`
	LANAllowlist      []string `json:"lan_allowlist"`
	MCPEndpointPath   string   `json:"mcp_endpoint_path"`
}

// TemplateSummary describes a built-in sanitized starter template.
type TemplateSummary struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	ToolCount   int    `json:"tool_count"`
	BaseURL     string `json:"base_url"`
}

// IsMutatingMethod reports whether an HTTP method mutates state.
func IsMutatingMethod(method string) bool {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case "POST", "PUT", "PATCH", "DELETE":
		return true
	default:
		return false
	}
}

// ToolRequiresApproval resolves whether calling t requires HITL confirmation.
func ToolRequiresApproval(t ToolDef) bool {
	if t.RequiresApproval != nil {
		return *t.RequiresApproval
	}
	return IsMutatingMethod(t.Method)
}
