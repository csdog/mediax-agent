package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func isolatedHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("MEDIAX_HOME", filepath.Join(home, ".mediax"))
	for _, name := range []string{"MEDIAX_MCP_URL", "MEDIAX_MCP_TOKEN", "MEDIAX_MCP_CONFIG", "MEDIAX_CLI_CONFIG"} {
		t.Setenv(name, "")
	}
	t.Setenv("MEDIAX_NO_UPDATE_CHECK", "1")
	return home
}

func cliJSON(t *testing.T, args ...string) (int, result) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(append(args, "--json"), &stdout, &stderr)
	if strings.Contains(stdout.String()+stderr.String(), "cli-test-secret") {
		t.Fatal("CLI printed the MCP token")
	}
	var decoded result
	if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid CLI output: %s, stderr=%s: %v", &stdout, &stderr, err)
	}
	if decoded.OK != (code == 0) || decoded.Version != version {
		t.Fatalf("unexpected envelope: %+v, exit %d", decoded, code)
	}
	return code, decoded
}

func TestDynamicMCPCommands(t *testing.T) {
	home := isolatedHome(t)
	var schemaVersion, listRequests atomic.Int32
	schemaVersion.Store(1)
	calls := make(chan map[string]any, 32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/mcp" || req.Header.Get("Authorization") != "Bearer cli-test-secret" {
			t.Errorf("wrong MCP path or token: %s", req.URL.Path)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if req.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if req.Method != http.MethodPost || !strings.Contains(req.Header.Get("Accept"), "text/event-stream") {
			t.Errorf("invalid MCP request: %s", req.Method)
		}
		var message struct {
			ID     int
			Method string
			Params map[string]any
		}
		if err := json.NewDecoder(req.Body).Decode(&message); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if message.Method != "initialize" && (req.Header.Get("Mcp-Session-Id") != "test-session" || req.Header.Get("MCP-Protocol-Version") != protocolVersion) {
			t.Error("missing negotiated MCP session or version")
		}
		body := ""
		switch message.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "test-session")
			body = `{"protocolVersion":"` + protocolVersion + `","capabilities":{"tools":{}}}`
		case "notifications/initialized":
			if message.ID != 0 {
				t.Error("notification must not have a request ID")
			}
			w.WriteHeader(http.StatusAccepted)
			return
		case "tools/list":
			listRequests.Add(1)
			if message.Params["cursor"] == nil {
				body = `{"tools":[{"name":"task_create","inputSchema":{"type":"object","properties":{"body":{"type":"string"}},"required":["body"]}},{"name":"task_reschedule","inputSchema":{"type":"object","properties":{"taskId":{"type":"string"},"scheduledAt":{"type":"string"}},"required":["taskId","scheduledAt"]}}],"nextCursor":"page-two"}`
			} else if schemaVersion.Load() == 1 {
				body = `{"tools":[{"name":"an_unlisted_tool","description":"Published by Desktop","inputSchema":{"type":"object","properties":{"accountId":{"type":"string"},"limit":{"type":"integer"},"details":{"type":"object"},"enabled":{"type":"boolean"},"title":{"anyOf":[{"type":"string"},{"type":"null"}]}},"required":["accountId","limit"]}}]}`
			} else {
				body = `{"tools":[{"name":"an_unlisted_tool","inputSchema":{"type":"object","properties":{"cursor":{"type":"string"}},"required":["cursor"]}}]}`
			}
		case "tools/call":
			calls <- message.Params
			if message.Params["arguments"].(map[string]any)["cursor"] == "fail" {
				body = `{"isError":true,"structuredContent":{"error":{"message":"任务已关闭 cli-test-secret"}}}`
			} else {
				body = `{"structuredContent":{"data":{"id":"success"}}}`
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/message\"}\n\ndata: {\"jsonrpc\":\"2.0\",\"id\":%d,\"result\":%s}\n\n", message.ID, body)
			return
		default:
			t.Errorf("unexpected RPC method: %s", message.Method)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":%s}`, message.ID, body)
	}))
	defer server.Close()
	writeTestFile(t, filepath.Join(agentHome(), "mcp.json"), fmt.Sprintf(`{"url":%q,"token":"cli-test-secret"}`, server.URL+"/mcp"))

	for range 2 {
		if code := run([]string{"--prime-mcp-tools"}, io.Discard, io.Discard); code != 0 {
			t.Fatalf("cache priming failed: %d", code)
		}
	}
	if !exists(cliSettingsPath()) || listRequests.Load() != 2 {
		t.Fatalf("install must write settings and fetch the two tool pages only once: %d requests", listRequests.Load())
	}
	if code, report := cliJSON(t, "doctor"); code != 0 || report.Data == nil {
		t.Fatalf("doctor failed: %+v", report)
	}
	if code, listed := cliJSON(t, "tools"); code != 0 || len(listed.Data.([]any)) != 3 {
		t.Fatalf("tools discovery missed a page: %+v", listed)
	}
	var help strings.Builder
	if code := run([]string{"an-unlisted-tool", "--help"}, &help, io.Discard); code != 0 || !strings.Contains(help.String(), "--account-id") || !strings.Contains(help.String(), "<integer> (required)") {
		t.Fatalf("unexpected generated help: %s", help.String())
	}
	code, output := cliJSON(t, "an-unlisted-tool", "--account-id", "007", "--limit", "2", "--enabled", "--details", `{"item":true}`, "--title", "123")
	if code != 0 || output.Data.(map[string]any)["id"] != "success" {
		t.Fatalf("dynamic tool failed: %+v", output)
	}
	checkCall(t, calls, "an_unlisted_tool", `{"accountId":"007","details":{"item":true},"enabled":true,"limit":2,"title":"123"}`)
	payload := filepath.Join(home, "publish payload.json")
	writeTestFile(t, payload, `{"body":"中文\n $()"}`)
	if code, output := cliJSON(t, "publish", "--file", payload); code != 0 || output.Action != "publish" {
		t.Fatalf("legacy publish failed: %+v", output)
	}
	checkCall(t, calls, "task_create", `{"body":"中文\n $()"}`)
	if code, output := cliJSON(t, "tasks", "reschedule", "task1", "--at", "2099-02-01T00:00:00Z"); code != 0 || output.Action != "tasks.reschedule" {
		t.Fatalf("legacy reschedule failed: %+v", output)
	}
	checkCall(t, calls, "task_reschedule", `{"scheduledAt":"2099-02-01T00:00:00Z","taskId":"task1"}`)

	schemaVersion.Store(2)
	if listRequests.Load() != 2 {
		t.Fatalf("cached commands fetched the tool list again: %d requests", listRequests.Load())
	}
	if code, output := cliJSON(t, "tools", "--refresh"); code != 0 {
		t.Fatalf("manual cache refresh failed: %+v", output)
	}
	if code, output := cliJSON(t, "an-unlisted-tool", "--account-id", "007"); code != 1 || output.Error == nil {
		t.Fatalf("CLI accepted a flag removed from Desktop: %+v", output)
	}
	if code, output := cliJSON(t, "call", "an_unlisted_tool", "--args-json", `{"cursor":"v2"}`); code != 0 {
		t.Fatalf("CLI did not recognize the updated schema: %+v", output)
	}
	checkCall(t, calls, "an_unlisted_tool", `{"cursor":"v2"}`)
	if code, output := cliJSON(t, "an-unlisted-tool", "--cursor", "fail"); code != 1 || output.Error == nil || output.Error.Message != "任务已关闭 [redacted]" {
		t.Fatalf("unexpected tool error: %+v", output)
	}
	checkCall(t, calls, "an_unlisted_tool", `{"cursor":"fail"}`)
	select {
	case call := <-calls:
		t.Fatalf("unexpected duplicate tool call: %+v", call)
	default:
	}
}

func checkCall(t *testing.T, calls <-chan map[string]any, name, arguments string) {
	t.Helper()
	select {
	case call := <-calls:
		body, _ := json.Marshal(call["arguments"])
		if call["name"] != name || string(body) != arguments {
			t.Fatalf("unexpected tool call %s %s", call["name"], body)
		}
	default:
		t.Fatal("expected a tool call")
	}
}

func TestMCPConfigAndRedirect(t *testing.T) {
	isolatedHome(t)
	file := filepath.Join(agentHome(), "mcp.json")
	writeTestFile(t, file, `{"url":"http://localhost:9/mcp","token":"cli-test-secret"}`)
	if resolved := resolveMCP(); resolved.source != "file" || resolved.config.URL != "http://localhost:9/mcp" {
		t.Fatal("did not resolve the Desktop MCP configuration")
	}
	t.Setenv("MEDIAX_MCP_TOKEN", "cli-test-secret")
	for _, remote := range []string{"https://localhost:9/mcp", "http://example.com:9/mcp", "http://localhost@127.0.0.1:9/mcp"} {
		t.Setenv("MEDIAX_MCP_URL", remote)
		if code, report := cliJSON(t, "doctor"); code != 1 || report.OK {
			t.Fatalf("doctor accepted remote or invalid URL %q", remote)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/mcp" {
			t.Error("MCP client followed a redirect")
		}
		http.Redirect(w, req, "/unexpected", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	t.Setenv("MEDIAX_MCP_URL", server.URL+"/mcp")
	if code, report := cliJSON(t, "tools", "--refresh"); code != 1 || report.Error == nil || !strings.Contains(report.Error.Message, "307") {
		t.Fatalf("expected a redirect error: %+v", report)
	}
}

func TestFailedToolRefreshPreservesCacheAndRecordsAttempt(t *testing.T) {
	isolatedHome(t)
	var slow atomic.Bool
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var message rpcMessage
		if err := json.NewDecoder(req.Body).Decode(&message); err != nil {
			t.Error(err)
			return
		}
		switch message.Method {
		case "initialize":
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"%s","capabilities":{"tools":{}}}}`, message.ID, protocolVersion)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			requests.Add(1)
			if slow.Load() {
				<-req.Context().Done()
				return
			}
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"cached_tool","inputSchema":{"type":"object"}}]}}`, message.ID)
		}
	}))
	defer server.Close()
	writeTestFile(t, cliSettingsPath(), `{"toolRefreshInterval":"1h","discoveryTimeout":"500ms","doctorTimeout":"250ms","toolCallTimeout":"0s"}`)
	settings, err := readCLISettings()
	if err != nil || settings.RefreshInterval != time.Hour || settings.DiscoveryTimeout != 500*time.Millisecond || settings.DoctorTimeout != 250*time.Millisecond {
		t.Fatalf("unexpected settings: %+v, %v", settings, err)
	}
	config := mcpConfig{URL: server.URL + "/mcp", Token: "cli-test-secret"}
	cache, err := refreshToolCache(config, settings, primeIfMissing)
	if err != nil || len(cache.Tools) != 1 {
		t.Fatalf("tool cache was not primed: %+v, %v", cache, err)
	}
	path := toolCachePath(config)
	cache.LastRequestedAt = time.Now().Add(-2 * time.Hour)
	if err := writeToolCache(path, cache); err != nil {
		t.Fatal(err)
	}
	slow.Store(true)
	if _, err := refreshToolCache(config, settings, refreshIfDue); err == nil {
		t.Fatal("refresh should have timed out")
	}
	recorded := readToolCache(path)
	if !recorded.LastRequestedAt.After(cache.LastRequestedAt) || len(recorded.Tools) != 1 || recorded.Tools[0].Name != "cached_tool" {
		t.Fatalf("failed refresh lost cache or request time: %+v", recorded)
	}
	if _, err := refreshToolCache(config, settings, refreshIfDue); err != nil || requests.Load() != 2 {
		t.Fatalf("failed refresh retried before the interval: %d requests, %v", requests.Load(), err)
	}
}

func TestVersion(t *testing.T) {
	var manifest struct{ Version string }
	content, err := os.ReadFile("../package.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(content, &manifest); err != nil || manifest.Version != version {
		t.Fatalf("CLI version %q differs from package version %q: %v", version, manifest.Version, err)
	}
}

func TestUpdateCache(t *testing.T) {
	isolatedHome(t)
	if err := os.Unsetenv("MEDIAX_NO_UPDATE_CHECK"); err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "" {
			t.Error("update check sent authorization")
		}
		if hits.Add(1) == 1 {
			_, _ = io.WriteString(w, `{"tag_name":"v99.0.0"}`)
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	t.Setenv("MEDIAX_UPDATE_URL", server.URL)
	path, site := updateLocation()
	refreshUpdateCache()
	refreshUpdateCache()
	cache := readUpdateCache(path, site)
	if hits.Load() != 1 || cache.LatestVersion == nil || !newerVersion(*cache.LatestVersion, version) {
		t.Fatalf("unexpected update cache: %+v (%d requests)", cache, hits.Load())
	}
	cache.CheckedAt = time.Now().Unix() - checkInterval
	writeTestFile(t, path, prettyJSON(cache))
	refreshUpdateCache()
	cache = readUpdateCache(path, site)
	if hits.Load() != 2 || cache.LatestVersion == nil || *cache.LatestVersion != "99.0.0" {
		t.Fatalf("cached version lost on update failure: %+v (%d requests)", cache, hits.Load())
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}
