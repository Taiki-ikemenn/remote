package main

import (
	"crypto/subtle"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// ファイル転送: 接続中のiPadだけが使える(セッションごとのトークン)。

func fileAuth(w http.ResponseWriter, r *http.Request) bool {
	t := r.URL.Query().Get("t")
	sessMu.Lock()
	s := curSess
	sessMu.Unlock()
	if s == nil || t == "" || subtle.ConstantTimeCompare([]byte(t), []byte(s.ftok)) != 1 {
		writeJSON(w, 401, map[string]any{"error": "接続していません"})
		return false
	}
	return true
}

func defaultUploadDir() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Downloads", "iPadRemote")
}

func uploadDir() string {
	cfgMu.Lock()
	d := cfg.UploadDir
	cfgMu.Unlock()
	if st, err := os.Stat(d); d == "" || err != nil || !st.IsDir() {
		d = defaultUploadDir()
	}
	os.MkdirAll(d, 0o755)
	return d
}

func handleFileSetDir(w http.ResponseWriter, r *http.Request) {
	if !fileAuth(w, r) {
		return
	}
	p := r.URL.Query().Get("path") // 空なら初期の場所に戻す
	if p != "" {
		st, err := os.Stat(p)
		if err != nil || !st.IsDir() {
			writeJSON(w, 400, map[string]any{"error": "フォルダが見つかりません"})
			return
		}
		tf := filepath.Join(p, ".ipr-write-test")
		if f, err := os.Create(tf); err != nil {
			writeJSON(w, 400, map[string]any{"error": "このフォルダには書き込めません"})
			return
		} else {
			f.Close()
			os.Remove(tf)
		}
	}
	cfgMu.Lock()
	cfg.UploadDir = p
	saveConfigLocked()
	cfgMu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true, "up": uploadDir()})
}

func safeName(n string) string {
	n = filepath.Base(strings.ReplaceAll(n, "\\", "/"))
	n = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, n)
	n = strings.Trim(n, " .")
	if n == "" {
		n = "file"
	}
	return n
}

func uniquePath(dir, name string) string {
	p := filepath.Join(dir, name)
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		if _, err := os.Stat(p); os.IsNotExist(err) {
			return p
		}
		p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
	}
}

func handleFileUp(w http.ResponseWriter, r *http.Request) {
	if !fileAuth(w, r) {
		return
	}
	dir := uploadDir()
	p := uniquePath(dir, safeName(r.URL.Query().Get("name")))
	f, err := os.Create(p)
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	n, err := io.Copy(f, r.Body)
	f.Close()
	if err != nil {
		os.Remove(p)
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	log.Printf("ファイル受信: %s (%d bytes)", p, n)
	writeJSON(w, 200, map[string]any{"ok": true, "path": p, "size": n})
}

type fEntry struct {
	N string `json:"n"`
	D bool   `json:"d"`
	S int64  `json:"s"`
	M int64  `json:"m"`
	P string `json:"p"`
}

func roots() []fEntry {
	var out []fEntry
	h, _ := os.UserHomeDir()
	for _, n := range []string{"Desktop", "Downloads", "Documents", "Pictures", "Videos", "Music"} {
		p := filepath.Join(h, n)
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			out = append(out, fEntry{N: n, D: true, P: p})
		}
	}
	if runtime.GOOS == "windows" {
		for c := 'A'; c <= 'Z'; c++ {
			p := string(c) + `:\`
			if _, err := os.Stat(p); err == nil {
				out = append(out, fEntry{N: string(c) + ": ドライブ", D: true, P: p})
			}
		}
	} else {
		out = append(out, fEntry{N: "/", D: true, P: "/"})
	}
	return out
}

func handleFileList(w http.ResponseWriter, r *http.Request) {
	if !fileAuth(w, r) {
		return
	}
	p := r.URL.Query().Get("path")
	if p == "" {
		writeJSON(w, 200, map[string]any{"path": "", "parent": "", "entries": roots(), "up": uploadDir()})
		return
	}
	des, err := os.ReadDir(p)
	if err != nil {
		writeJSON(w, 400, map[string]any{"error": "開けません: " + err.Error()})
		return
	}
	es := []fEntry{}
	for _, de := range des {
		info, err := de.Info()
		if err != nil {
			continue
		}
		es = append(es, fEntry{N: de.Name(), D: de.IsDir(), S: info.Size(), M: info.ModTime().Unix(), P: filepath.Join(p, de.Name())})
	}
	sort.Slice(es, func(i, j int) bool {
		if es[i].D != es[j].D {
			return es[i].D
		}
		return strings.ToLower(es[i].N) < strings.ToLower(es[j].N)
	})
	parent := filepath.Dir(p)
	if parent == p {
		parent = ""
	}
	writeJSON(w, 200, map[string]any{"path": p, "parent": parent, "entries": es, "up": uploadDir()})
}

func handleFileGet(w http.ResponseWriter, r *http.Request) {
	if !fileAuth(w, r) {
		return
	}
	p := r.URL.Query().Get("path")
	f, err := os.Open(p)
	if err != nil {
		http.Error(w, "not found", 404)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.Error(w, "not a file", 400)
		return
	}
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(filepath.Base(p)))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, filepath.Base(p), st.ModTime(), f)
}
