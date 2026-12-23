package toolhub

import (
	"sort"
	"strings"
)

var starterTemplates = map[string]Manual{
	"home-assistant": {
		ManualVersion: "1.0",
		UTCPVersion:   "0.1",
		Name:          "home-assistant",
		Description:   "Home Assistant REST API (estados de entidades e serviços)",
		BaseURL:       "${HA_BASE_URL}",
		Auth:          AuthConfig{Type: "bearer", Token: "${SECRET:HA_TOKEN}"},
		Tools: []ToolDef{
			{
				Name:        "ha_get_state",
				Description: "Consulta o estado atual de uma entidade (ex.: light.sala)",
				Method:      "GET",
				Path:        "/api/states/{entity_id}",
			},
			{
				Name:        "ha_call_service",
				Description: "Aciona um serviço do Home Assistant (ex.: domain=light, service=turn_on)",
				Method:      "POST",
				Path:        "/api/services/{domain}/{service}",
				BodySchema:  map[string]any{"type": "object", "properties": map[string]any{"entity_id": map[string]any{"type": "string"}}},
			},
		},
	},
	"plane": {
		ManualVersion: "1.0",
		UTCPVersion:   "0.1",
		Name:          "plane",
		Description:   "Plane Project Management (projetos e issues)",
		BaseURL:       "${PLANE_BASE_URL}",
		Auth:          AuthConfig{Type: "header", Header: "X-API-Key", Value: "${SECRET:PLANE_API_KEY}"},
		Tools: []ToolDef{
			{
				Name:        "plane_list_issues",
				Description: "Lista issues de um projeto no workspace Plane",
				Method:      "GET",
				Path:        "/api/v1/workspaces/{workspace}/projects/{project_id}/issues/",
			},
			{
				Name:        "plane_create_issue",
				Description: "Cria uma nova issue no projeto Plane",
				Method:      "POST",
				Path:        "/api/v1/workspaces/{workspace}/projects/{project_id}/issues/",
				BodySchema:  map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}, "priority": map[string]any{"type": "string"}}},
			},
		},
	},
	"github": {
		ManualVersion: "1.0",
		UTCPVersion:   "0.1",
		Name:          "github",
		Description:   "GitHub REST API (repositórios, issues e pull requests)",
		BaseURL:       "https://api.github.com",
		Auth:          AuthConfig{Type: "bearer", Token: "${SECRET:GITHUB_TOKEN}"},
		Headers:       map[string]string{"Accept": "application/vnd.github+json"},
		Tools: []ToolDef{
			{
				Name:        "github_list_prs",
				Description: "Lista pull requests de um repositório",
				Method:      "GET",
				Path:        "/repos/{owner}/{repo}/pulls",
				QueryParams: []string{"state", "per_page"},
			},
			{
				Name:        "github_create_issue",
				Description: "Abre uma issue em um repositório GitHub",
				Method:      "POST",
				Path:        "/repos/{owner}/{repo}/issues",
				BodySchema:  map[string]any{"type": "object", "properties": map[string]any{"title": map[string]any{"type": "string"}, "body": map[string]any{"type": "string"}}},
			},
		},
	},
	"disbox": {
		ManualVersion: "1.0",
		UTCPVersion:   "0.1",
		Name:          "disbox",
		Description:   "Disbox API (fila, histórico, busca e downloads)",
		BaseURL:       "${DISBOX_BASE_URL}",
		Auth:          AuthConfig{Type: "bearer", Token: "${SECRET:DISBOX_API_TOKEN}"},
		OpenAPISpec:   "/openapi.yaml",
		Tools: []ToolDef{
			{
				Name:        "disbox_get_queue",
				Description: "Lista itens na fila ativa do Disbox",
				Method:      "GET",
				Path:        "/v1/queue",
			},
			{
				Name:        "disbox_get_queue_status",
				Description: "Consulta capacidade de slots, jobs ativos e na fila",
				Method:      "GET",
				Path:        "/v1/queue-status",
			},
			{
				Name:        "disbox_get_history",
				Description: "Lista histórico recente de downloads e status",
				Method:      "GET",
				Path:        "/v1/history",
			},
			{
				Name:        "disbox_search",
				Description: "Busca mídia, anime ou torrents no Disbox",
				Method:      "GET",
				Path:        "/v1/search",
				QueryParams: []string{"query", "type"},
			},
			{
				Name:        "disbox_search_anime",
				Description: "Busca animes no AniList via Disbox",
				Method:      "GET",
				Path:        "/v1/anilist/search",
				QueryParams: []string{"query"},
			},
			{
				Name:        "disbox_search_tmdb",
				Description: "Busca filmes e séries no TMDB via Disbox (type: movie ou series)",
				Method:      "GET",
				Path:        "/v1/tmdb/search",
				QueryParams: []string{"query", "type"},
			},
			{
				Name:        "disbox_search_games",
				Description: "Busca catálogo de jogos no IGDB via Disbox",
				Method:      "GET",
				Path:        "/v1/search/games",
				QueryParams: []string{"query"},
			},
			{
				Name:        "disbox_get_game_downloads",
				Description: "Busca fontes de download/repacks para um jogo no Disbox",
				Method:      "GET",
				Path:        "/v1/search/games/downloads",
				QueryParams: []string{"title"},
			},
			{
				Name:        "disbox_get_hosters",
				Description: "Lista hosters suportados e limites atuais",
				Method:      "GET",
				Path:        "/v1/hosters",
			},
			{
				Name:        "disbox_get_profile",
				Description: "Consulta estatísticas do perfil do usuário (bytes baixados e status do FTP)",
				Method:      "GET",
				Path:        "/v1/user/profile",
			},
			{
				Name:        "disbox_add_torrent",
				Description: "Adiciona um magnet link à fila do Disbox",
				Method:      "POST",
				Path:        "/v1/add-torrent",
				BodySchema:  map[string]any{"type": "object", "properties": map[string]any{"link": map[string]any{"type": "string"}}, "required": []string{"link"}},
			},
			{
				Name:        "disbox_add_webdl",
				Description: "Adiciona um link direto (HTTP/HTTPS) à fila do Disbox",
				Method:      "POST",
				Path:        "/v1/add-webdl",
				BodySchema:  map[string]any{"type": "object", "properties": map[string]any{"link": map[string]any{"type": "string"}}, "required": []string{"link"}},
			},
			{
				Name:        "disbox_remove_download",
				Description: "Remove um ou mais downloads do histórico/fila do Disbox",
				Method:      "POST",
				Path:        "/v1/remove-download",
				BodySchema:  map[string]any{"type": "object", "properties": map[string]any{"token": map[string]any{"type": "string"}, "tokens": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}}},
			},
			{
				Name:        "disbox_remove_queue_item",
				Description: "Remove um item específico da fila do Disbox pelo ID",
				Method:      "DELETE",
				Path:        "/v1/queue/{id}",
			},
			{
				Name:        "disbox_move_queue_item",
				Description: "Move um item para nova posição (0-indexed) na fila do Disbox",
				Method:      "PATCH",
				Path:        "/v1/queue/{id}/position",
				BodySchema:  map[string]any{"type": "object", "properties": map[string]any{"new_position": map[string]any{"type": "integer"}}, "required": []string{"new_position"}},
			},
			{
				Name:        "disbox_send_ftp",
				Description: "Envia um download concluído para o FTP configurado",
				Method:      "POST",
				Path:        "/v1/ftp/send",
				BodySchema:  map[string]any{"type": "object", "properties": map[string]any{"token": map[string]any{"type": "string"}}, "required": []string{"token"}},
			},
			{
				Name:        "disbox_send_cloud",
				Description: "Envia um download concluído para um provedor cloud (googledrive, dropbox, onedrive, gofile, 1fichier, pixeldrain)",
				Method:      "POST",
				Path:        "/v1/integration/{provider}",
				BodySchema:  map[string]any{"type": "object", "properties": map[string]any{"token": map[string]any{"type": "string"}}, "required": []string{"token"}},
			},
		},
	},
	"n8n": {
		ManualVersion: "1.0",
		UTCPVersion:   "0.1",
		Name:          "n8n",
		Description:   "n8n Workflow Automation REST API",
		BaseURL:       "${N8N_BASE_URL}",
		Auth:          AuthConfig{Type: "header", Header: "X-N8N-API-KEY", Value: "${SECRET:N8N_API_KEY}"},
		Tools: []ToolDef{
			{
				Name:        "n8n_list_workflows",
				Description: "Lista workflows cadastrados no n8n",
				Method:      "GET",
				Path:        "/api/v1/workflows",
				QueryParams: []string{"active", "limit"},
			},
			{
				Name:        "n8n_trigger_webhook",
				Description: "Dispara um webhook n8n configurado",
				Method:      "POST",
				Path:        "/webhook/{webhook_id}",
				BodySchema:  map[string]any{"type": "object"},
			},
		},
	},
	"beszel": {
		ManualVersion: "1.0",
		UTCPVersion:   "0.1",
		Name:          "beszel",
		Description:   "Beszel Homelab Monitoring API (sistemas e métricas)",
		BaseURL:       "${BESZEL_BASE_URL}",
		Auth:          AuthConfig{Type: "bearer", Token: "${SECRET:BESZEL_TOKEN}"},
		Tools: []ToolDef{
			{
				Name:        "beszel_list_systems",
				Description: "Lista nós monitorados no Beszel",
				Method:      "GET",
				Path:        "/api/collections/systems/records",
				QueryParams: []string{"perPage"},
			},
		},
	},
}

// ListTemplates returns metadata for all built-in sanitized starter templates.
func ListTemplates() []TemplateSummary {
	keys := make([]string, 0, len(starterTemplates))
	for k := range starterTemplates {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]TemplateSummary, 0, len(keys))
	for _, k := range keys {
		m := starterTemplates[k]
		out = append(out, TemplateSummary{
			Name:        m.Name,
			Description: m.Description,
			ToolCount:   len(m.Tools),
			BaseURL:     m.BaseURL,
		})
	}
	return out
}

// GetTemplate returns a deep-enough copy of a built-in starter template.
func GetTemplate(name string) (*Manual, bool) {
	m, ok := starterTemplates[strings.ToLower(strings.TrimSpace(name))]
	if !ok {
		return nil, false
	}
	cp := m
	cp.Tools = append([]ToolDef(nil), m.Tools...)
	return &cp, true
}
