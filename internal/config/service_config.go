package config

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/dzshowrav/dz-harness/internal/paths"
	"github.com/dzshowrav/dz-harness/internal/version"
)

// RemoteConfig holds the generated remote route.
type RemoteConfig struct {
	Route string `json:"route"`
}

// ServiceInfo represents service.json configuration.
type ServiceInfo struct {
	Disabled       *bool             `json:"disabled,omitempty"`
	Remote         *RemoteConfig     `json:"remote,omitempty"`
	RemoteAccepted *bool             `json:"remoteAccepted,omitempty"`
	Hostname       *string           `json:"hostname,omitempty"`
	Port           *int              `json:"port,omitempty"`
	Password       *string           `json:"password,omitempty"`
	Cors           []string          `json:"cors,omitempty"`
	Env            map[string]string `json:"env,omitempty"`
}

var validServiceKeys = map[string]bool{
	"disabled": true,
	"remote":   true,
	"hostname": true,
	"port":     true,
	"password": true,
	"cors":     true,
	"env":      true,
}

// ServiceFilename returns the channel-specific service config/registration filename.
func ServiceFilename(ch string) string {
	if ch == "" {
		ch = version.Channel
	}
	if ch == "latest" || ch == "dev" || ch == "beta" || ch == "next" {
		return "service.json"
	}
	return "service-" + sanitizeChannel(ch) + ".json"
}

func sanitizeChannel(ch string) string {
	var b strings.Builder
	for i := 0; i < len(ch); i++ {
		c := ch[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			b.WriteByte(c)
		} else {
			b.WriteByte('-')
		}
	}
	return b.String()
}

// DefaultServicePort returns the deterministic default port for a channel.
func DefaultServicePort(ch string) int {
	if ch == "" {
		ch = version.Channel
	}
	var port int
	switch ch {
	case "latest", "dev", "beta", "next":
		port = 0xd200 // 53760 — distinct from opencode's 49374
	case "local":
		port = 0xd201
	default:
		h := fnv.New32a()
		_, _ = h.Write([]byte(ch))
		port = 10000 + int(h.Sum32()%50000)
	}
	if runtime.GOOS == "windows" && port >= 0x8000 {
		return 0x7000 | (port & 0xfff)
	}
	return port
}

// ServiceConfigPath returns the path to service.json under global config.
func ServiceConfigPath(g paths.Global) string {
	return filepath.Join(g.Config, ServiceFilename(version.Channel))
}

// RegistrationPath returns the path to service.json under global state.
func RegistrationPath(g paths.Global) string {
	return filepath.Join(g.State, ServiceFilename(version.Channel))
}

// StorageKey computes the storage key for an explicit --server URL.
func StorageKey(g paths.Global, serverURL, ch string) string {
	u, err := url.Parse(serverURL)
	if err != nil {
		return ""
	}
	address := u.Scheme + "://" + u.Host + strings.TrimRight(u.Path, "/")
	regData, err := os.ReadFile(filepath.Join(g.State, ServiceFilename(ch)))
	if err == nil {
		var reg struct {
			URL string `json:"url"`
		}
		if json.Unmarshal(regData, &reg) == nil && strings.TrimRight(reg.URL, "/") == address {
			return ""
		}
	}
	sum := sha256.Sum256([]byte(address))
	return hex.EncodeToString(sum[:])
}

// ReadServiceConfig loads service.json from disk.
func ReadServiceConfig(g paths.Global) (ServiceInfo, error) {
	p := ServiceConfigPath(g)
	data, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return ServiceInfo{}, nil
	}
	if err != nil {
		return ServiceInfo{}, err
	}
	var info ServiceInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return ServiceInfo{}, fmt.Errorf("Invalid service config at %s: %w", p, err)
	}
	return info, nil
}

// WriteServiceConfig persists service.json atomically with 0600 permissions.
func WriteServiceConfig(g paths.Global, info ServiceInfo) error {
	p := ServiceConfigPath(g)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := fmt.Sprintf("%s.%d.tmp", p, os.Getpid())
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func randomBytesBase64URL(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func randomRouteHex() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// EnsureServicePassword returns the stored password or generates and persists a new one.
func EnsureServicePassword(g paths.Global, override *string) (string, error) {
	existing, err := ReadServiceConfig(g)
	if err != nil {
		return "", err
	}
	if override == nil && existing.Password != nil && *existing.Password != "" {
		return *existing.Password, nil
	}
	next := ""
	if override != nil {
		next = *override
	} else {
		next, err = randomBytesBase64URL(32)
		if err != nil {
			return "", err
		}
	}
	existing.Password = &next
	if err := WriteServiceConfig(g, existing); err != nil {
		return "", err
	}
	return next, nil
}

func checkServiceKey(key string) error {
	if !validServiceKeys[key] {
		return fmt.Errorf("Unknown service config key: %s", key)
	}
	return nil
}

// GetServiceConfigValue implements `opencode service get [key] [name]`.
func GetServiceConfigValue(g paths.Global, key, name string) (string, error) {
	if key == "" {
		info, err := ReadServiceConfig(g)
		if err != nil {
			return "", err
		}
		safe := info
		safe.Password = nil
		// Redact sensitive route in full dump just like original.
		var raw map[string]any
		b, _ := json.Marshal(safe)
		_ = json.Unmarshal(b, &raw)
		if safe.Remote != nil {
			raw["remote"] = map[string]any{}
		}
		out, err := json.MarshalIndent(raw, "", "  ")
		if err != nil {
			return "", err
		}
		return string(out), nil
	}
	if err := checkServiceKey(key); err != nil {
		return "", err
	}
	if key != "env" && name != "" {
		return "", fmt.Errorf("Usage: dz-harness service get %s", key)
	}
	info, err := ReadServiceConfig(g)
	if err != nil {
		return "", err
	}
	switch key {
	case "disabled":
		if info.Disabled == nil {
			return "false", nil
		}
		return strconv.FormatBool(*info.Disabled), nil
	case "remote":
		return strconv.FormatBool(info.Remote != nil), nil
	case "hostname":
		if info.Hostname == nil {
			return "", nil
		}
		return *info.Hostname, nil
	case "port":
		if info.Port == nil {
			return "", nil
		}
		return strconv.Itoa(*info.Port), nil
	case "password":
		return EnsureServicePassword(g, nil)
	case "cors":
		list := info.Cors
		if list == nil {
			list = []string{}
		}
		b, _ := json.MarshalIndent(list, "", "  ")
		return string(b), nil
	case "env":
		env := info.Env
		if env == nil {
			env = map[string]string{}
		}
		if name == "" {
			b, _ := json.MarshalIndent(env, "", "  ")
			return string(b), nil
		}
		return env[name], nil
	}
	return "", nil
}

// SetServiceConfigValue implements `opencode service set <key> <value> [env-value]`.
// Caller stops the running background service if needed.
func SetServiceConfigValue(g paths.Global, key, value, nestedValue string, hasNested bool) error {
	if err := checkServiceKey(key); err != nil {
		return err
	}
	if key != "env" && hasNested {
		return fmt.Errorf("Usage: dz-harness service set %s <value>", key)
	}
	info, err := ReadServiceConfig(g)
	if err != nil {
		return err
	}
	switch key {
	case "disabled":
		if value != "true" && value != "false" {
			return errors.New("Disabled must be true or false")
		}
		b := value == "true"
		info.Disabled = &b
		return WriteServiceConfig(g, info)
	case "remote":
		if value != "true" && value != "false" {
			return errors.New("Remote must be true or false")
		}
		if value == "true" {
			if info.Remote == nil {
				route, err := randomRouteHex()
				if err != nil {
					return err
				}
				info.Remote = &RemoteConfig{Route: route}
			}
			return WriteServiceConfig(g, info)
		}
		if info.Remote != nil {
			t := true
			info.RemoteAccepted = &t
		}
		info.Remote = nil
		return WriteServiceConfig(g, info)
	case "hostname":
		info.Hostname = &value
		return WriteServiceConfig(g, info)
	case "port":
		port, err := strconv.Atoi(value)
		if err != nil || port < 1 || port > 65535 {
			return errors.New("Port must be between 1 and 65535")
		}
		info.Port = &port
		return WriteServiceConfig(g, info)
	case "password":
		_, err := EnsureServicePassword(g, &value)
		return err
	case "env":
		if !hasNested {
			return errors.New("Usage: dz-harness service set env <key> <value>")
		}
		if info.Env == nil {
			info.Env = map[string]string{}
		}
		info.Env[value] = nestedValue
		return WriteServiceConfig(g, info)
	case "cors":
		parts := strings.Split(value, ",")
		cors := make([]string, 0, len(parts))
		for _, p := range parts {
			origin := strings.TrimSpace(p)
			u, err := url.Parse(origin)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Scheme+"://"+u.Host != origin {
				return errors.New("CORS must be a comma-separated list of HTTP(S) origins without paths or trailing slashes")
			}
			cors = append(cors, origin)
		}
		info.Cors = cors
		return WriteServiceConfig(g, info)
	}
	return nil
}

// UnsetServiceConfigValue implements `opencode service unset <key> [name]`.
func UnsetServiceConfigValue(g paths.Global, key, name string) error {
	if err := checkServiceKey(key); err != nil {
		return err
	}
	if key != "env" && name != "" {
		return fmt.Errorf("Usage: dz-harness service unset %s", key)
	}
	info, err := ReadServiceConfig(g)
	if err != nil {
		return err
	}
	switch key {
	case "disabled":
		info.Disabled = nil
	case "remote":
		if info.Remote != nil {
			t := true
			info.RemoteAccepted = &t
		}
		info.Remote = nil
	case "hostname":
		info.Hostname = nil
	case "port":
		info.Port = nil
	case "password":
		info.Password = nil
	case "cors":
		info.Cors = nil
	case "env":
		if name == "" {
			return errors.New("Usage: dz-harness service unset env <key>")
		}
		if info.Env != nil {
			delete(info.Env, name)
			if len(info.Env) == 0 {
				info.Env = nil
			}
		}
	}
	return WriteServiceConfig(g, info)
}

// ProcessEnv returns env map without XDG_STATE_HOME so registration paths remain consistent.
func ProcessEnv(env map[string]string) map[string]string {
	if len(env) == 0 {
		return nil
	}
	out := make(map[string]string, len(env))
	for k, v := range env {
		if k == "XDG_STATE_HOME" {
			continue
		}
		out[k] = v
	}
	return out
}
