package redact

import (
	"regexp"
	"strings"
)

// Hidden replaces personal data that the user has not chosen to reveal.
const Hidden = "‹hidden, press u›"

// personalKeys are JSON keys that hold personal data. Nango puts e.g.
// connectSession.user.displayName and .email into operation meta.
var personalKeys = map[string]bool{
	"email": true, "e-mail": true, "emailaddress": true, "email_address": true,
	"displayname": true, "display_name": true, "fullname": true, "full_name": true,
	"firstname": true, "first_name": true, "lastname": true, "last_name": true,
	"username": true, "user_name": true,
	"phone": true, "phonenumber": true, "phone_number": true,
	"ip": true, "ipaddress": true, "ip_address": true, "address": true,
}

var emailPattern = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)

// IsPersonalName reports whether a key looks like personal data, including
// prefixed forms such as end_user_email or end_user_display_name, which
// Nango uses in connection tags.
func IsPersonalName(name string) bool {
	n := strings.ToLower(name)
	if personalKeys[n] {
		return true
	}
	for k := range personalKeys {
		if strings.HasSuffix(n, "_"+k) || strings.HasSuffix(n, "."+k) {
			return true
		}
	}
	return false
}

// Personal hides personal data inside a decoded JSON value: values under
// personal keys and anything shaped like an email address. It returns a copy.
func Personal(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			if IsPersonalName(k) && val != nil {
				out[k] = Hidden
				continue
			}
			out[k] = Personal(val)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = Personal(val)
		}
		return out
	case string:
		return PersonalText(t)
	}
	return v
}

// PersonalText hides email addresses in free text.
func PersonalText(s string) string { return emailPattern.ReplaceAllString(s, Hidden) }
