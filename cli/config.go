package main

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type mcpConfig struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

type resolvedMCP struct {
	path, dir, source string
	filePresent       bool
	config            *mcpConfig
	parseError        string
}

func env(name string) string {
	return strings.TrimSpace(os.Getenv(name))
}

func agentHome() string {
	root := env("MEDIAX_HOME")
	if root == "" {
		home, _ := os.UserHomeDir()
		root = filepath.Join(home, ".mediax")
	}
	return filepath.Join(root, "agent")
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func resolveMCP() resolvedMCP {
	resolved := resolvedMCP{dir: agentHome(), path: env("MEDIAX_MCP_CONFIG"), source: "none"}
	if resolved.path == "" {
		resolved.path = filepath.Join(resolved.dir, "mcp.json")
	}
	resolved.filePresent = exists(resolved.path)
	config := mcpConfig{URL: env("MEDIAX_MCP_URL"), Token: env("MEDIAX_MCP_TOKEN")}
	source := "env"
	if config.URL != "" || config.Token != "" {
		if config.URL == "" || config.Token == "" {
			resolved.parseError = "MEDIAX_MCP_URL and MEDIAX_MCP_TOKEN must be set together"
			return resolved
		}
	} else {
		source = "file"
		if !resolved.filePresent {
			return resolved
		}
		content, err := os.ReadFile(resolved.path)
		if err != nil {
			resolved.parseError = "Unable to read mcp.json"
			return resolved
		}
		if err := json.Unmarshal(content, &config); err != nil {
			resolved.parseError = "mcp.json must contain a URL and token"
			return resolved
		}
		config.URL, config.Token = strings.TrimSpace(config.URL), strings.TrimSpace(config.Token)
		if config.URL == "" || config.Token == "" {
			resolved.parseError = "mcp.json missing url or token"
			return resolved
		}
	}
	if !validMCPURL(config.URL) {
		resolved.parseError = "MCP URL must be HTTP on localhost or 127.0.0.1, with a path and without credentials, query, or fragment"
		return resolved
	}
	resolved.source, resolved.config = source, &config
	return resolved
}

func validMCPURL(raw string) bool {
	endpoint, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(endpoint.Hostname())
	return endpoint.Scheme == "http" && (host == "localhost" || host == "127.0.0.1") &&
		endpoint.User == nil && endpoint.Path != "" && !strings.ContainsAny(raw, "?#")
}

func redact(message, token string) string {
	if token == "" {
		return message
	}
	return strings.ReplaceAll(message, token, "[redacted]")
}
