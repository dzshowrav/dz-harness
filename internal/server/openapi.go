package server

import "encoding/json"

// OpenAPISpec returns the v2 OpenAPI document used by `opencode api <operationId>`.
func OpenAPISpec(baseURL string) []byte {
	op := func(id string) map[string]any {
		return map[string]any{"operationId": id, "responses": map[string]any{"200": map[string]any{"description": "OK"}}}
	}
	paths := map[string]any{
		"/api/info":                                    map[string]any{"get": op("server.info")},
		"/api/pair":                                    map[string]any{"post": op("server.pair")},
		"/auth/connect/{code}":                         map[string]any{"get": op("server.connect")},
		"/api/event":                                   map[string]any{"get": op("event.subscribe")},
		"/api/location":                                map[string]any{"get": op("location.get")},
		"/api/location/reload":                         map[string]any{"post": op("location.reload")},
		"/api/config":                                  map[string]any{"get": op("config.get")},
		"/api/config/shell":                            map[string]any{"get": op("config.shells")},
		"/api/experimental/config":                     map[string]any{"patch": op("experimental.config.update")},
		"/api/experimental/flag":                       map[string]any{"get": op("experimental.flag.get")},
		"/api/agent":                                   map[string]any{"get": op("agent.list")},
		"/api/agent/{agentID}":                         map[string]any{"get": op("agent.get")},
		"/api/model":                                   map[string]any{"get": op("model.list")},
		"/api/model/default":                           map[string]any{"get": op("model.default")},
		"/api/provider":                                map[string]any{"get": op("provider.list")},
		"/api/provider/{providerID}":                   map[string]any{"get": op("provider.get")},
		"/api/command":                                 map[string]any{"get": op("command.list")},
		"/api/skill":                                   map[string]any{"get": op("skill.list")},
		"/api/project":                                 map[string]any{"get": op("project.list")},
		"/api/credential":                              map[string]any{"get": op("credential.list"), "post": op("credential.create")},
		"/api/credential/{credentialID}":               map[string]any{"patch": op("credential.update"), "delete": op("credential.remove")},
		"/api/credential/{credentialID}/activate":      map[string]any{"post": op("credential.activate")},
		"/api/integration":                             map[string]any{"get": op("integration.list")},
		"/api/integration/{integrationID}":             map[string]any{"get": op("integration.get")},
		"/api/integration/{integrationID}/connect/key": map[string]any{"post": op("integration.connect.key")},
		"/api/mcp":                                     map[string]any{"get": op("mcp.list")},
		"/api/experimental/mcp/{server}":               map[string]any{"put": op("experimental.mcp.add"), "delete": op("experimental.mcp.remove")},
		"/api/experimental/mcp/{server}/connect":       map[string]any{"post": op("experimental.mcp.connect")},
		"/api/experimental/mcp/{server}/disconnect":    map[string]any{"post": op("experimental.mcp.disconnect")},
		"/api/plugin":                                  map[string]any{"get": op("plugin.list")},
		"/api/plugin/check":                            map[string]any{"post": op("plugin.check")},
		"/api/plugin/update":                           map[string]any{"post": op("plugin.update")},
		"/api/session":                                 map[string]any{"get": op("session.list"), "post": op("session.create")},
		"/api/session/active":                          map[string]any{"get": op("session.active")},
		"/api/session/{sessionID}":                     map[string]any{"get": op("session.get"), "delete": op("session.remove"), "patch": op("session.update")},
		"/api/session/{sessionID}/message":             map[string]any{"get": op("session.message.list")},
		"/api/session/{sessionID}/message/{messageID}": map[string]any{"get": op("session.message.get")},
		"/api/session/{sessionID}/prompt":              map[string]any{"post": op("session.prompt")},
		"/api/session/{sessionID}/interrupt":           map[string]any{"post": op("session.interrupt")},
		"/api/session/{sessionID}/agent":               map[string]any{"post": op("session.switchAgent")},
		"/api/session/{sessionID}/model":               map[string]any{"post": op("session.switchModel")},
		"/api/session/{sessionID}/fork":                map[string]any{"post": op("session.fork")},
		"/api/session/{sessionID}/permission":          map[string]any{"get": op("session.permission.list"), "post": op("session.permission.create")},
		"/api/session/{sessionID}/permission/{requestID}/reply": map[string]any{"post": op("session.permission.reply")},
		"/api/session/{sessionID}/form":                map[string]any{"get": op("session.form.list")},
		"/api/session/{sessionID}/form/{formID}":       map[string]any{"delete": op("session.form.cancel")},
		"/api/session/{sessionID}/inbox":               map[string]any{"get": op("session.inbox.list")},
		"/api/experimental/session/stats":              map[string]any{"get": op("experimental.session.stats")},
		"/api/experimental/session/{sessionID}/export": map[string]any{"get": op("experimental.session.export")},
		"/api/experimental/session/import":             map[string]any{"post": op("experimental.session.import")},
		"/api/experimental/session/{sessionID}/wait":   map[string]any{"post": op("experimental.session.wait")},
		"/api/experimental/job":                        map[string]any{"get": op("experimental.job.list")},
		"/api/experimental/machine":                    map[string]any{"get": op("experimental.machine.list"), "post": op("experimental.machine.add")},
		"/api/experimental/machine/{name}":             map[string]any{"delete": op("experimental.machine.remove")},
		"/api/debug/heap-dump":                         map[string]any{"post": op("debug.heapDump")},
		"/api/fs/list":                                 map[string]any{"get": op("fs.list")},
		"/api/fs/find":                                 map[string]any{"get": op("fs.find")},
		"/api/fs/read/{path}":                          map[string]any{"get": op("fs.read")},
		"/api/vcs":                                     map[string]any{"get": op("vcs.get")},
		"/api/vcs/status":                              map[string]any{"get": op("vcs.status")},
		"/api/vcs/branch":                              map[string]any{"get": op("vcs.branch.list")},
		"/api/vcs/diff":                                map[string]any{"get": op("vcs.diff")},
		"/api/worktree":                                map[string]any{"get": op("worktree.list"), "post": op("worktree.create"), "delete": op("worktree.remove")},
		"/api/form":                                    map[string]any{"get": op("form.list")},
	}
	doc := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":   "OpenCode API (DZ HARNESS)",
			"version": "2.6.4",
		},
		"servers": []map[string]any{{"url": baseURL}},
		"paths":   paths,
	}
	b, _ := json.MarshalIndent(doc, "", "  ")
	return b
}
