//go:build windows

package main

import (
	"fmt"
	"log"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
)

func comInit() func() {
	runtime.LockOSThread()
	_ = ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED)
	return func() {
		ole.CoUninitialize()
		runtime.UnlockOSThread()
	}
}

func defaultRender() (*wca.IMMDeviceEnumerator, *wca.IMMDevice, error) {
	var mmde *wca.IMMDeviceEnumerator
	if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &mmde); err != nil {
		return nil, nil, err
	}
	var dev *wca.IMMDevice
	if err := mmde.GetDefaultAudioEndpoint(wca.ERender, wca.EConsole, &dev); err != nil {
		mmde.Release()
		return nil, nil, err
	}
	return mmde, dev, nil
}

// ---- 音声の出力先の切り替え ----------------------------------------------
// WASAPIのループバックは「音量・ミュートのあと」の音を取るため、PCのミュートや音量0では
// iPadにも音が届かない。そこで、仮想オーディオデバイス(VB-CABLEなど)がある場合は、接続中だけ
// Windowsの既定の再生デバイスをそれに切り替え、その音を取り込む。PCのスピーカーは鳴らない。

var (
	routeMu    sync.Mutex
	savedAudio string // 切り替える前の既定デバイスID(空なら切り替えていない)
)

var (
	clsidPolicyConfig = ole.NewGUID("{870af99c-171d-4f9e-af0d-e63df40c2bc9}")
	iidPolicyConfig   = ole.NewGUID("{f8679f50-850a-41cf-9c72-430f290290c8}")
)

func setDefaultDevice(id string) error {
	unk, err := ole.CreateInstance(clsidPolicyConfig, iidPolicyConfig)
	if err != nil {
		return err
	}
	defer unk.Release()
	vtbl := *(**[24]uintptr)(unsafe.Pointer(unk))
	p, err := syscall.UTF16PtrFromString(id)
	if err != nil {
		return err
	}
	var last error
	for role := 0; role < 3; role++ { // 0=通常 1=マルチメディア 2=通信
		hr, _, _ := syscall.SyscallN(vtbl[13], uintptr(unsafe.Pointer(unk)), uintptr(unsafe.Pointer(p)), uintptr(role))
		if hr != 0 {
			last = ole.NewError(hr)
		}
	}
	return last
}

type audioDev struct{ id, name string }

func renderDevices(mmde *wca.IMMDeviceEnumerator) []audioDev {
	var dc *wca.IMMDeviceCollection
	if err := mmde.EnumAudioEndpoints(wca.ERender, wca.DEVICE_STATE_ACTIVE, &dc); err != nil {
		return nil
	}
	defer dc.Release()
	var n uint32
	_ = dc.GetCount(&n)
	var out []audioDev
	for i := uint32(0); i < n; i++ {
		var d *wca.IMMDevice
		if dc.Item(i, &d) != nil {
			continue
		}
		var id string
		_ = d.GetId(&id)
		name := ""
		var ps *wca.IPropertyStore
		if d.OpenPropertyStore(wca.STGM_READ, &ps) == nil {
			var pv wca.PROPVARIANT
			if ps.GetValue(&wca.PKEY_Device_FriendlyName, &pv) == nil {
				name = pv.String()
			}
			ps.Release()
		}
		d.Release()
		out = append(out, audioDev{id, name})
	}
	return out
}

func isVirtualCable(name string) bool {
	l := strings.ToLower(name)
	for _, k := range []string{"cable input", "vb-audio", "virtual cable", "virtual audio", "virtual-audio", "voicemeeter input"} {
		if strings.Contains(l, k) {
			return true
		}
	}
	return false
}

// Steamの「Steam Streaming Speakers」も、スピーカーのない仮想の出力先として使える
func isSteamSpeaker(name string) bool {
	return strings.Contains(strings.ToLower(name), "steam streaming speakers")
}

func currentDefaultID() string {
	mmde, dev, err := defaultRender()
	if err != nil {
		return ""
	}
	defer mmde.Release()
	defer dev.Release()
	var id string
	_ = dev.GetId(&id)
	return id
}

// PC本体のスピーカーを鳴らさずに音を取るため、仮想デバイスへ切り替える。
// 戻り値: 空なら成功、それ以外はiPadに見せる説明。
func setHostMute(on bool) string {
	var msg string
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer comInit()()
		mmde, dev, err := defaultRender()
		if err != nil {
			msg = "再生デバイスが見つかりません"
			return
		}
		dev.Release()
		defer mmde.Release()
		cur := currentDefaultID()
		var virt *audioDev
		devs := renderDevices(mmde)
		for _, pass := range []func(string) bool{isVirtualCable, isSteamSpeaker} {
			for _, d := range devs {
				if virt == nil && pass(d.name) {
					dd := d
					virt = &dd
				}
			}
		}
		if virt == nil {
			msg = "仮想オーディオデバイス(VB-CABLEまたはSteam Streaming Speakers)が見つからないため、PCの音は消せません"
			return
		}
		if cur == virt.id {
			return
		}
		routeMu.Lock()
		defer routeMu.Unlock()
		if savedAudio == "" {
			savedAudio = cur
			cfgMu.Lock()
			cfg.SavedAudio = cur
			saveConfigLocked()
			cfgMu.Unlock()
		}
		if err := setDefaultDevice(virt.id); err != nil {
			msg = "音の出力先を切り替えられませんでした: " + err.Error()
			return
		}
		log.Println("音の出力先を仮想デバイスに切り替えました:", virt.name)
	}()
	<-done
	return msg
}

func restoreHostMute() {
	restoreEndpointMute()
	routeMu.Lock()
	prev := savedAudio
	savedAudio = ""
	routeMu.Unlock()
	if prev == "" {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer comInit()()
		if err := setDefaultDevice(prev); err != nil {
			log.Println("音の出力先を元に戻せませんでした:", err)
			return
		}
		log.Println("音の出力先を元に戻しました")
		cfgMu.Lock()
		cfg.SavedAudio = ""
		saveConfigLocked()
		cfgMu.Unlock()
	}()
	<-done
}

// 前回、アプリが異常終了して仮想デバイスのままになっていたら、起動時に元へ戻す
func recoverAudioRoute() {
	cfgMu.Lock()
	prev := cfg.SavedAudio
	stuckMute := cfg.MutedByApp
	cfgMu.Unlock()
	if stuckMute { // 前回、ミュートしたまま終了していたら、ミュートを解く
		epMuteMu.Lock()
		f := false
		savedEpMute = &f
		epMuteMu.Unlock()
		restoreEndpointMute()
	}
	if prev == "" {
		return
	}
	routeMu.Lock()
	savedAudio = prev
	routeMu.Unlock()
	restoreHostMute()
}

// 既定の再生デバイスの音をそのまま取り込む(WASAPI ループバック)
func startDefaultLoopback(cb func(rate, ch int, pcm []int16)) (func(), error) {
	stop := make(chan struct{})
	ready := make(chan error, 1)
	go func() {
		defer comInit()()
		mmde, dev, err := defaultRender()
		if err != nil {
			ready <- err
			return
		}
		defer mmde.Release()
		defer dev.Release()
		var ac *wca.IAudioClient
		if err := dev.Activate(wca.IID_IAudioClient, wca.CLSCTX_ALL, nil, &ac); err != nil {
			ready <- err
			return
		}
		defer ac.Release()
		var wfx *wca.WAVEFORMATEX
		if err := ac.GetMixFormat(&wfx); err != nil {
			ready <- err
			return
		}
		rate := int(wfx.NSamplesPerSec)
		ch := int(wfx.NChannels)
		bits := int(wfx.WBitsPerSample)
		tag := wfx.WFormatTag
		if err := ac.Initialize(wca.AUDCLNT_SHAREMODE_SHARED, wca.AUDCLNT_STREAMFLAGS_LOOPBACK, wca.REFERENCE_TIME(2000000), 0, wfx, nil); err != nil {
			ready <- err
			return
		}
		var acc *wca.IAudioCaptureClient
		if err := ac.GetService(wca.IID_IAudioCaptureClient, &acc); err != nil {
			ready <- err
			return
		}
		defer acc.Release()
		if err := ac.Start(); err != nil {
			ready <- err
			return
		}
		defer ac.Stop()
		ready <- nil
		isFloat := bits == 32 && (tag == 3 || tag == 0xFFFE)
		tk := time.NewTicker(8 * time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tk.C:
			}
			for {
				var n uint32
				if acc.GetNextPacketSize(&n) != nil || n == 0 {
					break
				}
				var data *byte
				var frames, flags uint32
				if acc.GetBuffer(&data, &frames, &flags, nil, nil) != nil {
					break
				}
				count := int(frames) * ch
				pcm := make([]int16, count)
				if flags&0x2 == 0 && data != nil && count > 0 {
					switch {
					case isFloat:
						src := unsafe.Slice((*float32)(unsafe.Pointer(data)), count)
						for i, v := range src {
							if v > 1 {
								v = 1
							} else if v < -1 {
								v = -1
							}
							pcm[i] = int16(v * 32767)
						}
					case bits == 16:
						src := unsafe.Slice((*int16)(unsafe.Pointer(data)), count)
						copy(pcm, src)
					case bits == 24 || bits == 32:
						step := bits / 8
						raw := unsafe.Slice(data, count*step)
						for i := 0; i < count; i++ {
							pcm[i] = int16(int32(raw[i*step+step-2]) | int32(int8(raw[i*step+step-1]))<<8)
						}
					}
				}
				_ = acc.ReleaseBuffer(frames)
				if count > 0 {
					cb(rate, ch, pcm)
				}
			}
		}
	}()
	if err := <-ready; err != nil {
		return nil, fmt.Errorf("%v", err)
	}
	return func() { close(stop) }, nil
}

// ---- PCのスピーカー(既定の出力)のミュート。プロセスループバックのときに使う --------

var (
	epMuteMu    sync.Mutex
	savedEpMute *bool
	capPre      bool
)

func endpointMute(on bool) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer comInit()()
		mmde, dev, err := defaultRender()
		if err != nil {
			return
		}
		defer mmde.Release()
		defer dev.Release()
		var aev *wca.IAudioEndpointVolume
		if err := dev.Activate(wca.IID_IAudioEndpointVolume, wca.CLSCTX_ALL, nil, &aev); err != nil {
			return
		}
		defer aev.Release()
		epMuteMu.Lock()
		defer epMuteMu.Unlock()
		if savedEpMute == nil {
			var cur bool
			if aev.GetMute(&cur) == nil {
				savedEpMute = &cur
			}
		}
		_ = aev.SetMute(on, nil)
		cfgMu.Lock()
		cfg.MutedByApp = on
		saveConfigLocked()
		cfgMu.Unlock()
	}()
	<-done
}

func restoreEndpointMute() {
	epMuteMu.Lock()
	prev := savedEpMute
	savedEpMute = nil
	epMuteMu.Unlock()
	if prev == nil {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer comInit()()
		mmde, dev, err := defaultRender()
		if err != nil {
			return
		}
		defer mmde.Release()
		defer dev.Release()
		var aev *wca.IAudioEndpointVolume
		if err := dev.Activate(wca.IID_IAudioEndpointVolume, wca.CLSCTX_ALL, nil, &aev); err != nil {
			return
		}
		defer aev.Release()
		_ = aev.SetMute(*prev, nil)
		cfgMu.Lock()
		cfg.MutedByApp = false
		saveConfigLocked()
		cfgMu.Unlock()
	}()
	<-done
}

// 音の取り込みを始める。mute=true のときは、PCのスピーカーを鳴らさない。
// 1) プロセスループバック(スピーカーをミュートしても音が取れる)
// 2) だめなら、仮想デバイスへ出力先を切り替えてループバック
func startAudioCapture(mute bool, cb func(rate, ch int, pcm []int16)) (func(), string, error) {
	if stop, err := startProcessLoopback(cb); err == nil {
		capPre = true
		if mute {
			endpointMute(true)
		}
		return stop, "", nil
	} else {
		log.Println("プロセスループバックは使えませんでした:", err)
	}
	capPre = false
	msg := ""
	if mute {
		msg = setHostMute(true)
	}
	stop, err := startDefaultLoopback(cb)
	return stop, msg, err
}
