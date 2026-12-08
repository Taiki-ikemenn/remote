package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

type Device struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Secret  string `json:"secret"`
	Created int64  `json:"created"`
}

type DispDefault struct {
	X        int  `json:"x"`
	Y        int  `json:"y"`
	W        int  `json:"w"`
	H        int  `json:"h"`
	Attached bool `json:"attached"`
}

type Config struct {
	Devices         []Device               `json:"devices"`
	FPS             int                    `json:"fps"`
	BitrateMbps     int                    `json:"bitrateMbps"`
	MaxHeight       int                    `json:"maxHeight"`
	Baseline        bool                   `json:"baseline"`
	Encoder         string                 `json:"encoder"`
	Port            int                    `json:"port"`
	MuteHost        bool                   `json:"muteHost"`
	UploadDir       string                 `json:"uploadDir"`
	Grab            string                 `json:"grab"` // "", "gdi", "dd"
	Migrated        int                    `json:"migrated"`
	SavedAudio      string                 `json:"savedAudio"`
	MutedByApp      bool                   `json:"mutedByApp"`
	DisplayDefaults map[string]DispDefault `json:"displayDefaults"`
}

var (
	cfg   = Config{FPS: 60, BitrateMbps: 40, MuteHost: true, DisplayDefaults: map[string]DispDefault{}}
	cfgMu sync.Mutex
)

func appDir() string {
	d, err := os.UserConfigDir()
	if err != nil || d == "" {
		d = os.TempDir()
	}
	p := filepath.Join(d, "iPadRemote")
	_ = os.MkdirAll(p, 0o755)
	return p
}

func cfgPath() string { return filepath.Join(appDir(), "config.json") }

func loadConfig() {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	b, err := os.ReadFile(cfgPath())
	if err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	if cfg.FPS <= 0 {
		cfg.FPS = 60
	}
	if cfg.BitrateMbps <= 0 {
		cfg.BitrateMbps = 40
	}
	if cfg.Migrated < 1 { // v1.3: 既定を無線向けに(高すぎるビットレートと自動で入った互換モードを戻す)
		cfg.BitrateMbps = 15
		cfg.Baseline = false
		cfg.Migrated = 1
		defer saveConfigLocked()
	}
	if cfg.DisplayDefaults == nil {
		cfg.DisplayDefaults = map[string]DispDefault{}
	}
}

func saveConfigLocked() {
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return
	}
	tmp := cfgPath() + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, cfgPath())
	}
}

func saveConfig() {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	saveConfigLocked()
}

func findDevice(id string) (Device, bool) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	for _, d := range cfg.Devices {
		if d.ID == id {
			return d, true
		}
	}
	return Device{}, false
}
