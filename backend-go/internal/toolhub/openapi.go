package toolhub

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var nonIdentPattern = regexp.MustCompile(`[^a-zA-Z0-9]+`)

// ImportOpenAPIJSON converts an OpenAPI 3.x or Swagger 2.0 JSON document into a UTCP Manual.
func ImportOpenAPIJSON(name, baseURLOverride string, raw []byte) (*Manual, error) {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("OpenAPI JSON inválido: %w", err)
	}

	info, _ := doc["info"].(map[string]any)
	title, _ := info["title"].(string)
	desc, _ := info["description"].(string)

	manualName := sanitizeIdent(name)
	if manualName == "" {
		manualName = sanitizeIdent(title)
	}
	if manualName == "" {
		manualName = "imported_api"
	}

	baseURL := strings.TrimSpace(baseURLOverride)
	if baseURL == "" {
		baseURL = extractOpenAPIBaseURL(doc)
	}
	if baseURL == "" {
		baseURL = "https://api.example.com"
	}

	paths, _ := doc["paths"].(map[string]any)
	if len(paths) == 0 {
		return nil, fmt.Errorf("documento OpenAPI não contém 'paths'")
	}

	pathKeys := make([]string, 0, len(paths))
	for p := range paths {
		pathKeys = append(pathKeys, p)
	}
	sort.Strings(pathKeys)

	httpMethods := []string{"get", "post", "put", "patch", "delete"}
	seenNames := map[string]int{}
	var tools []ToolDef

	for _, p := range pathKeys {
		pathItem, ok := paths[p].(map[string]any)
		if !ok {
			continue
		}
		for _, m := range httpMethods {
			op, ok := pathItem[m].(map[string]any)
			if !ok {
				continue
			}
			opID, _ := op["operationId"].(string)
			toolName := sanitizeIdent(opID)
			if toolName == "" {
				toolName = sanitizeIdent(m + "_" + strings.ReplaceAll(p, "/", "_"))
			}
			if toolName == "" {
				toolName = m + "_endpoint"
			}
			if count := seenNames[toolName]; count > 0 {
				seenNames[toolName] = count + 1
				toolName = fmt.Sprintf("%s_%d", toolName, count+1)
			} else {
				seenNames[toolName] = 1
			}

			summary, _ := op["summary"].(string)
			opDesc, _ := op["description"].(string)
			finalDesc := strings.TrimSpace(summary)
			if finalDesc == "" {
				finalDesc = strings.TrimSpace(opDesc)
			}
			if finalDesc == "" {
				finalDesc = fmt.Sprintf("%s %s", strings.ToUpper(m), p)
			}

			var queryParams []string
			if params, ok := op["parameters"].([]any); ok {
				for _, rawP := range params {
					pm, _ := rawP.(map[string]any)
					in, _ := pm["in"].(string)
					pn, _ := pm["name"].(string)
					if in == "query" && pn != "" {
						queryParams = append(queryParams, pn)
					}
				}
			}

			var bodySchema map[string]any
			if reqBody, ok := op["requestBody"].(map[string]any); ok {
				if content, ok := reqBody["content"].(map[string]any); ok {
					if appJSON, ok := content["application/json"].(map[string]any); ok {
						if schema, ok := appJSON["schema"].(map[string]any); ok {
							bodySchema = schema
						}
					}
				}
			}

			tools = append(tools, ToolDef{
				Name:        toolName,
				Description: finalDesc,
				Method:      strings.ToUpper(m),
				Path:        p,
				QueryParams: queryParams,
				BodySchema:  bodySchema,
			})
		}
	}

	if len(tools) == 0 {
		return nil, fmt.Errorf("nenhuma operação HTTP encontrada nos paths do OpenAPI")
	}

	return &Manual{
		ManualVersion: "1.0",
		UTCPVersion:   "0.1",
		Name:          manualName,
		Description:   strings.TrimSpace(desc),
		BaseURL:       strings.TrimRight(baseURL, "/"),
		Auth:          AuthConfig{Type: "none"},
		Tools:         tools,
	}, nil
}

func extractOpenAPIBaseURL(doc map[string]any) string {
	if servers, ok := doc["servers"].([]any); ok && len(servers) > 0 {
		if s0, ok := servers[0].(map[string]any); ok {
			if u, _ := s0["url"].(string); strings.TrimSpace(u) != "" {
				return strings.TrimSpace(u)
			}
		}
	}
	host, _ := doc["host"].(string)
	if strings.TrimSpace(host) != "" {
		scheme := "https"
		if schemes, ok := doc["schemes"].([]any); ok && len(schemes) > 0 {
			if s0, _ := schemes[0].(string); s0 != "" {
				scheme = s0
			}
		}
		basePath, _ := doc["basePath"].(string)
		return fmt.Sprintf("%s://%s%s", scheme, strings.TrimSpace(host), basePath)
	}
	return ""
}

var camelBoundaryPattern = regexp.MustCompile(`([a-z0-9])([A-Z])`)

func sanitizeIdent(raw string) string {
	spaced := camelBoundaryPattern.ReplaceAllString(strings.TrimSpace(raw), "${1}_${2}")
	s := strings.Trim(nonIdentPattern.ReplaceAllString(strings.ToLower(spaced), "_"), "_")
	if len(s) > 48 {
		s = strings.Trim(s[:48], "_")
	}
	return s
}
