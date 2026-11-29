package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/config"
)

const (
	launchModePanel  = "panel"
	launchModeSilent = "silent"
)

// launchPrefs stores whether the user prefers the interactive terminal panel
// or silent background + browser launch when opening the desktop app.
type launchPrefs struct {
	Mode       string `json:"mode"`
	Configured bool   `json:"configured"`
}

func normalizeLaunchMode(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case launchModePanel:
		return launchModePanel, true
	case launchModeSilent:
		return launchModeSilent, true
	default:
		return "", false
	}
}

func launchPrefsPath(dataDir string) string {
	return filepath.Join(dataDir, "launch-mode.json")
}

// readLaunchPrefs returns persisted launch preferences, defaulting to panel mode
// with Configured=false so first run always opens the interactive options terminal.
func readLaunchPrefs(dataDir string) launchPrefs {
	def := launchPrefs{Mode: launchModePanel, Configured: false}
	if strings.TrimSpace(dataDir) == "" {
		return def
	}
	raw, err := os.ReadFile(launchPrefsPath(dataDir))
	if err != nil {
		return def
	}
	var prefs launchPrefs
	if json.Unmarshal(raw, &prefs) != nil {
		return def
	}
	norm, ok := normalizeLaunchMode(prefs.Mode)
	if !ok {
		return def
	}
	prefs.Mode = norm
	return prefs
}

func writeLaunchPrefs(dataDir, mode string, configured bool) error {
	norm, ok := normalizeLaunchMode(mode)
	if !ok {
		return fmt.Errorf("invalid launch mode %q", mode)
	}
	if strings.TrimSpace(dataDir) == "" {
		return fmt.Errorf("empty data dir")
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	payload, err := json.MarshalIndent(launchPrefs{
		Mode:       norm,
		Configured: configured,
	}, "", "  ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')

	target := launchPrefsPath(dataDir)
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, payload, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return os.WriteFile(target, payload, 0o600)
	}
	return nil
}

func isGoTestProcess() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	lower := strings.ToLower(exe)
	return strings.Contains(lower, "go-build") ||
		strings.HasSuffix(lower, ".test") ||
		strings.HasSuffix(lower, ".test.exe")
}

// applyLaunchModeSetting persists the launch mode preference and updates OS shortcuts.
func applyLaunchModeSetting(cfg config.GatewaySettings, mode string) (launchPrefs, error) {
	norm, ok := normalizeLaunchMode(mode)
	if !ok {
		return launchPrefs{}, fmt.Errorf("modo de inicialização inválido: %q", mode)
	}
	if err := writeLaunchPrefs(cfg.Dirs.DataDir, norm, true); err != nil {
		return launchPrefs{}, err
	}
	if !isGoTestProcess() {
		exePath, err := os.Executable()
		if err != nil || strings.TrimSpace(exePath) == "" {
			exePath = "agy-gateway"
		}
		workDir := resolveConsoleWorkDir(cfg.Dirs.DataDir)
		_, _ = syncAppShortcutsForMode(exePath, workDir, norm)
	}
	return launchPrefs{Mode: norm, Configured: true}, nil
}
