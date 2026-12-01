package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3afero"
	"github.com/spf13/afero"
)

const defaultBucketPort = 9000

func bucketURL(port int) string {
	return fmt.Sprintf("http://localhost:%d", port)
}

// bucketName maps an orbital service name to a valid S3 bucket name.
func bucketName(name string) string {
	b := strings.ReplaceAll(strings.ToLower(name), "_", "-")
	if len(b) > 63 {
		b = strings.TrimRight(b[:63], "-")
	}
	return b
}

// bucketHandler serves dir as a single S3 bucket over the S3 protocol.
// gofakes3 does not verify signatures, so this is for localhost use only.
func bucketHandler(name, dir string) (http.Handler, error) {
	fs := afero.NewBasePathFs(afero.NewOsFs(), dir)
	backend, err := s3afero.SingleBucket(bucketName(name), fs, nil)
	if err != nil {
		return nil, err
	}
	return gofakes3.New(backend).Server(), nil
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
	if len(bucketName(name)) < 3 {
		return fmt.Errorf("bucket name %q is too short; use at least 3 characters", name)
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
	fmt.Printf("S3: endpoint %s, bucket %q, any access key and secret\n", s.URL, bucketName(name))
	fmt.Printf("Link: ENDPOINT=$%s_URL$ BUCKET=$%s_BUCKET$\n", strings.ToUpper(name), strings.ToUpper(name))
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
	h, err := bucketHandler(s.Name, s.DataDir)
	if err != nil {
		return err
	}
	fmt.Printf("Serving bucket %s at http://%s\n", s.Name, addr)
	return http.ListenAndServe(addr, h)
}
