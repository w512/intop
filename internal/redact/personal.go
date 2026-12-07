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
	// Client IP headers that Nango records on incoming requests.
	"x-forwarded-for": true, "x-real-ip": true, "x-client-ip": true,
	"cf-connecting-ip": true, "true-client-ip": true, "forwarded": true,
}

// personNames are keys that hold a person's name only in an object that
// describes a person, e.g. a Notion user {"type":"person","name":…}; on
// their own they usually name an integration, error or record.
var personNames = map[string]bool{"name": true}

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
		person := isPerson(t)
		out := make(map[string]any, len(t))
		for k, val := range t {
			if (IsPersonalName(k) || person && personNames[strings.ToLower(k)]) && val != nil {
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

// isPerson reports whether an object describes a person: it has a
// personal field or a person or user type.
func isPerson(m map[string]any) bool {
	for k := range m {
		if IsPersonalName(k) {
			return true
		}
	}
	t, _ := m["type"].(string)
	return t == "person" || t == "user"
}

// jsonField matches "key": "value" in JSON kept as text, such as a
// truncated response Nango stores in operation meta. The value may be cut
// off without its closing quote.
var jsonField = regexp.MustCompile(`"([A-Za-z0-9_.\-]+)"\s*:\s*"((?:[^"\\]|\\.)*)("|$)`)

var personInText = regexp.MustCompile(`"type"\s*:\s*"(person|user)"`)

// PersonalText hides email addresses in free text, and personal fields of
// JSON embedded in it.
func PersonalText(s string) string {
	if strings.Contains(s, `"`) {
		person := personInText.MatchString(s)
		s = jsonField.ReplaceAllStringFunc(s, func(f string) string {
			m := jsonField.FindStringSubmatch(f)
			key := strings.ToLower(m[1])
			if IsPersonalName(key) || person && personNames[key] {
				return `"` + m[1] + `":"` + Hidden + m[3]
			}
			return f
		})
	}
	return emailPattern.ReplaceAllString(s, Hidden)
}
