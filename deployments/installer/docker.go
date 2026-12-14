package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
)

// Logger receives progress messages.
type Logger func(format string, args ...any)

// dockerOutput runs docker and returns its trimmed output.
func dockerOutput(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// compose runs "docker compose" in dir and streams its output to log.
func compose(ctx context.Context, dir string, log Logger, args ...string) error {
	cmd := exec.CommandContext(ctx, "docker", append([]string{"compose"}, args...)...)
	cmd.Dir = dir
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	var wg sync.WaitGroup
	wg.Add(1)
	var tail []string
	go func() {
		defer wg.Done()
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			line := strings.TrimRight(sc.Text(), "\r")
			if line == "" {
				continue
			}
			log("  %s", line)
			tail = append(tail, line)
			if len(tail) > 20 {
				tail = tail[1:]
			}
		}
	}()
	err := cmd.Run()
	pw.Close()
	wg.Wait()
	if err != nil {
		if len(tail) > 0 {
			return fmt.Errorf("docker compose %s failed: %w\n%s", strings.Join(args, " "), err, strings.Join(tail, "\n"))
		}
		return fmt.Errorf("docker compose %s failed: %w", strings.Join(args, " "), err)
	}
	return nil
}

// runningServices returns the services of this deployment that are running.
func runningServices(ctx context.Context, dir string) map[string]bool {
	out, err := dockerOutput(ctx, dir, "compose", "ps", "--status", "running", "--services")
	running := map[string]bool{}
	if err != nil {
		return running
	}
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			running[l] = true
		}
	}
	return running
}

var errNoDocker = errors.New("docker is not installed")

// dockerVersions returns the docker engine and compose versions.
func dockerVersions(ctx context.Context) (engine, composeV string, err error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return "", "", errNoDocker
	}
	engine, err = dockerOutput(ctx, "", "info", "--format", "{{.ServerVersion}}")
	if err != nil {
		if strings.Contains(strings.ToLower(engine), "permission denied") {
			return "", "", errors.New("no permission to use Docker - run the installer with sudo, or add your user to the 'docker' group")
		}
		return "", "", errors.New("Docker is installed but not running - start Docker and try again")
	}
	composeV, err = dockerOutput(ctx, "", "compose", "version", "--short")
	if err != nil {
		return engine, "", errors.New("the Docker Compose plugin is missing - install 'docker-compose-plugin'")
	}
	return engine, strings.TrimPrefix(composeV, "v"), nil
}

// versionAtLeast compares dotted versions like "2.24.1".
func versionAtLeast(v string, minParts ...int) bool {
	parts := strings.FieldsFunc(v, func(r rune) bool { return r == '.' || r == '-' || r == '+' })
	for i, m := range minParts {
		n := 0
		if i < len(parts) {
			fmt.Sscanf(parts[i], "%d", &n)
		}
		if n != m {
			return n > m
		}
	}
	return true
}
