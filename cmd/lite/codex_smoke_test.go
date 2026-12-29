package main

import (
	"context"

	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Optional offline check with a real Codex client and synthetic Chat frames.
func TestCodexCLI(t *testing.T) {
	if os.Getenv("WBLITE_TEST_CODEX") != "1" {
		t.Skip("set WBLITE_TEST_CODEX=1 to test local codex")
	}
	dir := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" || r.Method != "POST" {
			http.NotFound(w, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		_, custom, err := responsesToChat(raw)
		if err != nil {
			t.Error(err)
			http.Error(w, "invalid", 400)
			return
		}
		frames := `data: {"choices":[{"delta":{"content":"LOCAL_TEST_OK"},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"
		if err := writeResponse(w, strings.NewReader(frames), "test", true, nil, custom); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	cfg := fmt.Sprintf(`model="test"
model_provider="localtest"
[model_providers.localtest]
name="Local test"
base_url="%s/v1"
wire_api="responses"
env_key="LOCAL_TEST_KEY"
request_max_retries=0
stream_max_retries=0
`, srv.URL)
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "codex", "exec", "--ephemeral", "--skip-git-repo-check", "--sandbox", "read-only", "ping")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CODEX_HOME="+dir, "LOCAL_TEST_KEY=offline")
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "LOCAL_TEST_OK") {
		t.Fatalf("%v %.1000s", err, out)
	}
}
