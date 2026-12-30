// Фокус для Windows и Mac: блок видео, ночной режим, правила для сайтов и программ.
// Ослабить что-либо можно только одноразовым кодом Google Authenticator владельца ключа.
package main

import (
	"fmt"
	"net"
	"os"
	"time"
)

var version = "1.0.0" // подставляется при сборке

// quiet: установка из установщика (.pkg / Setup.exe) — без своих окон.
var quiet bool

const listenAddr = "127.0.0.1:47890"
const uiURL = "http://127.0.0.1:47890/"

func main() {
	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "service":
		runService()
	case "install", "":
		quiet = len(os.Args) > 2 && os.Args[2] == "/quiet"
		install()
	case "open", "uninstall":
		openUI()
	case "gray":
		runGrayAgent() // помощник в сеансе пользователя: держит экран чёрно-белым
	case "watch":
		runWatchAgent() // помощник в сеансе пользователя: какая программа открыта («Семья»)
	case "version":
		fmt.Println(version)
	default:
		fmt.Println("fokus: install | service | version")
	}
}

func runService() {
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return // уже запущен
	}
	loadState()
	go serveUI(ln)
	go updateLoop()
	tick := 0
	for {
		enforce(tick%200 == 0) // раз в ~10 минут — полная перезапись (на случай ручных правок)
		tick++
		time.Sleep(3 * time.Second)
	}
}

var lastKey string
var lastVideo, lastVK, lastIG, videoKnown bool

// enforce применяет текущие блокировки. Пишет в систему только при изменениях.
func enforce(force bool) {
	stMu.Lock()
	a := computeActive(st, time.Now())
	stMu.Unlock()
	key := fmt.Sprint(a.Video, a.Night, a.VK, a.IG, a.Sites, a.Paths)
	if force || key != lastKey {
		applyBlocks(a)
		lastKey = key
	}
	// Блок видео включился или снялся: Chrome сам долго не перечитывает правила,
	// поэтому перезапускаем его (вкладки восстановятся).
	if videoKnown && (a.Video != lastVideo || a.VK != lastVK || a.IG != lastIG) {
		go restartChrome()
	}
	lastVideo, lastVK, lastIG, videoKnown = a.Video, a.VK, a.IG, true
	killApps(a.Apps)
	setGray(a.Gray)
	if !force {
		go func() { watchForeground(); familyTick() }()
	}
}
