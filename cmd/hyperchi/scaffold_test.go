package main

import (
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGeneratedProjectsBuild(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"site", "full", "tailwind", "strict", "strict-tailwind"} {
		t.Run(kind, func(t *testing.T) {
			t.Chdir(t.TempDir())
			template, tailwind := kind, false
			if kind == "tailwind" || kind == "strict-tailwind" {
				template, tailwind = "full", true
			}
			strict := strings.HasPrefix(kind, "strict")
			if strict {
				template = "full"
			}
			if err := createProject("sample", root, template, tailwind, strict); err != nil {
				t.Fatal(err)
			}
			if err := createProject("sample", root, template, tailwind, false); err == nil {
				t.Fatal("existing project overwritten")
			}
			if strict {
				cmd := newRootCmd()
				cmd.SetArgs([]string{"csp", "check", "sample/templates"})
				if err := cmd.Execute(); err != nil {
					t.Fatal(err)
				}
			}
			checkStyleSetup(t, "sample", kind)
			if kind == "site" {
				if _, err := os.Stat("sample/package.json"); !os.IsNotExist(err) {
					t.Fatal("site scaffold includes Node dependencies")
				}
			}
			source, err := os.ReadFile("sample/main.go")
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(source), "http.ListenAndServe(") {
				t.Fatal("scaffold bypasses server lifecycle")
			}
			binary := filepath.Join(t.TempDir(), "app")
			cmd := exec.Command("go", "build", "-o", binary, ".")
			cmd.Dir = "sample"
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("generated %s: %v\n%s", kind, err, output)
			}
			testGeneratedServer(t, binary, "sample", kind)
		})
	}
}

func testGeneratedServer(t *testing.T, binary, dir, kind string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "server.log")
	logs, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := logs.Close(); err != nil {
			t.Errorf("close server log: %v", err)
		}
	})
	process := exec.Command(binary)
	process.Dir = dir
	process.Env = append(os.Environ(), "HOST=127.0.0.1", "PORT="+port, "ENVIRONMENT=production")
	process.Stdout = logs
	process.Stderr = logs
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := process.Process.Signal(os.Interrupt); err != nil {
			t.Error(err)
		}
		done := make(chan error, 1)
		go func() { done <- process.Wait() }()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("server exit: %v", err)
			}
		case <-time.After(5 * time.Second):
			if err := process.Process.Kill(); err != nil {
				t.Errorf("kill server: %v", err)
			}
			waitErr := <-done
			output, err := os.ReadFile(logPath)
			if err != nil {
				t.Errorf("read server log: %v", err)
			}
			t.Errorf("server failed graceful shutdown (%v); log:\n%s", waitErr, output)
		}
	}()
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(10 * time.Second)
	for {
		res, err := client.Get("http://" + addr + "/")
		if err == nil {
			if cerr := res.Body.Close(); cerr != nil {
				t.Fatal(cerr)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("generated server did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// The favicon is linked, so browsers stop requesting /favicon.ico (a 404
	// on every page load).
	paths := []string{"/", "/static/favicon.svg"}
	switch kind {
	case "site":
		paths = append(paths, "/healthz", "/static/site.css")
	case "full":
		paths = append(paths, "/static/css/app.css")
	}
	for _, path := range paths {
		for _, method := range []string{"GET", "HEAD"} {
			req, err := http.NewRequest(method, "http://"+addr+path, nil)
			if err != nil {
				t.Fatal(err)
			}
			res, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			body, readErr := io.ReadAll(res.Body)
			if cerr := res.Body.Close(); cerr != nil {
				t.Fatal(cerr)
			}
			if readErr != nil {
				t.Fatal(readErr)
			}
			if res.StatusCode != 200 {
				t.Errorf("%s %s: %d", method, path, res.StatusCode)
			}
			if method == "HEAD" && len(body) != 0 {
				t.Error("HEAD returned body")
			}
			if method == "GET" && path == "/" && !strings.Contains(string(body), `<link rel="icon" href="/static/favicon.svg"`) {
				t.Error("home page does not link /static/favicon.svg")
			}
			if method == "GET" && path == "/" {
				checkStylesheetLink(t, string(body), kind)
			}
			if strings.HasPrefix(kind, "strict") && (strings.Contains(res.Header.Get("Content-Security-Policy"), "unsafe-") || !strings.Contains(res.Header.Get("Content-Security-Policy"), "script-src 'self'")) {
				t.Error("strict scaffold lost its production policy")
			}
			if res.Header.Get("Content-Security-Policy") == "" {
				t.Error("production scaffold lacks CSP")
			}
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "hyperchi.db")); !os.IsNotExist(err) {
		t.Error("scaffold created an unwanted database")
	}
}

// checkStyleSetup checks which CSS toolchain a generated project carries: the
// full template is plain CSS with Vite for JS only, and --tailwind adds the
// Tailwind files on top of the same stylesheet.
func checkStyleSetup(t *testing.T, dir, kind string) {
	t.Helper()
	if kind == "site" {
		return
	}
	exists := func(rel string) bool {
		_, err := os.Stat(filepath.Join(dir, rel))
		return err == nil
	}
	pkg, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !exists("static/css/app.css") {
		t.Error("project has no static/css/app.css")
	}
	hasTailwind := strings.Contains(string(pkg), "tailwindcss")
	for _, rel := range []string{"src/tailwind.css", "postcss.config.js"} {
		if exists(rel) != strings.HasSuffix(kind, "tailwind") {
			t.Errorf("%s project: %s present = %v", kind, rel, exists(rel))
		}
	}
	if hasTailwind != strings.HasSuffix(kind, "tailwind") {
		t.Errorf("%s project: package.json requires Tailwind = %v", kind, hasTailwind)
	}
}

// checkStylesheetLink checks the stylesheet the production home page loads.
func checkStylesheetLink(t *testing.T, body, kind string) {
	t.Helper()
	want := map[string]string{
		"full":     `<link rel="stylesheet" href="/static/css/app.css?v=`,
		"tailwind": `<link rel="stylesheet" href="/dist/assets/tailwind.css">`,
	}[kind]
	if want != "" && !strings.Contains(body, want) {
		t.Errorf("%s home page does not link %s", kind, want)
	}
	if kind == "tailwind" && strings.Contains(body, "/static/css/app.css") {
		t.Error("tailwind home page also links app.css, which tailwind.css already imports")
	}
}
