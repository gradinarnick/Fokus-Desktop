package main

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"runtime"
	"strings"
	"time"
)

//go:embed ui
var uiFiles embed.FS

var pendingSecret string // новый ключ, ещё не подтверждённый кодом
var pendingImported bool  // ключ взят из QR Google Authenticator

func serveUI(ln net.Listener) {
	sub, _ := fs.Sub(uiFiles, "ui")
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(sub)))
	mux.HandleFunc("/api/state", apiState)
	mux.HandleFunc("/api/do", apiDo)
	mux.HandleFunc("/api/apps", apiApps)
	mux.HandleFunc("/api/gray", apiGray)
	mux.HandleFunc("/api/fg", apiFg)
	mux.HandleFunc("/family/join", apiFamilyJoin)
	srv := &http.Server{Handler: guard(mux), ReadTimeout: 20 * time.Second}
	_ = srv.Serve(ln)
}

// guard: только с этого компьютера и только со страницы «Фокуса» (защита от чужих сайтов).
func guard(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != listenAddr && r.Host != "localhost:47890" {
			http.Error(w, "forbidden", 403)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Header.Get("X-Fokus") != "1" {
			http.Error(w, "forbidden", 403)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		h.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func stateView() map[string]any {
	now := time.Now()
	a := computeActive(st, now)
	unl := map[string]int64{}
	for k, v := range st.Unlock {
		if v > now.Unix() {
			unl[k] = v
		}
	}
	v := map[string]any{
		"version":      version,
		"os":           runtime.GOOS,
		"keySet":       st.Secret != "",
		"video":        st.VideoBlock,
		"night":        st.Night,
		"nightStart":   st.NightStart,
		"nightEnd":     st.NightEnd,
		"rules":        append([]Rule{}, st.Rules...),
		"unlocks":      unl,
		"activeVideo":  a.Video,
		"activeNight":  a.Night,
		"vkMinutes":    vkMinutes,
		"igMinutes":    igMinutes,
		"nightNow":     st.Night && inRange(now, st.NightStart, st.NightEnd),
		"blockedSites": len(a.Sites),
		"freeLeft":     freeLeft(st, now),
		"freeTimes":    freeTimes,
		"freeMinutes":  freeMinutes,
		"tgBlock":      st.TgBlock,
		"gray":         st.Gray,
		"activeTg":     a.Tg,
		"activeGray":   a.Gray,
		"tgMinutes":    tgMinutes,
		"grayMinutes":  grayMinutes,
		"famURL":       st.FamURL,
		"famOwner":     famOwner(),
	}
	if pendingSecret != "" {
		v["pendingKey"] = prettyKey(pendingSecret)
		v["pendingURI"] = "otpauth://totp/Fokus:" + runtime.GOOS + "?secret=" + pendingSecret + "&issuer=Fokus"
		v["pendingImported"] = pendingImported
	}
	return v
}

func apiState(w http.ResponseWriter, r *http.Request) {
	stMu.Lock()
	defer stMu.Unlock()
	writeJSON(w, stateView())
}

// apiGray — для помощника чёрно-белого экрана: "1" — держать экран серым, "0" — вернуть цвет.
func apiGray(w http.ResponseWriter, r *http.Request) {
	stMu.Lock()
	on := computeActive(st, time.Now()).Gray
	stMu.Unlock()
	if on {
		_, _ = w.Write([]byte("1"))
	} else {
		_, _ = w.Write([]byte("0"))
	}
}

func apiApps(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, runningApps())
}

type doReq struct {
	Action  string `json:"action"`
	Code    string `json:"code"`
	Scope   string `json:"scope"`
	Minutes int    `json:"minutes"`
	From    int    `json:"from"`
	To      int    `json:"to"`
	Index   int    `json:"index"`
	Rule    Rule   `json:"rule"`
}

func apiDo(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "post", 405)
		return
	}
	var q doReq
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&q) != nil {
		http.Error(w, "bad", 400)
		return
	}
	stMu.Lock()
	res, uninstall := doAction(q)
	if res == "" {
		saveLocked()
	}
	view := stateView()
	stMu.Unlock()
	if res != "" {
		view["error"] = res
	}
	writeJSON(w, view)
	if uninstall {
		go func() {
			time.Sleep(time.Second)
			uninstallAll()
		}()
		return
	}
	go enforce(true)
}

// code проверяет код владельца ключа. Пока ключ не настроен — всё разрешено.
func codeOK(q doReq) bool {
	if st.Secret == "" {
		return true
	}
	return verifyLocked(st.Secret, q.Code)
}

const badCode = "Код неверный или уже использован. Попроси новый."

func doAction(q doReq) (errText string, uninstall bool) {
	switch q.Action {
	case "key_new":
		if st.Secret != "" && !codeOK(q) {
			return badCode, false
		}
		pendingSecret, pendingImported = newSecret(), false
	case "key_import":
		// Ключ из QR-кода Google Authenticator (экспорт аккаунтов). Сменить настроенный ключ — только по коду.
		if st.Secret != "" && !codeOK(q) {
			return badCode, false
		}
		sec := strings.ToUpper(strings.ReplaceAll(q.Scope, " ", ""))
		if len(sec) < 16 || strings.Trim(sec, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567=") != "" {
			return "В QR-коде нет подходящего ключа.", false
		}
		pendingSecret, pendingImported = strings.TrimRight(sec, "="), true
	case "key_cancel":
		pendingSecret, pendingImported = "", false
	case "key_confirm":
		if pendingSecret == "" || !verifyLocked(pendingSecret, q.Code) {
			return "Код не подошёл. Проверь, что ключ введён верно и время на телефоне автоматическое.", false
		}
		st.Secret = pendingSecret
		pendingSecret, pendingImported = "", false
	case "video_on":
		st.VideoBlock = true
	case "video_off":
		// Насовсем не выключается: код открывает видео на время, потом блок вернётся сам.
		if !codeOK(q) {
			return badCode, false
		}
		m := q.Minutes
		if m < 5 || m > 240 {
			m = 30
		}
		st.Unlock["video"] = time.Now().Add(time.Duration(m) * time.Minute).Unix()
	case "night_on":
		st.Night = true
	case "night_off":
		if !codeOK(q) {
			return badCode, false
		}
		st.Night = false
	case "night_hours":
		if !codeOK(q) {
			return badCode, false
		}
		if q.From < 0 || q.From >= 1440 || q.To < 0 || q.To >= 1440 {
			return "Неверное время", false
		}
		st.NightStart, st.NightEnd = q.From, q.To
	case "rule_add":
		t := strings.ToLower(strings.TrimSpace(q.Rule.Target))
		if q.Rule.Kind == "site" {
			t = strings.TrimPrefix(strings.TrimPrefix(t, "https://"), "http://")
			t = strings.TrimPrefix(t, "www.")
			if i := strings.IndexAny(t, "?#"); i >= 0 {
				t = t[:i]
			}
			t = strings.TrimSuffix(t, "/")
		} else {
			t = strings.TrimSpace(q.Rule.Target)
		}
		if t == "" || (q.Rule.Kind != "site" && q.Rule.Kind != "app") {
			return "Пустое правило", false
		}
		if q.Rule.Mode != "always" && q.Rule.Mode != "night" && q.Rule.Mode != "sched" {
			q.Rule.Mode = "always"
		}
		q.Rule.Target = t
		st.Rules = append(st.Rules, q.Rule)
	case "rule_del":
		if q.Index < 0 || q.Index >= len(st.Rules) {
			return "Нет такого правила", false
		}
		if !codeOK(q) {
			return badCode, false
		}
		st.Rules = append(st.Rules[:q.Index], st.Rules[q.Index+1:]...)
	case "unlock":
		okScope := q.Scope == "all" || q.Scope == "video"
		if strings.HasPrefix(q.Scope, "rule:") {
			for _, r := range st.Rules {
				if "rule:"+r.Target == q.Scope {
					okScope = true
				}
			}
		}
		if !okScope {
			return "Неверный выбор", false
		}
		if q.Minutes < 5 || q.Minutes > 240 {
			return "Неверное время", false
		}
		if !codeOK(q) {
			return badCode, false
		}
		st.Unlock[q.Scope] = time.Now().Add(time.Duration(q.Minutes) * time.Minute).Unix()
	case "free":
		now := time.Now()
		if st.Unlock["video"] > now.Unix() {
			return "Видео уже открыто", false
		}
		if freeLeft(st, now) == 0 {
			return "На сегодня всё. Завтра снова", false
		}
		day := now.Format("2006-01-02")
		if st.FreeDay != day {
			st.FreeDay, st.FreeCount = day, 0
		}
		st.FreeCount++
		st.Unlock["video"] = now.Add(freeMinutes * time.Minute).Unix()
	case "vk":
		// ВКонтакте без видео на 5/10/15/20 минут, без кода.
		ok := false
		for _, m := range vkMinutes {
			if q.Minutes == m {
				ok = true
			}
		}
		if !ok {
			return "Нет такого времени", false
		}
		st.Unlock["vk"] = time.Now().Add(time.Duration(q.Minutes) * time.Minute).Unix()
	case "all_free":
		// Просьба Коли (30.12.2026): всё на 5 минут без кода, сколько угодно раз.
		st.Unlock["all"] = time.Now().Add(5 * time.Minute).Unix()
	case "ig":
		// ВКонтакте без видео на 5/10/15/20 минут, без кода.
		ok := false
		for _, m := range igMinutes {
			if q.Minutes == m {
				ok = true
			}
		}
		if !ok {
			return "Нет такого времени", false
		}
		st.Unlock["ig"] = time.Now().Add(time.Duration(q.Minutes) * time.Minute).Unix()
	case "night_break":
		now := time.Now()
		if !(st.Night && inRange(now, st.NightStart, st.NightEnd)) {
			return "Сейчас не ночь", false
		}
		st.Unlock["night"] = now.Add(nightBreakMinutes * time.Minute).Unix()
	case "lock":
		delete(st.Unlock, q.Scope)
	// Telegram: закрыть — сразу, снять насовсем — по коду, открыть на 2/5/10/15 минут — без кода.
	case "tg_on":
		st.TgBlock = true
	case "tg_off":
		if !codeOK(q) {
			return badCode, false
		}
		st.TgBlock = false
	case "tg_open":
		if !inList(tgMinutes, q.Minutes) {
			return "Неверное время", false
		}
		st.Unlock["tg"] = time.Now().Add(time.Duration(q.Minutes) * time.Minute).Unix()
	// Чёрно-белый экран: включить — сразу, выключить насовсем — по коду, цвет на 2…20 минут — без кода.
	case "gray_on":
		st.Gray = true
	case "gray_off":
		if !codeOK(q) {
			return badCode, false
		}
		st.Gray = false
	case "gray_open":
		if !inList(grayMinutes, q.Minutes) {
			return "Неверное время", false
		}
		st.Unlock["gray"] = time.Now().Add(time.Duration(q.Minutes) * time.Minute).Unix()
	case "fam_owner":
		if q.Scope == "Коля" || q.Scope == "Диана" {
			st.FamOwner = q.Scope
		}
	case "update_now":
		go checkUpdate()
	case "uninstall":
		if !codeOK(q) {
			return badCode, false
		}
		return "", true
	default:
		return "Неизвестное действие", false
	}
	return "", false
}

func inList(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
