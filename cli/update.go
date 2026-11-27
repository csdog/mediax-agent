package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	releasesURL   = "https://api.github.com/repos/csdog/mediax-agent/releases/latest"
	installURL    = "https://raw.githubusercontent.com/csdog/mediax-agent/main/skills/install.md"
	checkInterval = 24 * 60 * 60
)

type updateCache struct {
	Site          string  `json:"site_url"`
	CheckedAt     int64   `json:"checked_at"`
	LatestVersion *string `json:"latest_version"`
}

var versionPattern = regexp.MustCompile(`^([0-9]+)\.([0-9]+)\.([0-9]+)(?:[-+][0-9A-Za-z.-]+)?$`)

func normalizeVersion(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) > 0 && (raw[0] == 'v' || raw[0] == 'V') {
		raw = raw[1:]
	}
	if !versionPattern.MatchString(raw) {
		return ""
	}
	return raw
}

func newerVersion(latest, current string) bool {
	a := versionPattern.FindStringSubmatch(normalizeVersion(latest))
	b := versionPattern.FindStringSubmatch(normalizeVersion(current))
	if a == nil || b == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		left, _ := strconv.ParseUint(a[i], 10, 64)
		right, _ := strconv.ParseUint(b[i], 10, 64)
		if left != right {
			return left > right
		}
	}
	return false
}

func updateLocation() (string, string) {
	site, ok := os.LookupEnv("MEDIAX_UPDATE_URL")
	if !ok {
		site = releasesURL
	}
	return filepath.Join(agentHome(), "update.json"), strings.TrimRight(site, "/")
}

func readUpdateCache(path, site string) updateCache {
	var cache updateCache
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &cache) == nil && cache.Site == site {
		return cache
	}
	return updateCache{}
}

func (cache updateCache) fresh(now int64) bool {
	return now >= cache.CheckedAt && now-cache.CheckedAt < checkInterval
}

func latestVersion(site string) string {
	parsed, err := url.Parse(site)
	if err != nil || parsed.User != nil {
		return ""
	}
	host := parsed.Hostname()
	loopback := host == "localhost" || host == "127.0.0.1" || host == "::1"
	if parsed.Scheme != "https" && (parsed.Scheme != "http" || !loopback) {
		return ""
	}
	req, err := http.NewRequest(http.MethodGet, site, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "mediax-agent/"+version)
	client := &http.Client{
		Timeout:       time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	reply, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer reply.Body.Close()
	if reply.StatusCode < 200 || reply.StatusCode >= 300 {
		return ""
	}
	var data struct {
		Tag string `json:"tag_name"`
	}
	if json.NewDecoder(io.LimitReader(reply.Body, 1024*1024)).Decode(&data) != nil {
		return ""
	}
	return normalizeVersion(data.Tag)
}

func refreshUpdateCache() {
	if _, disabled := os.LookupEnv("MEDIAX_NO_UPDATE_CHECK"); disabled {
		return
	}
	path, site := updateLocation()
	cache := readUpdateCache(path, site)
	now := time.Now().Unix()
	if cache.fresh(now) {
		return
	}
	if latest := latestVersion(site); latest != "" {
		cache.LatestVersion = &latest
	}
	cache.Site, cache.CheckedAt = site, now

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".mediax-update-*.json")
	if err != nil {
		return
	}
	defer os.Remove(temp.Name())
	_, writeErr := fmt.Fprintln(temp, prettyJSON(cache))
	closeErr := temp.Close()
	if writeErr == nil && closeErr == nil {
		_ = os.Rename(temp.Name(), path)
	}
}

func notifyUpdate(stderr io.Writer) {
	if _, disabled := os.LookupEnv("MEDIAX_NO_UPDATE_CHECK"); disabled {
		return
	}
	file, ok := stderr.(*os.File)
	if !ok || !isTerminal(file) {
		return
	}
	path, site := updateLocation()
	cache := readUpdateCache(path, site)
	if cache.LatestVersion != nil && newerVersion(*cache.LatestVersion, version) {
		fmt.Fprintf(stderr, "WARN [Update available] : %s → %s.\nChangelog: %s\nCopy and chat with AI to update:\n请根据 %s，安装 mediax\n",
			version, *cache.LatestVersion, installURL, installURL)
	}
	if cache.fresh(time.Now().Unix()) {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	// A short-lived command cannot keep a background goroutine alive after it exits.
	child := exec.Command(exe, "--refresh-update-cache")
	if child.Start() == nil {
		_ = child.Process.Release()
	}
}
