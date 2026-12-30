package main

import "runtime"

// Пока закрыто видео, Chrome ищет адреса только через фильтр NextDNS «Фокус»:
// он закрывает любые сайты с видео и пиратские кинотеатры целыми категориями.
const nextDNSProfile = "b7f741"

// На время кнопки «ВКонтакте» — копия фильтра, где ВК открыт (сообщения, музыка, сервисы),
// а видео ВК закрыто: его серверы в чёрном списке, адреса vk.com/video — в правилах Chrome.
const nextDNSVKProfile = "bf3af6"

// На время кнопки «Instagram» — копия фильтра «Фокус», где Instagram разрешён, а всё остальное закрыто так же.
const nextDNSIGProfile = "1bf3b9"

var dnsDevice = map[string]string{"windows": "Windows", "darwin": "Mac"}[runtime.GOOS]

func dohTemplate(a Active) string {
	id := nextDNSProfile
	if a.VK {
		id = nextDNSVKProfile
	}
	if a.IG {
		id = nextDNSIGProfile
	}
	return "https://dns.nextdns.io/" + id + "/" + dnsDevice
}

// Домены ВК, которые открываются кнопкой «ВКонтакте» (ночью тоже).
var vkDomains = map[string]bool{"vk.com": true, "vk.ru": true, "vk.me": true, "m.vk.com": true}

// Минуты для кнопки «ВКонтакте».
var vkMinutes = []int{5, 10, 15, 20}

// Instagram: домены, которые не закрываются ночью, пока он открыт кнопкой, и минуты для кнопки.
var igDomains = map[string]bool{"instagram.com": true, "cdninstagram.com": true, "threads.net": false}
var igMinutes = []int{2, 3, 15, 30}

// Программы, которые закрываются при блоке видео: другие браузеры и видеоплееры.
var videoApps = func() []string {
	if runtime.GOOS == "windows" {
		return []string{
			"msedge.exe", "firefox.exe", "browser.exe", "opera.exe", "opera_gx.exe", "brave.exe", "vivaldi.exe",
			"iexplore.exe", "waterfox.exe", "librewolf.exe", "tor.exe", "chromium.exe", "yandex.exe", "arc.exe",
			"vlc.exe", "wmplayer.exe", "mpc-hc.exe", "mpc-hc64.exe", "mpc-be.exe", "mpc-be64.exe", "PotPlayer.exe",
			"PotPlayerMini.exe", "PotPlayerMini64.exe", "KMPlayer.exe", "KMPlayer64.exe", "mpv.exe", "GOM.exe",
			"smplayer.exe", "5KPlayer.exe", "Video.UI.exe", "Microsoft.Media.Player.exe", "Kodi.exe", "Plex.exe",
		}
	}
	return []string{
		"Safari", "Firefox", "Microsoft Edge", "Opera", "Opera GX", "Brave Browser", "Yandex", "Vivaldi", "Arc",
		"Orion", "Chromium", "Tor Browser", "VLC", "QuickTime Player", "IINA", "Infuse", "Infuse 7", "Movist",
		"Movist Pro", "Elmedia Video Player", "TV", "5KPlayer", "Plex", "Kodi",
	}
}()

// Программы, закрытые ночью (соцсети, игры). Telegram ночью открыт (просьба Коли).
var nightApps = func() []string {
	if runtime.GOOS == "windows" {
		return []string{"Discord.exe", "steam.exe", "EpicGamesLauncher.exe", "Battle.net.exe", "Instagram.exe", "TikTok.exe"}
	}
	return []string{"Discord", "Steam", "Steam Helper", "Battle.net"}
}()

// Exe-файлы, которые Windows не даёт запустить (IFEO), пока действует блок видео: только браузеры.
var ifeoBrowsers = []string{
	"msedge.exe", "firefox.exe", "browser.exe", "opera.exe", "opera_gx.exe", "brave.exe", "vivaldi.exe",
	"iexplore.exe", "waterfox.exe", "librewolf.exe", "chromium.exe", "yandex.exe",
}

// Telegram (если включено «Telegram закрыт»): сайты и программа. Открывается без кода на tgMinutes минут.
var tgDomains = []string{"telegram.org", "web.telegram.org", "t.me", "telegram.me", "telegra.ph"}
var tgApps = func() []string {
	if runtime.GOOS == "windows" {
		return []string{"Telegram.exe", "AyuGram.exe", "Kotatogram.exe", "64Gram.exe", "Unigram.exe"}
	}
	return []string{"Telegram", "Telegram Desktop", "Telegram Lite", "Unigram"}
}()
var tgMinutes = []int{2, 5, 10, 15}

// Цвет на время, пока включён чёрно-белый экран.
var grayMinutes = []int{2, 5, 10, 15, 20}
