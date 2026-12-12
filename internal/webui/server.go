// Package webui provides a loopback-only browser interface for asdf.
package webui

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/asdf-vm/asdf/internal/config"
	"github.com/asdf-vm/asdf/internal/installs"
	"github.com/asdf-vm/asdf/internal/pluginindex"
	"github.com/asdf-vm/asdf/internal/plugins"
	"github.com/asdf-vm/asdf/internal/resolve"
	"github.com/asdf-vm/asdf/internal/toolversions"
)

//go:embed assets/*
var assets embed.FS

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
var versionPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+:-]*$`)

type tool struct {
	Name      string   `json:"name"`
	Installed []string `json:"installed"`
	Current   []string `json:"current"`
	Missing   []string `json:"missing"`
	Source    string   `json:"source"`
	Error     string   `json:"error,omitempty"`
}

type job struct {
	Command string `json:"command"`
	Output  string `json:"output"`
	Running bool   `json:"running"`
	Error   string `json:"error,omitempty"`
}

type server struct {
	conf                                  config.Config
	dir, version, token, host, executable string
	mu                                    sync.Mutex
	catalogMu                             sync.Mutex
	job                                   job
}

// Serve starts an HTTP UI bound exclusively to IPv4 loopback.
func Serve(ctx context.Context, port int, dir, version, executable string, out io.Writer) error {
	if port < 0 || port > 65535 {
		return fmt.Errorf("port must be between 0 and 65535")
	}
	if dir == "" {
		dir = "."
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("project path must be a directory")
	}
	conf, err := config.LoadConfig()
	if err != nil {
		return err
	}
	executable, err = exec.LookPath(executable)
	if err != nil {
		return fmt.Errorf("cannot find asdf executable: %w", err)
	}
	executable, err = filepath.Abs(executable)
	if err != nil {
		return err
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}
	defer listener.Close()
	s := &server{conf: conf, dir: dir, version: version, executable: executable, token: hex.EncodeToString(secret), host: listener.Addr().String()}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	httpServer := &http.Server{Handler: s.handler(ctx), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		httpServer.Shutdown(shutdownCtx)
	}()
	fmt.Fprintf(out, "asdf UI: http://%s\nProject: %s\nPress Ctrl+C to stop.\n", s.host, dir)
	err = httpServer.Serve(listener)
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

func (s *server) handler(ctx context.Context) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if r.Host != s.host {
			http.Error(w, "invalid host", http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+s.host {
			http.Error(w, "invalid origin", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if r.Header.Get("X-ASDF-Token") != s.token {
				http.Error(w, "invalid session", http.StatusForbidden)
				return
			}
			switch {
			case r.URL.Path == "/api/versions" && r.Method == http.MethodGet:
				s.availableVersions(w, r)
			case r.URL.Path == "/api/plugins" && r.Method == http.MethodGet:
				s.catalog(w)
			case r.URL.Path == "/api/state" && r.Method == http.MethodGet:
				s.state(w)
			case r.URL.Path == "/api/job" && r.Method == http.MethodGet:
				s.mu.Lock()
				defer s.mu.Unlock()
				writeJSON(w, s.job)
			case r.URL.Path == "/api/action" && r.Method == http.MethodPost:
				s.action(ctx, w, r)
			default:
				http.Error(w, "unsupported endpoint or method", http.StatusNotFound)
			}
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		path := r.URL.Path
		if path == "/" {
			page, _ := assets.ReadFile("assets/index.html")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, strings.ReplaceAll(string(page), "__TOKEN__", s.token))
			return
		}
		if path != "/app.js" && path != "/i18n.js" && path != "/style.css" {
			http.NotFound(w, r)
			return
		}
		content, err := assets.ReadFile("assets" + path)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if path == "/app.js" || path == "/i18n.js" {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		} else {
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
		}
		w.Write(content)
	})
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(value)
}

type catalogPlugin struct {
	Name      string `json:"name"`
	URL       string `json:"url"`
	Installed bool   `json:"installed"`
}

func (s *server) catalog(w http.ResponseWriter) {
	s.catalogMu.Lock()
	defer s.catalogMu.Unlock()
	conf := s.conf
	disabled, err := conf.DisablePluginShortNameRepository()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	if disabled {
		http.Error(w, "当前配置已禁用插件名称索引，请先启用 disable_plugin_short_name_repository 配置对应的插件索引功能。", 400)
		return
	}
	duration, err := conf.PluginRepositoryLastCheckDuration()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	index := pluginindex.Build(conf.DataDir, conf.PluginIndexURL, duration.Never, duration.Every)
	available, err := index.Get()
	if err != nil {
		http.Error(w, "无法加载插件索引，请检查网络后重试："+err.Error(), 502)
		return
	}
	installed, err := plugins.List(conf, false, false)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	names := map[string]bool{}
	for _, p := range installed {
		names[p.Name] = true
	}
	result := []catalogPlugin{}
	for _, p := range available {
		result = append(result, catalogPlugin{Name: p.Name, URL: p.URL, Installed: names[p.Name]})
	}
	writeJSON(w, result)
}

func (s *server) state(w http.ResponseWriter) {
	list, err := plugins.List(s.conf, false, false)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	tools := []tool{}
	for _, p := range list {
		t := tool{Name: p.Name, Installed: []string{}, Current: []string{}, Missing: []string{}}
		installed, err := installs.Installed(s.conf, p)
		if installed != nil {
			t.Installed = installed
		}
		if err != nil {
			t.Error = err.Error()
		}
		current, found, err := resolve.Version(s.conf, p, s.dir)
		if err != nil {
			t.Error = err.Error()
		}
		if found {
			t.Current = current.Versions
			for _, v := range current.Versions {
				if v != "system" && !installs.IsInstalled(s.conf, p, toolversions.Parse(v)) {
					t.Missing = append(t.Missing, v)
				}
			}
			t.Source = current.Source
			if current.Directory != "" {
				t.Source = filepath.Join(current.Directory, current.Source)
			}
		}
		tools = append(tools, t)
	}
	writeJSON(w, map[string]any{"tools": tools, "directory": s.dir, "dataDir": s.conf.DataDir, "version": s.version})
}

type actionRequest struct {
	Action  string `json:"action"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Scope   string `json:"scope"`
}

func (s *server) availableVersions(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if !namePattern.MatchString(name) {
		http.Error(w, "invalid plugin name", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.executable, "list", "all", name)
	cmd.Dir = s.dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.WaitDelay = 3 * time.Second
	output, err := cmd.Output()
	if err != nil {
		http.Error(w, "无法读取可安装版本，请重试或使用 latest："+stderr.String()+err.Error(), 502)
		return
	}
	result := []string{}
	seen := map[string]bool{}
	for _, v := range strings.Fields(string(output)) {
		if versionPattern.MatchString(v) && !seen[v] {
			result = append(result, v)
			seen[v] = true
		}
	}
	writeJSON(w, result)
}

func actionArgs(a actionRequest) ([]string, error) {
	if !namePattern.MatchString(a.Name) {
		return nil, fmt.Errorf("invalid plugin name")
	}
	switch a.Action {
	case "add":
		return []string{"plugin", "add", a.Name}, nil
	case "update":
		return []string{"plugin", "update", a.Name}, nil
	case "available":
		return []string{"list", "all", a.Name}, nil
	case "install", "uninstall", "set", "reshim":
		// Match the UI's stable-version choice to asdf's native alias.
		if a.Action == "install" && a.Version == "stable" {
			a.Version = "latest"
		}
		if !versionPattern.MatchString(a.Version) {
			return nil, fmt.Errorf("invalid version")
		}
		args := []string{a.Action}
		if a.Action == "set" {
			if a.Scope != "project" && a.Scope != "home" {
				return nil, fmt.Errorf("invalid scope")
			}
			if a.Scope == "home" {
				args = append(args, "--home")
			}
		}
		return append(args, a.Name, a.Version), nil
	default:
		return nil, fmt.Errorf("unsupported action")
	}
}

func (s *server) action(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	var a actionRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&a); err != nil {
		http.Error(w, "invalid request", 400)
		return
	}
	args, err := actionArgs(a)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	s.mu.Lock()
	if s.job.Running {
		s.mu.Unlock()
		http.Error(w, "另一个操作正在运行，请稍后重试", 409)
		return
	}
	command := "asdf " + strings.Join(args, " ")
	s.job = job{Command: command, Output: "$ " + command + "\n", Running: true}
	s.mu.Unlock()
	go func() {
		if a.Action == "add" {
			s.catalogMu.Lock()
			defer s.catalogMu.Unlock()
		}
		commandCtx, cancel := context.WithTimeout(ctx, 60*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(commandCtx, s.executable, args...)
		cmd.Dir = s.dir
		cmd.Stdout = jobWriter{s}
		cmd.Stderr = jobWriter{s}
		cmd.WaitDelay = 3 * time.Second
		err := cmd.Run()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.job.Running = false
		if err != nil {
			s.job.Error = err.Error()
		} else {
			if !strings.HasSuffix(s.job.Output, "\n") {
				s.job.Output += "\n"
			}
			s.job.Output += "[Process completed successfully]\n"
		}
	}()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	writeJSON(w, map[string]bool{"accepted": true})
}

type jobWriter struct{ s *server }

func (w jobWriter) Write(p []byte) (int, error) {
	w.s.mu.Lock()
	defer w.s.mu.Unlock()
	w.s.job.Output += string(p)
	const limit = 1024 * 1024
	if len(w.s.job.Output) > limit {
		w.s.job.Output = w.s.job.Output[len(w.s.job.Output)-limit:]
	}
	return len(p), nil
}
