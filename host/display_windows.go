//go:build windows

package main

import (
	"fmt"
	"sort"
	"strings"
	"syscall"
	"unsafe"
)

var (
	procEnumDisplayDevices   = user32.NewProc("EnumDisplayDevicesW")
	procEnumDisplaySettings  = user32.NewProc("EnumDisplaySettingsW")
	procChangeDisplaySetting = user32.NewProc("ChangeDisplaySettingsExW")
	dxgi                     = syscall.NewLazyDLL("dxgi.dll")
	procCreateDXGIFactory1   = dxgi.NewProc("CreateDXGIFactory1")
)

type displayDevice struct {
	cb           uint32
	DeviceName   [32]uint16
	DeviceString [128]uint16
	StateFlags   uint32
	DeviceID     [128]uint16
	DeviceKey    [128]uint16
}

type devMode struct {
	DeviceName         [32]uint16
	SpecVersion        uint16
	DriverVersion      uint16
	Size               uint16
	DriverExtra        uint16
	Fields             uint32
	PosX, PosY         int32
	DisplayOrientation uint32
	DisplayFixedOutput uint32
	Color              int16
	Duplex             int16
	YResolution        int16
	TTOption           int16
	Collate            int16
	FormName           [32]uint16
	LogPixels          uint16
	BitsPerPel         uint32
	PelsWidth          uint32
	PelsHeight         uint32
	DisplayFlags       uint32
	DisplayFrequency   uint32
	ICMMethod          uint32
	ICMIntent          uint32
	MediaType          uint32
	DitherType         uint32
	Reserved1          uint32
	Reserved2          uint32
	PanningWidth       uint32
	PanningHeight      uint32
}

const (
	dmPosition  = 0x20
	dmBits      = 0x40000
	dmPelsW     = 0x80000
	dmPelsH     = 0x100000
	dmFreq      = 0x400000
	cdsUpdate   = 0x1
	cdsNoReset  = 0x10000000
	enumCurrent = 0xFFFFFFFF
)

func u16s(a []uint16) string { return syscall.UTF16ToString(a) }

// ---- DXGI: どのGPU(adapter)の何番目の出力か ---------------------------------------

type dxgiOut struct{ adapter, output int }

func vt(obj uintptr, idx int, args ...uintptr) uintptr {
	tbl := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(tbl + uintptr(idx)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

func dxgiOutputs() map[string]dxgiOut {
	res := map[string]dxgiOut{}
	// IID_IDXGIFactory1 {770aae78-f26f-4dba-a829-253c83d1b387}
	iid := [16]byte{0x78, 0xae, 0x0a, 0x77, 0x6f, 0xf2, 0xba, 0x4d, 0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}
	var factory uintptr
	if r, _, _ := procCreateDXGIFactory1.Call(uintptr(unsafe.Pointer(&iid[0])), uintptr(unsafe.Pointer(&factory))); r != 0 || factory == 0 {
		return res
	}
	defer vt(factory, 2)
	for ai := 0; ; ai++ {
		var adapter uintptr
		if vt(factory, 12, uintptr(ai), uintptr(unsafe.Pointer(&adapter))) != 0 || adapter == 0 {
			break
		}
		for oi := 0; ; oi++ {
			var out uintptr
			if vt(adapter, 7, uintptr(oi), uintptr(unsafe.Pointer(&out))) != 0 || out == 0 {
				break
			}
			var desc [96]byte
			if vt(out, 7, uintptr(unsafe.Pointer(&desc[0]))) == 0 {
				name := syscall.UTF16ToString((*[32]uint16)(unsafe.Pointer(&desc[0]))[:])
				if _, dup := res[name]; !dup {
					res[name] = dxgiOut{ai, oi}
				}
			}
			vt(out, 2)
		}
		vt(adapter, 2)
	}
	return res
}

func listDisplays() []Display {
	var out []Display
	dx := dxgiOutputs()
	for i := uint32(0); ; i++ {
		var dd displayDevice
		dd.cb = uint32(unsafe.Sizeof(dd))
		r, _, _ := procEnumDisplayDevices.Call(0, uintptr(i), uintptr(unsafe.Pointer(&dd)), 0)
		if r == 0 {
			break
		}
		if dd.StateFlags&0x8 != 0 { // MIRRORING_DRIVER
			continue
		}
		name := u16s(dd.DeviceName[:])
		d := Display{ID: name, Attached: dd.StateFlags&0x1 != 0, Primary: dd.StateFlags&0x4 != 0, Index: -1}
		adapter := u16s(dd.DeviceString[:])
		var mon displayDevice
		mon.cb = uint32(unsafe.Sizeof(mon))
		mr, _, _ := procEnumDisplayDevices.Call(uintptr(unsafe.Pointer(&dd.DeviceName[0])), 0, uintptr(unsafe.Pointer(&mon)), 0)
		label := adapter
		if mr != 0 {
			if ms := u16s(mon.DeviceString[:]); ms != "" {
				label = ms
			}
		}
		d.Name = label
		low := strings.ToLower(adapter + " " + label)
		for _, k := range []string{"virtual", "indirect", "idd", "parsec", "spacedesk", "usb mobile monitor", "mtt"} {
			if strings.Contains(low, k) {
				d.Virtual = true
			}
		}
		var dm devMode
		dm.Size = uint16(unsafe.Sizeof(dm))
		if er, _, _ := procEnumDisplaySettings.Call(uintptr(unsafe.Pointer(&dd.DeviceName[0])), uintptr(enumCurrent), uintptr(unsafe.Pointer(&dm))); er != 0 {
			d.W, d.H, d.X, d.Y = int(dm.PelsWidth), int(dm.PelsHeight), int(dm.PosX), int(dm.PosY)
		}
		if o, ok := dx[name]; ok && d.Attached {
			d.Index = o.output
			d.Adapter = o.adapter
		}
		out = append(out, d)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func changeMode(id string, w, h, x, y int, flags uint32) error {
	var dm devMode
	dm.Size = uint16(unsafe.Sizeof(dm))
	name16 := utf16Ptr(id)
	procEnumDisplaySettings.Call(uintptr(unsafe.Pointer(name16)), uintptr(enumCurrent), uintptr(unsafe.Pointer(&dm)))
	dm.Size = uint16(unsafe.Sizeof(dm))
	dm.Fields = dmPosition | dmPelsW | dmPelsH
	dm.PelsWidth, dm.PelsHeight = uint32(w), uint32(h)
	dm.PosX, dm.PosY = int32(x), int32(y)
	if w > 0 && dm.BitsPerPel == 0 {
		dm.BitsPerPel = 32
		dm.Fields |= dmBits
	}
	r, _, _ := procChangeDisplaySetting.Call(uintptr(unsafe.Pointer(name16)), uintptr(unsafe.Pointer(&dm)), 0, uintptr(flags), 0)
	if int32(r) != 0 {
		return fmt.Errorf("ChangeDisplaySettingsEx が失敗しました(コード %d)。その解像度に対応していない可能性があります", int32(r))
	}
	return nil
}

func utf16Ptr(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

func commitDisplays() {
	procChangeDisplaySetting.Call(0, 0, 0, 0, 0)
}

func applyDisplay(id string, w, h, x, y int) error {
	if w < 320 || h < 240 {
		return fmt.Errorf("解像度が小さすぎます")
	}
	if err := changeMode(id, w, h, x, y, cdsUpdate|cdsNoReset); err != nil {
		return err
	}
	commitDisplays()
	return nil
}

func attachDisplay(id string, w, h, x, y int) error { return applyDisplay(id, w, h, x, y) }

func detachDisplay(id string) error {
	var dm devMode
	dm.Size = uint16(unsafe.Sizeof(dm))
	dm.Fields = dmPosition | dmPelsW | dmPelsH
	name16 := utf16Ptr(id)
	r, _, _ := procChangeDisplaySetting.Call(uintptr(unsafe.Pointer(name16)), uintptr(unsafe.Pointer(&dm)), 0, uintptr(cdsUpdate|cdsNoReset), 0)
	if int32(r) != 0 {
		return fmt.Errorf("外せませんでした(コード %d)", int32(r))
	}
	commitDisplays()
	return nil
}
