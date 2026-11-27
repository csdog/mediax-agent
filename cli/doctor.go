package main

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"
)

type doctorData struct {
	CLI struct {
		Version  string `json:"version"`
		Runtime  string `json:"runtime"`
		Platform string `json:"platform"`
		Arch     string `json:"arch"`
	} `json:"cli"`
	Config struct {
		Dir          string  `json:"dir"`
		DirPresent   bool    `json:"dirPresent"`
		SettingsPath string  `json:"settingsPath"`
		Path         string  `json:"path"`
		FilePresent  bool    `json:"filePresent"`
		Source       string  `json:"source"`
		ParseError   *string `json:"parseError"`
		URL          *string `json:"url"`
		TokenPresent bool    `json:"tokenPresent"`
	} `json:"config"`
	Desktop struct {
		Configured bool      `json:"configured"`
		Reachable  bool      `json:"reachable"`
		Probe      *mcpProbe `json:"probe"`
		Note       string    `json:"note"`
	} `json:"desktop"`
	Readiness struct {
		CanCallControlAPI bool     `json:"canCallControlApi"`
		Blockers          []string `json:"blockers"`
	} `json:"readiness"`
}

type mcpProbe struct {
	OK        bool    `json:"ok"`
	URL       string  `json:"url"`
	Status    *int    `json:"status"`
	LatencyMs int64   `json:"latencyMs"`
	Error     *string `json:"error"`
	Protocol  string  `json:"protocolVersion,omitempty"`
	Tools     int     `json:"tools"`
}

func diagnose(settings cliSettings) doctorData {
	resolved := resolveMCP()
	report := doctorData{}
	report.CLI.Version = version
	report.CLI.Runtime = "go " + strings.TrimPrefix(runtime.Version(), "go")
	report.CLI.Platform, report.CLI.Arch = runtime.GOOS, runtime.GOARCH
	if runtime.GOOS == "windows" {
		report.CLI.Platform = "win32"
	}
	if runtime.GOARCH == "amd64" {
		report.CLI.Arch = "x64"
	}
	report.Config.Dir, report.Config.Path = resolved.dir, resolved.path
	report.Config.DirPresent, report.Config.FilePresent = exists(resolved.dir), resolved.filePresent
	report.Config.Source = resolved.source
	report.Config.SettingsPath = cliSettingsPath()
	report.Readiness.Blockers = []string{}
	if resolved.parseError != "" {
		report.Config.ParseError = &resolved.parseError
		report.Readiness.Blockers = append(report.Readiness.Blockers, resolved.parseError)
	}
	if resolved.config == nil {
		report.Desktop.Note = "No MediaX MCP configuration. Start Desktop or set MEDIAX_MCP_URL and MEDIAX_MCP_TOKEN."
		report.Readiness.Blockers = append(report.Readiness.Blockers, report.Desktop.Note)
		return report
	}
	config := resolved.config
	report.Config.URL = &config.URL
	report.Config.TokenPresent, report.Desktop.Configured = true, true
	cache := readToolCache(toolCachePath(*config))
	scheduleToolRefresh(cache, settings)
	probe := probeMCP(*config, settings, len(cache.Tools))
	report.Desktop.Probe, report.Desktop.Reachable = &probe, probe.OK
	report.Readiness.CanCallControlAPI = probe.OK
	report.Desktop.Note = "MediaX Desktop MCP is ready."
	if !probe.OK {
		report.Desktop.Note = "MediaX Desktop MCP connection failed."
		report.Readiness.Blockers = append(report.Readiness.Blockers, *probe.Error)
	}
	return report
}

func probeMCP(config mcpConfig, settings cliSettings, cachedTools int) mcpProbe {
	started := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), settings.DoctorTimeout)
	defer cancel()
	client := newMCPClient(config, settings)
	defer client.close()
	err := client.initialize(ctx)
	probe := mcpProbe{URL: config.URL, Protocol: client.protocol, Tools: cachedTools, LatencyMs: time.Since(started).Round(time.Millisecond).Milliseconds()}
	if err == nil {
		status := 200
		probe.OK, probe.Status = true, &status
	} else {
		var statusError mcpHTTPError
		if errors.As(err, &statusError) {
			status := int(statusError)
			probe.Status = &status
		}
		message := err.Error()
		probe.Error = &message
	}
	return probe
}

func (report doctorData) lines() []string {
	config, desktop := report.Config, report.Desktop
	lines := []string{
		"MediaX Agent doctor  v" + version, "",
		fmt.Sprintf("CLI     %s · %s/%s", report.CLI.Runtime, report.CLI.Platform, report.CLI.Arch),
		"Config  " + config.Path,
		fmt.Sprintf("        present=%t source=%s", config.FilePresent, config.Source),
		fmt.Sprintf("Desktop configured=%t reachable=%t", desktop.Configured, desktop.Reachable),
		"        " + desktop.Note,
	}
	if probe := desktop.Probe; probe != nil {
		lines = append(lines, fmt.Sprintf("MCP     %s · %dms", probe.URL, probe.LatencyMs))
		if probe.OK {
			lines = append(lines, fmt.Sprintf("        protocol=%s cachedTools=%d", probe.Protocol, probe.Tools))
		}
	}
	if report.Readiness.CanCallControlAPI {
		return append(lines, "", "OK — MediaX MCP reachable.")
	}
	lines = append(lines, "", "Not ready:")
	for _, blocker := range report.Readiness.Blockers {
		lines = append(lines, "  - "+blocker)
	}
	return lines
}
