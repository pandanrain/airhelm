//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmApp        = 0x8000
	wmTrayIcon   = wmApp + 1
	wmDestroy    = 0x0002
	wmCommand    = 0x0111
	wmRButtonUp  = 0x0205
	wmLButtonUp  = 0x0202
	wmLButtonDbl = 0x0203
	nimAdd       = 0x00000000
	nimDelete    = 0x00000002
	nifMessage   = 0x00000001
	nifIcon      = 0x00000002
	nifTip       = 0x00000004
	mfString     = 0x00000000
	mfSeparator  = 0x00000800
	tpmRightBtn  = 0x0002
	idiApp       = 32512
	mbOK         = 0x00000000
	mbIconInfo   = 0x00000040
	cmdOpenWeb   = 1001
	cmdStart     = 1002
	cmdRestart   = 1003
	cmdStop      = 1004
	cmdDoctor    = 1005
	cmdOpenDir   = 1006
	cmdQuitKeep  = 1007
	cmdStopQuit  = 1008
)

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	shell32              = windows.NewLazySystemDLL("shell32.dll")
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procRegisterClassExW = user32.NewProc("RegisterClassExW")
	procCreateWindowExW  = user32.NewProc("CreateWindowExW")
	procDefWindowProcW   = user32.NewProc("DefWindowProcW")
	procGetMessageW      = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessageW = user32.NewProc("DispatchMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procLoadIconW        = user32.NewProc("LoadIconW")
	procCreatePopupMenu  = user32.NewProc("CreatePopupMenu")
	procAppendMenuW      = user32.NewProc("AppendMenuW")
	procDestroyMenu      = user32.NewProc("DestroyMenu")
	procTrackPopupMenu   = user32.NewProc("TrackPopupMenu")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
	procSetForegroundWnd = user32.NewProc("SetForegroundWindow")
	procMessageBoxW      = user32.NewProc("MessageBoxW")
	procShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")
	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type point struct {
	x, y int32
}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
}

type upState struct {
	PID    int    `json:"pid"`
	WebURL string `json:"webUrl"`
}

var (
	mainHwnd uintptr
	nid      notifyIconDataW
)

func defaultWebURL() string {
	return "http" + "://127.0.0.1:6790"
}

func airhelmRootDir() string {
	if v := strings.TrimSpace(os.Getenv("AIRHELM_DIR")); v != "" {
		return v
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".airhelm")
}

func resolveWebURL() string {
	p := filepath.Join(airhelmRootDir(), "run", "up-state.json")
	if raw, err := os.ReadFile(p); err == nil {
		var st upState
		if json.Unmarshal(raw, &st) == nil && strings.TrimSpace(st.WebURL) != "" {
			return strings.TrimSpace(st.WebURL)
		}
	}
	return defaultWebURL()
}

func airhelmCoreBinary() string {
	exe, err := os.Executable()
	if err == nil {
		sibling := filepath.Join(filepath.Dir(exe), "airhelm.exe")
		if _, statErr := os.Stat(sibling); statErr == nil {
			return sibling
		}
	}
	if p, err := exec.LookPath("airhelm.exe"); err == nil {
		return p
	}
	return "airhelm.exe"
}

func runAirhelmHidden(args ...string) (string, error) {
	cmd := exec.Command(airhelmCoreBinary(), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func isDaemonHealthy(baseURL string) bool {
	c := &http.Client{Timeout: 1200 * time.Millisecond}
	resp, err := c.Get(strings.TrimRight(baseURL, "/") + "/healthz")
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func openBrowser(target string) {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Start()
}

func showMessage(title, body string) {
	if len(body) > 2000 {
		body = body[:2000] + "\n..."
	}
	tPtr, _ := windows.UTF16PtrFromString(title)
	bPtr, _ := windows.UTF16PtrFromString(body)
	_, _, _ = procMessageBoxW.Call(0, uintptr(unsafe.Pointer(bPtr)), uintptr(unsafe.Pointer(tPtr)), mbOK|mbIconInfo)
}

func ensureRunningAndOpen() {
	url := resolveWebURL()
	if !isDaemonHealthy(url) {
		if out, err := runAirhelmHidden("up", "-d", "--no-pair"); err != nil {
			showMessage("Airhelm 启动失败", fmt.Sprintf("%v\n%s", err, out))
			return
		}
		url = resolveWebURL()
	}
	openBrowser(url)
}

func showTrayMenu(hwnd uintptr) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)

	appendItem := func(id uintptr, label string) {
		ptr, _ := windows.UTF16PtrFromString(label)
		_, _, _ = procAppendMenuW.Call(menu, mfString, id, uintptr(unsafe.Pointer(ptr)))
	}
	appendSep := func() {
		_, _, _ = procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	}

	appendItem(cmdOpenWeb, "打开 Web 控制台")
	appendSep()
	appendItem(cmdStart, "启动守护服务")
	appendItem(cmdRestart, "重启守护服务")
	appendItem(cmdStop, "停止守护服务")
	appendSep()
	appendItem(cmdDoctor, "环境体检 (Doctor)")
	appendItem(cmdOpenDir, "打开数据与日志目录")
	appendSep()
	appendItem(cmdQuitKeep, "退出托盘（保持后台运行）")
	appendItem(cmdStopQuit, "停止服务并退出")

	var pt point
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWnd.Call(hwnd)
	_, _, _ = procTrackPopupMenu.Call(menu, tpmRightBtn, uintptr(pt.x), uintptr(pt.y), 0, hwnd, 0)
}

func handleMenuCommand(id uintptr) {
	switch id {
	case cmdOpenWeb:
		go ensureRunningAndOpen()
	case cmdStart:
		go func() {
			if out, err := runAirhelmHidden("up", "-d", "--no-pair"); err != nil {
				showMessage("Airhelm 启动失败", fmt.Sprintf("%v\n%s", err, out))
			}
		}()
	case cmdRestart:
		go func() {
			if out, err := runAirhelmHidden("restart"); err != nil {
				showMessage("Airhelm 重启失败", fmt.Sprintf("%v\n%s", err, out))
			}
		}()
	case cmdStop:
		go func() {
			if out, err := runAirhelmHidden("down"); err != nil {
				showMessage("Airhelm 停止失败", fmt.Sprintf("%v\n%s", err, out))
			}
		}()
	case cmdDoctor:
		go func() {
			out, _ := runAirhelmHidden("doctor")
			if out == "" {
				out = "未返回体检信息。"
			}
			showMessage("Airhelm 环境体检 (Doctor)", out)
		}()
	case cmdOpenDir:
		dir := airhelmRootDir()
		_ = os.MkdirAll(dir, 0755)
		cmd := exec.Command("explorer", dir)
		_ = cmd.Start()
	case cmdQuitKeep:
		_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
		_, _, _ = procPostQuitMessage.Call(0)
	case cmdStopQuit:
		_, _ = runAirhelmHidden("down")
		_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
		_, _, _ = procPostQuitMessage.Call(0)
	}
}

func wndProc(hwnd uintptr, umsg uint32, wParam, lParam uintptr) uintptr {
	switch umsg {
	case wmTrayIcon:
		switch lParam {
		case wmRButtonUp:
			showTrayMenu(hwnd)
		case wmLButtonDbl, wmLButtonUp:
			go ensureRunningAndOpen()
		}
		return 0
	case wmCommand:
		handleMenuCommand(wParam & 0xFFFF)
		return 0
	case wmDestroy:
		_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(umsg), wParam, lParam)
	return ret
}

func main() {
	runtime.LockOSThread()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := windows.UTF16PtrFromString("AirhelmDesktopTrayClass")
	wndName, _ := windows.UTF16PtrFromString("Airhelm Desktop")
	hIcon, _, _ := procLoadIconW.Call(0, idiApp)

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(wndProc),
		hInstance:     hInst,
		hIcon:         hIcon,
		lpszClassName: className,
	}
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	mainHwnd, _, _ = procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(wndName)),
		0, 0, 0, 0, 0,
		0, 0, hInst, 0,
	)

	nid = notifyIconDataW{
		cbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
		hWnd:             mainHwnd,
		uID:              1,
		uFlags:           nifMessage | nifIcon | nifTip,
		uCallbackMessage: wmTrayIcon,
		hIcon:            hIcon,
	}
	tip, _ := windows.UTF16FromString("Airhelm Desktop — 点击打开控制台")
	copy(nid.szTip[:], tip)
	_, _, _ = procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))

	go ensureRunningAndOpen()

	var m msg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}
