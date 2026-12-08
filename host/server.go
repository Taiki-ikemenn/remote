package main

import (
	"io/fs"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
)

func localOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			http.Error(w, "このPCの中からだけ開けます", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

func noStore(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		h.ServeHTTP(w, r)
	})
}

func registerRoutes(mux *http.ServeMux, sub fs.FS) {
	static := noStore(http.FileServer(http.FS(sub)))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/admin") {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/admin.html" {
			http.NotFound(w, r)
			return
		}
		static.ServeHTTP(w, r)
	}))

	mux.HandleFunc("/admin", localOnly(func(w http.ResponseWriter, r *http.Request) {
		b, err := fs.ReadFile(sub, "admin.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(b)
	}))

	mux.HandleFunc("/api/hello", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		h, _ := os.Hostname()
		writeJSON(w, 200, map[string]any{
			"name":    h,
			"version": version,
			"ready":   ffmpegReady(),
			"status":  ffmpegStatus(),
			"os":      runtime.GOOS,
		})
	})
	mux.HandleFunc("/api/pair/start", postOnly(handlePairStart))
	mux.HandleFunc("/api/pair/finish", postOnly(handlePairFinish))
	mux.HandleFunc("/api/challenge", handleChallenge)
	mux.HandleFunc("/api/offer", postOnly(handleOffer))
	mux.HandleFunc("/api/file/up", postOnly(handleFileUp))
	mux.HandleFunc("/api/file/setdir", postOnly(handleFileSetDir))
	mux.HandleFunc("/api/file/list", handleFileList)
	mux.HandleFunc("/api/file/get", handleFileGet)

	registerAdmin(mux)
}

func postOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		h(w, r)
	}
}

func handleOffer(w http.ResponseWriter, r *http.Request) {
	var in struct{ DeviceID, CN, SN, SDP, MAC string }
	if readJSON(r, &in) != nil || in.SDP == "" {
		writeJSON(w, 400, map[string]string{"error": "bad request"})
		return
	}
	dev, ok := findDevice(in.DeviceID)
	if !ok {
		writeJSON(w, 401, map[string]string{"error": "unknown device"})
		return
	}
	if !useNonce(in.SN) {
		writeJSON(w, 401, map[string]string{"error": "expired"})
		return
	}
	if !eqHex(offerMAC(dev.Secret, in.SN, in.CN, in.SDP), in.MAC) {
		writeJSON(w, 401, map[string]string{"error": "bad mac"})
		return
	}
	if !ffmpegReady() {
		writeJSON(w, 503, map[string]string{"error": "PC側の準備中です: " + ffmpegStatus()})
		return
	}
	ans, err := startSession(in.SDP, dev)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]string{"sdp": ans, "mac": answerMAC(dev.Secret, in.SN, in.CN, ans)})
}
