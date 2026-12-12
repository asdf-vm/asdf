package webui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/asdf-vm/asdf/internal/config"
)

func TestActionArgs(t *testing.T) {
	for _, a := range []actionRequest{
		{Action: "install", Name: "../python", Version: "3.12"},
		{Action: "install", Name: "python", Version: "--help"},
		{Action: "install", Name: "python", Version: "3.12; touch /tmp/oops"},
		{Action: "set", Name: "python", Version: "3.12", Scope: "unknown"},
		{Action: "exec", Name: "python", Version: "3.12"},
	} {
		if _, err := actionArgs(a); err == nil {
			t.Errorf("accepted invalid action: %+v", a)
		}
	}
	args, err := actionArgs(actionRequest{Action: "set", Name: "nodejs", Version: "22.0.0", Scope: "home"})
	if err != nil || strings.Join(args, " ") != "set --home nodejs 22.0.0" {
		t.Fatalf("unexpected command: %v %v", args, err)
	}
}

func testServer(t *testing.T) *server {
	t.Helper()
	root := t.TempDir()
	return &server{host: "127.0.0.1:9630", token: "test-token", dir: root, conf: config.Config{DataDir: root, DefaultToolVersionsFilename: ".tool-versions"}}
}

func request(s *server, method, path, body, host, token, origin string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://"+host+path, strings.NewReader(body))
	r.Header.Set("X-ASDF-Token", token)
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	w := httptest.NewRecorder()
	s.handler(context.Background()).ServeHTTP(w, r)
	return w
}

func TestRequestProtection(t *testing.T) {
	s := testServer(t)
	cases := []struct {
		path, host, token, origin string
		status                    int
	}{
		{"/api/state", s.host, "", "", 403},
		{"/api/state", "attacker.example", s.token, "", 403},
		{"/api/state", s.host, s.token, "https://attacker.example", 403},
		{"/api/state", s.host, s.token, "", 200},
		{"/", s.host, "", "", 200},
		{"/i18n.js", s.host, "", "", 200},
		{"/missing", s.host, "", "", 404},
	}
	for _, c := range cases {
		w := request(s, "GET", c.path, "", c.host, c.token, c.origin)
		if w.Code != c.status {
			t.Errorf("%+v got %d: %s", c, w.Code, w.Body.String())
		}
	}
	page := request(s, "GET", "/", "", s.host, "", "")
	if !strings.Contains(page.Body.String(), `content="test-token"`) || strings.Contains(page.Body.String(), "__TOKEN__") {
		t.Fatal("page missing session token")
	}
}

func TestStateResolvesRealProject(t *testing.T) {
	t.Setenv("ASDF_NODEJS_VERSION", "")
	s := testServer(t)
	for _, dir := range []string{"plugins/nodejs", "installs/nodejs/22.0.0", "installs/nodejs/20.0.0"} {
		if err := os.MkdirAll(filepath.Join(s.dir, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(s.dir, ".tool-versions"), []byte("nodejs 22.0.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	w := request(s, "GET", "/api/state", "", s.host, s.token, "")
	var result struct {
		Tools []tool `json:"tools"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Tools) != 1 || len(result.Tools[0].Installed) != 2 || len(result.Tools[0].Current) != 1 || result.Tools[0].Current[0] != "22.0.0" {
		t.Fatalf("unexpected state: %+v", result)
	}
	if len(result.Tools[0].Missing) != 0 {
		t.Fatal("installed version reported as missing")
	}
	if err := os.WriteFile(filepath.Join(s.dir, ".tool-versions"), []byte("nodejs 24.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w = request(s, "GET", "/api/state", "", s.host, s.token, "")
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Tools[0].Missing) != 1 || result.Tools[0].Missing[0] != "24.0.0" {
		t.Fatal("missing configured version was not detected")
	}
}

func TestActionJobLifecycle(t *testing.T) {
	s := testServer(t)
	s.executable = filepath.Join(s.dir, "fake-asdf")
	script := "#!/bin/sh\nprintf 'command: %s %s %s\\n' \"$1\" \"$2\" \"$3\"\nexit 1\n"
	if err := os.WriteFile(s.executable, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	s.job.Running = true
	body := `{"action":"install","name":"nodejs","version":"22.0.0"}`
	if w := request(s, "POST", "/api/action", body, s.host, s.token, ""); w.Code != http.StatusConflict {
		t.Fatalf("concurrent command accepted: %d", w.Code)
	}
	s.job.Running = false
	if w := request(s, "POST", "/api/action", body, s.host, s.token, ""); w.Code != http.StatusAccepted {
		t.Fatalf("command rejected: %d %s", w.Code, w.Body.String())
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		result := s.job
		s.mu.Unlock()
		if !result.Running {
			if result.Error == "" || !strings.Contains(result.Output, "command: install nodejs 22.0.0") {
				t.Fatalf("missing failure/output: %+v", result)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("job did not finish")
}

func TestSilentActionProducesActivityLog(t *testing.T) {
	s := testServer(t)
	s.executable = filepath.Join(s.dir, "fake-asdf")
	if err := os.WriteFile(s.executable, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	body := `{"action":"set","name":"java","version":"openjdk-17.0.2","scope":"project"}`
	if w := request(s, "POST", "/api/action", body, s.host, s.token, ""); w.Code != http.StatusAccepted {
		t.Fatalf("command rejected: %d %s", w.Code, w.Body.String())
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		w := request(s, "GET", "/api/job", "", s.host, s.token, "")
		var result job
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if !result.Running {
			if result.Error != "" || !strings.Contains(result.Output, "$ asdf set java openjdk-17.0.2\n") || !strings.Contains(result.Output, "[Process completed successfully]") {
				t.Fatalf("missing activity log: %+v", result)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("job did not finish")
}

func TestJobOutputBounded(t *testing.T) {
	s := testServer(t)
	writer := jobWriter{s}
	data := []byte(strings.Repeat("x", 2*1024*1024))
	n, err := writer.Write(data)
	if err != nil || n != len(data) || len(s.job.Output) != 1024*1024 {
		t.Fatal("output limit failed")
	}
}

func TestCatalog(t *testing.T) {
	s := testServer(t)
	s.conf.Settings.Loaded = true
	s.conf.Settings.PluginRepositoryLastCheckDuration.Never = true
	for _, dir := range []string{"plugin-index/plugins", "plugins/python"} {
		if err := os.MkdirAll(filepath.Join(s.dir, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range map[string]string{
		"plugin-index/repo-updated":   "",
		"plugin-index/plugins/python": "repository = https://example.com/python.git\n",
		"plugin-index/plugins/ruby":   "repository = https://example.com/ruby.git\n",
	} {
		if err := os.WriteFile(filepath.Join(s.dir, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if w := request(s, "GET", "/api/plugins", "", s.host, "", ""); w.Code != 403 {
		t.Fatal("catalog missing session protection")
	}
	w := request(s, "GET", "/api/plugins", "", s.host, s.token, "")
	var result []catalogPlugin
	if w.Code != 200 {
		t.Fatalf("catalog failed: %d %s", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result) != 2 || result[0].Name != "python" || !result[0].Installed || result[1].Installed || result[1].URL != "https://example.com/ruby.git" {
		t.Fatalf("incorrect catalog: %+v", result)
	}
	s.conf.Settings.DisablePluginShortNameRepository = true
	if w := request(s, "GET", "/api/plugins", "", s.host, s.token, ""); w.Code != 400 {
		t.Fatal("disabled index ignored")
	}
}

func TestStableInstallAlias(t *testing.T) {
	args, err := actionArgs(actionRequest{Action: "install", Name: "maven", Version: "stable"})
	if err != nil || strings.Join(args, " ") != "install maven latest" {
		t.Fatalf("incorrect stable alias: %v %v", args, err)
	}
}

func TestAvailableVersions(t *testing.T) {
	s := testServer(t)
	s.executable = filepath.Join(s.dir, "fake-asdf")
	if err := os.WriteFile(s.executable, []byte("#!/bin/sh\n[ \"$1 $2 $3\" = 'list all maven' ] || exit 1\nprintf '3.9.8 3.9.9 3.9.9\\n'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	w := request(s, "GET", "/api/versions?name=maven", "", s.host, s.token, "")
	var result []string
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if strings.Join(result, ",") != "3.9.8,3.9.9" {
		t.Fatalf("unexpected versions: %v", result)
	}
	if w := request(s, "GET", "/api/versions?name=../maven", "", s.host, s.token, ""); w.Code != 400 {
		t.Fatal("invalid name accepted")
	}
}
