//go:build windows

package main

import (
	"math"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	procSendInput  = user32.NewProc("SendInput")
	procGetMetrics = user32.NewProc("GetSystemMetrics")
)

type mouseInput struct {
	dx, dy    int32
	mouseData uint32
	dwFlags   uint32
	time      uint32
	extra     uintptr
}

type keybdInput struct {
	vk, scan uint16
	flags    uint32
	time     uint32
	extra    uintptr
}

type inputM struct {
	typ uint32
	mi  mouseInput
}

type inputK struct {
	typ uint32
	ki  keybdInput
	_   [8]byte
}

func sendMouse(flags uint32, dx, dy int32, data uint32) {
	in := inputM{typ: 0, mi: mouseInput{dx: dx, dy: dy, mouseData: data, dwFlags: flags}}
	_, _, _ = procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func sendKey(vk, scan uint16, flags uint32) {
	in := inputK{typ: 1, ki: keybdInput{vk: vk, scan: scan, flags: flags}}
	_, _, _ = procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func metric(i int) int {
	r, _, _ := procGetMetrics.Call(uintptr(i))
	return int(int32(r))
}

func inputMove(d Display, fx, fy float64) {
	if d.W == 0 || d.H == 0 {
		return
	}
	fx = math.Min(1, math.Max(0, fx))
	fy = math.Min(1, math.Max(0, fy))
	px := float64(d.X) + fx*float64(d.W-1)
	py := float64(d.Y) + fy*float64(d.H-1)
	vx, vy := metric(76), metric(77)
	vw, vh := metric(78), metric(79)
	if vw <= 1 || vh <= 1 {
		return
	}
	ax := int32((px - float64(vx)) * 65535 / float64(vw-1))
	ay := int32((py - float64(vy)) * 65535 / float64(vh-1))
	const move, abs, virt = 0x1, 0x8000, 0x4000
	sendMouse(move|abs|virt, ax, ay, 0)
}

func inputButton(down bool, btn int) {
	var f uint32
	switch btn {
	case 2:
		f = 0x8 // RIGHTDOWN
		if !down {
			f = 0x10
		}
	case 1:
		f = 0x20 // MIDDLEDOWN
		if !down {
			f = 0x40
		}
	default:
		f = 0x2 // LEFTDOWN
		if !down {
			f = 0x4
		}
	}
	sendMouse(f, 0, 0, 0)
}

// dx, dy は「ノッチ数」。正のdyは下へスクロール(DOMのdeltaYと同じ向き)
func inputWheel(dx, dy float64) {
	if dy != 0 {
		sendMouse(0x800, 0, 0, uint32(int32(-dy*120)))
	}
	if dx != 0 {
		sendMouse(0x1000, 0, 0, uint32(int32(dx*120)))
	}
}

type sc struct {
	scan uint16
	ext  bool
}

var scanMap = map[string]sc{
	"Escape": {0x01, false}, "Digit1": {0x02, false}, "Digit2": {0x03, false}, "Digit3": {0x04, false},
	"Digit4": {0x05, false}, "Digit5": {0x06, false}, "Digit6": {0x07, false}, "Digit7": {0x08, false},
	"Digit8": {0x09, false}, "Digit9": {0x0A, false}, "Digit0": {0x0B, false}, "Minus": {0x0C, false},
	"Equal": {0x0D, false}, "Backspace": {0x0E, false}, "Tab": {0x0F, false},
	"KeyQ": {0x10, false}, "KeyW": {0x11, false}, "KeyE": {0x12, false}, "KeyR": {0x13, false},
	"KeyT": {0x14, false}, "KeyY": {0x15, false}, "KeyU": {0x16, false}, "KeyI": {0x17, false},
	"KeyO": {0x18, false}, "KeyP": {0x19, false}, "BracketLeft": {0x1A, false}, "BracketRight": {0x1B, false},
	"Enter": {0x1C, false}, "ControlLeft": {0x1D, false}, "KeyA": {0x1E, false}, "KeyS": {0x1F, false},
	"KeyD": {0x20, false}, "KeyF": {0x21, false}, "KeyG": {0x22, false}, "KeyH": {0x23, false},
	"KeyJ": {0x24, false}, "KeyK": {0x25, false}, "KeyL": {0x26, false}, "Semicolon": {0x27, false},
	"Quote": {0x28, false}, "Backquote": {0x29, false}, "ShiftLeft": {0x2A, false}, "Backslash": {0x2B, false},
	"KeyZ": {0x2C, false}, "KeyX": {0x2D, false}, "KeyC": {0x2E, false}, "KeyV": {0x2F, false},
	"KeyB": {0x30, false}, "KeyN": {0x31, false}, "KeyM": {0x32, false}, "Comma": {0x33, false},
	"Period": {0x34, false}, "Slash": {0x35, false}, "ShiftRight": {0x36, false}, "NumpadMultiply": {0x37, false},
	"AltLeft": {0x38, false}, "Space": {0x39, false}, "CapsLock": {0x3A, false},
	"F1": {0x3B, false}, "F2": {0x3C, false}, "F3": {0x3D, false}, "F4": {0x3E, false}, "F5": {0x3F, false},
	"F6": {0x40, false}, "F7": {0x41, false}, "F8": {0x42, false}, "F9": {0x43, false}, "F10": {0x44, false},
	"NumLock": {0x45, false}, "ScrollLock": {0x46, false},
	"Numpad7": {0x47, false}, "Numpad8": {0x48, false}, "Numpad9": {0x49, false}, "NumpadSubtract": {0x4A, false},
	"Numpad4": {0x4B, false}, "Numpad5": {0x4C, false}, "Numpad6": {0x4D, false}, "NumpadAdd": {0x4E, false},
	"Numpad1": {0x4F, false}, "Numpad2": {0x50, false}, "Numpad3": {0x51, false}, "Numpad0": {0x52, false},
	"NumpadDecimal": {0x53, false}, "IntlBackslash": {0x56, false}, "F11": {0x57, false}, "F12": {0x58, false},
	"IntlRo": {0x73, false}, "IntlYen": {0x7D, false}, "Convert": {0x79, false}, "NonConvert": {0x7B, false},
	"KanaMode":     {0x70, false},
	"ControlRight": {0x1D, true}, "AltRight": {0x38, true}, "NumpadEnter": {0x1C, true}, "NumpadDivide": {0x35, true},
	"PrintScreen": {0x37, true}, "Home": {0x47, true}, "ArrowUp": {0x48, true}, "PageUp": {0x49, true},
	"ArrowLeft": {0x4B, true}, "ArrowRight": {0x4D, true}, "End": {0x4F, true}, "ArrowDown": {0x50, true},
	"PageDown": {0x51, true}, "Insert": {0x52, true}, "Delete": {0x53, true},
	"MetaLeft": {0x5B, true}, "MetaRight": {0x5C, true}, "ContextMenu": {0x5D, true},
}

func inputKey(code string, down bool) {
	s, ok := scanMap[code]
	if !ok {
		return
	}
	flags := uint32(0x8) // KEYEVENTF_SCANCODE
	if s.ext {
		flags |= 0x1
	}
	if !down {
		flags |= 0x2
	}
	sendKey(0, s.scan, flags)
}

func inputText(text string) {
	for _, u := range utf16.Encode([]rune(text)) {
		sendKey(0, u, 0x4)
		sendKey(0, u, 0x4|0x2)
	}
}

var _ = syscall.Errno(0)
