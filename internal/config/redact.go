package config

import (
	"net/url"
	"regexp"
	"strings"
)

var secretNameRe = regexp.MustCompile(`(?i)(?:api.?key|secret|password|token$|authorization$|cookie$|credential|private.?key)`)

// RedactConfig redacts secret-bearing keys, headers, and URL credentials for `debug config`.
func RedactConfig(value any, headers bool) any {
	switch v := value.(type) {
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = RedactConfig(item, headers)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			if s, ok := item.(string); ok {
				if headers || secretNameRe.MatchString(key) {
					out[key] = "***"
					continue
				}
				if strings.HasPrefix(strings.ToLower(s), "http://") || strings.HasPrefix(strings.ToLower(s), "https://") {
					u, err := url.Parse(s)
					if err != nil {
						out[key] = "***"
						continue
					}
					if u.User != nil {
						out[key] = "***"
						continue
					}
					secretParam := false
					for param := range u.Query() {
						if secretNameRe.MatchString(param) {
							secretParam = true
							break
						}
					}
					if secretParam {
						out[key] = "***"
						continue
					}
				}
			}
			out[key] = RedactConfig(item, headers || strings.EqualFold(key, "headers"))
		}
		return out
	default:
		return value
	}
}
