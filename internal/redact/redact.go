// Package redact hides secrets in log data before it reaches the screen.
//
// Nango logs can carry request headers, URLs and bodies. The UI shows them only
// after passing them through this package; nothing is unmasked on demand.
package redact

import (
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// Mask replaces a hidden value.
const Mask = "••••••"

var sensitiveHeaders = map[string]bool{
	"authorization":       true,
	"proxy-authorization": true,
	"cookie":              true,
	"set-cookie":          true,
	"x-api-key":           true,
	"api-key":             true,
	"apikey":              true,
	"x-auth-token":        true,
	"x-access-token":      true,
	"x-csrf-token":        true,
	"x-nango-signature":   true,
	"x-hub-signature":     true,
	"x-hub-signature-256": true,
	"x-slack-signature":   true,
	"connection-config":   true,
}

// sensitiveWords mark a header, query parameter or JSON key as secret when
// they appear anywhere in its lowercase name.
var sensitiveWords = []string{"token", "secret", "password", "passwd", "credential", "signature", "api_key", "apikey", "api-key", "private_key", "client_secret", "sessionid", "session_id", "authorization", "cookie"}

// IsSensitiveName reports whether a header, parameter or key name looks secret.
func IsSensitiveName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if sensitiveHeaders[n] {
		return true
	}
	for _, w := range sensitiveWords {
		if strings.Contains(n, w) {
			return true
		}
	}
	return false
}

// Header masks one header value, keeping an auth scheme such as "Bearer".
func Header(name, value string) string {
	if !IsSensitiveName(name) {
		return Text(value)
	}
	if scheme, _, ok := strings.Cut(value, " "); ok && isAuthScheme(scheme) {
		return scheme + " " + Mask
	}
	return Mask
}

// Headers returns masked headers sorted by name.
func Headers(h map[string]string) [][2]string {
	names := make([]string, 0, len(h))
	for k := range h {
		names = append(names, k)
	}
	sort.Strings(names)
	out := make([][2]string, 0, len(names))
	for _, k := range names {
		out = append(out, [2]string{k, Header(k, h[k])})
	}
	return out
}

func isAuthScheme(s string) bool {
	switch strings.ToLower(s) {
	case "bearer", "basic", "token", "digest", "bot":
		return true
	}
	return false
}

// URL masks secret query parameters and user info in a URL.
func URL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.RawQuery == "" && u.User == nil) {
		return Text(raw)
	}
	if u.User != nil {
		u.User = url.User(Mask)
	}
	if u.RawQuery != "" {
		q := u.Query()
		for k := range q {
			if IsSensitiveName(k) || k == "key" || k == "code" || k == "sig" {
				q[k] = []string{Mask}
			}
		}
		// Encode sorts keys; keep the mask readable instead of percent-encoded.
		u.RawQuery = strings.ReplaceAll(q.Encode(), url.QueryEscape(Mask), Mask)
	}
	return u.String()
}

// Value masks secrets inside a decoded JSON value (body, payload, meta).
// It returns a copy; the input is not modified.
func Value(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			if IsSensitiveName(k) {
				if val == nil {
					out[k] = nil
				} else {
					out[k] = Mask
				}
				continue
			}
			out[k] = Value(val)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = Value(val)
		}
		return out
	case string:
		return Text(t)
	}
	return v
}

var tokenPatterns = []*regexp.Regexp{
	// Authorization schemes inside free text.
	regexp.MustCompile(`(?i)\b(bearer|basic|token)\s+[A-Za-z0-9\-._~+/]{8,}=*`),
	// Well-known provider token prefixes: GitHub, Slack, Stripe, Google, OpenAI-style.
	regexp.MustCompile(`\b(gh[pousr]_[A-Za-z0-9]{16,}|github_pat_[A-Za-z0-9_]{16,}|xox[abposr]-[A-Za-z0-9-]{10,}|sk_(live|test)_[A-Za-z0-9]{10,}|ya29\.[A-Za-z0-9\-_]{10,}|sk-[A-Za-z0-9\-_]{20,})`),
	// JSON web tokens.
	regexp.MustCompile(`\beyJ[A-Za-z0-9\-_]{8,}\.[A-Za-z0-9\-_]{8,}\.[A-Za-z0-9\-_]{8,}`),
}

// Text masks token-looking substrings in free text such as log messages.
func Text(s string) string {
	for i, re := range tokenPatterns {
		if i == 0 {
			s = re.ReplaceAllStringFunc(s, func(m string) string {
				scheme, _, _ := strings.Cut(m, " ")
				return scheme + " " + Mask
			})
			continue
		}
		s = re.ReplaceAllString(s, Mask)
	}
	return s
}
