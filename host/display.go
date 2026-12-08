package main

import (
	"sort"
	"sync"
)

type Display struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	X        int    `json:"x"`
	Y        int    `json:"y"`
	W        int    `json:"w"`
	H        int    `json:"h"`
	Primary  bool   `json:"primary"`
	Attached bool   `json:"attached"`
	Virtual  bool   `json:"virtual"`
	Index    int    `json:"index"`
	Adapter  int    `json:"adapter"`
}

var dispMu sync.Mutex

// currentDisplays は現在のディスプレイ一覧を返し、初めて見たものは「デフォルト」として記録する
func currentDisplays() []Display {
	dispMu.Lock()
	defer dispMu.Unlock()
	ds := listDisplays()
	changed := false
	cfgMu.Lock()
	for _, d := range ds {
		if _, ok := cfg.DisplayDefaults[d.ID]; !ok {
			w, h := d.W, d.H
			if w == 0 || h == 0 {
				w, h = 1920, 1080
			}
			cfg.DisplayDefaults[d.ID] = DispDefault{X: d.X, Y: d.Y, W: w, H: h, Attached: d.Attached}
			changed = true
		}
	}
	if changed {
		saveConfigLocked()
	}
	cfgMu.Unlock()
	return ds
}

func attachedDisplays() []Display {
	var out []Display
	for _, d := range currentDisplays() {
		if d.Attached {
			out = append(out, d)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Index < out[j].Index })
	return out
}

func pickDisplay(id string) (Display, bool) {
	ds := attachedDisplays()
	for _, d := range ds {
		if d.ID == id {
			return d, true
		}
	}
	for _, d := range ds {
		if d.Primary {
			return d, true
		}
	}
	if len(ds) > 0 {
		return ds[0], true
	}
	return Display{}, false
}

func resetDisplays() error {
	dispMu.Lock()
	defer dispMu.Unlock()
	cfgMu.Lock()
	defs := make(map[string]DispDefault, len(cfg.DisplayDefaults))
	for k, v := range cfg.DisplayDefaults {
		defs[k] = v
	}
	cfgMu.Unlock()
	cur := listDisplays()
	// 先に「あとから足したもの」を外し、そのあと元の大きさ・位置へ戻す
	for _, d := range cur {
		if df, ok := defs[d.ID]; ok && !df.Attached && d.Attached {
			_ = detachDisplay(d.ID)
		}
	}
	var firstErr error
	for _, d := range cur {
		df, ok := defs[d.ID]
		if !ok || !df.Attached {
			continue
		}
		if err := applyDisplay(d.ID, df.W, df.H, df.X, df.Y); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
