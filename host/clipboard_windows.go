//go:build windows

package main

import (
	"errors"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	kernel32Clip     = syscall.NewLazyDLL("kernel32.dll")
	procOpenClip     = user32.NewProc("OpenClipboard")
	procCloseClip    = user32.NewProc("CloseClipboard")
	procEmptyClip    = user32.NewProc("EmptyClipboard")
	procSetClipData  = user32.NewProc("SetClipboardData")
	procGlobalAlloc  = kernel32Clip.NewProc("GlobalAlloc")
	procGlobalLock   = kernel32Clip.NewProc("GlobalLock")
	procGlobalUnlock = kernel32Clip.NewProc("GlobalUnlock")
	procGlobalFree   = kernel32Clip.NewProc("GlobalFree")
)

// PCのクリップボードに文字を入れる
func setClipboard(text string) error {
	u := utf16.Encode([]rune(text))
	u = append(u, 0)
	size := uintptr(len(u) * 2)
	h, _, _ := procGlobalAlloc.Call(0x2, size) // GMEM_MOVEABLE
	if h == 0 {
		return errors.New("メモリを確保できません")
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		procGlobalFree.Call(h)
		return errors.New("メモリをロックできません")
	}
	copy(unsafe.Slice((*uint16)(unsafe.Pointer(p)), len(u)), u)
	procGlobalUnlock.Call(h)
	opened := false
	for i := 0; i < 20; i++ {
		if r, _, _ := procOpenClip.Call(0); r != 0 {
			opened = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !opened {
		procGlobalFree.Call(h)
		return errors.New("クリップボードを開けません")
	}
	defer procCloseClip.Call()
	procEmptyClip.Call()
	if r, _, _ := procSetClipData.Call(13, h); r == 0 { // CF_UNICODETEXT
		procGlobalFree.Call(h)
		return errors.New("クリップボードに入れられません")
	}
	return nil
}
