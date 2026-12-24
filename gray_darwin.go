//go:build darwin

package main

// Чёрно-белый экран на Mac: системные «Оттенки серого» (Универсальный доступ → Экран → Фильтры).
// Включаем их от имени того, кто сидит за компьютером, и повторяем каждые 20 секунд,
// чтобы выключить вручную в настройках не получилось.

import (
	"os/exec"
	"strings"
	"time"
)

var grayOn bool
var graySetAt time.Time

const grayJXA = `ObjC.import('Foundation');
$.NSBundle.bundleWithPath('/System/Library/PrivateFrameworks/UniversalAccess.framework').load;
ObjC.bindFunction('UAGrayscaleSetEnabled', ['void', ['bool']]);
$.UAGrayscaleSetEnabled(%v);`

func consoleUser() (uid, user string, ok bool) {
	out, err := exec.Command("stat", "-f", "%Su", "/dev/console").Output()
	user = strings.TrimSpace(string(out))
	if err != nil || user == "" || user == "root" {
		return "", "", false
	}
	idOut, err := exec.Command("id", "-u", user).Output()
	if err != nil {
		return "", "", false
	}
	return strings.TrimSpace(string(idOut)), user, true
}

func setGray(on bool) {
	if on == grayOn && (!on || time.Since(graySetAt) < 20*time.Second) {
		return
	}
	uid, user, ok := consoleUser()
	if !ok {
		return
	}
	script := strings.Replace(grayJXA, "%v", map[bool]string{true: "true", false: "false"}[on], 1)
	if exec.Command("launchctl", "asuser", uid, "sudo", "-u", user, "osascript", "-l", "JavaScript", "-e", script).Run() == nil {
		grayOn, graySetAt = on, time.Now()
	}
}

func runGrayAgent() {}
