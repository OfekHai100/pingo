package api

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/config"
	"pinger/backend/internal/resource"
)

const (
	envKeyPostgres  = "PGDATA_HOST_PATH"
	envKeyPrometheus = "PROMDATA_HOST_PATH"
	envKeyGrafana   = "GRAFANADATA_HOST_PATH"
)

type dockerVolume struct {
	Key      string   `json:"key"`       // env var name
	Label    string   `json:"label"`     // human-readable service name
	HostPath string   `json:"host_path"` // empty = named Docker volume (inside WSL)
	Disk     diskInfo `json:"disk"`
}

type dockerVolumesResponse struct {
	EnvFilePath string         `json:"env_file_path"` // absolute path to .env
	Volumes     []dockerVolume `json:"volumes"`
}

// resolveComposePath returns the absolute path to the docker-compose file,
// derived from the .env file's directory (same folder, known filename).
func resolveComposePath(cfg *config.Config) string {
	envPath := resolveEnvPath(cfg)
	if envPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(envPath), "docker-compose.dev.yml")
}

// resolveEnvPath resolves the DockerComposeEnvPath relative to the config file.
func resolveEnvPath(cfg *config.Config) string {
	if cfg.DockerComposeEnvPath == "" {
		return ""
	}
	if filepath.IsAbs(cfg.DockerComposeEnvPath) {
		return cfg.DockerComposeEnvPath
	}
	base := filepath.Dir(cfg.FilePath)
	if base == "" || base == "." {
		base, _ = os.Getwd()
	}
	return filepath.Join(base, cfg.DockerComposeEnvPath)
}

// readDockerEnv reads KEY=VALUE pairs from the .env file.
// Missing file returns an empty map (not an error).
func readDockerEnv(envPath string) (map[string]string, error) {
	env := map[string]string{}
	f, err := os.Open(envPath)
	if os.IsNotExist(err) {
		return env, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok {
			env[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return env, scanner.Err()
}

func adminDockerVolumesGetHandler(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		envPath := resolveEnvPath(cfg)
		if envPath == "" {
			c.JSON(http.StatusNotFound, gin.H{"error": "docker_compose_env_path not configured"})
			return
		}

		env, err := readDockerEnv(envPath)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("read .env: %v", err)})
			return
		}

		absEnvPath, _ := filepath.Abs(envPath)

		volumes := []dockerVolume{
			{Key: envKeyPostgres, Label: "PostgreSQL (pgdata)", HostPath: env[envKeyPostgres]},
			{Key: envKeyPrometheus, Label: "Prometheus (promdata)", HostPath: env[envKeyPrometheus]},
			{Key: envKeyGrafana, Label: "Grafana (grafanadata)", HostPath: env[envKeyGrafana]},
		}
		for i, v := range volumes {
			if v.HostPath != "" {
				h, _ := resource.SenseHost(v.HostPath)
				volumes[i].Disk = diskInfo{FreeBytes: h.FreeDiskBytes, TotalBytes: h.TotalDiskBytes}
			}
		}

		c.JSON(http.StatusOK, dockerVolumesResponse{
			EnvFilePath: absEnvPath,
			Volumes:     volumes,
		})
	}
}

type dockerVolumePatchRequest struct {
	// Map of env key → host path (empty string = revert to named volume)
	Paths map[string]string `json:"paths" binding:"required"`
}

func adminDockerVolumesPatchHandler(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		envPath := resolveEnvPath(cfg)
		if envPath == "" {
			c.JSON(http.StatusNotFound, gin.H{"error": "docker_compose_env_path not configured"})
			return
		}

		var req dockerVolumePatchRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		allowed := map[string]bool{envKeyPostgres: true, envKeyPrometheus: true, envKeyGrafana: true}
		for k, hostPath := range req.Paths {
			if !allowed[k] {
				c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("unknown volume key: %q", k)})
				return
			}
			if hostPath != "" {
				if err := os.MkdirAll(hostPath, 0o755); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("%s: cannot create directory: %v", k, err)})
					return
				}
			}
		}

		env, err := readDockerEnv(envPath)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("read .env: %v", err)})
			return
		}

		for k, v := range req.Paths {
			if v == "" {
				delete(env, k)
			} else {
				env[k] = v
			}
		}

		if err := writeDockerEnv(envPath, env); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("write .env: %v", err)})
			return
		}

		// Determine which services changed and need restarting.
		serviceFor := map[string]string{
			envKeyPostgres:   "postgres",
			envKeyPrometheus: "prometheus",
			envKeyGrafana:    "grafana",
		}
		var services []string
		for k := range req.Paths {
			if svc, ok := serviceFor[k]; ok {
				services = append(services, svc)
			}
		}

		composePath := resolveComposePath(cfg)
		if composePath == "" || len(services) == 0 {
			c.JSON(http.StatusOK, gin.H{"restarted": false, "restart_error": "compose path not configured"})
			return
		}

		restartCtx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()

		args := append([]string{"compose", "-f", composePath, "up", "-d"}, services...)
		cmd := exec.CommandContext(restartCtx, "docker", args...)
		cmd.Dir = filepath.Dir(composePath)
		out, restartErr := cmd.CombinedOutput()
		if restartErr != nil {
			c.JSON(http.StatusOK, gin.H{
				"restarted":     false,
				"restart_error": fmt.Sprintf("%v\n%s", restartErr, strings.TrimSpace(string(out))),
			})
			return
		}

		c.JSON(http.StatusOK, gin.H{"restarted": true, "restarted_services": services})
	}
}

// writeDockerEnv writes env as KEY=VALUE lines, preserving non-volume keys.
func writeDockerEnv(envPath string, env map[string]string) error {
	if err := os.MkdirAll(filepath.Dir(envPath), 0o755); err != nil {
		return err
	}
	var sb strings.Builder
	sb.WriteString("# Docker Compose volume host paths — managed by Pingo admin.\n")
	sb.WriteString("# Empty or absent = use Docker named volume (data stored inside WSL VHDX).\n")
	sb.WriteString("# Non-empty = bind-mount the specified host directory.\n")
	sb.WriteString("# Restart Docker containers after changing: docker compose -f docker-compose.dev.yml up -d\n\n")

	for _, k := range []string{envKeyPostgres, envKeyPrometheus, envKeyGrafana} {
		if v, ok := env[k]; ok && v != "" {
			fmt.Fprintf(&sb, "%s=%s\n", k, v)
		} else {
			fmt.Fprintf(&sb, "# %s=\n", k)
		}
	}

	// Preserve other keys not managed by this handler.
	managedKeys := map[string]bool{envKeyPostgres: true, envKeyPrometheus: true, envKeyGrafana: true}
	for k, v := range env {
		if !managedKeys[k] {
			fmt.Fprintf(&sb, "%s=%s\n", k, v)
		}
	}

	return os.WriteFile(envPath, []byte(sb.String()), 0o644)
}
