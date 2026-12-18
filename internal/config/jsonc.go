package config

import (
	"bytes"
	"encoding/json"
)

// StripJSONC removes // line comments, /* block comments */, and trailing commas from JSONC text.
func StripJSONC(src []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(src))
	n := len(src)
	inStr := false
	escaped := false

	for i := 0; i < n; i++ {
		c := src[i]
		if inStr {
			out.WriteByte(c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			out.WriteByte(c)
			continue
		}
		if c == '/' && i+1 < n {
			if src[i+1] == '/' {
				i += 2
				for i < n && src[i] != '\n' {
					i++
				}
				if i < n && src[i] == '\n' {
					out.WriteByte('\n')
				}
				continue
			}
			if src[i+1] == '*' {
				i += 2
				for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
					if src[i] == '\n' {
						out.WriteByte('\n')
					}
					i++
				}
				i++ // skip '/'
				continue
			}
		}
		if c == ',' {
			// Look ahead past whitespace and comments for ']' or '}'
			j := i + 1
			for j < n {
				b := src[j]
				if b == ' ' || b == '\t' || b == '\r' || b == '\n' {
					j++
					continue
				}
				if b == '/' && j+1 < n && src[j+1] == '/' {
					j += 2
					for j < n && src[j] != '\n' {
						j++
					}
					continue
				}
				if b == '/' && j+1 < n && src[j+1] == '*' {
					j += 2
					for j+1 < n && !(src[j] == '*' && src[j+1] == '/') {
						j++
					}
					j += 2
					continue
				}
				break
			}
			if j < n && (src[j] == ']' || src[j] == '}') {
				continue
			}
		}
		out.WriteByte(c)
	}
	return out.Bytes()
}

// ParseJSONC unmarshals JSONC into target.
func ParseJSONC(src []byte, target any) error {
	cleaned := StripJSONC(src)
	if len(bytes.TrimSpace(cleaned)) == 0 {
		return nil
	}
	return json.Unmarshal(cleaned, target)
}
