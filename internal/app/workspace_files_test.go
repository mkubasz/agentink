package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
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

	dir := t.TempDir()
	_, a := start(t, dir)
	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)

	pngBytes := makeTinyPNG(t)

	// 1. Upload PNG screenshot
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)

	fw, err := mw.CreateFormFile("file", "Screen Shot 2026.png")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}

	if _, err := fw.Write(pngBytes); err != nil {
		t.Fatalf("write png: %v", err)
	}

	_ = mw.Close()

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, srv.URL+"/v1/attachments", &body)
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
		t.Fatalf("POST /v1/attachments status = %d, want 201", resp.StatusCode)
	}

	var att api.AttachmentResponse
	if err := json.NewDecoder(resp.Body).Decode(&att); err != nil {
		t.Fatalf("decode attachment: %v", err)
	}

	if !att.IsImage || att.ContentType != "image/png" || !strings.HasPrefix(att.URL, "/v1/attachments/") {
		t.Fatalf("unexpected attachment response: %+v", att)
	}

	if _, err := os.Stat(att.Path); err != nil {
		t.Fatalf("uploaded file missing on disk at %q: %v", att.Path, err)
	}

	// 2. Serve PNG inline with strict CSP
	getReq, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+att.URL, nil)
	getResp, err := srv.Client().Do(getReq)
	if err != nil {
		t.Fatalf("GET attachment: %v", err)
	}

	defer func() { _ = getResp.Body.Close() }()

	if getResp.StatusCode != http.StatusOK || getResp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("GET attachment = %d CT=%q, want 200 image/png", getResp.StatusCode, getResp.Header.Get("Content-Type"))
	}

	if !strings.Contains(getResp.Header.Get("Content-Security-Policy"), "script-src 'none'") {
		t.Fatalf("missing strict CSP on attachment: %q", getResp.Header.Get("Content-Security-Policy"))
	}

	// 3. Upload HTML document — must be served as attachment, never text/html
	var htmlBody bytes.Buffer
	mw2 := multipart.NewWriter(&htmlBody)
	fw2, _ := mw2.CreateFormFile("file", "evil.html")
	_, _ = fw2.Write([]byte("<html><script>alert(1)</script></html>"))
	_ = mw2.Close()

	req2, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, srv.URL+"/v1/attachments", &htmlBody)
	req2.Header.Set("Content-Type", mw2.FormDataContentType())

	resp2, err := srv.Client().Do(req2)
	if err != nil {
		t.Fatalf("POST html: %v", err)
	}

	defer func() { _ = resp2.Body.Close() }()

	var att2 api.AttachmentResponse
	if err := json.NewDecoder(resp2.Body).Decode(&att2); err != nil {
		t.Fatalf("decode html attachment: %v", err)
	}

	if att2.IsImage {
		t.Fatalf("html must not be flagged as image: %+v", att2)
	}

	getReq2, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+att2.URL, nil)
	getResp2, err := srv.Client().Do(getReq2)
	if err != nil {
		t.Fatalf("GET html attachment: %v", err)
	}

	defer func() { _ = getResp2.Body.Close() }()

	if getResp2.Header.Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("HTML attachment CT = %q, want application/octet-stream", getResp2.Header.Get("Content-Type"))
	}

	if !strings.HasPrefix(getResp2.Header.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("HTML attachment Content-Disposition = %q, want attachment", getResp2.Header.Get("Content-Disposition"))
	}
}

func TestApp_FileContentAndSearchBoundary(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	projDir := t.TempDir()
	outsideDir := t.TempDir()

	goFile := filepath.Join(projDir, "internal", "demo.go")
	if err := os.MkdirAll(filepath.Dir(goFile), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(goFile, []byte("package demo\n\nfunc Hello() string { return \"hi\" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(projDir, ".git"), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(projDir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	secretFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(secretFile, []byte("top secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	c, a := start(t, dataDir)
	if _, err := c.RegisterProject(context.Background(), api.RegisterProjectRequest{Slug: "demo", Path: projDir}); err != nil {
		t.Fatalf("register project: %v", err)
	}

	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)

	// 1. Read registered file via file:// URI
	fileURI := "file://" + filepath.ToSlash(goFile)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/v1/files/content?path="+url.QueryEscape(fileURI), nil)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET /v1/files/content: %v", err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/files/content status = %d, want 200", resp.StatusCode)
	}

	var fc api.FileContentResponse
	if err := json.NewDecoder(resp.Body).Decode(&fc); err != nil {
		t.Fatalf("decode FileContentResponse: %v", err)
	}

	if fc.Language != "go" || fc.RelPath != "internal/demo.go" || fc.LineCount != 4 {
		t.Fatalf("unexpected FileContentResponse: %+v", fc)
	}

	// 2. Reject file outside registered workspace
	reqOut, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/v1/files/content?path="+url.QueryEscape(secretFile), nil)
	respOut, err := srv.Client().Do(reqOut)
	if err != nil {
		t.Fatalf("GET outside file: %v", err)
	}

	defer func() { _ = respOut.Body.Close() }()

	if respOut.StatusCode != http.StatusForbidden {
		t.Fatalf("outside file status = %d, want 403", respOut.StatusCode)
	}

	// 3. Search project files skips .git and finds demo.go
	reqSearch, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/v1/files/search?project=demo&q=demo", nil)
	respSearch, err := srv.Client().Do(reqSearch)
	if err != nil {
		t.Fatalf("GET /v1/files/search: %v", err)
	}

	defer func() { _ = respSearch.Body.Close() }()

	if respSearch.StatusCode != http.StatusOK {
		t.Fatalf("search status = %d, want 200", respSearch.StatusCode)
	}

	var fsResp api.FileSearchResponse
	if err := json.NewDecoder(respSearch.Body).Decode(&fsResp); err != nil {
		t.Fatalf("decode FileSearchResponse: %v", err)
	}

	if len(fsResp.Files) != 1 || fsResp.Files[0].Rel != "internal/demo.go" {
		t.Fatalf("unexpected search results: %+v", fsResp.Files)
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
