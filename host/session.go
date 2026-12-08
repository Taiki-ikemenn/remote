package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"log"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/interceptor"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

var (
	sessMu  sync.Mutex
	curSess *Session
	apiOnce sync.Once
	rtcAPI  *webrtc.API
)

var h264Params = []string{
	"level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f",
	"level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=640c1f",
	"level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=4d001f",
}

func getAPI() *webrtc.API {
	apiOnce.Do(func() {
		m := &webrtc.MediaEngine{}
		pt := uint8(102)
		for _, f := range h264Params {
			_ = m.RegisterCodec(webrtc.RTPCodecParameters{
				RTPCodecCapability: webrtc.RTPCodecCapability{
					MimeType: webrtc.MimeTypeH264, ClockRate: 90000, SDPFmtpLine: f,
					RTCPFeedback: []webrtc.RTCPFeedback{{Type: "nack"}, {Type: "nack", Parameter: "pli"}},
				},
				PayloadType: webrtc.PayloadType(pt),
			}, webrtc.RTPCodecTypeVideo)
			pt += 2
		}
		ir := &interceptor.Registry{}
		_ = webrtc.RegisterDefaultInterceptors(m, ir)
		se := webrtc.SettingEngine{}
		se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
		_ = se.SetEphemeralUDPPortRange(50000, 50200)
		se.SetICEMulticastDNSMode(ice.MulticastDNSModeQueryOnly)
		if os.Getenv("REMOTE_TEST") != "" {
			se.SetIncludeLoopbackCandidate(true)
		}
		rtcAPI = webrtc.NewAPI(webrtc.WithMediaEngine(m), webrtc.WithInterceptorRegistry(ir), webrtc.WithSettingEngine(se))
	})
	return rtcAPI
}

type Session struct {
	dev   Device
	ftok  string
	pc    *webrtc.PeerConnection
	track *webrtc.TrackLocalStaticRTP

	mu     sync.Mutex
	ctrl   *webrtc.DataChannel
	audio  *webrtc.DataChannel
	cap    *Capture
	disp   Display
	closed bool

	rtpMu   sync.Mutex
	seq     uint16
	lastTS  uint32
	tsOff   uint32
	haveTS  bool
	bytes   int64
	frames  int64
	audioOn atomic.Bool
	stopAud func()
	muted   bool
}

func sessionActive() bool {
	sessMu.Lock()
	defer sessMu.Unlock()
	return curSess != nil
}

func stopSession() {
	sessMu.Lock()
	s := curSess
	curSess = nil
	sessMu.Unlock()
	if s != nil {
		s.close()
	}
}

func stopSessionFor(id string) {
	sessMu.Lock()
	s := curSess
	sessMu.Unlock()
	if s != nil && s.dev.ID == id {
		stopSession()
	}
}

func restartCaptureIfActive() {
	sessMu.Lock()
	s := curSess
	sessMu.Unlock()
	if s != nil {
		s.restartCapture()
		s.sendState()
	}
}

func startSession(offerSDP string, dev Device) (string, error) {
	stopSession()
	pc, err := getAPI().NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return "", err
	}
	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{
		MimeType: webrtc.MimeTypeH264, ClockRate: 90000, SDPFmtpLine: h264Params[0],
	}, "video", "remote")
	if err != nil {
		pc.Close()
		return "", err
	}
	sender, err := pc.AddTrack(track)
	if err != nil {
		pc.Close()
		return "", err
	}
	go func() {
		buf := make([]byte, 1500)
		for {
			if _, _, err := sender.Read(buf); err != nil {
				return
			}
		}
	}()

	s := &Session{dev: dev, pc: pc, track: track, ftok: randHex(16)}
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		switch dc.Label() {
		case "ctrl":
			s.mu.Lock()
			s.ctrl = dc
			s.mu.Unlock()
			dc.OnOpen(func() { s.sendState(); s.sendJSON(map[string]any{"t": "ftok", "tok": s.ftok}) })
			dc.OnMessage(func(m webrtc.DataChannelMessage) { s.handleCtrl(m.Data) })
		case "audio":
			s.mu.Lock()
			s.audio = dc
			s.mu.Unlock()
			dc.OnOpen(func() { s.startAudio() })
		}
	})
	var discTimer *time.Timer
	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		log.Println("接続状態:", st.String())
		switch st {
		case webrtc.PeerConnectionStateConnected:
			if discTimer != nil {
				discTimer.Stop()
			}
			s.onConnected()
		case webrtc.PeerConnectionStateDisconnected:
			discTimer = time.AfterFunc(10*time.Second, func() { s.shutdownIfCurrent() })
		case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed:
			s.shutdownIfCurrent()
		}
	})

	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offerSDP}); err != nil {
		pc.Close()
		return "", err
	}
	ans, err := pc.CreateAnswer(nil)
	if err != nil {
		pc.Close()
		return "", err
	}
	gather := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(ans); err != nil {
		pc.Close()
		return "", err
	}
	select {
	case <-gather:
	case <-time.After(3 * time.Second):
	}
	ld := pc.LocalDescription()
	if ld == nil {
		pc.Close()
		return "", errors.New("answerを作れませんでした")
	}
	sessMu.Lock()
	curSess = s
	sessMu.Unlock()
	return ld.SDP, nil
}

func (s *Session) shutdownIfCurrent() {
	sessMu.Lock()
	if curSess == s {
		curSess = nil
	}
	sessMu.Unlock()
	s.close()
}

func (s *Session) close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	c := s.cap
	s.cap = nil
	stop := s.stopAud
	s.stopAud = nil
	s.mu.Unlock()
	if c != nil {
		c.Stop()
	}
	if stop != nil {
		stop()
	}
	restoreHostMute()
	keepAwake(false)
	_ = s.pc.Close()
	log.Println("接続を終了しました")
}

func (s *Session) onConnected() {
	keepAwake(true)
	s.mu.Lock()
	if s.closed || s.cap != nil {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	d, ok := pickDisplay(s.disp.ID)
	if !ok {
		log.Println("ディスプレイが見つかりません")
		return
	}
	s.mu.Lock()
	s.disp = d
	s.mu.Unlock()
	s.startCaptureFor(d)
	s.sendState()
	go s.statsLoop()
}

func (s *Session) startCaptureFor(d Display) {
	cfgMu.Lock()
	o := CapOpts{Disp: d, FPS: cfg.FPS, Mbps: cfg.BitrateMbps, MaxH: cfg.MaxHeight, Baseline: cfg.Baseline}
	cfgMu.Unlock()
	c := startCapture(o, s.rtpSink())
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		c.Stop()
		return
	}
	s.cap = c
	s.mu.Unlock()
}

func (s *Session) restartCapture() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	old := s.cap
	s.cap = nil
	id := s.disp.ID
	s.mu.Unlock()
	if old != nil {
		old.Stop()
	}
	d, ok := pickDisplay(id)
	if !ok {
		return
	}
	s.mu.Lock()
	s.disp = d
	s.mu.Unlock()
	s.startCaptureFor(d)
}

// rtpSink は、captureごとにRTPの連番・時刻をつなぎ直して送るための関数を返す
func (s *Session) rtpSink() func(*rtp.Packet) {
	first := true
	return func(p *rtp.Packet) {
		s.rtpMu.Lock()
		if first {
			first = false
			if s.haveTS {
				s.tsOff = s.lastTS + 3000 - p.Timestamp
			} else {
				s.tsOff = 0
			}
			s.haveTS = true
		}
		p.Timestamp += s.tsOff
		s.lastTS = p.Timestamp
		p.SequenceNumber = s.seq
		s.seq++
		s.bytes += int64(len(p.Payload) + 12)
		if p.Marker {
			s.frames++
		}
		s.rtpMu.Unlock()
		_ = s.track.WriteRTP(p)
	}
}

func (s *Session) statsLoop() {
	var lastB, lastF int64
	tick := 0
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for range t.C {
		s.mu.Lock()
		closed := s.closed
		enc := ""
		if s.cap != nil {
			enc = s.cap.Encoder
		}
		s.mu.Unlock()
		if closed {
			return
		}
		s.rtpMu.Lock()
		b, f := s.bytes, s.frames
		s.rtpMu.Unlock()
		s.sendJSON(map[string]any{"t": "stats", "kbps": (b - lastB) * 8 / 1000, "fps": f - lastF, "enc": enc})
		tick++
		if tick%5 == 0 {
			log.Printf("映像の状態: %d fps / %d kbps / %s", f-lastF, (b-lastB)*8/1000, enc)
		}
		lastB, lastF = b, f
	}
}

func (s *Session) sendJSON(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	s.mu.Lock()
	dc := s.ctrl
	s.mu.Unlock()
	if dc != nil && dc.ReadyState() == webrtc.DataChannelStateOpen {
		_ = dc.SendText(string(b))
	}
}

func (s *Session) sendState() {
	ds := currentDisplays()
	cfgMu.Lock()
	st := map[string]any{
		"t": "state", "displays": ds, "fps": cfg.FPS, "mbps": cfg.BitrateMbps, "maxh": cfg.MaxHeight,
		"baseline": cfg.Baseline, "muteHost": cfg.MuteHost, "os": goos(), "ff": ffmpegStatus(),
	}
	cfgMu.Unlock()
	s.mu.Lock()
	st["cur"] = s.disp.ID
	s.mu.Unlock()
	h, _ := os.Hostname()
	st["host"] = h
	s.sendJSON(st)
}

// ---- 音声 ----------------------------------------------------------------

func (s *Session) startAudio() {
	s.mu.Lock()
	if s.closed || s.stopAud != nil {
		s.mu.Unlock()
		return
	}
	dc := s.audio
	s.mu.Unlock()
	cfgMu.Lock()
	mute := cfg.MuteHost
	cfgMu.Unlock()
	if mute {
		if m := setHostMute(true); m != "" {
			s.sendJSON(map[string]any{"t": "err", "msg": m})
		}
	}
	stop, err := startAudioCapture(func(rate, ch int, pcm []int16) {
		if dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen || dc.BufferedAmount() > 512*1024 {
			return
		}
		b := make([]byte, 5+len(pcm)*2)
		binary.LittleEndian.PutUint32(b[0:4], uint32(rate))
		b[4] = byte(ch)
		for i, v := range pcm {
			binary.LittleEndian.PutUint16(b[5+i*2:], uint16(v))
		}
		_ = dc.Send(b)
	})
	if err != nil {
		log.Println("音声の取得に失敗:", err)
		restoreHostMute()
		return
	}
	s.mu.Lock()
	s.stopAud = stop
	s.mu.Unlock()
}

// ---- 操作メッセージ ------------------------------------------------------------

type ctrlMsg struct {
	T        string  `json:"t"`
	ID       string  `json:"id"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	B        int     `json:"b"`
	DX       float64 `json:"dx"`
	DY       float64 `json:"dy"`
	Code     string  `json:"code"`
	Text     string  `json:"text"`
	Paste    bool    `json:"paste"`
	W        int     `json:"w"`
	H        int     `json:"h"`
	PX       int     `json:"px"`
	PY       int     `json:"py"`
	FPS      int     `json:"fps"`
	Mbps     int     `json:"mbps"`
	MaxH     *int    `json:"maxh"`
	Baseline *bool   `json:"baseline"`
	On       bool    `json:"on"`
	Mode     string  `json:"mode"`
	Ts       float64 `json:"ts"`
}

func (s *Session) curDisp() Display {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.disp
}

func (s *Session) handleCtrl(data []byte) {
	var m ctrlMsg
	if json.Unmarshal(data, &m) != nil {
		return
	}
	switch m.T {
	case "mm":
		inputMove(s.curDisp(), m.X, m.Y)
	case "md":
		inputMove(s.curDisp(), m.X, m.Y)
		inputButton(true, m.B)
	case "mu":
		inputMove(s.curDisp(), m.X, m.Y)
		inputButton(false, m.B)
	case "wh":
		inputWheel(m.DX, m.DY)
	case "kd":
		inputKey(m.Code, true)
	case "ku":
		inputKey(m.Code, false)
	case "txt":
		inputText(m.Text)
	case "clip":
		if err := setClipboard(m.Text); err != nil {
			s.sendJSON(map[string]any{"t": "err", "msg": err.Error()})
			break
		}
		if m.Paste {
			time.Sleep(60 * time.Millisecond)
			inputKey("ControlLeft", true)
			inputKey("KeyV", true)
			inputKey("KeyV", false)
			inputKey("ControlLeft", false)
		}
		s.sendJSON(map[string]any{"t": "ok", "msg": "PCに貼り付けました"})
	case "ping":
		s.sendJSON(map[string]any{"t": "pong", "ts": m.Ts})
	case "sel":
		go func() {
			s.mu.Lock()
			s.disp = Display{ID: m.ID}
			s.mu.Unlock()
			s.restartCapture()
			s.sendState()
		}()
	case "q":
		cfgMu.Lock()
		if m.FPS >= 15 && m.FPS <= 240 {
			cfg.FPS = m.FPS
		}
		if m.Mbps >= 2 && m.Mbps <= 400 {
			cfg.BitrateMbps = m.Mbps
		}
		if m.MaxH != nil && *m.MaxH >= 0 {
			cfg.MaxHeight = *m.MaxH
		}
		if m.Baseline != nil {
			cfg.Baseline = *m.Baseline
		}
		saveConfigLocked()
		cfgMu.Unlock()
		go func() { s.restartCapture(); s.sendState() }()
	case "mute":
		cfgMu.Lock()
		cfg.MuteHost = m.On
		saveConfigLocked()
		cfgMu.Unlock()
		if s.audioActive() {
			go func() {
				s.mu.Lock()
				stop := s.stopAud
				s.stopAud = nil
				s.mu.Unlock()
				if stop != nil {
					stop()
				}
				if m.On {
					if msg := setHostMute(true); msg != "" {
						s.sendJSON(map[string]any{"t": "err", "msg": msg})
					}
				} else {
					restoreHostMute()
				}
				s.startAudio()
			}()
		}
		s.sendState()
	case "disp":
		go func() {
			if err := applyDisplay(m.ID, m.W, m.H, m.PX, m.PY); err != nil {
				s.sendJSON(map[string]any{"t": "err", "msg": "ディスプレイを変更できませんでした: " + err.Error()})
			}
			time.Sleep(900 * time.Millisecond)
			s.restartCapture()
			s.sendState()
		}()
	case "dadd":
		go func() {
			if err := attachDisplay(m.ID, m.W, m.H, m.PX, m.PY); err != nil {
				s.sendJSON(map[string]any{"t": "err", "msg": "仮想ディスプレイを追加できませんでした: " + err.Error()})
			}
			time.Sleep(1200 * time.Millisecond)
			s.sendState()
		}()
	case "drem":
		go func() {
			if err := detachDisplay(m.ID); err != nil {
				s.sendJSON(map[string]any{"t": "err", "msg": "ディスプレイを外せませんでした: " + err.Error()})
			}
			time.Sleep(1200 * time.Millisecond)
			s.restartCapture()
			s.sendState()
		}()
	case "dreset":
		go func() {
			if err := resetDisplays(); err != nil {
				s.sendJSON(map[string]any{"t": "err", "msg": "元に戻せませんでした: " + err.Error()})
			}
			time.Sleep(1200 * time.Millisecond)
			s.restartCapture()
			s.sendState()
		}()
	case "power":
		if err := applyClamshell(m.Mode == "clamshell"); err != nil {
			s.sendJSON(map[string]any{"t": "err", "msg": "電源設定を変更できませんでした: " + err.Error()})
		} else {
			s.sendJSON(map[string]any{"t": "ok", "msg": map[string]string{"clamshell": "閉じても止まらない設定にしました", "restore": "閉じるとスリープする設定に戻しました"}[m.Mode]})
		}
	}
}

func (s *Session) audioActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopAud != nil
}
