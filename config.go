package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func configPath(name string) string {
	return filepath.Join(serviceDir(name), "config.toml")
}

func envFilePath(name string) string {
	return filepath.Join(serviceDir(name), ".env")
}

func defaultConfig(s service) string {
	out := fmt.Sprintf(`url = %s
# port = 0 means the service does not listen on a port
port = %d
build = %s
start = %s
language = %s
restart_on_crash = %t
# memory_limit is in MB (0 = unlimited)
memory_limit = %d
`, tomlString(s.URL), s.Port, tomlString(s.BuildCmd), tomlString(s.StartCmd), tomlString(s.Language), s.RestartOnCrash, s.MemoryLimitMB)
	if s.RootDir != "" {
		out += "dir = " + tomlString(s.RootDir) + "\n"
	}
	if s.Cron != "" {
		out += "cron = " + tomlString(s.Cron) + "\n"
	}
	if len(s.Domains) > 0 {
		out += "domains = " + tomlString(strings.Join(s.Domains, ",")) + "\n"
	}
	return out
}

// cleanRootDir keeps a configured build directory inside the cloned repo.
func cleanRootDir(v string) (string, error) {
	clean := filepath.Clean(v)
	if clean == "." {
		return "", nil
	}
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid dir %q (must stay inside the repo)", v)
	}
	return clean, nil
}

func tomlString(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, `"`, `\"`)
	return `"` + v + `"`
}

func parseConfig(raw string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		out[strings.TrimSpace(k)] = trimQuotes(strings.TrimSpace(v))
	}
	return out
}

func serializeEnv(env map[string]string) string {
	var b strings.Builder
	for _, k := range envKeys(env) {
		fmt.Fprintf(&b, "%s=%s\n", k, env[k])
	}
	return b.String()
}

var serviceRef = regexp.MustCompile(`(?i)\$([A-Za-z0-9][A-Za-z0-9_-]*_(?:URL|BUCKET))\$`)

// expandEnvRefs resolves $SERVICE_URL$ and $SERVICE_BUCKET$ placeholders
// against deployed services.
func expandEnvRefs(env map[string]string) map[string]string {
	if len(env) == 0 {
		return env
	}
	services, err := listServices()
	if err != nil {
		return env
	}
	refs := make(map[string]string, len(services)*2)
	for _, s := range services {
		if s.URL != "" {
			refs[strings.ToUpper(s.Name)+"_URL"] = s.URL
		}
		if s.Kind == "bucket" {
			refs[strings.ToUpper(s.Name)+"_BUCKET"] = bucketName(s.Name)
		}
	}
	out := make(map[string]string, len(env))
	for k, v := range env {
		out[k] = serviceRef.ReplaceAllStringFunc(v, func(ref string) string {
			if val, ok := refs[strings.ToUpper(strings.Trim(ref, "$"))]; ok {
				return val
			}
			return ref
		})
	}
	return out
}

func parseEnvFile(raw string) (map[string]string, error) {
	env := map[string]string{}
	for n, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !ok || !validEnvKey.MatchString(k) {
			return nil, fmt.Errorf("invalid env line %d: %q", n+1, line)
		}
		env[k] = trimQuotes(strings.TrimSpace(v))
	}
	return env, nil
}

func trimQuotes(v string) string {
	if len(v) < 2 {
		return v
	}
	if v[0] == '"' && v[len(v)-1] == '"' {
		v = v[1 : len(v)-1]
		v = strings.ReplaceAll(v, `\"`, `"`)
		return strings.ReplaceAll(v, `\\`, `\`)
	}
	if v[0] == '\'' && v[len(v)-1] == '\'' {
		return v[1 : len(v)-1]
	}
	return v
}

func resolve(s service) (service, error) {
	cfgRaw, err := os.ReadFile(configPath(s.Name))
	if err != nil {
		return s, err
	}
	cfg := parseConfig(string(cfgRaw))
	if v := cfg["dir"]; v != "" {
		root, err := cleanRootDir(v)
		if err != nil {
			return s, err
		}
		s.RootDir = root
	}
	repo := repoWorkDir(s)
	if st, err := detectStack(repo); err == nil {
		s.Language, s.BuildCmd, s.StartCmd = st.name, st.buildCmd, st.startCmd
	}
	if p := detectPort(repo); p != 0 {
		s.Port = p
	}
	if v := cfg["url"]; v != "" {
		s.URL = v
	}
	if v := cfg["language"]; v != "" {
		s.Language = v
	}
	if v := cfg["build"]; v != "" {
		s.BuildCmd = v
	}
	if v := cfg["start"]; v != "" {
		s.StartCmd = v
	}
	if v := cfg["port"]; v != "" {
		p, err := parsePort(v)
		if err != nil {
			return s, err
		}
		s.Port = p
	}
	if s.Kind == "bucket" {
		s.URL = bucketURL(s.Port)
	}
	if v := cfg["restart_on_crash"]; v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return s, fmt.Errorf("invalid restart_on_crash %q (use true or false)", v)
		}
		s.RestartOnCrash = b
	}
	if v := cfg["memory_limit"]; v != "" {
		mb, err := strconv.Atoi(v)
		if err != nil || mb < 0 {
			return s, fmt.Errorf("invalid memory_limit %q (use 0 for unlimited or a positive number of MB)", v)
		}
		s.MemoryLimitMB = mb
	}
	if v := cfg["cron"]; v != "" {
		if _, err := nextCron(v, time.Now()); err != nil {
			return s, err
		}
		s.Cron, s.Port = v, 0
	}
	if v := cfg["domains"]; v != "" {
		s.Domains = nil
		for _, d := range strings.Split(v, ",") {
			if d = strings.ToLower(strings.TrimSpace(d)); d != "" {
				s.Domains = append(s.Domains, d)
			}
		}
	}
	envRaw, err := os.ReadFile(envFilePath(s.Name))
	if err != nil {
		return s, err
	}
	env, err := parseEnvFile(string(envRaw))
	if err != nil {
		return s, err
	}
	s.Env = env
	return s, nil
}

func openEditor(path string) error {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	parts := strings.Fields(editor)
	cmd := exec.Command(parts[0], append(parts[1:], path)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func editAndApply(s service, path, content, label string) error {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return err
		}
	}
	if err := openEditor(path); err != nil {
		return fmt.Errorf("open editor: %w", err)
	}
	s, err := resolve(s)
	if err != nil {
		return err
	}
	if err := saveService(s); err != nil {
		return err
	}
	if err := restartService(s); err != nil {
		return err
	}
	fmt.Printf("Updated %s for %s.\n", label, s.Name)
	return nil
}
