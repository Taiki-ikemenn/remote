//go:build windows

package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
)

// プロセスループバック(Windows 10 2004以降 / Windows 11):
// このアプリ以外が鳴らしている音を、スピーカーの音量・ミュートより前の段階で取り込む。
// これなら、PCのスピーカーをミュートにしても、iPadには音が届く。ドライバも要らない。

var (
	mmdevapi          = syscall.NewLazyDLL("mmdevapi.dll")
	procActivateAsync = mmdevapi.NewProc("ActivateAudioInterfaceAsync")
	procCreateEventW  = kernel32Clip.NewProc("CreateEventW")
	procWaitObj       = kernel32Clip.NewProc("WaitForSingleObject")
	procCloseHandle   = kernel32Clip.NewProc("CloseHandle")

	iidAgile = ole.NewGUID("{94ea2b94-e9cc-49e0-c0ff-ee64ca8f5b90}")
	iidCompl = ole.NewGUID("{41d949ab-9862-444a-80f6-c261334da5eb}")

	handlerOnce sync.Once
	handlerVtbl [4]uintptr
	handlerObj  struct {
		vtbl *[4]uintptr
		done chan struct{}
	}
)

func initHandler() {
	handlerOnce.Do(func() {
		handlerObj.done = make(chan struct{}, 4)
		handlerVtbl[0] = syscall.NewCallback(func(this, riid, ppv uintptr) uintptr {
			g := (*ole.GUID)(unsafe.Pointer(riid))
			out := (*uintptr)(unsafe.Pointer(ppv))
			if ole.IsEqualGUID(g, ole.IID_IUnknown) || ole.IsEqualGUID(g, iidAgile) || ole.IsEqualGUID(g, iidCompl) {
				*out = this
				return 0
			}
			*out = 0
			return 0x80004002 // E_NOINTERFACE
		})
		handlerVtbl[1] = syscall.NewCallback(func(this uintptr) uintptr { return 1 })
		handlerVtbl[2] = syscall.NewCallback(func(this uintptr) uintptr { return 1 })
		handlerVtbl[3] = syscall.NewCallback(func(this, op uintptr) uintptr {
			select {
			case handlerObj.done <- struct{}{}:
			default:
			}
			return 0
		})
		handlerObj.vtbl = &handlerVtbl
	})
}

type activationParams struct {
	vt       uint16
	r1, r2   uint16
	r3       uint16
	cb       uint32
	pad      uint32
	blobData uintptr
}

type loopbackParams struct {
	activationType uint32 // 1 = PROCESS_LOOPBACK
	pid            uint32
	mode           uint32 // 0 = 対象を含める, 1 = 対象を除く
}

func startProcessLoopback(cb func(rate, ch int, pcm []int16)) (func(), error) {
	initHandler()
	stop := make(chan struct{})
	ready := make(chan error, 1)
	go func() {
		defer comInit()()
		for len(handlerObj.done) > 0 {
			<-handlerObj.done
		}
		lp := &loopbackParams{activationType: 1, pid: uint32(os.Getpid()), mode: 1}
		pv := &activationParams{vt: 0x41, cb: uint32(unsafe.Sizeof(*lp)), blobData: uintptr(unsafe.Pointer(lp))}
		id, _ := syscall.UTF16PtrFromString(`VAD\Process_Loopback`)
		var op uintptr
		hr, _, _ := procActivateAsync.Call(uintptr(unsafe.Pointer(id)), uintptr(unsafe.Pointer(wca.IID_IAudioClient)),
			uintptr(unsafe.Pointer(pv)), uintptr(unsafe.Pointer(&handlerObj)), uintptr(unsafe.Pointer(&op)))
		if hr != 0 || op == 0 {
			ready <- fmt.Errorf("ActivateAudioInterfaceAsync: 0x%x", uint32(hr))
			return
		}
		select {
		case <-handlerObj.done:
		case <-time.After(5 * time.Second):
			ready <- errors.New("プロセスループバックの準備がタイムアウトしました")
			return
		}
		opVtbl := *(**[5]uintptr)(unsafe.Pointer(op))
		var actHR int32
		var unk uintptr
		hr, _, _ = syscall.SyscallN(opVtbl[3], op, uintptr(unsafe.Pointer(&actHR)), uintptr(unsafe.Pointer(&unk)))
		syscall.SyscallN(opVtbl[2], op)
		if hr != 0 || actHR < 0 || unk == 0 {
			ready <- fmt.Errorf("GetActivateResult: 0x%x / 0x%x", uint32(hr), uint32(actHR))
			return
		}
		var acPtr uintptr
		uv := *(**[3]uintptr)(unsafe.Pointer(unk))
		hr, _, _ = syscall.SyscallN(uv[0], unk, uintptr(unsafe.Pointer(wca.IID_IAudioClient)), uintptr(unsafe.Pointer(&acPtr)))
		syscall.SyscallN(uv[2], unk)
		if hr != 0 || acPtr == 0 {
			ready <- fmt.Errorf("IAudioClient取得: 0x%x", uint32(hr))
			return
		}
		ac := (*wca.IAudioClient)(unsafe.Pointer(acPtr))
		defer ac.Release()
		const rate, ch = 48000, 2
		wfx := &wca.WAVEFORMATEX{WFormatTag: 1, NChannels: ch, NSamplesPerSec: rate, NAvgBytesPerSec: rate * ch * 2, NBlockAlign: ch * 2, WBitsPerSample: 16}
		flags := uint32(wca.AUDCLNT_STREAMFLAGS_LOOPBACK | wca.AUDCLNT_STREAMFLAGS_EVENTCALLBACK | wca.AUDCLNT_STREAMFLAGS_NOPERSIST)
		if err := ac.Initialize(wca.AUDCLNT_SHAREMODE_SHARED, flags, wca.REFERENCE_TIME(200000), 0, wfx, nil); err != nil {
			ready <- fmt.Errorf("Initialize: %v", err)
			return
		}
		ev, _, _ := procCreateEventW.Call(0, 0, 0, 0)
		if ev == 0 {
			ready <- errors.New("CreateEvent")
			return
		}
		defer procCloseHandle.Call(ev)
		if err := ac.SetEventHandle(ev); err != nil {
			ready <- fmt.Errorf("SetEventHandle: %v", err)
			return
		}
		var acc *wca.IAudioCaptureClient
		if err := ac.GetService(wca.IID_IAudioCaptureClient, &acc); err != nil {
			ready <- fmt.Errorf("GetService: %v", err)
			return
		}
		defer acc.Release()
		if err := ac.Start(); err != nil {
			ready <- fmt.Errorf("Start: %v", err)
			return
		}
		defer ac.Stop()
		ready <- nil
		for {
			select {
			case <-stop:
				return
			default:
			}
			procWaitObj.Call(ev, 100)
			for {
				var n uint32
				if acc.GetNextPacketSize(&n) != nil || n == 0 {
					break
				}
				var data *byte
				var frames, fl uint32
				if acc.GetBuffer(&data, &frames, &fl, nil, nil) != nil {
					break
				}
				count := int(frames) * ch
				pcm := make([]int16, count)
				if fl&0x2 == 0 && data != nil && count > 0 {
					copy(pcm, unsafe.Slice((*int16)(unsafe.Pointer(data)), count))
				}
				_ = acc.ReleaseBuffer(frames)
				if count > 0 {
					cb(rate, ch, pcm)
				}
			}
		}
	}()
	if err := <-ready; err != nil {
		return nil, err
	}
	log.Println("音声: プロセスループバックで取り込み中(PCのスピーカーの音量・ミュートに影響されません)")
	return func() { close(stop) }, nil
}
