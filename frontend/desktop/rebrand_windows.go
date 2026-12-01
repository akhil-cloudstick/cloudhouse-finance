//go:build windows

package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Bump when the rebrand step changes, so installs that already ran it run it again.
const rebrandMarker = "rebrand-cloudhouse-finance-v1"

// The shortcuts that start this exe get the app's own name. PowerShell does the .lnk reading, the same COM object
// Windows' own shell uses; the exe's path comes in through the environment so no quoting can break the script.
const renameShortcutsScript = `
$ErrorActionPreference = 'SilentlyContinue'
$exe = $env:CH_REBRAND_EXE
$name = $env:CH_REBRAND_NAME
$shell = New-Object -ComObject WScript.Shell
foreach ($dir in @([Environment]::GetFolderPath('Programs'), [Environment]::GetFolderPath('Desktop'))) {
  if (-not $dir) { continue }
  Get-ChildItem -LiteralPath $dir -Filter *.lnk | ForEach-Object {
    $target = $shell.CreateShortcut($_.FullName).TargetPath
    if ($target -and ($target -ieq $exe) -and ($_.BaseName -ne $name)) {
      $wanted = Join-Path $dir ($name + '.lnk')
      if (Test-Path -LiteralPath $wanted) { Remove-Item -LiteralPath $_.FullName -Force }
      else { Rename-Item -LiteralPath $_.FullName -NewName ($name + '.lnk') }
    }
  }
}
`

/* rebrandInstall runs once per install, after an in-app update. Earlier builds were named after the business, and
 * an in-app update only swaps the exe: its shortcuts and its Apps & Features entry kept that name, and Explorer kept
 * the old cached icon. This renames them to CloudHouse Finance and tells Explorer to redraw icons. A fresh install
 * or a setup-run upgrade already gets all of this from the installer, so the step then changes nothing. */
func rebrandInstall() {
	defer func() { _ = recover() }()
	marker := filepath.Join(crashDir(), rebrandMarker)
	if _, err := os.Stat(marker); err == nil {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", renameShortcutsScript)
	cmd.Env = append(os.Environ(), "CH_REBRAND_EXE="+exe, "CH_REBRAND_NAME="+windowTitle)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	if err := cmd.Run(); err != nil {
		return // try again next start
	}

	renameUninstallEntry()
	refreshShellIcons()
	_ = os.MkdirAll(filepath.Dir(marker), 0o700)
	_ = os.WriteFile(marker, []byte(time.Now().Format(time.RFC3339)), 0o600)
}

// installerAppID is the AppId scripts/package-win.cjs gives this business's installer (sha1 of its code).
func installerAppID() string {
	slug := tenantSlug
	if slug == "" {
		slug = "cloudhouse"
	}
	sum := sha1.Sum([]byte("cloudhouse-finance:" + slug))
	h := hex.EncodeToString(sum[:])
	return strings.ToUpper("{" + h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32] + "}")
}

// renameUninstallEntry renames this app's row in Settings → Apps (the installer is per-user, so it lives in HKCU).
func renameUninstallEntry() {
	path := `Software\Microsoft\Windows\CurrentVersion\Uninstall\` + installerAppID() + "_is1"
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return // not installed by the setup (a portable copy): nothing to rename
	}
	defer key.Close()
	_ = key.SetStringValue("DisplayName", windowTitle)
}

// refreshShellIcons asks Explorer to drop its cached icons, so shortcuts and taskbar pins show the new one.
func refreshShellIcons() {
	const shcneAssocChanged = 0x08000000
	windows.NewLazySystemDLL("shell32.dll").NewProc("SHChangeNotify").Call(shcneAssocChanged, 0, 0, 0)
}
