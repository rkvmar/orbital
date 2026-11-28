package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const defaultBucketPort = 9000

func bucketURL(port int) string {
	return fmt.Sprintf("http://localhost:%d", port)
}

// bucketHandler serves PUT/GET/DELETE of files under dir. Keys are URL paths.
func bucketHandler(dir string) http.Handler {
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		read := r.Method == http.MethodGet || r.Method == http.MethodHead
		if key == "" || key == "." || strings.Contains("/"+key+"/", "/../") {
			if read {
				files.ServeHTTP(w, r)
			} else {
				http.Error(w, "invalid key", http.StatusBadRequest)
			}
			return
		}
		full := filepath.Join(dir, filepath.FromSlash(key))
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			files.ServeHTTP(w, r)
		case http.MethodPut:
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			tmp, err := os.CreateTemp(filepath.Dir(full), ".upload-*")
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			tmpName := tmp.Name()
			if _, err := io.Copy(tmp, r.Body); err != nil {
				tmp.Close()
				os.Remove(tmpName)
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			if err := tmp.Close(); err != nil {
				os.Remove(tmpName)
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			if err := os.Rename(tmpName, full); err != nil {
				os.Remove(tmpName)
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusCreated)
		case http.MethodDelete:
			if err := os.Remove(full); err != nil {
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.Header().Set("Allow", "GET, HEAD, PUT, DELETE")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
}

func cmdBucket(args []string) error {
	if len(args) < 1 || args[0] != "add" {
		return fmt.Errorf("usage: orbital bucket add <name> [--port <port>]")
	}
	return cmdBucketAdd(args[1:])
}

func cmdBucketAdd(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: orbital bucket add <name> [--port <port>]")
	}
	name := args[0]
	fs := flag.NewFlagSet("bucket add", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	port := fs.Int("port", defaultBucketPort, "port to listen on")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if !validName.MatchString(name) {
		return fmt.Errorf("invalid name %q (use letters, numbers, - and _)", name)
	}
	if _, err := loadService(name); err == nil {
		return fmt.Errorf("service %q already exists", name)
	}
	forcedPort := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "port" {
			forcedPort = true
		}
	})
	hostPort, err := choosePort(*port, forcedPort)
	if err != nil {
		return err
	}

	dir := serviceDir(name)
	dataDir := filepath.Join(dir, "data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	s := service{
		Name: name, Language: "bucket", Port: hostPort, Kind: "bucket",
		DataDir: dataDir, URL: bucketURL(hostPort),
		StartCmd: "orbital _bucket-serve " + shellQuote(name), StartedAt: time.Now(),
	}
	if err := os.WriteFile(configPath(name), []byte(defaultConfig(s)), 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return err
	}
	if err := os.WriteFile(envFilePath(name), nil, 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return err
	}
	pid, err := startProcess(s, dir, filepath.Join(dir, "log.txt"))
	if err != nil {
		_ = os.RemoveAll(dir)
		return err
	}
	s.PID = pid
	if err := saveService(s); err != nil {
		_ = stopProcess(pid)
		_ = os.RemoveAll(dir)
		return err
	}
	if err := waitForService(&s, 5*time.Second); err != nil {
		_ = stopProcess(pid)
		_ = os.RemoveAll(dir)
		return err
	}
	fmt.Printf("Added bucket %s at %s (pid %d)\n", name, s.URL, s.PID)
	return nil
}

// cmdBucketServe runs the bucket's HTTP server in the foreground.
func cmdBucketServe(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: orbital _bucket-serve <name>")
	}
	s, err := loadService(args[0])
	if err != nil {
		return err
	}
	port := s.Port
	if raw := os.Getenv("PORT"); raw != "" {
		port, err = strconv.Atoi(raw)
		if err != nil || port < 1 || port > 65535 {
			return fmt.Errorf("invalid PORT %q", raw)
		}
	}
	if port < 1 || port > 65535 {
		return fmt.Errorf("bucket %s has invalid port %d", s.Name, port)
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	fmt.Printf("Serving bucket %s at http://%s\n", s.Name, addr)
	return http.ListenAndServe(addr, bucketHandler(s.DataDir))
}
