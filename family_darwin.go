//go:build darwin

package main

import (
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var lsField = regexp.MustCompile(`"(LSBundlePath|LSDisplayName)"="(.*)"`)
var lastFgCheck time.Time

// watchForeground: на Mac открытую программу показывает lsappinfo от имени того, кто сидит за компьютером.
func watchForeground() {
	if time.Since(lastFgCheck) < 3*time.Second {
		return
	}
	lastFgCheck = time.Now()
	uid, user, ok := consoleUser()
	if !ok {
		return
	}
	out, err := exec.Command("launchctl", "asuser", uid, "sudo", "-u", user, "/bin/sh", "-c",
		`a=$(lsappinfo front); lsappinfo info -only bundlepath "$a"; lsappinfo info -only name "$a"`).Output()
	if err != nil {
		return
	}
	var path, name string
	for _, m := range lsField.FindAllStringSubmatch(string(out), -1) {
		if m[1] == "LSBundlePath" {
			path = m[2]
		} else {
			name = m[2]
		}
	}
	app := strings.TrimSuffix(filepath.Base(path), ".app")
	if path == "" || app == "Finder" || app == "loginwindow" {
		return
	}
	if name == "" {
		name = app
	}
	setForeground(app, name)
}

func runWatchAgent() {}
