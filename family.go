package main

// «Семья» (просьба Коли, 30.12.2026; Диана знает и согласна): раз в 30 секунд компьютер сообщает
// на страницу семьи, какая программа открыта сейчас и сколько минут сегодня в каждой, и забирает
// команды: kick — закрыть программу, block — закрыть её на N минут, unblock — открыть обратно.
// Адрес страницы приходит только ссылкой «Этот компьютер» со страницы семьи, в коде его нет.

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"
)

const familyHost = "https://fokus-diana.gradinarnick.workers.dev/"

var (
	fgApp, fgLabel string    // открытая сейчас программа (имя для закрытия и подпись)
	fgAt, fgSince  time.Time // когда её видели последний раз и с какого времени она открыта
	lastFamSync    time.Time
	lastFamCount   time.Time
	famBusy        bool
)

// setForeground — вызывается из определения открытой программы (Mac — lsappinfo, Windows — помощник).
func setForeground(app, label string) {
	stMu.Lock()
	defer stMu.Unlock()
	if app != fgApp {
		fgSince = time.Now()
	}
	fgApp, fgLabel, fgAt = app, label, time.Now()
}

// familyTick — из enforce раз в 3 секунды: считает время и раз в 30 секунд связывается со страницей семьи.
func familyTick() {
	stMu.Lock()
	if st.FamURL == "" {
		stMu.Unlock()
		return
	}
	now := time.Now()
	day := now.Format("2006-01-02")
	if st.FamDay != day {
		st.FamDay, st.FamUse = day, map[string]int64{}
	}
	if st.FamUse == nil {
		st.FamUse = map[string]int64{}
	}
	if st.FamLabels == nil {
		st.FamLabels = map[string]string{}
	}
	if fgApp != "" && now.Sub(fgAt) < 15*time.Second && !lastFamCount.IsZero() {
		d := now.Sub(lastFamCount)
		if d > 0 && d < time.Minute {
			st.FamUse[fgApp] += int64(d / time.Millisecond)
			st.FamLabels[fgApp] = fgLabel
		}
	}
	lastFamCount = now
	if famBusy || now.Sub(lastFamSync) < 30*time.Second {
		stMu.Unlock()
		return
	}
	lastFamSync, famBusy = now, true
	if st.FamID == "" {
		b := make([]byte, 12)
		_, _ = rand.Read(b)
		st.FamID = "d" + hex.EncodeToString(b)
	}
	name, _ := os.Hostname()
	body := map[string]any{"id": st.FamID, "name": name, "owner": famOwner(), "platform": runtime.GOOS, "day": day}
	if fgApp != "" && now.Sub(fgAt) < 15*time.Second {
		body["app"], body["label"], body["since"] = fgApp, fgLabel, fgSince.UnixMilli()
	}
	var use []map[string]any
	for app, ms := range st.FamUse {
		if m := ms / 60000; m >= 1 {
			use = append(use, map[string]any{"app": app, "label": st.FamLabels[app], "min": m})
		}
	}
	sort.Slice(use, func(i, j int) bool { return use[i]["min"].(int64) > use[j]["min"].(int64) })
	if len(use) > 40 {
		use = use[:40]
	}
	body["usage"] = use
	var bl []map[string]any
	for app, until := range st.FamBlock {
		if until > now.Unix() {
			bl = append(bl, map[string]any{"app": app, "label": st.FamLabels[app], "until": until * 1000})
		}
	}
	body["blocks"] = bl
	url := st.FamURL
	saveLocked()
	stMu.Unlock()
	go famSync(url, body)
}

func famOwner() string {
	if st.FamOwner == "" {
		return "Коля"
	}
	return st.FamOwner
}

func famSync(url string, body map[string]any) {
	defer func() { stMu.Lock(); famBusy = false; stMu.Unlock() }()
	b, _ := json.Marshal(body)
	cl := http.Client{Timeout: 15 * time.Second}
	resp, err := cl.Post(url+"report", "application/json", bytes.NewReader(b))
	if err != nil {
		return
	}
	defer resp.Body.Close()
	var r struct {
		Cmds []struct {
			Action  string `json:"action"`
			App     string `json:"app"`
			Minutes int    `json:"minutes"`
		} `json:"cmds"`
	}
	if json.NewDecoder(resp.Body).Decode(&r) != nil || len(r.Cmds) == 0 {
		return
	}
	var kill []string
	stMu.Lock()
	if st.FamBlock == nil {
		st.FamBlock = map[string]int64{}
	}
	for _, c := range r.Cmds {
		if c.App == "" {
			continue
		}
		switch c.Action {
		case "kick":
			kill = append(kill, c.App)
		case "block":
			m := c.Minutes
			if m < 1 {
				m = 15
			}
			st.FamBlock[c.App] = time.Now().Add(time.Duration(m) * time.Minute).Unix()
			kill = append(kill, c.App)
		case "unblock":
			delete(st.FamBlock, c.App)
		}
	}
	saveLocked()
	stMu.Unlock()
	killApps(kill)
	go enforce(true)
}

// famBlocked — программы, закрытые со страницы семьи (сильнее любых разблокировок).
func famBlocked(s *State) []string {
	var out []string
	now := time.Now().Unix()
	for app, until := range s.FamBlock {
		if until > now {
			out = append(out, app)
		}
	}
	return out
}

// apiFamilyJoin — ссылка «Этот компьютер» со страницы семьи.
func apiFamilyJoin(w http.ResponseWriter, r *http.Request) {
	u := r.URL.Query().Get("u")
	if !strings.HasPrefix(u, familyHost) || len(u) < len(familyHost)+10 {
		http.Error(w, "bad link", 400)
		return
	}
	if !strings.HasSuffix(u, "/") {
		u += "/"
	}
	stMu.Lock()
	st.FamURL = u
	saveLocked()
	stMu.Unlock()
	lastFamSync = time.Time{}
	http.Redirect(w, r, "/#family", http.StatusFound)
}

// apiFg — помощник Windows присылает открытую программу (служба сама её не видит).
func apiFg(w http.ResponseWriter, r *http.Request) {
	var q struct{ App, Label string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&q) == nil {
		setForeground(q.App, q.Label)
	}
	_, _ = w.Write([]byte("ok"))
}
