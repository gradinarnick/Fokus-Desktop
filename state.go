package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Rule — правило для сайта или программы.
type Rule struct {
	Target string `json:"target"` // домен (youtube.com) или программа (Telegram.exe / Telegram)
	Kind   string `json:"kind"`   // "site" | "app"
	Mode   string `json:"mode"`   // "always" | "night" | "sched"
	From   int    `json:"from"`   // минуты от полуночи (для sched)
	To     int    `json:"to"`
}

// State — всё, что «Фокус» помнит. Файл доступен только системе/администратору.
type State struct {
	Secret     string           `json:"secret"`
	LastStep   int64            `json:"lastStep"`
	VideoBlock bool             `json:"videoBlock"`
	Night      bool             `json:"night"`
	NightStart int              `json:"nightStart"`
	NightEnd   int              `json:"nightEnd"`
	Rules      []Rule           `json:"rules"`
	Unlock     map[string]int64 `json:"unlock"`    // "all" | "video" | "night" -> до какого времени (unix)
	FreeDay    string           `json:"freeDay"`   // день (ГГГГ-ММ-ДД), когда открывали видео без кода
	FreeCount  int              `json:"freeCount"` // сколько раз в этот день
	TgBlock    bool             `json:"tgBlock"`   // Telegram закрыт, открывается кнопками 2/5/10/15 мин (как на Android)
	Gray       bool             `json:"gray"`      // чёрно-белый экран, цвет — кнопками 2…20 мин (как на Android)
	// «Семья» (30.12.2026)
	FamURL    string            `json:"famURL"`    // адрес страницы семьи (приходит ссылкой «Этот компьютер»)
	FamOwner  string            `json:"famOwner"`  // чей компьютер: Коля или Диана
	FamID     string            `json:"famID"`
	FamDay    string            `json:"famDay"`
	FamUse    map[string]int64  `json:"famUse"`    // программа -> миллисекунд сегодня
	FamLabels map[string]string `json:"famLabels"` // программа -> подпись
	FamBlock  map[string]int64  `json:"famBlock"`  // программа -> закрыта семьёй до (unix)
}

// Ночью без кода можно открыть всё (кроме видео) на nightBreakMinutes минут: срочно ответить.
const nightBreakMinutes = 2

// Видео без кода: freeTimes раз в день по freeMinutes минут.
const freeTimes, freeMinutes = 5, 10

func freeLeft(s *State, now time.Time) int {
	if s.FreeDay != now.Format("2006-01-02") {
		return freeTimes
	}
	if s.FreeCount >= freeTimes {
		return 0
	}
	return freeTimes - s.FreeCount
}

var (
	stMu sync.Mutex
	st   *State
)

func statePath() string { return filepath.Join(dataDir(), "state.json") }

func loadState() {
	stMu.Lock()
	defer stMu.Unlock()
	s := &State{VideoBlock: true, Night: false, NightStart: 22 * 60, NightEnd: 7 * 60, Unlock: map[string]int64{}}
	if b, err := os.ReadFile(statePath()); err == nil {
		_ = json.Unmarshal(b, s)
	}
	if s.Unlock == nil {
		s.Unlock = map[string]int64{}
	}
	// Блок видео нельзя выключить насовсем: только открыть на время, потом он закроется сам.
	s.VideoBlock = true
	st = s
}

// saveLocked — вызывать под stMu.
func saveLocked() {
	b, _ := json.MarshalIndent(st, "", "  ")
	tmp := statePath() + ".tmp"
	if os.WriteFile(tmp, b, 0600) == nil {
		_ = os.Rename(tmp, statePath())
	}
}

func unlocked(s *State, scope string) bool {
	return s.Unlock[scope] > time.Now().Unix()
}

func minuteOfDay(t time.Time) int { return t.Hour()*60 + t.Minute() }

func inRange(t time.Time, from, to int) bool {
	if from == to {
		return false
	}
	m := minuteOfDay(t)
	if from < to {
		return m >= from && m < to
	}
	return m >= from || m < to
}

// Что сейчас действует.
type Active struct {
	Video bool
	Night bool
	VK    bool     // ВКонтакте открыт кнопкой (без видео)
	IG    bool     // Instagram открыт кнопкой
	Tg    bool     // Telegram закрыт
	Gray  bool     // экран чёрно-белый
	Sites []string // домены, закрытые полностью
	Paths []string // адреса с путём (только Chrome)
	Apps  []string // программы, которые закрываются
}

func computeActive(s *State, now time.Time) Active {
	a := Active{}
	a.Apps = famBlocked(s) // закрыто со страницы семьи — сильнее любых разблокировок
	if unlocked(s, "all") {
		return a
	}
	a.Video = s.VideoBlock && !unlocked(s, "video")
	a.Night = s.Night && inRange(now, s.NightStart, s.NightEnd) && !unlocked(s, "night")
	a.VK = unlocked(s, "vk")
	a.IG = unlocked(s, "ig")
	a.Tg = s.TgBlock && !unlocked(s, "tg")
	a.Gray = s.Gray && !unlocked(s, "gray")
	seen := map[string]bool{}
	add := func(d string) {
		if !seen[d] {
			seen[d] = true
			a.Sites = append(a.Sites, d)
		}
	}
	if a.Video {
		for _, d := range videoDomains {
			add(d)
		}
		for _, d := range dohDomains {
			add(d)
		}
		a.Paths = append(a.Paths, videoPaths...)
		a.Apps = append(a.Apps, videoApps...)
	}
	if a.Night {
		for _, d := range nightDomains {
			if (a.VK && vkDomains[d]) || (a.IG && igDomains[d]) {
				continue
			}
			add(d)
		}
		a.Apps = append(a.Apps, nightApps...)
	}
	if a.Tg {
		for _, d := range tgDomains {
			add(d)
		}
		a.Apps = append(a.Apps, tgApps...)
	}
	for _, r := range s.Rules {
		if unlocked(s, "rule:"+r.Target) {
			continue // это правило открыто по коду на время
		}
		on := r.Mode == "always" || (r.Mode == "night" && a.Night) || (r.Mode == "sched" && inRange(now, r.From, r.To))
		if !on {
			continue
		}
		if r.Kind == "app" {
			a.Apps = append(a.Apps, r.Target)
		} else if strings.Contains(r.Target, "/") {
			a.Paths = append(a.Paths, r.Target)
		} else {
			add(r.Target)
		}
	}
	return a
}
