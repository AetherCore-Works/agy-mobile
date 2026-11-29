package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestConsoleHelpersCrossPlatform(t *testing.T) {
	customDir := t.TempDir()
	t.Setenv("AGY_WORKSPACE", customDir)
	if got := resolveConsoleWorkDir("fallback"); got != customDir {
		t.Fatalf("expected AGY_WORKSPACE=%q, got %q", customDir, got)
	}

	h := newSupervisorPlatformHandle()
	h.closeHandle()

	logFile := filepath.Join(customDir, "gateway.err.log")
	if err := os.WriteFile(logFile, []byte("linha1\nlinha2\nlinha3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	showLogTail(logFile, 2)

	// LAN IP detection should never panic and exclude loopbacks
	for _, ip := range detectLANIPs() {
		if ip == "127.0.0.1" {
			t.Fatalf("loopback IP should be filtered from detectLANIPs")
		}
	}
}

func TestShouldRunConsoleController(t *testing.T) {
	cases := []struct {
		name        string
		goos        string
		args        []string
		headlessEnv string
		noConsole   string
		interactive bool
		want        bool
	}{
		{"windows interactive default", "windows", nil, "", "", true, true},
		{"windows non-interactive", "windows", nil, "", "", false, false},
		{"windows daemon flag", "windows", []string{"--daemon"}, "", "", true, false},
		{"windows headless env", "windows", nil, "1", "", true, false},
		{"windows no console env", "windows", nil, "", "true", true, false},
		{"linux default stays foreground server", "linux", nil, "", "", true, false},
		{"darwin default stays foreground server", "darwin", nil, "", "", true, false},
		{"linux explicit --console flag", "linux", []string{"--console"}, "", "", true, true},
		{"linux --daemon overrides --console", "linux", []string{"--daemon", "--console"}, "", "", true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := shouldRunConsoleController(tc.goos, tc.args, tc.headlessEnv, tc.noConsole, tc.interactive)
			if got != tc.want {
				t.Fatalf("shouldRunConsoleController(%q, %v, %q, %q, %v) = %v, want %v",
					tc.goos, tc.args, tc.headlessEnv, tc.noConsole, tc.interactive, got, tc.want)
			}
		})
	}
}

func TestBuildTtydArgsBindsLoopback(t *testing.T) {
	for _, tc := range []struct {
		goos  string
		shell string
	}{
		{"linux", "/bin/bash"},
		{"windows", "powershell.exe"},
	} {
		args := buildTtydArgs(tc.goos, "/tmp", tc.shell)
		idx := slices.Index(args, "-i")
		if idx < 0 || idx+1 >= len(args) || args[idx+1] != "127.0.0.1" {
			t.Fatalf("expected -i 127.0.0.1 in ttyd args for %s, got %v", tc.goos, args)
		}
	}
}

func TestLaunchPrefsPersistenceAndStartupAction(t *testing.T) {
	dataDir := t.TempDir()

	// Fresh install (no file yet): must default to panel + Configured=false so first run opens options terminal.
	firstRun := readLaunchPrefs(dataDir)
	if firstRun.Mode != launchModePanel || firstRun.Configured {
		t.Fatalf("expected first-run defaults (panel, configured=false), got %+v", firstRun)
	}

	if err := writeLaunchPrefs(dataDir, "SILENT", true); err != nil {
		t.Fatalf("writeLaunchPrefs silent failed: %v", err)
	}
	gotSilent := readLaunchPrefs(dataDir)
	if gotSilent.Mode != launchModeSilent || !gotSilent.Configured {
		t.Fatalf("expected silent/configured=true, got %+v", gotSilent)
	}

	if err := writeLaunchPrefs(dataDir, launchModePanel, true); err != nil {
		t.Fatalf("writeLaunchPrefs panel failed: %v", err)
	}
	gotPanel := readLaunchPrefs(dataDir)
	if gotPanel.Mode != launchModePanel || !gotPanel.Configured {
		t.Fatalf("expected panel/configured=true, got %+v", gotPanel)
	}

	cases := []struct {
		name        string
		goos        string
		args        []string
		headlessEnv string
		noConsole   string
		interactive bool
		prefs       launchPrefs
		want        consoleStartupAction
	}{
		{"windows first run opens panel", "windows", nil, "", "", true, firstRun, consoleActionPanel},
		{"windows first run --console opens panel", "windows", []string{"--console"}, "", "", true, firstRun, consoleActionPanel},
		{"windows configured panel stays panel", "windows", []string{"--console"}, "", "", true, gotPanel, consoleActionPanel},
		{"windows configured silent double-click runs silent", "windows", nil, "", "", true, gotSilent, consoleActionSilentLaunch},
		{"windows configured silent --console shortcut runs silent", "windows", []string{"--console"}, "", "", true, gotSilent, consoleActionSilentLaunch},
		{"windows configured silent overridden by --panel", "windows", []string{"--panel"}, "", "", true, gotSilent, consoleActionPanel},
		{"--launch-silent runs silent even non-interactive", "windows", []string{"--launch-silent"}, "", "", false, firstRun, consoleActionSilentLaunch},
		{"--daemon always runs server", "windows", []string{"--daemon"}, "", "", false, gotSilent, consoleActionServer},
		{"AGY_HEADLESS always runs server", "windows", []string{"--console"}, "1", "", true, gotPanel, consoleActionServer},
		{"linux default stays server", "linux", nil, "", "", true, gotSilent, consoleActionServer},
		{"linux --console respects silent", "linux", []string{"--console"}, "", "", true, gotSilent, consoleActionSilentLaunch},
		{"linux --panel forces panel", "linux", []string{"--panel"}, "", "", true, gotSilent, consoleActionPanel},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveConsoleStartupAction(tc.goos, tc.args, tc.headlessEnv, tc.noConsole, tc.interactive, tc.prefs)
			if got != tc.want {
				t.Fatalf("resolveConsoleStartupAction(...) = %q, want %q", got, tc.want)
			}
		})
	}
}
