package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type toolCache struct {
	LastRequestedAt time.Time `json:"lastRequestedAt"`
	Tools           []mcpTool `json:"tools"`
}

type toolCacheMode int

const (
	refreshIfDue toolCacheMode = iota
	primeIfMissing
	refreshNow
)

const missingToolCache = "本地还没有 MCP 工具列表。启动 MediaX Desktop 后重试，或运行 mediax-cli tools --refresh。"

func toolCachePath(config mcpConfig) string {
	id := sha256.Sum256([]byte(config.URL + "\x00" + config.Token))
	return filepath.Join(agentHome(), "cache", "mcp-tools-"+hex.EncodeToString(id[:])+".json")
}

func readToolCache(path string) toolCache {
	var cache toolCache
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &cache) == nil {
		return cache
	}
	return toolCache{}
}

func (cache toolCache) due(now time.Time, interval time.Duration) bool {
	return interval > 0 && (now.Before(cache.LastRequestedAt) || now.Sub(cache.LastRequestedAt) >= interval)
}

func writeToolCache(path string, cache toolCache) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".mcp-tools-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	writeErr := json.NewEncoder(temp).Encode(cache)
	closeErr := temp.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(temp.Name(), path)
}

func refreshToolCache(config mcpConfig, settings cliSettings, mode toolCacheMode) (toolCache, error) {
	path := toolCachePath(config)
	lock, acquired, err := lockToolCache(path + ".lock")
	if err != nil {
		return toolCache{}, fmt.Errorf("cannot lock the MCP tool cache: %w", err)
	}
	if !acquired {
		return readToolCache(path), errors.New("MCP 工具列表正在刷新。")
	}
	defer lock.Close()

	cache := readToolCache(path)
	now := time.Now()
	switch mode {
	case primeIfMissing:
		if cache.Tools != nil {
			return cache, nil
		}
	case refreshIfDue:
		if !cache.due(now, settings.RefreshInterval) {
			return cache, nil
		}
	}

	// Write the attempt time before making the request. A timeout or interrupted worker
	// should not cause every new invocation to launch another refresh.
	cache.LastRequestedAt = now
	if err := writeToolCache(path, cache); err != nil {
		return cache, fmt.Errorf("cannot write the MCP tool cache: %w", err)
	}
	client := newMCPClient(config, settings)
	defer client.close()
	ctx, cancel := context.WithTimeout(context.Background(), settings.DiscoveryTimeout)
	defer cancel()
	tools, err := discoverTools(ctx, client)
	if err != nil {
		return cache, err
	}
	cache.Tools = tools
	if err := writeToolCache(path, cache); err != nil {
		return cache, fmt.Errorf("cannot write the MCP tool cache: %w", err)
	}
	return cache, nil
}

func scheduleToolRefresh(cache toolCache, settings cliSettings) {
	if !cache.due(time.Now(), settings.RefreshInterval) {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	// The worker re-reads the connection and cache after taking a cross-process lock.
	child := exec.Command(exe, "--refresh-mcp-tools")
	if child.Start() == nil {
		_ = child.Process.Release()
	}
}

func runToolCacheWorker(mode toolCacheMode) int {
	resolved := resolveMCP()
	if resolved.config == nil {
		return 1
	}
	settings, err := readCLISettings()
	if err != nil {
		return 1
	}
	if _, err := refreshToolCache(*resolved.config, settings, mode); err != nil {
		return 1
	}
	return 0
}
