//go:build desktop

package main

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"github.com/jchv/go-webview2/pkg/edge"
	"github.com/jchv/go-webview2/webviewloader"
	"github.com/lxn/win"
	"golang.org/x/sys/windows"
)

const (
	trayMessage = win.WM_APP + 1
	saveMessage = win.WM_APP + 2
)

type trayState struct {
	Checking, CanRun, Running, ServiceChecking, ServiceFailed, CanToggle bool
	Verified                                                             int
}
type relayWindow struct {
	hwnd           win.HWND
	browser        *edge.Chromium
	tray           win.NOTIFYICONDATA
	registered     bool
	taskbarCreated uint32
	state          trayState
	saveText       string
	saveReport     bool
}

func wide(s string) *uint16 { return windows.StringToUTF16Ptr(s) }
func nativeAlert(message string) {
	win.MessageBox(0, wide(message), wide("ConfigRelay"), win.MB_ICONERROR)
}

func nativeWindow(address string) error {
	if v, err := webviewloader.GetInstalledVersion(); err != nil || v == "" {
		return errors.New("Install the Microsoft Edge WebView2 Runtime to open ConfigRelay.")
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	w := &relayWindow{browser: edge.NewChromium()}
	w.browser.DataPath = filepath.Join(dir, "ConfigRelay", "WebView2")
	w.browser.SetGlobalPermission(edge.CoreWebView2PermissionStateDeny)
	_, token, _ := strings.Cut(address, "#")
	w.browser.MessageCallback = func(msg string) { w.receive(token, msg) }
	w.taskbarCreated = win.RegisterWindowMessage(wide("TaskbarCreated"))
	icon := relayIcon()
	if icon == 0 {
		icon = win.LoadIcon(0, win.MAKEINTRESOURCE(win.IDI_APPLICATION))
	} else {
		defer win.DestroyIcon(icon)
	}
	class := win.WNDCLASSEX{LpfnWndProc: windows.NewCallback(w.proc), HInstance: win.GetModuleHandle(nil), HIcon: icon, HIconSm: icon,
		HCursor: win.LoadCursor(0, win.MAKEINTRESOURCE(win.IDC_ARROW)), LpszClassName: wide("ConfigRelayDesktop")}
	class.CbSize = uint32(unsafe.Sizeof(class))
	if win.RegisterClassEx(&class) == 0 {
		return errors.New("Could not register the ConfigRelay window.")
	}
	width, height := win.GetSystemMetrics(win.SM_CXSCREEN), win.GetSystemMetrics(win.SM_CYSCREEN)
	cw, ch := min(width, 1120), min(height-50, 800)
	w.hwnd = win.CreateWindowEx(0, class.LpszClassName, wide("ConfigRelay"), win.WS_OVERLAPPEDWINDOW, (width-cw)/2, (height-ch)/2, cw, ch, 0, 0, class.HInstance, nil)
	if w.hwnd == 0 || !w.browser.Embed(uintptr(w.hwnd)) {
		return errors.New("Could not initialize the WebView2 window.")
	}
	if settings, err := w.browser.GetSettings(); err == nil {
		settings.PutAreDevToolsEnabled(false)
		settings.PutAreDefaultContextMenusEnabled(false)
	}
	w.tray = win.NOTIFYICONDATA{HWnd: w.hwnd, UID: 1, UFlags: win.NIF_ICON | win.NIF_MESSAGE | win.NIF_TIP, UCallbackMessage: trayMessage, HIcon: icon}
	w.tray.CbSize = uint32(unsafe.Sizeof(w.tray))
	copy(w.tray.SzTip[:], windows.StringToUTF16("ConfigRelay"))
	w.registered = win.Shell_NotifyIcon(win.NIM_ADD, &w.tray)
	w.browser.Resize()
	w.browser.Navigate(address)
	w.show()
	var msg win.MSG
	for win.GetMessage(&msg, 0, 0, 0) > 0 {
		win.TranslateMessage(&msg)
		win.DispatchMessage(&msg)
	}
	return nil
}

// Draw the stacked layers mark at tray size without loading a file from disk.
func relayIcon() win.HICON {
	var pixels [32 * 32]uint32
	var mask [128]byte
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			d := max(x-16, 16-x)
			color := uint32(0xff087869)
			if d <= 10 {
				if y >= 6+d/2 && y <= 16-d/2 {
					color = 0xffffffff
				}
				if y+d/2 == 20 || y+d/2 == 21 || y+d/2 == 25 || y+d/2 == 26 {
					color = 0xff90eed5
				}
			}
			pixels[y*32+x] = color
		}
	}
	info := win.ICONINFO{FIcon: 1, HbmColor: win.CreateBitmap(32, 32, 1, 32, unsafe.Pointer(&pixels[0])), HbmMask: win.CreateBitmap(32, 32, 1, 1, unsafe.Pointer(&mask[0]))}
	defer win.DeleteObject(win.HGDIOBJ(info.HbmColor))
	defer win.DeleteObject(win.HGDIOBJ(info.HbmMask))
	return win.CreateIconIndirect(&info)
}

func (w *relayWindow) show() {
	win.ShowWindow(w.hwnd, win.SW_RESTORE)
	win.SetForegroundWindow(w.hwnd)
	w.browser.Focus()
}

func (w *relayWindow) proc(hwnd win.HWND, msg uint32, wp, lp uintptr) uintptr {
	switch msg {
	case win.WM_SIZE:
		w.browser.Resize()
	case win.WM_CLOSE:
		if w.registered {
			win.ShowWindow(hwnd, win.SW_HIDE)
			return 0
		}
	case win.WM_DESTROY:
		if w.registered {
			win.Shell_NotifyIcon(win.NIM_DELETE, &w.tray)
		}
		win.PostQuitMessage(0)
		return 0
	case trayMessage:
		switch lp {
		case win.WM_LBUTTONUP:
			w.show()
		case win.WM_RBUTTONUP:
			w.popup()
		}
		return 0
	case saveMessage:
		text := w.saveText
		w.saveText = ""
		if text != "" {
			w.save(text, w.saveReport)
		}
		return 0
	}
	if msg != 0 && msg == w.taskbarCreated && w.tray.HWnd != 0 {
		w.registered = win.Shell_NotifyIcon(win.NIM_ADD, &w.tray)
		if !w.registered {
			w.show()
		}
	}
	return win.DefWindowProc(hwnd, msg, wp, lp)
}

func (w *relayWindow) popup() {
	menu := win.CreatePopupMenu()
	defer win.DestroyMenu(menu)
	var commands []string
	add := func(label, action string, enabled bool) {
		item := win.MENUITEMINFO{FMask: win.MIIM_ID | win.MIIM_STRING | win.MIIM_STATE, WID: uint32(len(commands) + 1), DwTypeData: wide(label)}
		item.CbSize = uint32(unsafe.Sizeof(item))
		if !enabled {
			item.FState = win.MFS_DISABLED
		}
		win.InsertMenuItem(menu, uint32(len(commands)), true, &item)
		commands = append(commands, action)
	}
	s := w.state
	add(fmt.Sprintf("%d verified in window", s.Verified), "", false)
	if win.IsWindowVisible(w.hwnd) && !win.IsIconic(w.hwnd) {
		add("Hide ConfigRelay", "hide", true)
	} else {
		add("Show ConfigRelay", "show", true)
	}
	if s.Checking {
		add("Stop Check", "run", true)
	} else {
		add("Run Check", "run", s.CanRun)
	}
	add("Copy Verified Links", "copy", s.Verified > 0)
	if s.Running {
		if s.ServiceChecking {
			add("Refreshing subscription…", "", false)
		} else if s.ServiceFailed {
			add("Last refresh failed", "", false)
		}
		add("Stop Background Service", "service", s.CanToggle)
	} else {
		add("Start Saved Service", "service", s.CanToggle)
	}
	add("Copy Subscription URL", "subscription", s.Running)
	add("Software Updates…", "updates", true)
	add("Quit ConfigRelay", "quit", true)
	var pos win.POINT
	win.GetCursorPos(&pos)
	win.SetForegroundWindow(w.hwnd)
	id := win.TrackPopupMenu(menu, win.TPM_RETURNCMD|win.TPM_RIGHTBUTTON, pos.X, pos.Y, 0, w.hwnd, nil)
	win.PostMessage(w.hwnd, win.WM_NULL, 0, 0)
	if id == 0 || int(id) > len(commands) {
		return
	}
	action := commands[id-1]
	switch action {
	case "hide":
		win.ShowWindow(w.hwnd, win.SW_HIDE)
	case "show":
		w.show()
	case "quit":
		win.DestroyWindow(w.hwnd)
	default:
		if action == "updates" {
			w.show()
		}
		w.browser.Eval("window.relayTray?.(" + strconv.Quote(action) + ")")
	}
}

func (w *relayWindow) receive(token, msg string) {
	var m struct {
		Token, Name string
		Body        json.RawMessage
	}
	if token == "" || json.Unmarshal([]byte(msg), &m) != nil || subtle.ConstantTimeCompare([]byte(token), []byte(m.Token)) != 1 {
		return
	}
	switch m.Name {
	case "trayState":
		var state trayState
		if json.Unmarshal(m.Body, &state) == nil {
			w.state = state
		}
	case "downloadUpdate":
		win.ShellExecute(w.hwnd, wide("open"), wide(localUpdater().downloadURL()), nil, nil, win.SW_SHOWNORMAL)
	case "releases":
		win.ShellExecute(w.hwnd, wide("open"), wide(releases), nil, nil, win.SW_SHOWNORMAL)
	case "copyText", "saveLinks", "saveReport":
		var text string
		if json.Unmarshal(m.Body, &text) != nil || text == "" {
			return
		}
		if m.Name != "copyText" {
			w.saveReport = m.Name == "saveReport"
			// Open modal dialogs outside WebView2 callbacks.
			w.saveText = text
			win.PostMessage(w.hwnd, saveMessage, 0, 0)
		} else if !w.copy(text) {
			w.browser.Eval("toast('Clipboard unavailable.')")
		}
	}
}

func (w *relayWindow) copy(text string) bool {
	data, err := windows.UTF16FromString(text)
	if err != nil || !win.OpenClipboard(w.hwnd) {
		return false
	}
	defer win.CloseClipboard()
	mem := win.GlobalAlloc(win.GMEM_MOVEABLE, uintptr(len(data)*2))
	ptr := win.GlobalLock(mem)
	if ptr == nil {
		win.GlobalFree(mem)
		return false
	}
	copy(unsafe.Slice((*uint16)(ptr), len(data)), data)
	win.GlobalUnlock(mem)
	if !win.EmptyClipboard() || win.SetClipboardData(win.CF_UNICODETEXT, win.HANDLE(mem)) == 0 {
		win.GlobalFree(mem)
		return false
	}
	return true
}

func (w *relayWindow) save(text string, report bool) {
	name, ext := "verified.txt", "txt"
	if report {
		name, ext = "diagnostics.json", "json"
	}
	path := make([]uint16, 32768)
	copy(path, windows.StringToUTF16(name))
	dialog := win.OPENFILENAME{HwndOwner: w.hwnd, LpstrFile: &path[0], NMaxFile: uint32(len(path)), LpstrDefExt: wide(ext), Flags: win.OFN_OVERWRITEPROMPT | win.OFN_NOCHANGEDIR | win.OFN_PATHMUSTEXIST}
	dialog.LStructSize = uint32(unsafe.Sizeof(dialog))
	if win.GetSaveFileName(&dialog) && writeAtomic(windows.UTF16ToString(path), []byte(text)) != nil {
		nativeAlert("Could not save the file.")
	}
}
