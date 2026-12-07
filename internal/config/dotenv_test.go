package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadDotEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	content := `# comment
NT_TEST_PLAIN=abc
export NT_TEST_EXPORTED=def
NT_TEST_QUOTED="with # hash"
NT_TEST_SINGLE='single'
NT_TEST_COMMENTED=value # trailing
NT_TEST_PRESET=from-file
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NT_TEST_PRESET", "from-env")
	for _, k := range []string{"NT_TEST_PLAIN", "NT_TEST_EXPORTED", "NT_TEST_QUOTED", "NT_TEST_SINGLE", "NT_TEST_COMMENTED"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}

	if err := LoadDotEnv(path); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"NT_TEST_PLAIN":     "abc",
		"NT_TEST_EXPORTED":  "def",
		"NT_TEST_QUOTED":    "with # hash",
		"NT_TEST_SINGLE":    "single",
		"NT_TEST_COMMENTED": "value",
		"NT_TEST_PRESET":    "from-env",
	}
	for k, v := range want {
		if got := os.Getenv(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
}

func TestLoadDotEnvMissingFile(t *testing.T) {
	if err := LoadDotEnv(filepath.Join(t.TempDir(), "nope")); err != nil {
		t.Fatal(err)
	}
}

func TestLoadDotEnvBadLineHidesValue(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	os.WriteFile(path, []byte("NT_OK=1\nsecret-value-without-key\n"), 0o600)
	t.Setenv("NT_OK", "")
	err := LoadDotEnv(path)
	if err == nil || !strings.Contains(err.Error(), ":2:") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "secret-value") {
		t.Fatal("errors must not echo file contents")
	}
}
