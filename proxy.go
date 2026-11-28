package main

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/crypto/acme/autocert"
)

func proxyPorts() (int, int, error) {
	raw, err := os.ReadFile(configPath("proxy"))
	if err != nil {
		return 0, 0, err
	}
	cfg := parseConfig(string(raw))
	httpPort, httpsPort := 80, 443
	if v := cfg["http_port"]; v != "" {
		p, err := parsePort(v)
		if err != nil || p == 0 {
			return 0, 0, fmt.Errorf("invalid http_port %q (use 1-65535)", v)
		}
		httpPort = p
	}
	if v := cfg["https_port"]; v != "" {
		p, err := parsePort(v)
		if err != nil || p == 0 {
			return 0, 0, fmt.Errorf("invalid https_port %q (use 1-65535)", v)
		}
		httpsPort = p
	}
	return httpPort, httpsPort, nil
}

func proxyDomains() ([]string, error) {
	services, err := listServices()
	if err != nil {
		return nil, err
	}
	var domains []string
	seen := map[string]bool{}
	for _, s := range services {
		if s.Kind == "proxy" || s.Port == 0 {
			continue
		}
		for _, d := range s.Domains {
			d = strings.ToLower(strings.TrimSpace(d))
			if d != "" && !seen[d] {
				seen[d] = true
				domains = append(domains, d)
			}
		}
	}
	return domains, nil
}

func proxyRoutes() (map[string]string, error) {
	services, err := listServices()
	if err != nil {
		return nil, err
	}
	routes := map[string]string{}
	for _, s := range services {
		if s.Kind == "proxy" || s.Port == 0 {
			continue
		}
		for _, d := range s.Domains {
			if d = strings.ToLower(strings.TrimSpace(d)); d != "" {
				routes[d] = net.JoinHostPort("127.0.0.1", strconv.Itoa(s.Port))
			}
		}
	}
	return routes, nil
}

func hostOnly(hostport string) string {
	if host, _, err := net.SplitHostPort(hostport); err == nil {
		return strings.ToLower(host)
	}
	return strings.ToLower(hostport)
}

func cmdProxyServe(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("usage: orbital _proxy")
	}
	domains, err := proxyDomains()
	if err != nil {
		return err
	}
	if len(domains) == 0 {
		return fmt.Errorf("no domains configured (set domains = \"example.com\" in a service config)")
	}
	httpPort, httpsPort, err := proxyPorts()
	if err != nil {
		return err
	}
	manager := &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		HostPolicy: autocert.HostWhitelist(domains...),
		Cache:      autocert.DirCache(filepath.Join(rootDir(), "certs")),
	}
	redirect := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := hostOnly(r.Host)
		if httpsPort != 443 {
			host = net.JoinHostPort(host, strconv.Itoa(httpsPort))
		}
		http.Redirect(w, r, "https://"+host+r.URL.RequestURI(), http.StatusMovedPermanently)
	})
	go func() {
		addr := fmt.Sprintf(":%d", httpPort)
		if err := http.ListenAndServe(addr, manager.HTTPHandler(redirect)); err != nil {
			fmt.Fprintf(os.Stderr, "orbital: proxy HTTP listener: %v\n", err)
		}
	}()
	srv := &http.Server{
		Addr:      fmt.Sprintf(":%d", httpsPort),
		Handler:   proxyHandler(),
		TLSConfig: manager.TLSConfig(),
	}
	return srv.ListenAndServeTLS("", "")
}

func proxyHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes, err := proxyRoutes()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		target, ok := routes[hostOnly(r.Host)]
		if !ok {
			http.NotFound(w, r)
			return
		}
		backend, _ := url.Parse("http://" + target)
		httputil.NewSingleHostReverseProxy(backend).ServeHTTP(w, r)
	})
}
