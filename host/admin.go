package main

import (
	"net/http"
	"os"
	"runtime"
)

func registerAdmin(mux *http.ServeMux) {
	mux.HandleFunc("/admin/api/log", localOnly(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte(logRing.Text()))
	}))
	mux.HandleFunc("/admin/api/status", localOnly(func(w http.ResponseWriter, r *http.Request) {
		cfgMu.Lock()
		devs := make([]map[string]any, 0, len(cfg.Devices))
		for _, d := range cfg.Devices {
			devs = append(devs, map[string]any{"id": d.ID, "name": d.Name, "created": d.Created})
		}
		set := map[string]any{
			"fps": cfg.FPS, "bitrateMbps": cfg.BitrateMbps, "maxHeight": cfg.MaxHeight,
			"baseline": cfg.Baseline, "muteHost": cfg.MuteHost, "encoder": cfg.Encoder, "grab": cfg.Grab,
		}
		cfgMu.Unlock()
		h, _ := os.Hostname()
		writeJSON(w, 200, map[string]any{
			"version":   version,
			"host":      h,
			"os":        runtime.GOOS,
			"urls":      accessURLs(),
			"pin":       getPIN(),
			"devices":   devs,
			"settings":  set,
			"ffmpeg":    ffmpegStatus(),
			"displays":  currentDisplays(),
			"active":    sessionActive(),
			"autostart": autostartEnabled(),
		})
	}))

	mux.HandleFunc("/admin/api/newpin", localOnly(postOnly(func(w http.ResponseWriter, r *http.Request) {
		newPIN()
		writeJSON(w, 200, map[string]string{"pin": getPIN()})
	})))

	mux.HandleFunc("/admin/api/revoke", localOnly(postOnly(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ ID string }
		if readJSON(r, &in) != nil {
			writeJSON(w, 400, map[string]string{"error": "bad request"})
			return
		}
		cfgMu.Lock()
		out := cfg.Devices[:0]
		for _, d := range cfg.Devices {
			if d.ID != in.ID {
				out = append(out, d)
			}
		}
		cfg.Devices = out
		saveConfigLocked()
		cfgMu.Unlock()
		stopSessionFor(in.ID)
		writeJSON(w, 200, map[string]string{"ok": "1"})
	})))

	mux.HandleFunc("/admin/api/settings", localOnly(postOnly(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			FPS         *int    `json:"fps"`
			BitrateMbps *int    `json:"bitrateMbps"`
			MaxHeight   *int    `json:"maxHeight"`
			Baseline    *bool   `json:"baseline"`
			MuteHost    *bool   `json:"muteHost"`
			ResetEnc    bool    `json:"resetEncoder"`
			Grab        *string `json:"grab"`
		}
		if readJSON(r, &in) != nil {
			writeJSON(w, 400, map[string]string{"error": "bad request"})
			return
		}
		cfgMu.Lock()
		if in.FPS != nil && *in.FPS >= 15 && *in.FPS <= 240 {
			cfg.FPS = *in.FPS
		}
		if in.BitrateMbps != nil && *in.BitrateMbps >= 2 && *in.BitrateMbps <= 400 {
			cfg.BitrateMbps = *in.BitrateMbps
		}
		if in.MaxHeight != nil && *in.MaxHeight >= 0 {
			cfg.MaxHeight = *in.MaxHeight
		}
		if in.Baseline != nil {
			cfg.Baseline = *in.Baseline
		}
		if in.MuteHost != nil {
			cfg.MuteHost = *in.MuteHost
		}
		if in.Grab != nil && (*in.Grab == "" || *in.Grab == "gdi" || *in.Grab == "dd") {
			cfg.Grab = *in.Grab
			cfg.Encoder = ""
		}
		if in.ResetEnc {
			cfg.Encoder = ""
		}
		saveConfigLocked()
		cfgMu.Unlock()
		restartCaptureIfActive()
		writeJSON(w, 200, map[string]string{"ok": "1"})
	})))

	mux.HandleFunc("/admin/api/power", localOnly(postOnly(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Mode string }
		if readJSON(r, &in) != nil {
			writeJSON(w, 400, map[string]string{"error": "bad request"})
			return
		}
		if err := applyClamshell(in.Mode == "clamshell"); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]string{"ok": "1"})
	})))

	mux.HandleFunc("/admin/api/autostart", localOnly(postOnly(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ On bool }
		if readJSON(r, &in) != nil {
			writeJSON(w, 400, map[string]string{"error": "bad request"})
			return
		}
		if err := setAutostart(in.On); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]string{"ok": "1"})
	})))
}

var _ = runtime.GOOS
