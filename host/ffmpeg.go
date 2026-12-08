package main

import (
	"archive/zip"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const ffmpegURL = "https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/ffmpeg-master-latest-win64-gpl.zip"

var (
	ffMu     sync.Mutex
	ffPath   string
	ffStatus = "確認中"
	ffOK     bool
)

func ffmpegReady() bool {
	ffMu.Lock()
	defer ffMu.Unlock()
	return ffOK
}

func ffmpegStatus() string {
	ffMu.Lock()
	defer ffMu.Unlock()
	return ffStatus
}

func ffmpegBin() string {
	ffMu.Lock()
	defer ffMu.Unlock()
	return ffPath
}

func setFF(path, status string, ok bool) {
	ffMu.Lock()
	if path != "" {
		ffPath = path
	}
	ffStatus = status
	ffOK = ok
	ffMu.Unlock()
}

func findFFmpeg() string {
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name = "ffmpeg.exe"
	}
	var cands []string
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		cands = append(cands, filepath.Join(d, name), filepath.Join(d, "ffmpeg", name), filepath.Join(d, "ffmpeg", "bin", name))
	}
	cands = append(cands, filepath.Join(appDir(), name))
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

func ensureFFmpeg() {
	if p := findFFmpeg(); p != "" {
		setFF(p, "準備OK", true)
		log.Println("ffmpeg:", p)
		return
	}
	if runtime.GOOS != "windows" {
		setFF("", "ffmpegが見つかりません", false)
		return
	}
	dst := filepath.Join(appDir(), "ffmpeg.exe")
	for attempt := 1; attempt <= 3; attempt++ {
		setFF("", "映像エンコーダー(ffmpeg)をダウンロード中…", false)
		log.Println("ffmpegをダウンロードします(初回のみ、約100MB)…")
		if err := downloadFFmpeg(dst); err != nil {
			log.Println("ダウンロード失敗:", err)
			setFF("", "ffmpegのダウンロードに失敗しました: "+err.Error(), false)
			time.Sleep(5 * time.Second)
			continue
		}
		setFF(dst, "準備OK", true)
		log.Println("ffmpegの準備ができました")
		return
	}
}

type progressReader struct {
	r     io.Reader
	total int64
	n     int64
	last  time.Time
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.n += int64(n)
	if time.Since(p.last) > time.Second && p.total > 0 {
		p.last = time.Now()
		setFF("", fmt.Sprintf("映像エンコーダー(ffmpeg)をダウンロード中… %d%%", p.n*100/p.total), false)
	}
	return n, err
}

func downloadFFmpeg(dst string) error {
	tmp := filepath.Join(appDir(), "ffmpeg.zip.part")
	defer os.Remove(tmp)
	resp, err := (&http.Client{Timeout: 0}).Get(ffmpegURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	pr := &progressReader{r: resp.Body, total: resp.ContentLength}
	if _, err := io.Copy(f, pr); err != nil {
		f.Close()
		return err
	}
	f.Close()
	zr, err := zip.OpenReader(tmp)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, zf := range zr.File {
		if strings.HasSuffix(strings.ToLower(zf.Name), "/bin/ffmpeg.exe") {
			rc, err := zf.Open()
			if err != nil {
				return err
			}
			out, err := os.Create(dst + ".part")
			if err != nil {
				rc.Close()
				return err
			}
			_, err = io.Copy(out, rc)
			rc.Close()
			out.Close()
			if err != nil {
				return err
			}
			return os.Rename(dst+".part", dst)
		}
	}
	return fmt.Errorf("zipの中にffmpeg.exeが見つかりません")
}
