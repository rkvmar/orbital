package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
)

func TestProxyRouting(t *testing.T) {
	t.Setenv("ORBITAL_HOME", t.TempDir())
	for _, s := range []service{
		{Name: "web", Port: 8080, Domains: []string{"Headways.rkmr.dev", "headways.transbay.dev"}},
		{Name: "api", Port: 8081, Domains: []string{"headwaysapi.rkmr.dev"}},
		{Name: "proxy", Kind: "proxy", Port: 443, Domains: []string{"ignored.example.com"}},
		{Name: "portless", Domains: []string{"none.example.com"}},
	} {
		if err := saveService(s); err != nil {
			t.Fatal(err)
		}
	}
	domains, err := proxyDomains()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"headwaysapi.rkmr.dev", "headways.rkmr.dev", "headways.transbay.dev"}
	if !reflect.DeepEqual(domains, want) {
		t.Fatalf("proxyDomains = %v, want %v", domains, want)
	}
	routes, err := proxyRoutes()
	if err != nil {
		t.Fatal(err)
	}
	if routes["headways.rkmr.dev"] != "127.0.0.1:8080" || routes["headwaysapi.rkmr.dev"] != "127.0.0.1:8081" {
		t.Fatalf("unexpected routes: %v", routes)
	}
	for _, d := range []string{"ignored.example.com", "none.example.com", "unknown.example.com"} {
		if _, ok := routes[d]; ok {
			t.Errorf("unexpected route for %q", d)
		}
	}
	if got := hostOnly("HEADWAYS.rkmr.dev:443"); got != "headways.rkmr.dev" {
		t.Fatalf("hostOnly = %q", got)
	}
}

func TestProxyHandler(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "backend-response")
	}))
	defer backend.Close()
	u, err := url.Parse(backend.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORBITAL_HOME", t.TempDir())
	if err := saveService(service{Name: "web", Port: port, Domains: []string{"app.test"}}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "http://app.test/", nil)
	rec := httptest.NewRecorder()
	proxyHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "backend-response" {
		t.Fatalf("proxy response = %d %q", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest("GET", "http://unknown.test/", nil)
	rec = httptest.NewRecorder()
	proxyHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown host = %d", rec.Code)
	}
}

func TestProxyPorts(t *testing.T) {
	t.Setenv("ORBITAL_HOME", t.TempDir())
	if err := os.MkdirAll(serviceDir("proxy"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath("proxy"), []byte("http_port = \"8080\"\nhttps_port = \"8443\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	httpPort, httpsPort, err := proxyPorts()
	if err != nil || httpPort != 8080 || httpsPort != 8443 {
		t.Fatalf("proxyPorts = %d, %d, %v", httpPort, httpsPort, err)
	}
	if err := os.WriteFile(configPath("proxy"), []byte("http_port = \"0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := proxyPorts(); err == nil {
		t.Fatal("proxyPorts accepted port 0")
	}
}

func TestDomainsResolve(t *testing.T) {
	t.Setenv("ORBITAL_HOME", t.TempDir())
	if err := os.MkdirAll(serviceDir("web"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath("web"), []byte("domains = \"A.Example.com, b.example.com\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(envFilePath("web"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := resolve(service{Name: "web"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a.example.com", "b.example.com"}
	if !reflect.DeepEqual(got.Domains, want) {
		t.Fatalf("domains = %v, want %v", got.Domains, want)
	}
}

func TestDefaultConfigDomains(t *testing.T) {
	cfg := parseConfig(defaultConfig(service{Domains: []string{"a.example.com", "b.example.com"}}))
	if cfg["domains"] != "a.example.com,b.example.com" {
		t.Fatalf("unexpected config: %v", cfg)
	}
}

func TestProxyWorkDir(t *testing.T) {
	t.Setenv("ORBITAL_HOME", t.TempDir())
	if got := serviceWorkDir(service{Name: "proxy", Kind: "proxy"}); got != filepath.Join(serviceDir("proxy")) {
		t.Fatalf("proxy workdir = %q", got)
	}
}
