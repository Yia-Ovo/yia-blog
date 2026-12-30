package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const staticValidConfig = `server:
  http_host: 127.0.0.1
  http_port: 8081
  env: prod
  shutdown_timeout: 10s
gin:
  mode: release
mysql:
  host: unresolvable.example.invalid
  port: 13306
  user: synthetic-user
  database: synthetic-data
redis:
  addr: unresolvable.example.invalid:16379
  db_index: 0
  dial_timeout: 2s
jwt:
  custom_secret: synthetic-user-secret-with-at-least-32-bytes
  admin_secret: synthetic-admin-secret-with-at-least-32-bytes
  expire_hour: 2h
logger:
  path: TARGET_DIRECTORY
`

func staticReportFailed(r report) bool {
	for _, item := range r.Checks {
		if item.Status == "fail" {
			return true
		}
	}
	return false
}

func TestStaticConfigurationIsReadOnlyAndDoesNotContactServices(t *testing.T) {
	dir := t.TempDir()
	logDir := filepath.Join(dir, "must-not-exist")
	data := strings.ReplaceAll(staticValidConfig, "TARGET_DIRECTORY", filepath.ToSlash(logDir))
	path := filepath.Join(dir, "synthetic.yaml")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	r := inspectConfiguration(path)
	if staticReportFailed(r) {
		t.Fatalf("valid static configuration rejected: %+v", r.Checks)
	}
	if _, err := os.Stat(logDir); !os.IsNotExist(err) {
		t.Fatal("static check created a log directory")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != data {
		t.Fatal("static check rewrote configuration")
	}
	encoded, _ := json.Marshal(r)
	for _, secret := range []string{"synthetic-user-secret", "synthetic-admin-secret", "unresolvable", "synthetic-user"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("static report leaked config value %q", secret)
		}
	}
}

func TestStaticConfigurationRejectsUnsafeProductionAndRedactsParseErrors(t *testing.T) {
	for _, sample := range []struct{ name, before, after string }{
		{"missing-mysql", "mysql:", "unused_mysql:"},
		{"public-listener", "http_host: 127.0.0.1", "http_host: 0.0.0.0"},
		{"pprof", "env: prod", "env: prod\n  enable_pprof: true"},
		{"placeholder", "synthetic-user-secret-with-at-least-32-bytes", "REPLACE_WITH_RANDOM_USER_SECRET"},
		{"bad-duration", "expire_hour: 2h", "expire_hour: secret-value-must-not-leak"},
		{"duplicate-field", "http_port: 8081", "http_port: 8081\n  http_port: 8082"},
		{"credential-cors", "mode: release", "mode: release\n  cors:\n    enabled: true\n    allow_credentials: true\n    allow_origins: ['*']"},
	} {
		t.Run(sample.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "synthetic.yaml")
			if err := os.WriteFile(path, []byte(strings.Replace(staticValidConfig, sample.before, sample.after, 1)), 0600); err != nil {
				t.Fatal(err)
			}
			r := inspectConfiguration(path)
			if !staticReportFailed(r) {
				t.Fatal("unsafe or invalid configuration accepted")
			}
			raw, _ := json.Marshal(r)
			if strings.Contains(string(raw), "secret-value-must-not-leak") {
				t.Fatal("raw parse error leaked a credential")
			}
		})
	}
}

func TestStaticModelChecksOnlyInspectNamedKeyWithoutCallingProvider(t *testing.T) {
	path := filepath.Join(t.TempDir(), "synthetic.yaml")
	data := staticValidConfig + `ai:
  enabled: true
  models:
    - enabled: true
      id: extra
      model: synthetic-model
      protocol: chat_completions
      base_url: https://unresolvable.example.invalid/v1
      api_key_env: YIA_STATIC_TEST_API_KEY
`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("YIA_STATIC_TEST_API_KEY", "")
	if !staticReportFailed(inspectConfiguration(path)) {
		t.Fatal("missing configured model key accepted")
	}
	t.Setenv("YIA_STATIC_TEST_API_KEY", "synthetic-provider-credential-never-output")
	r := inspectConfiguration(path)
	if staticReportFailed(r) {
		t.Fatalf("valid local model configuration rejected: %+v", r.Checks)
	}
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "synthetic-provider-credential") {
		t.Fatal("model key leaked")
	}
}
