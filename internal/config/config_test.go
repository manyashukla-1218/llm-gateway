package config

import "testing"

func TestLoadDefaults(t *testing.T) {
	t.Setenv("PORT", "")
	t.Setenv("OLLAMA_URL", "")

	cfg := Load()

	if cfg.Port != "8080" {
		t.Errorf("Port = %q, want 8080", cfg.Port)
	}
	if cfg.OllamaURL != "http://localhost:11434" {
		t.Errorf("OllamaURL = %q, want default", cfg.OllamaURL)
	}
}

func TestLoadFromEnv(t *testing.T) {
	t.Setenv("PORT", "9090")
	t.Setenv("GROQ_API_KEY", "test-key")

	cfg := Load()

	if cfg.Port != "9090" {
		t.Errorf("Port = %q, want 9090", cfg.Port)
	}
	if cfg.GroqAPIKey != "test-key" {
		t.Errorf("GroqAPIKey = %q, want test-key", cfg.GroqAPIKey)
	}
}
func TestParseKeys(t *testing.T) {
	got := parseKeys(" alice:key-1 , bob:key-2 ,broken, :nokey, noname:,alice2:a:b")

	want := map[string]string{"key-1": "alice", "key-2": "bob", "a:b": "alice2"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for k, name := range want {
		if got[k] != name {
			t.Errorf("key %q: got %q, want %q", k, got[k], name)
		}
	}
}

func TestParseKeysEmpty(t *testing.T) {
	if got := parseKeys(""); len(got) != 0 {
		t.Errorf("got %v, want empty map", got)
	}
}

func TestGetEnvInt(t *testing.T) {
	t.Setenv("N_OK", "7")
	t.Setenv("N_BAD", "abc")
	t.Setenv("N_NEG", "-3")

	if got := getEnvInt("N_OK", 1); got != 7 {
		t.Errorf("valid: got %d, want 7", got)
	}
	if got := getEnvInt("N_BAD", 1); got != 1 {
		t.Errorf("invalid: got %d, want fallback 1", got)
	}
	if got := getEnvInt("N_NEG", 1); got != 1 {
		t.Errorf("negative: got %d, want fallback 1", got)
	}
	if got := getEnvInt("N_MISSING", 9); got != 9 {
		t.Errorf("missing: got %d, want fallback 9", got)
	}
}
func TestDatabasePathDefaultAndOverride(t *testing.T) {
	t.Setenv("DATABASE_PATH", "")
	if got := Load().DatabasePath; got != "data/gateway.db" {
		t.Errorf("default = %q, want data/gateway.db", got)
	}

	t.Setenv("DATABASE_PATH", "other/usage.db")
	if got := Load().DatabasePath; got != "other/usage.db" {
		t.Errorf("override = %q, want other/usage.db", got)
	}
}
