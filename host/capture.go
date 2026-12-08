package main

import (
	"bufio"
	"fmt"
	"log"
	"net"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/pion/rtp"
)

type CapOpts struct {
	Disp     Display
	FPS      int
	Mbps     int
	MaxH     int
	Baseline bool
}

type Capture struct {
	opts    CapOpts
	onRTP   func(*rtp.Packet)
	mu      sync.Mutex
	cmd     *exec.Cmd
	conn    net.PacketConn
	stopped bool
	Encoder string
}

func startCapture(o CapOpts, onRTP func(*rtp.Packet)) *Capture {
	c := &Capture{opts: o, onRTP: onRTP}
	go c.run()
	return c
}

func (c *Capture) Stop() {
	c.mu.Lock()
	c.stopped = true
	cmd := c.cmd
	conn := c.conn
	c.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if conn != nil {
		_ = conn.Close()
	}
}

func (c *Capture) isStopped() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stopped
}

func encoderOrder() []string {
	cfgMu.Lock()
	pref := cfg.Encoder
	cfgMu.Unlock()
	all := []string{"h264_nvenc", "h264_qsv", "h264_amf", "libx264"}
	if runtime.GOOS != "windows" {
		all = []string{"libx264"}
	}
	if pref == "" {
		return all
	}
	out := []string{pref}
	for _, e := range all {
		if e != pref {
			out = append(out, e)
		}
	}
	return out
}

func (c *Capture) run() {
	encs := encoderOrder()
	grabbers := []bool{false} // false = ddagrab (Windows) / テスト映像 (その他)
	if runtime.GOOS == "windows" {
		grabbers = []bool{false, true} // true = gdigrab
		cfgMu.Lock()
		g := cfg.Grab
		cfgMu.Unlock()
		if c.opts.Disp.Index < 0 || g == "gdi" {
			grabbers = []bool{true}
		} else if g == "dd" {
			grabbers = []bool{false}
		}
	}
	for gi, gdi := range grabbers {
		if gdi && gi > 0 { // 高速方式(DXGI)が全部だめだった: 次回から最初からGDIを使う
			cfgMu.Lock()
			if cfg.Grab == "" {
				cfg.Grab = "gdi"
				saveConfigLocked()
				log.Println("この画面は高速方式を使えないため、標準方式(GDI)を記憶しました")
			}
			cfgMu.Unlock()
		}
		for _, enc := range encs {
			if c.isStopped() {
				return
			}
			ok := c.tryOnce(enc, gdi)
			if ok { // 動き出して、あとで終了した(停止要求 or 異常終了)
				return
			}
		}
	}
	log.Println("映像の取得に失敗しました。ffmpegの出力ログを確認してください。")
}

// tryOnce: ffmpegを1回起動する。最初のパケットが来たら true を返し、終了まで見守る。
func (c *Capture) tryOnce(enc string, gdi bool) bool {
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		log.Println("UDP:", err)
		return false
	}
	port := conn.LocalAddr().(*net.UDPAddr).Port
	args := buildFFArgs(c.opts, enc, gdi, port)
	cmd := exec.Command(ffmpegBin(), args...)
	hideWindow(cmd)
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		log.Println("ffmpeg起動失敗:", err)
		conn.Close()
		return false
	}
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		_ = cmd.Process.Kill()
		conn.Close()
		return true
	}
	c.cmd, c.conn = cmd, conn
	c.mu.Unlock()

	var lastErr []string
	var errMu sync.Mutex
	go func() {
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			errMu.Lock()
			lastErr = append(lastErr, sc.Text())
			if len(lastErr) > 12 {
				lastErr = lastErr[1:]
			}
			errMu.Unlock()
		}
	}()
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()

	gotFirst := make(chan struct{}, 1)
	go func() {
		buf := make([]byte, 2048)
		first := true
		for {
			n, _, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			p := &rtp.Packet{}
			if p.Unmarshal(buf[:n]) != nil {
				continue
			}
			if first {
				first = false
				gotFirst <- struct{}{}
			}
			c.onRTP(p)
		}
	}()

	select {
	case <-gotFirst:
		c.Encoder = enc
		mode := "ddagrab"
		if gdi {
			mode = "gdigrab"
		}
		if runtime.GOOS != "windows" {
			mode = "テスト映像"
		}
		log.Printf("映像開始: %s / %s / %dx%d @%dfps %dMbps", enc, mode, c.opts.Disp.W, c.opts.Disp.H, c.opts.FPS, c.opts.Mbps)
		if enc != "" {
			cfgMu.Lock()
			if cfg.Encoder != enc {
				cfg.Encoder = enc
				saveConfigLocked()
			}
			cfgMu.Unlock()
		}
		<-exited
		conn.Close()
		return true
	case <-exited:
	case <-time.After(6 * time.Second):
	}
	// 失敗: 次の候補へ
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	conn.Close()
	errMu.Lock()
	msg := strings.Join(lastErr, " | ")
	errMu.Unlock()
	log.Printf("エンコーダー %s (gdi=%v) は使えませんでした: %s", enc, gdi, msg)
	return false
}

func buildFFArgs(o CapOpts, enc string, gdi bool, port int) []string {
	fps := o.FPS
	if fps <= 0 {
		fps = 60
	}
	d := o.Disp
	a := []string{"-hide_banner", "-loglevel", "warning", "-fflags", "nobuffer", "-flags", "low_delay"}
	if runtime.GOOS == "windows" {
		if !gdi {
			if d.Adapter > 0 {
				a = append(a, "-init_hw_device", fmt.Sprintf("d3d11va=cap:%d", d.Adapter), "-filter_hw_device", "cap")
			}
			a = append(a, "-f", "lavfi", "-i",
				fmt.Sprintf("ddagrab=output_idx=%d:framerate=%d:draw_mouse=1,hwdownload,format=bgra", d.Index, fps))
		} else {
			a = append(a, "-f", "gdigrab", "-framerate", fmt.Sprint(fps), "-draw_mouse", "1",
				"-offset_x", fmt.Sprint(d.X), "-offset_y", fmt.Sprint(d.Y),
				"-video_size", fmt.Sprintf("%dx%d", d.W, d.H), "-i", "desktop")
		}
	} else {
		w, h := d.W, d.H
		if w == 0 {
			w, h = 1280, 720
		}
		a = append(a, "-re", "-f", "lavfi", "-i", fmt.Sprintf("testsrc2=size=%dx%d:rate=%d", w, h, fps))
	}
	var vf []string
	if o.MaxH > 0 && d.H > o.MaxH {
		vf = append(vf, fmt.Sprintf("scale=-2:%d:flags=fast_bilinear", o.MaxH))
	}
	pix := "yuv420p"
	if enc == "h264_qsv" || enc == "h264_amf" {
		pix = "nv12"
	}
	vf = append(vf, "format="+pix)
	a = append(a, "-vf", strings.Join(vf, ","))

	g := fps / 2
	if g < 10 {
		g = 10
	}
	br := o.Mbps * 1000
	buf := br / 5
	prof := "high"
	if o.Baseline {
		prof = "baseline"
	}
	common := []string{"-g", fmt.Sprint(g), "-bf", "0",
		"-b:v", fmt.Sprintf("%dk", br), "-maxrate", fmt.Sprintf("%dk", br), "-bufsize", fmt.Sprintf("%dk", buf)}
	switch enc {
	case "h264_nvenc":
		a = append(a, "-c:v", "h264_nvenc", "-preset", "p4", "-tune", "ll", "-rc", "vbr", "-zerolatency", "1", "-forced-idr", "1", "-profile:v", prof)
		a = append(a, common...)
	case "h264_qsv":
		a = append(a, "-c:v", "h264_qsv", "-preset", "veryfast", "-look_ahead", "0", "-profile:v", prof)
		a = append(a, common...)
	case "h264_amf":
		a = append(a, "-c:v", "h264_amf", "-usage", "ultralowlatency", "-quality", "speed", "-rc", "cbr", "-profile:v", prof)
		a = append(a, common...)
	default:
		a = append(a, "-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency", "-profile:v", prof)
		a = append(a, common...)
	}
	a = append(a, "-bsf:v", "dump_extra=freq=keyframe", "-an", "-f", "rtp", "-payload_type", "96",
		fmt.Sprintf("rtp://127.0.0.1:%d?pkt_size=1200", port))
	return a
}
