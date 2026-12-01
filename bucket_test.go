package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBucketHandler(t *testing.T) {
	dir := t.TempDir()
	h, err := bucketHandler("photos", dir)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h)
	defer ts.Close()

	do := func(method, target, body string) (*http.Response, string) {
		req, err := http.NewRequest(method, ts.URL+target, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp, string(b)
	}

	resp, body := do(http.MethodPut, "/photos/a/cat.txt", "meow")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT = %d: %s", resp.StatusCode, body)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "a", "cat.txt")); err != nil || string(got) != "meow" {
		t.Fatalf("stored file = %q, %v", got, err)
	}

	resp, body = do(http.MethodGet, "/photos/a/cat.txt", "")
	if resp.StatusCode != http.StatusOK || body != "meow" {
		t.Fatalf("GET = %d %q", resp.StatusCode, body)
	}

	resp, _ = do(http.MethodHead, "/photos/a/cat.txt", "")
	if resp.StatusCode != http.StatusOK || resp.ContentLength != 4 {
		t.Fatalf("HEAD = %d, length %d", resp.StatusCode, resp.ContentLength)
	}

	resp, body = do(http.MethodGet, "/photos?list-type=2&prefix=a/", "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "<Key>a/cat.txt</Key>") {
		t.Fatalf("list = %d %q", resp.StatusCode, body)
	}

	// The server exposes one bucket only: the service name, lowercased.
	resp, body = do(http.MethodGet, "/other/a/cat.txt", "")
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(body, "NoSuchBucket") {
		t.Fatalf("wrong bucket = %d %q", resp.StatusCode, body)
	}

	// Object keys are confined to the bucket directory, even with "..".
	do(http.MethodPut, "/photos/../outside.txt", "no")
	if exists(filepath.Join(filepath.Dir(dir), "outside.txt")) {
		t.Fatal("wrote outside the bucket")
	}

	resp, body = do(http.MethodDelete, "/photos/a/cat.txt", "")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE = %d: %s", resp.StatusCode, body)
	}
	if exists(filepath.Join(dir, "a", "cat.txt")) {
		t.Fatal("file survived delete")
	}
}

func TestBucketName(t *testing.T) {
	for in, want := range map[string]string{
		"photos":    "photos",
		"My_Photos": "my-photos",
	} {
		if got := bucketName(in); got != want {
			t.Errorf("bucketName(%q) = %q, want %q", in, got, want)
		}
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
	env := expandEnvRefs(map[string]string{"UPLOADS": "$PHOTOS_URL$", "BUCKET": "$PHOTOS_BUCKET$"})
	if env["UPLOADS"] != s.URL {
		t.Fatalf("$PHOTOS_URL$ = %q, want %q", env["UPLOADS"], s.URL)
	}
	if env["BUCKET"] != "photos" {
		t.Fatalf("$PHOTOS_BUCKET$ = %q, want photos", env["BUCKET"])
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
