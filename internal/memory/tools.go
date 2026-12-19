package memory

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/provider"
)

var toolNameSet = map[string]bool{
	"memory_store":        true,
	"memory_query":        true,
	"memory_list":         true,
	"memory_update":       true,
	"memory_delete":       true,
	"memory_clear":        true,
	"memory_batch_store":  true,
	"memory_batch_delete": true,
	"memory_link":         true,
	"memory_get_links":    true,
	"memory_stats":        true,
	"memory_cleanup":      true,
	"memory_export":       true,
	"memory_import":       true,
}

// IsMemoryTool reports whether name is one of the 14 built-in agentmemory tools.
func IsMemoryTool(name string) bool {
	return toolNameSet[name]
}

// Specs returns all 14 built-in agentmemory tool definitions for LLMs and MCP tools/list.
func Specs() []provider.ToolSpec {
	return []provider.ToolSpec{
		{
			Name:        "memory_store",
			Description: "Store a new persistent memory entry with content, optional tags, scope (project|global), and metadata.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"content":  map[string]any{"type": "string", "description": "Memory content (required, non-empty)"},
					"tags":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"scope":    map[string]any{"type": "string", "description": "project (default) or global"},
					"metadata": map[string]any{"type": "object"},
				},
				"required": []string{"content"},
			},
		},
		{
			Name:        "memory_query",
			Description: "Search persistent memories using BM25 ranking with optional limit (k), tags, and scope filter.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string"},
					"k":     map[string]any{"type": "number", "description": "Max results (default 10)"},
					"tags":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"scope": map[string]any{"type": "string", "description": "all (default), project, or global"},
				},
				"required": []string{"query"},
			},
		},
		{
			Name:        "memory_list",
			Description: "List stored persistent memories with optional tag, scope, and limit filters.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"tags":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"scope": map[string]any{"type": "string", "description": "all (default), project, or global"},
					"limit": map[string]any{"type": "number", "description": "Max results (default 50)"},
				},
			},
		},
		{
			Name:        "memory_update",
			Description: "Update an existing memory entry by ID (content, tags replace, metadata merge).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":       map[string]any{"type": "string"},
					"content":  map[string]any{"type": "string"},
					"tags":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"metadata": map[string]any{"type": "object"},
				},
				"required": []string{"id"},
			},
		},
		{
			Name:        "memory_delete",
			Description: "Delete a memory entry by ID (also removes its links).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id": map[string]any{"type": "string"},
				},
				"required": []string{"id"},
			},
		},
		{
			Name:        "memory_clear",
			Description: "Delete all memories in the given scope (project, global, or all).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"scope": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "memory_batch_store",
			Description: "Store multiple memory entries in one call.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"memories": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"content":  map[string]any{"type": "string"},
								"tags":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
								"scope":    map[string]any{"type": "string"},
								"metadata": map[string]any{"type": "object"},
							},
						},
					},
				},
				"required": []string{"memories"},
			},
		},
		{
			Name:        "memory_batch_delete",
			Description: "Delete multiple memory entries by their IDs.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
				"required": []string{"ids"},
			},
		},
		{
			Name:        "memory_link",
			Description: "Create a bidirectional link between two memories (related, contradicts, extends, supersedes).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"sourceId": map[string]any{"type": "string"},
					"targetId": map[string]any{"type": "string"},
					"linkType": map[string]any{"type": "string", "description": "related (default), contradicts, extends, supersedes"},
				},
				"required": []string{"sourceId", "targetId"},
			},
		},
		{
			Name:        "memory_get_links",
			Description: "Get all bidirectional links connected to a memory ID.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id": map[string]any{"type": "string"},
				},
				"required": []string{"id"},
			},
		},
		{
			Name:        "memory_stats",
			Description: "Return memory counts, link counts, access totals, and top tags.",
			Parameters: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			Name:        "memory_cleanup",
			Description: "Remove duplicate memory entries (keeping newest) and orphan links.",
			Parameters: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			Name:        "memory_export",
			Description: "Export memories and links as a portable JSON bundle.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"scope": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "memory_import",
			Description: "Import a JSON bundle of memories and links (remapping IDs cleanly).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"memories": map[string]any{"type": "array"},
					"links":    map[string]any{"type": "array"},
				},
				"required": []string{"memories"},
			},
		},
	}
}

func toStringSlice(raw any) []string {
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, it := range arr {
		if s, ok := it.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func strVal(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func intVal(m map[string]any, key string, def int) int {
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	}
	return def
}

// Execute runs any of the 14 built-in agentmemory tools against store.
func Execute(store *db.Store, projectID, name string, input map[string]any) (string, map[string]any, error) {
	if store == nil {
		return "", nil, fmt.Errorf("memory store unavailable")
	}
	if input == nil {
		input = map[string]any{}
	}
	toJSON := func(v any, meta map[string]any) (string, map[string]any, error) {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return "", meta, err
		}
		return string(b), meta, nil
	}
	switch name {
	case "memory_store":
		meta, _ := input["metadata"].(map[string]any)
		e, err := store.MemoryStore(projectID, strVal(input, "scope"), strVal(input, "content"), toStringSlice(input["tags"]), meta)
		if err != nil {
			return "", nil, err
		}
		return toJSON(e, map[string]any{"id": e.ID, "scope": e.Scope})
	case "memory_query":
		res, err := store.MemoryQuery(projectID, strVal(input, "scope"), strVal(input, "query"), toStringSlice(input["tags"]), intVal(input, "k", 10))
		if err != nil {
			return "", nil, err
		}
		return toJSON(map[string]any{"results": res, "count": len(res)}, map[string]any{"count": len(res)})
	case "memory_list":
		res, err := store.MemoryList(projectID, strVal(input, "scope"), toStringSlice(input["tags"]), intVal(input, "limit", 50))
		if err != nil {
			return "", nil, err
		}
		return toJSON(map[string]any{"memories": res, "count": len(res)}, map[string]any{"count": len(res)})
	case "memory_update":
		var contentPtr *string
		if raw, has := input["content"]; has {
			if s, ok := raw.(string); ok {
				contentPtr = &s
			}
		}
		_, hasTags := input["tags"]
		meta, _ := input["metadata"].(map[string]any)
		e, err := store.MemoryUpdate(strVal(input, "id"), contentPtr, toStringSlice(input["tags"]), hasTags, meta)
		if err != nil {
			return "", nil, err
		}
		return toJSON(e, map[string]any{"id": e.ID})
	case "memory_delete":
		id := strVal(input, "id")
		if err := store.MemoryDelete(id); err != nil {
			return "", nil, err
		}
		return toJSON(map[string]any{"deleted": true, "id": id}, map[string]any{"deleted": true})
	case "memory_clear":
		n, err := store.MemoryClear(projectID, strVal(input, "scope"))
		if err != nil {
			return "", nil, err
		}
		return toJSON(map[string]any{"deleted": n}, map[string]any{"deleted": n})
	case "memory_batch_store":
		raw, _ := json.Marshal(input["memories"])
		var items []db.MemoryEntry
		if err := json.Unmarshal(raw, &items); err != nil {
			return "", nil, err
		}
		created, err := store.MemoryBatchStore(projectID, "project", items)
		if err != nil {
			return "", nil, err
		}
		return toJSON(map[string]any{"stored": created, "count": len(created)}, map[string]any{"count": len(created)})
	case "memory_batch_delete":
		n, err := store.MemoryBatchDelete(toStringSlice(input["ids"]))
		if err != nil {
			return "", nil, err
		}
		return toJSON(map[string]any{"deleted": n}, map[string]any{"deleted": n})
	case "memory_link":
		l, err := store.MemoryLink(strVal(input, "sourceId"), strVal(input, "targetId"), strVal(input, "linkType"))
		if err != nil {
			return "", nil, err
		}
		return toJSON(l, map[string]any{"linkType": l.LinkType})
	case "memory_get_links":
		links, err := store.MemoryGetLinks(strVal(input, "id"))
		if err != nil {
			return "", nil, err
		}
		return toJSON(map[string]any{"links": links, "count": len(links)}, map[string]any{"count": len(links)})
	case "memory_stats":
		st, err := store.MemoryStats(projectID)
		if err != nil {
			return "", nil, err
		}
		return toJSON(st, map[string]any{"total": st.Total})
	case "memory_cleanup":
		n, err := store.MemoryCleanup(projectID)
		if err != nil {
			return "", nil, err
		}
		return toJSON(map[string]any{"removed": n}, map[string]any{"removed": n})
	case "memory_export":
		b, err := store.MemoryExport(projectID, strVal(input, "scope"))
		if err != nil {
			return "", nil, err
		}
		return toJSON(b, map[string]any{"count": len(b.Memories)})
	case "memory_import":
		raw, _ := json.Marshal(input)
		var bundle db.MemoryExportBundle
		if err := json.Unmarshal(raw, &bundle); err != nil {
			return "", nil, err
		}
		mCnt, lCnt, err := store.MemoryImport(projectID, bundle)
		if err != nil {
			return "", nil, err
		}
		return toJSON(map[string]any{"importedMemories": mCnt, "importedLinks": lCnt}, map[string]any{"imported": mCnt})
	default:
		return "", nil, fmt.Errorf("unknown memory tool: %s", name)
	}
}

// FormatRecallContext queries top relevant memories for auto-recall system context injection.
func FormatRecallContext(store *db.Store, projectID, userText string, k int) string {
	if store == nil || strings.TrimSpace(userText) == "" {
		return ""
	}
	hits, err := store.MemoryQuery(projectID, "all", userText, nil, k)
	if err != nil || len(hits) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Relevant persistent memories (built-in agentmemory):\n")
	for _, h := range hits {
		tagStr := ""
		if len(h.Tags) > 0 {
			tagStr = " [" + strings.Join(h.Tags, ", ") + "]"
		}
		b.WriteString(fmt.Sprintf("- (%s/%s)%s: %s\n", h.ID, h.Scope, tagStr, h.Content))
	}
	return strings.TrimSpace(b.String())
}
