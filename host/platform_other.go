//go:build !windows

package main

import (
	"encoding/binary"
	"log"
	"math"
	"os"
	"os/exec"
	"runtime"
	"time"
)

// Windows以外(開発・動作確認用)の簡易版。実際の機能はWindows版でだけ動きます。

func platformInit(minimized bool) {}
func platformShutdown()           {}
func hideWindow(cmd *exec.Cmd)    {}
func openBrowser(url string)      {}
func keepAwake(on bool)           {}
func setHostMute(on bool) string  { log.Println("[test] host mute", on); return "" }
func recoverAudioRoute()          {}
func restoreHostMute()            {}

func askApprove(name string) bool {
	log.Printf("[test] 承認ダイアログ: %s -> %v", name, os.Getenv("REMOTE_TEST") != "")
	return os.Getenv("REMOTE_TEST") != ""
}

func applyClamshell(on bool) error { log.Println("[test] clamshell", on); return nil }
func setAutostart(on bool) error   { return nil }
func autostartEnabled() bool       { return false }

var testDisplays = []Display{
	{ID: `\\.\DISPLAY1`, Name: "テスト画面1", X: 0, Y: 0, W: 1280, H: 720, Primary: true, Attached: true, Index: 0},
	{ID: `\\.\DISPLAY2`, Name: "テスト仮想ディスプレイ", X: 1280, Y: 0, W: 1280, H: 720, Attached: true, Virtual: true, Index: 1},
}

func listDisplays() []Display { return append([]Display(nil), testDisplays...) }

func applyDisplay(id string, w, h, x, y int) error {
	for i := range testDisplays {
		if testDisplays[i].ID == id {
			testDisplays[i].W, testDisplays[i].H, testDisplays[i].X, testDisplays[i].Y = w, h, x, y
			testDisplays[i].Attached = true
		}
	}
	return nil
}
func attachDisplay(id string, w, h, x, y int) error { return applyDisplay(id, w, h, x, y) }
func detachDisplay(id string) error {
	for i := range testDisplays {
		if testDisplays[i].ID == id && !testDisplays[i].Primary {
			testDisplays[i].Attached = false
		}
	}
	return nil
}

func inputMove(d Display, fx, fy float64) { log.Printf("[test] move %.3f %.3f on %s", fx, fy, d.ID) }
func inputButton(down bool, btn int)      { log.Printf("[test] button %d down=%v", btn, down) }
func inputWheel(dx, dy float64)           { log.Printf("[test] wheel %.2f %.2f", dx, dy) }
func inputKey(code string, down bool)     { log.Printf("[test] key %s down=%v", code, down) }
func inputText(text string)               { log.Printf("[test] text %q", text) }

func startAudioCapture(mute bool, cb func(rate, ch int, pcm []int16)) (func(), string, error) {
	if mute {
		setHostMute(true)
	}
	stop := make(chan struct{})
	go func() {
		const rate = 48000
		phase := 0.0
		t := time.NewTicker(10 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
			}
			pcm := make([]int16, 480*2)
			for i := 0; i < 480; i++ {
				v := int16(math.Sin(phase) * 8000)
				phase += 2 * math.Pi * 440 / rate
				pcm[i*2], pcm[i*2+1] = v, v
			}
			cb(rate, 2, pcm)
		}
	}()
	return func() { close(stop) }, "", nil
}

var _ = binary.LittleEndian
var _ = runtime.GOOS

func setClipboard(text string) error { log.Printf("[test] clipboard %d chars", len([]rune(text))); return nil }
