//go:build windows

package main

import (
	"fmt"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
)

var (
	muteMu    sync.Mutex
	savedMute *bool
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

// PC本体のスピーカーをミュートにする(元の状態は覚えておく)
func setHostMute(on bool) {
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
		muteMu.Lock()
		defer muteMu.Unlock()
		if savedMute == nil {
			var cur bool
			if aev.GetMute(&cur) == nil {
				savedMute = &cur
			}
		}
		_ = aev.SetMute(on, nil)
	}()
	<-done
}

func restoreHostMute() {
	muteMu.Lock()
	prev := savedMute
	savedMute = nil
	muteMu.Unlock()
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
	}()
	<-done
}

// 既定の再生デバイスの音をそのまま取り込む(WASAPI ループバック)
func startAudioCapture(cb func(rate, ch int, pcm []int16)) (func(), error) {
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
