//go:build windows

package main

// Чёрно-белый экран на Windows. Служба работает от имени системы и не может красить чужой экран,
// поэтому в сеансе пользователя запускается помощник «fokus.exe gray». Он держит экран серым
// (Magnification API, встроен в Windows) и сам выходит, когда служба говорит «цвет можно».
// Если помощник закрыть в диспетчере задач, служба запустит его снова через несколько секунд.

import (
	"io"
	"net"
	"net/http"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var (
	magDLL    = syscall.NewLazyDLL("Magnification.dll")
	magInit   = magDLL.NewProc("MagInitialize")
	magUninit = magDLL.NewProc("MagUninitialize")
	magSetFS  = magDLL.NewProc("MagSetFullscreenColorEffect")
)

const grayAgentAddr = "127.0.0.1:47891"

var lastGrayLaunch time.Time

func setGray(on bool) {
	if !on {
		return // помощник сам увидит и вернёт цвет
	}
	if c, err := net.DialTimeout("tcp", grayAgentAddr, 500*time.Millisecond); err == nil {
		c.Close()
		return
	}
	if time.Since(lastGrayLaunch) < 8*time.Second {
		return
	}
	lastGrayLaunch = time.Now()
	launchAsUser(exePath(), "gray")
}

func grayWanted() (want, ok bool) {
	req, _ := http.NewRequest("GET", "http://"+listenAddr+"/api/gray", nil)
	req.Header.Set("X-Fokus", "1")
	cl := http.Client{Timeout: 3 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		return true, false
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return string(b) == "1", true
}

func runGrayAgent() {
	ln, err := net.Listen("tcp", grayAgentAddr) // один помощник на компьютер
	if err != nil {
		return
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	runtime.LockOSThread()
	if r, _, _ := magInit.Call(); r == 0 {
		return
	}
	gray := [25]float32{0.3, 0.3, 0.3, 0, 0, 0.59, 0.59, 0.59, 0, 0, 0.11, 0.11, 0.11, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 1}
	ident := [25]float32{1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 1}
	fails := 0
	for {
		_, _, _ = magSetFS.Call(uintptr(unsafe.Pointer(&gray[0])))
		want, ok := grayWanted()
		if ok {
			fails = 0
		} else {
			fails++
		}
		// Служба сказала «цвет» — выходим. Службы нет 20 минут (удалили «Фокус») — тоже.
		if (ok && !want) || fails > 600 {
			break
		}
		time.Sleep(2 * time.Second)
	}
	_, _, _ = magSetFS.Call(uintptr(unsafe.Pointer(&ident[0])))
	_, _, _ = magUninit.Call()
}
