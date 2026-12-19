package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	sessionCookieSeconds = 400 * 24 * 60 * 60
	fileTicketTTLSeconds = 60 * 60
	sessionKeyLabel      = "opencode-session-v1"
	fileTicketKeyLabel   = "opencode-machine-file-v1"
)

// AuthConfig configures server authentication.
type AuthConfig struct {
	Username string
	Password string
}

func equalSecret(actual, expected string) bool {
	ha := sha256.Sum256([]byte(actual))
	hb := sha256.Sum256([]byte(expected))
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}

func signToken(password, payload, label string) string {
	macKey := hmac.New(sha256.New, []byte(password))
	_, _ = macKey.Write([]byte(label))
	derived := macKey.Sum(nil)

	mac := hmac.New(sha256.New, derived)
	_, _ = mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// IssueSessionToken mints a signed session token matching OpenCode's `<seconds>.<mac>` format.
func (a AuthConfig) IssueSessionToken(now time.Time) string {
	if a.Password == "" {
		return ""
	}
	stamp := strconv.FormatInt(now.Unix()+sessionCookieSeconds, 10)
	return fmt.Sprintf("%s.%s", stamp, signToken(a.Password, stamp, sessionKeyLabel))
}

// VerifySessionToken validates a signed session token and rejects expired tokens.
func (a AuthConfig) VerifySessionToken(token string) bool {
	if a.Password == "" {
		return false
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return false
	}
	exp, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return false
	}
	if time.Now().Unix() > exp {
		return false
	}
	expected := signToken(a.Password, parts[0], sessionKeyLabel)
	return subtle.ConstantTimeCompare([]byte(parts[1]), []byte(expected)) == 1
}

// Authorized checks HTTP Basic Auth or Bearer token against password or signed session token.
func (a AuthConfig) Authorized(r *http.Request) bool {
	if a.Password == "" {
		return true
	}
	user, pass, ok := r.BasicAuth()
	if ok {
		if user != a.Username {
			return false
		}
		return equalSecret(pass, a.Password) || a.VerifySessionToken(pass)
	}
	authz := r.Header.Get("Authorization")
	if strings.HasPrefix(authz, "Bearer ") {
		tok := strings.TrimPrefix(authz, "Bearer ")
		return equalSecret(tok, a.Password) || a.VerifySessionToken(tok)
	}
	return false
}
