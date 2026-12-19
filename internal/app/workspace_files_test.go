package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
)

func makeTinyPNG(t *testing.T) []byte {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{R: 61, G: 92, B: 43, A: 255})

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}

	return buf.Bytes()
}

func TestApp_AttachmentsUploadAndServe(t *testing.T) {
	t.Parallel()

	_, a := start(t, t.TempDir())
	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)

	shot := uploadAttachment(t, srv, "Screen Shot 2026.png", makeTinyPNG(t))

	if !shot.IsImage || shot.ContentType != "image/png" || !strings.HasPrefix(shot.URL, "/v1/attachments/") {
		t.Fatalf("unexpected attachment response: %+v", shot)
	}

	if _, err := os.Stat(shot.Path); err != nil {
		t.Fatalf("uploaded file missing on disk at %q: %v", shot.Path, err)
	}

	served := getFromServer(t, srv, shot.URL)
	if served.StatusCode != http.StatusOK || served.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("GET attachment = %d CT=%q, want 200 image/png", served.StatusCode, served.Header.Get("Content-Type"))
	}

	if !strings.Contains(served.Header.Get("Content-Security-Policy"), "script-src 'none'") {
		t.Fatalf("missing strict CSP on attachment: %q", served.Header.Get("Content-Security-Policy"))
	}

	assertHTMLServedAsDownload(t, srv)
}

func assertHTMLServedAsDownload(t *testing.T, srv *httptest.Server) {
	t.Helper()

	att := uploadAttachment(t, srv, "evil.html", []byte("<html><script>alert(1)</script></html>"))
	if att.IsImage {
		t.Fatalf("html must not be flagged as image: %+v", att)
	}

	served := getFromServer(t, srv, att.URL)
	if served.Header.Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("HTML attachment CT = %q, want application/octet-stream", served.Header.Get("Content-Type"))
	}

	if !strings.HasPrefix(served.Header.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("HTML attachment Content-Disposition = %q, want attachment", served.Header.Get("Content-Disposition"))
	}
}

func uploadAttachment(t *testing.T, srv *httptest.Server, name string, content []byte) api.AttachmentResponse {
	t.Helper()

	var body bytes.Buffer

	mw := multipart.NewWriter(&body)

	fw, err := mw.CreateFormFile("file", name)
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}

	if _, err := fw.Write(content); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}

	_ = mw.Close()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/v1/attachments", &body)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}

	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST /v1/attachments: %v", err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /v1/attachments %s status = %d, want 201", name, resp.StatusCode)
	}

	var att api.AttachmentResponse
	if err := json.NewDecoder(resp.Body).Decode(&att); err != nil {
		t.Fatalf("decode attachment %s: %v", name, err)
	}

	return att
}

type servedResponse struct {
	StatusCode int
	Header     http.Header
	Body       []byte
}

func getFromServer(t *testing.T, srv *httptest.Server, path string) servedResponse {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+path, nil)
	if err != nil {
		t.Fatalf("NewRequest %s: %v", path, err)
	}

	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}

	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	return servedResponse{StatusCode: resp.StatusCode, Header: resp.Header, Body: body}
}

func TestApp_FileContentAndSearchBoundary(t *testing.T) {
	t.Parallel()

	projDir := t.TempDir()

	goFile := filepath.Join(projDir, "internal", "demo.go")
	writeFileWithDirs(t, goFile, "package demo\n\nfunc Hello() string { return \"hi\" }\n")
	writeFileWithDirs(t, filepath.Join(projDir, ".git", "HEAD"), "ref: refs/heads/main\n")

	secretFile := filepath.Join(t.TempDir(), "secret.txt")
	writeFileWithDirs(t, secretFile, "top secret")

	c, a := start(t, t.TempDir())
	if _, err := c.RegisterProject(t.Context(), api.RegisterProjectRequest{Slug: testProjectDemo, Path: projDir}); err != nil {
		t.Fatalf("register project: %v", err)
	}

	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)

	assertReadsProjectFile(t, srv, goFile)

	outside := getFromServer(t, srv, "/v1/files/content?path="+url.QueryEscape(secretFile))
	if outside.StatusCode != http.StatusForbidden {
		t.Fatalf("outside file status = %d, want 403", outside.StatusCode)
	}

	assertSearchSkipsGitDir(t, srv)
}

func assertReadsProjectFile(t *testing.T, srv *httptest.Server, goFile string) {
	t.Helper()

	fileURI := "file://" + filepath.ToSlash(goFile)

	resp := getFromServer(t, srv, "/v1/files/content?path="+url.QueryEscape(fileURI))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/files/content status = %d, want 200", resp.StatusCode)
	}

	var fc api.FileContentResponse
	if err := json.Unmarshal(resp.Body, &fc); err != nil {
		t.Fatalf("decode FileContentResponse: %v", err)
	}

	if fc.Language != "go" || fc.RelPath != "internal/demo.go" || fc.LineCount != 4 {
		t.Fatalf("unexpected FileContentResponse: %+v", fc)
	}
}

func assertSearchSkipsGitDir(t *testing.T, srv *httptest.Server) {
	t.Helper()

	resp := getFromServer(t, srv, "/v1/files/search?project=demo&q=demo")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("search status = %d, want 200", resp.StatusCode)
	}

	var found api.FileSearchResponse
	if err := json.Unmarshal(resp.Body, &found); err != nil {
		t.Fatalf("decode FileSearchResponse: %v", err)
	}

	if len(found.Files) != 1 || found.Files[0].Rel != "internal/demo.go" {
		t.Fatalf("unexpected search results: %+v", found.Files)
	}
}

func writeFileWithDirs(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestApp_InstallProjectSyncsSkillsAndSpecsDir(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	projDir := t.TempDir()

	c, a := start(t, dataDir)
	if _, err := c.RegisterProject(context.Background(), api.RegisterProjectRequest{Slug: "fresh", Path: projDir, SpecsDir: "docs/specs"}); err != nil {
		t.Fatalf("register project: %v", err)
	}

	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)

	reqBody := bytes.NewBufferString(`{"sync_skills":true,"create_specs_dir":true}`)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, srv.URL+"/v1/projects/fresh/install", reqBody)
	req.Header.Set("Content-Type", "application/json")

	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST /v1/projects/fresh/install: %v", err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("install status = %d, want 200", resp.StatusCode)
	}

	var out api.InstallProjectResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode install response: %v", err)
	}

	if !out.SpecsDirCreated || out.SkillsChanged == 0 || len(out.Targets) == 0 {
		t.Fatalf("unexpected install response: %+v", out)
	}

	if _, err := os.Stat(filepath.Join(projDir, "docs", "specs")); err != nil {
		t.Fatalf("expected docs/specs created: %v", err)
	}

	if _, err := os.Stat(filepath.Join(projDir, ".agents", "skills", "ink", "SKILL.md")); err != nil {
		t.Fatalf("expected .agents/skills/ink/SKILL.md installed: %v", err)
	}
}
