package config

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

const Version = "0.1.0"

// Config holds backend runtime settings loaded from .env and environment variables.
type Config struct {
	Addr           string
	DataDir        string
	DefaultBaseURL string
	DefaultAPIKey  string
}

// Load resolves configuration from optional .env files and environment variables.
func Load() Config {
	loadDotEnv(".env")
	loadDotEnv(filepath.Join("..", ".env"))

	addr := getenvDefault("NOVELFILM_ADDR", "127.0.0.1:8090")
	dataDir := getenvDefault("NOVELFILM_DATA_DIR", defaultDataDir())
	if abs, err := filepath.Abs(dataDir); err == nil {
		dataDir = abs
	}

	return Config{
		Addr:           addr,
		DataDir:        dataDir,
		DefaultBaseURL: getenvDefault("NOVELFILM_BASE_URL", "https://supercoding.me/v1"),
		DefaultAPIKey:  strings.TrimSpace(os.Getenv("NOVELFILM_API_KEY")),
	}
}

func defaultDataDir() string {
	// If executed inside backend/, store data in ../data by default so root data/ is shared.
	if _, err := os.Stat("go.mod"); err == nil {
		if _, pErr := os.Stat(filepath.Join("..", "docs")); pErr == nil {
			return filepath.Join("..", "data")
		}
	}
	return "data"
}

func getenvDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.Trim(strings.TrimSpace(line[idx+1:]), `"'`)
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, val)
		}
	}
}
