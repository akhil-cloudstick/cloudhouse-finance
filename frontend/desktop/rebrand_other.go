//go:build !windows

package main

// rebrandInstall has nothing to do here: the Mac updater moves the bundle to its new name itself
// (update.installPath), and a Linux build is a single binary with no shortcut.
func rebrandInstall() {}
