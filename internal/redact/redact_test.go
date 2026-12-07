package redact

import (
	"strings"
	"testing"
)

func TestHeader(t *testing.T) {
	cases := []struct{ name, value, want string }{
		{"Authorization", "Bearer ghp_abcdefghijklmnopqrstuvwxyz", "Bearer " + Mask},
		{"authorization", "Basic dXNlcjpwYXNz", "Basic " + Mask},
		{"Cookie", "session=abc", Mask},
		{"X-Api-Key", "k_123", Mask},
		{"X-Custom-Token", "abc", Mask},
		{"Content-Type", "application/json", "application/json"},
		{"Accept", "*/*", "*/*"},
	}
	for _, c := range cases {
		if got := Header(c.name, c.value); got != c.want {
			t.Errorf("Header(%q, %q) = %q, want %q", c.name, c.value, got, c.want)
		}
	}
}

func TestHeadersSorted(t *testing.T) {
	got := Headers(map[string]string{"b": "2", "Authorization": "Bearer x", "a": "1"})
	if got[0][0] != "Authorization" || got[0][1] != "Bearer "+Mask || got[1][0] != "a" {
		t.Fatalf("Headers = %v", got)
	}
}

func TestURL(t *testing.T) {
	got := URL("https://user:pass@api.example.com/v1/x?access_token=secret123&limit=10&key=abc")
	for _, leak := range []string{"secret123", "pass", "abc"} {
		if strings.Contains(got, leak) {
			t.Fatalf("URL leaks %q: %s", leak, got)
		}
	}
	if !strings.Contains(got, "limit=10") {
		t.Fatalf("URL dropped a harmless parameter: %s", got)
	}
	if plain := "https://api.example.com/v1/x"; URL(plain) != plain {
		t.Fatalf("URL changed a plain URL: %s", URL(plain))
	}
}

func TestValue(t *testing.T) {
	in := map[string]any{
		"refresh_token": "1//abc",
		"client_secret": "s",
		"nested":        []any{map[string]any{"password": "p", "name": "ok"}},
		"title":         "hello",
		"author":        "someone",
	}
	out := Value(in).(map[string]any)
	if out["refresh_token"] != Mask || out["client_secret"] != Mask {
		t.Fatalf("secrets not masked: %v", out)
	}
	nested := out["nested"].([]any)[0].(map[string]any)
	if nested["password"] != Mask || nested["name"] != "ok" {
		t.Fatalf("nested = %v", nested)
	}
	if out["title"] != "hello" || out["author"] != "someone" {
		t.Fatalf("harmless keys changed: %v", out)
	}
	if in["refresh_token"] != "1//abc" {
		t.Fatal("input must not be modified")
	}
}

func TestText(t *testing.T) {
	in := "call failed with Bearer abcdefghijklmnop and token ghp_ABCDEFGHIJKLMNOPQRSTUVWX, jwt eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U"
	got := Text(in)
	for _, leak := range []string{"abcdefghijklmnop", "ghp_ABC", "eyJhbGci"} {
		if strings.Contains(got, leak) {
			t.Fatalf("Text leaks %q: %s", leak, got)
		}
	}
	if !strings.Contains(got, "Bearer "+Mask) {
		t.Fatalf("scheme must be kept: %s", got)
	}
	if plain := "403 — insufficient permissions"; Text(plain) != plain {
		t.Fatalf("Text changed plain text: %s", Text(plain))
	}
}

func TestPersonal(t *testing.T) {
	in := map[string]any{
		"connectSession": map[string]any{"user": map[string]any{"id": "u1", "displayName": "Jane Roe", "email": "jane@example.com"}},
		"browser":        map[string]any{"name": "Chrome"},
		"note":           "contact jane@example.com",
	}
	out := Personal(in).(map[string]any)
	user := out["connectSession"].(map[string]any)["user"].(map[string]any)
	if user["displayName"] != Hidden || user["email"] != Hidden || user["id"] != "u1" {
		t.Fatalf("user = %v", user)
	}
	if out["browser"].(map[string]any)["name"] != "Chrome" {
		t.Fatal("non-personal names must stay")
	}
	if strings.Contains(out["note"].(string), "jane@") {
		t.Fatalf("email in text not hidden: %v", out["note"])
	}
}

func TestIsPersonalNamePrefixed(t *testing.T) {
	for _, k := range []string{"end_user_email", "end_user_display_name", "user.email", "Email"} {
		if !IsPersonalName(k) {
			t.Errorf("%s should be personal", k)
		}
	}
	for _, k := range []string{"end_user_id", "origin", "plan", "browser.name"} {
		if IsPersonalName(k) {
			t.Errorf("%s should not be personal", k)
		}
	}
}

func TestPersonalEmbeddedJSON(t *testing.T) {
	// Nango keeps a truncated action response as a string in operation meta.
	in := `{"users":[{"id":"42ceeb9b","type":"person","name":"Jane Roe","email":"ja`
	out := PersonalText(in)
	if strings.Contains(out, "Jane Roe") || strings.Contains(out, `"email":"ja`) {
		t.Fatalf("personal fields leak: %s", out)
	}
	if !strings.Contains(out, `"id":"42ceeb9b"`) || !strings.Contains(out, `"name":"`+Hidden+`"`) {
		t.Fatalf("other fields should stay: %s", out)
	}
	// A name that does not belong to a person stays.
	if got := PersonalText(`{"name":"NangoError","message":"boom"}`); got != `{"name":"NangoError","message":"boom"}` {
		t.Fatalf("non-person name hidden: %s", got)
	}
}

func TestPersonalObjects(t *testing.T) {
	v := Personal(map[string]any{
		"person":          map[string]any{"type": "person", "name": "Jane Roe", "id": "u1"},
		"error":           map[string]any{"name": "NangoError"},
		"x-forwarded-for": "203.0.113.7",
		"X-Real-IP":       "203.0.113.7",
	}).(map[string]any)
	if v["person"].(map[string]any)["name"] != Hidden || v["person"].(map[string]any)["id"] != "u1" {
		t.Fatalf("person name: %v", v["person"])
	}
	if v["error"].(map[string]any)["name"] != "NangoError" {
		t.Fatal("error name should stay")
	}
	if v["x-forwarded-for"] != Hidden || v["X-Real-IP"] != Hidden {
		t.Fatalf("client IP headers should be hidden: %v", v)
	}
}
