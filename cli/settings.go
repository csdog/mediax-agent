package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type cliSettings struct {
	RefreshInterval     time.Duration
	DiscoveryTimeout    time.Duration
	ConnectionTimeout   time.Duration
	DoctorTimeout       time.Duration
	ToolCallTimeout     time.Duration
	SessionCloseTimeout time.Duration
}

type durationSetting struct {
	name, fallback string
	target         *time.Duration
	allowZero      bool
}

func cliSettingsPath() string {
	if path := env("MEDIAX_CLI_CONFIG"); path != "" {
		return path
	}
	return filepath.Join(agentHome(), "cli.json")
}

func settingsFields(settings *cliSettings) []durationSetting {
	return []durationSetting{
		{"toolRefreshInterval", "5m", &settings.RefreshInterval, true},
		{"discoveryTimeout", "3s", &settings.DiscoveryTimeout, false},
		{"connectionTimeout", "3s", &settings.ConnectionTimeout, false},
		{"doctorTimeout", "1.5s", &settings.DoctorTimeout, false},
		{"toolCallTimeout", "0s", &settings.ToolCallTimeout, true},
		{"sessionCloseTimeout", "1s", &settings.SessionCloseTimeout, false},
	}
}

func readCLISettings() (cliSettings, error) {
	var settings cliSettings
	path := cliSettingsPath()
	overrides := make(map[string]string)
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &overrides); err != nil || overrides == nil {
			return settings, fmt.Errorf("invalid CLI settings in %s: expected an object with duration strings", path)
		}
	} else if !os.IsNotExist(err) {
		return settings, fmt.Errorf("cannot read CLI settings: %w", err)
	}
	for _, field := range settingsFields(&settings) {
		value, ok := overrides[field.name]
		if !ok {
			value = field.fallback
		}
		duration, err := time.ParseDuration(value)
		if err != nil || duration < 0 || (duration == 0 && !field.allowZero) {
			return settings, fmt.Errorf("invalid %s in %s: expected a duration such as 500ms or 5m", field.name, path)
		}
		*field.target = duration
	}
	return settings, nil
}

func installCLISettings() error {
	// An explicit settings path belongs to its caller and may be read-only.
	if env("MEDIAX_CLI_CONFIG") != "" {
		return nil
	}
	path := cliSettingsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	defaults := make(map[string]string)
	for _, field := range settingsFields(&cliSettings{}) {
		defaults[field.name] = field.fallback
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if os.IsExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	_, writeErr := fmt.Fprintln(file, prettyJSON(defaults))
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(path)
	}
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}
