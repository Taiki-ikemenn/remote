//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"
)

var (
	user32            = syscall.NewLazyDLL("user32.dll")
	kernel32          = syscall.NewLazyDLL("kernel32.dll")
	procMessageBoxW   = user32.NewProc("MessageBoxW")
	procSetDPIAware   = user32.NewProc("SetProcessDPIAware")
	procShowWindow    = user32.NewProc("ShowWindow")
	procGetConsoleWnd = kernel32.NewProc("GetConsoleWindow")
	procSetConsoleCP  = kernel32.NewProc("SetConsoleOutputCP")
	procSetConsoleTit = kernel32.NewProc("SetConsoleTitleW")
	procExecState     = kernel32.NewProc("SetThreadExecutionState")
)

func wstr(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func platformInit(minimized bool) {
	_, _, _ = procSetDPIAware.Call()
	_, _, _ = procSetConsoleCP.Call(65001)
	_, _, _ = procSetConsoleTit.Call(uintptr(unsafe.Pointer(wstr("iPad Remote ホスト"))))
	if minimized {
		if h, _, _ := procGetConsoleWnd.Call(); h != 0 {
			_, _, _ = procShowWindow.Call(h, 6) // SW_MINIMIZE
		}
	}
}

func platformShutdown() {
	restoreHostMute()
	keepAwake(false)
}

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

func openBrowser(url string) {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	hideWindow(cmd)
	_ = cmd.Start()
}

func askApprove(name string) bool {
	msg := fmt.Sprintf("「%s」からの接続を許可しますか？\n\n心当たりがない場合は「いいえ」を押してください。", name)
	// MB_YESNO(4) | MB_ICONQUESTION(0x20) | MB_DEFBUTTON2(0x100) | MB_SETFOREGROUND(0x10000) | MB_TOPMOST(0x40000)
	r, _, _ := procMessageBoxW.Call(0, uintptr(unsafe.Pointer(wstr(msg))), uintptr(unsafe.Pointer(wstr("iPad Remote - 接続の許可"))), 0x4|0x20|0x100|0x10000|0x40000)
	return r == 6 // IDYES
}

func keepAwake(on bool) {
	const esContinuous = 0x80000000
	const esSystem = 0x00000001
	const esDisplay = 0x00000002
	if on {
		_, _, _ = procExecState.Call(uintptr(esContinuous | esSystem | esDisplay))
	} else {
		_, _, _ = procExecState.Call(uintptr(esContinuous))
	}
}

func runHidden(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// ノートPCのフタを閉じても何もしない(電源接続時)設定 / 元に戻す
func applyClamshell(on bool) error {
	const subButtons = "4f971e89-eebd-4455-a8de-9e59040e7347"
	const lidAction = "5ca83367-6e45-459f-a27b-476b1d01c936"
	val := "1" // スリープ
	standby := "30"
	if on {
		val = "0" // 何もしない
		standby = "0"
	}
	steps := [][]string{
		{"/setacvalueindex", "SCHEME_CURRENT", subButtons, lidAction, val},
		{"/setdcvalueindex", "SCHEME_CURRENT", subButtons, lidAction, val},
		{"/change", "standby-timeout-ac", standby},
		{"/setactive", "SCHEME_CURRENT"},
	}
	for _, s := range steps {
		if out, err := runHidden("powercfg", s...); err != nil {
			return fmt.Errorf("powercfg %s: %v %s", s[0], err, strings.TrimSpace(out))
		}
	}
	return nil
}

const runKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`

func setAutostart(on bool) error {
	if on {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		_, err = runHidden("reg", "add", runKey, "/v", "iPadRemote", "/t", "REG_SZ", "/d", `"`+exe+`" -minimized -noopen`, "/f")
		return err
	}
	_, _ = runHidden("reg", "delete", runKey, "/v", "iPadRemote", "/f")
	return nil
}

func autostartEnabled() bool {
	_, err := runHidden("reg", "query", runKey, "/v", "iPadRemote")
	return err == nil
}
