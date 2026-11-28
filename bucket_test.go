package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBucketHandler(t *testing.T) {
	dir := t.TempDir()
	h := bucketHandler(dir)

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/photos/cat.txt", strings.NewReader("meow")))
	if w.Code != http.StatusCreated {
		t.Fatalf("PUT = %d: %s", w.Code, w.Body.String())
	}
	if got, err := os.ReadFile(filepath.Join(dir, "photos", "cat.txt")); err != nil || string(got) != "meow" {
		t.Fatalf("stored file = %q, %v", got, err)
	}

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/photos/cat.txt", nil))
	if w.Code != http.StatusOK || w.Body.String() != "meow" {
		t.Fatalf("GET = %d %q", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "photos/") {
		t.Fatalf("listing = %d %q", w.Code, w.Body.String())
	}

	// Keys are normalized against the bucket root, so ".." can never escape it.
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/../../../outside.txt", strings.NewReader("no")))
	if w.Code != http.StatusCreated {
		t.Fatalf("PUT with .. = %d: %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "outside.txt")); !os.IsNotExist(err) {
		t.Fatalf("wrote outside the bucket: %v", err)
	}

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/..", strings.NewReader("no")))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("PUT /.. = %d, want 400", w.Code)
	}

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/photos/cat.txt", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST = %d, want 405", w.Code)
	}

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/photos/cat.txt", nil))
	if w.Code != http.StatusNoContent {
		t.Fatalf("DELETE = %d", w.Code)
	}
	if exists(filepath.Join(dir, "photos", "cat.txt")) {
		t.Fatal("file survived delete")
	}
}

func TestBucketAddLifecycle(t *testing.T) {
	t.Setenv("ORBITAL_HOME", t.TempDir())
	binDir := t.TempDir()
	fake := filepath.Join(binDir, "orbital")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nwhile :; do nc -l 127.0.0.1 \"$PORT\" >/dev/null 2>&1; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	if err := cmdBucket([]string{"add", "photos", "--port", "19000"}); err != nil {
		t.Fatal(err)
	}
	s, err := loadService("photos")
	if err != nil {
		t.Fatal(err)
	}
	if s.Kind != "bucket" || s.URL != "http://localhost:19000" || s.Port != 19000 ||
		s.PID <= 0 || !alive(s.PID) || !exists(s.DataDir) {
		t.Fatalf("unexpected bucket service: %+v", s)
	}
	env := expandEnvRefs(map[string]string{"UPLOADS": "$PHOTOS_URL$"})
	if env["UPLOADS"] != s.URL {
		t.Fatalf("$PHOTOS_URL$ = %q, want %q", env["UPLOADS"], s.URL)
	}

	// Config changes to the port must keep the URL used by $PHOTOS_URL$ in sync.
	if err := os.WriteFile(configPath("photos"), []byte("port = 19001\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(envFilePath("photos"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := cmdUpdate([]string{"photos"}); err != nil {
		t.Fatal(err)
	}
	s, err = loadService("photos")
	if err != nil {
		t.Fatal(err)
	}
	if s.Port != 19001 || s.URL != "http://localhost:19001" {
		t.Fatalf("update did not apply config: %+v", s)
	}
	if err := cmdStop([]string{"photos"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdStart([]string{"photos"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdRemove([]string{"photos"}); err != nil {
		t.Fatal(err)
	}
	if _, err := loadService("photos"); err == nil {
		t.Fatal("bucket survived remove")
	}
}
