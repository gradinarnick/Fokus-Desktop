//go:build windows

package main

// Служба Windows работает от имени системы и не видит окна пользователя. Поэтому в его сеансе
// работает помощник «fokus.exe watch»: раз в 3 секунды сообщает службе, какая программа на переднем плане.
// Закроют его в диспетчере задач — служба запустит снова.

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

const watchAgentAddr = "127.0.0.1:47892"

var (
	procFgWindow    = user32.NewProc("GetForegroundWindow")
	procWindowPid   = user32.NewProc("GetWindowThreadProcessId")
	lastWatchLaunch time.Time
)

func watchForeground() {
	stMu.Lock()
	on := st.FamURL != ""
	stMu.Unlock()
	if !on {
		return
	}
	if c, err := net.DialTimeout("tcp", watchAgentAddr, 500*time.Millisecond); err == nil {
		c.Close()
		return
	}
	if time.Since(lastWatchLaunch) < 10*time.Second {
		return
	}
	lastWatchLaunch = time.Now()
	launchAsUser(exePath(), "watch")
}

var exeLabels = map[string]string{"chrome": "Chrome", "msedge": "Edge", "firefox": "Firefox", "telegram": "Telegram",
	"explorer": "Проводник", "winword": "Word", "excel": "Excel", "powerpnt": "PowerPoint", "steam": "Steam",
	"discord": "Discord", "whatsapp": "WhatsApp", "viber": "Viber", "spotify": "Spotify", "code": "VS Code"}

func runWatchAgent() {
	ln, err := net.Listen("tcp", watchAgentAddr) // один помощник на компьютер
	if err != nil {
		return
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	cl := http.Client{Timeout: 3 * time.Second}
	fails := 0
	for {
		time.Sleep(3 * time.Second)
		hwnd, _, _ := procFgWindow.Call()
		if hwnd == 0 {
			continue
		}
		var pid uint32
		procWindowPid.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		p := imagePath(pid)
		if p == "" {
			continue
		}
		exe := filepath.Base(p)
		low := strings.ToLower(strings.TrimSuffix(exe, filepath.Ext(exe)))
		if low == "fokus" || low == "lockapp" || low == "searchhost" || low == "shellexperiencehost" {
			continue
		}
		label := exeLabels[low]
		if label == "" {
			label = strings.TrimSuffix(exe, filepath.Ext(exe))
		}
		b, _ := json.Marshal(map[string]string{"App": exe, "Label": label})
		req, _ := http.NewRequest("POST", "http://"+listenAddr+"/api/fg", bytes.NewReader(b))
		req.Header.Set("X-Fokus", "1")
		resp, err := cl.Do(req)
		if err != nil {
			if fails++; fails > 40 { // служба пропала надолго — выходим, она запустит помощника снова
				return
			}
			continue
		}
		resp.Body.Close()
		fails = 0
	}
}
