//go:build windows

// Package winapi is a thin, dependency-free binding to the few Win32 calls
// the autocorrector needs. System DLLs are loaded from System32 only.
package winapi

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// SystemDLL lazily loads a DLL by absolute System32 path, so a library
// planted next to the executable or in the working directory is never used.
func SystemDLL(name string) *syscall.LazyDLL {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return syscall.NewLazyDLL(filepath.Join(root, "System32", name))
}

var (
	user32   = SystemDLL("user32.dll")
	kernel32 = SystemDLL("kernel32.dll")
	shell32  = SystemDLL("shell32.dll")
	gdi32    = SystemDLL("gdi32.dll")

	pSetWindowsHookEx       = user32.NewProc("SetWindowsHookExW")
	pUnhookWindowsHookEx    = user32.NewProc("UnhookWindowsHookEx")
	pCallNextHookEx         = user32.NewProc("CallNextHookEx")
	pGetMessage             = user32.NewProc("GetMessageW")
	pTranslateMessage       = user32.NewProc("TranslateMessage")
	pDispatchMessage        = user32.NewProc("DispatchMessageW")
	pPostQuitMessage        = user32.NewProc("PostQuitMessage")
	pGetForegroundWindow    = user32.NewProc("GetForegroundWindow")
	pGetWindowThreadProcess = user32.NewProc("GetWindowThreadProcessId")
	pGetKeyboardLayout      = user32.NewProc("GetKeyboardLayout")
	pToUnicodeEx            = user32.NewProc("ToUnicodeEx")
	pGetAsyncKeyState       = user32.NewProc("GetAsyncKeyState")
	pGetKeyState            = user32.NewProc("GetKeyState")
	pSendInput              = user32.NewProc("SendInput")
	pGetClassName           = user32.NewProc("GetClassNameW")
	pGetWindowText          = user32.NewProc("GetWindowTextW")
	pGetGUIThreadInfo       = user32.NewProc("GetGUIThreadInfo")
	pGetWindowLongPtr       = user32.NewProc("GetWindowLongPtrW")
	pRegisterClassEx        = user32.NewProc("RegisterClassExW")
	pCreateWindowEx         = user32.NewProc("CreateWindowExW")
	pDefWindowProc          = user32.NewProc("DefWindowProcW")
	pDestroyWindow          = user32.NewProc("DestroyWindow")
	pPostMessage            = user32.NewProc("PostMessageW")
	pFindWindow             = user32.NewProc("FindWindowW")
	pRegisterHotKey         = user32.NewProc("RegisterHotKey")
	pUnregisterHotKey       = user32.NewProc("UnregisterHotKey")
	pRegisterWindowMessage  = user32.NewProc("RegisterWindowMessageW")
	pCreatePopupMenu        = user32.NewProc("CreatePopupMenu")
	pAppendMenu             = user32.NewProc("AppendMenuW")
	pTrackPopupMenu         = user32.NewProc("TrackPopupMenu")
	pDestroyMenu            = user32.NewProc("DestroyMenu")
	pGetCursorPos           = user32.NewProc("GetCursorPos")
	pSetForegroundWindow    = user32.NewProc("SetForegroundWindow")
	pCreateIconIndirect     = user32.NewProc("CreateIconIndirect")
	pDestroyIcon            = user32.NewProc("DestroyIcon")
	pShellNotifyIcon        = shell32.NewProc("Shell_NotifyIconW")
	pShellExecute           = shell32.NewProc("ShellExecuteW")
	pCreateBitmap           = gdi32.NewProc("CreateBitmap")
	pDeleteObject           = gdi32.NewProc("DeleteObject")
	pGetModuleHandle        = kernel32.NewProc("GetModuleHandleW")
	pAttachConsole          = kernel32.NewProc("AttachConsole")
	pOpenProcess            = kernel32.NewProc("OpenProcess")
	pCreateMutex            = kernel32.NewProc("CreateMutexW")

	pQueryFullProcessImageName = kernel32.NewProc("QueryFullProcessImageNameW")
)

// Hook types, messages and flags.
const (
	WHKeyboardLL = 13
	WHMouseLL    = 14

	WMKeyDown       = 0x0100
	WMKeyUp         = 0x0101
	WMSysKeyDown    = 0x0104
	WMSysKeyUp      = 0x0105
	WMLButtonDown   = 0x0201
	WMRButtonDown   = 0x0204
	WMMButtonDown   = 0x0207
	WMXButtonDown   = 0x020B
	WMClose         = 0x0010
	WMDestroy       = 0x0002
	WMCommand       = 0x0111
	WMHotKey        = 0x0312
	WMContextMenu   = 0x007B
	WMRButtonUp     = 0x0205
	WMLButtonUp     = 0x0202
	WMLButtonDblClk = 0x0203
	WMApp           = 0x8000

	LLKHFInjected = 0x10

	InputKeyboard    = 1
	KeyEventKeyUp    = 0x0002
	KeyEventUnicode  = 0x0004
	KeyEventScanCode = 0x0008

	// Magic marks the key events this program injects so the hook ignores them.
	Magic = 0x41435345 // "ACSE"

	esPassword = 0x20
)

// Virtual keys used by the program.
const (
	VKBack    = 0x08
	VKTab     = 0x09
	VKReturn  = 0x0D
	VKShift   = 0x10
	VKControl = 0x11
	VKMenu    = 0x12
	VKCapital = 0x14
	VKEscape  = 0x1B
	VKSpace   = 0x20
	VKLWin    = 0x5B
	VKRWin    = 0x5C
	VKNumLock = 0x90
	VKLShift  = 0xA0
	VKRShift  = 0xA1
	VKLCtrl   = 0xA2
	VKRCtrl   = 0xA3
	VKLMenu   = 0xA4
	VKRMenu   = 0xA5
	VKPacket  = 0xE7
	VKF9      = 0x78
)

// KbdLLHook is KBDLLHOOKSTRUCT.
type KbdLLHook struct {
	VkCode    uint32
	ScanCode  uint32
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

// Point is POINT.
type Point struct{ X, Y int32 }

// Msg is MSG.
type Msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      Point
}

// KeybdInput is KEYBDINPUT.
type KeybdInput struct {
	Vk        uint16
	Scan      uint16
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

// Input is INPUT holding a KEYBDINPUT (padded to the size of MOUSEINPUT).
type Input struct {
	Type uint32
	Ki   KeybdInput
	_    [8]byte
}

// inputSize is sizeof(INPUT): 40 on 64-bit Windows, 28 on 32-bit.
const inputSize = unsafe.Sizeof(Input{})

func init() {
	want := uintptr(28)
	if unsafe.Sizeof(uintptr(0)) == 8 {
		want = 40
	}
	if inputSize != want {
		panic("winapi: INPUT layout mismatch")
	}
}

// GUIThreadInfo is GUITHREADINFO.
type GUIThreadInfo struct {
	Size        uint32
	Flags       uint32
	Active      uintptr
	Focus       uintptr
	Capture     uintptr
	MenuOwner   uintptr
	MoveSize    uintptr
	Caret       uintptr
	CaretLeft   int32
	CaretTop    int32
	CaretRight  int32
	CaretBottom int32
}

// WndClassEx is WNDCLASSEXW.
type WndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

// NotifyIconData is NOTIFYICONDATAW (Vista+ layout).
type NotifyIconData struct {
	Size            uint32
	Wnd             uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GUID            [16]byte
	BalloonIcon     uintptr
}

// IconInfo is ICONINFO.
type IconInfo struct {
	Icon     uint32
	XHotspot uint32
	YHotspot uint32
	Mask     uintptr
	Color    uintptr
}

// Tray notification constants.
const (
	NIMAdd     = 0
	NIMModify  = 1
	NIMDelete  = 2
	NIFMessage = 0x1
	NIFIcon    = 0x2
	NIFTip     = 0x4

	MFString    = 0x0
	MFSeparator = 0x800
	MFChecked   = 0x8

	TPMRightButton = 0x2
	TPMReturnCmd   = 0x100

	ModAlt      = 0x1
	ModControl  = 0x2
	ModNoRepeat = 0x4000

	swShowNormal = 1
	attachParent = ^uint32(0) // ATTACH_PARENT_PROCESS
)

// HookProc is the callback type for SetWindowsHookEx.
type HookProc func(code int32, wParam, lParam uintptr) uintptr

// ModuleHandle returns the HINSTANCE of the running executable.
func ModuleHandle() uintptr {
	h, _, _ := pGetModuleHandle.Call(0)
	return h
}

// SetHook installs a low-level hook and returns its handle (0 on failure).
func SetHook(kind int, proc uintptr) uintptr {
	h, _, _ := pSetWindowsHookEx.Call(uintptr(kind), proc, ModuleHandle(), 0)
	return h
}

func Unhook(h uintptr) { pUnhookWindowsHookEx.Call(h) }

func CallNextHook(code int32, wParam, lParam uintptr) uintptr {
	r, _, _ := pCallNextHookEx.Call(0, uintptr(code), wParam, lParam)
	return r
}

// GetMessage returns false when the message loop must end.
func GetMessage(m *Msg) bool {
	r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(m)), 0, 0, 0)
	return int32(r) > 0
}

func TranslateMessage(m *Msg) { pTranslateMessage.Call(uintptr(unsafe.Pointer(m))) }
func DispatchMessage(m *Msg)  { pDispatchMessage.Call(uintptr(unsafe.Pointer(m))) }
func PostQuit()               { pPostQuitMessage.Call(0) }

func ForegroundWindow() uintptr {
	h, _, _ := pGetForegroundWindow.Call()
	return h
}

// WindowThreadProcess returns the thread and process IDs owning hwnd.
func WindowThreadProcess(hwnd uintptr) (tid, pid uint32) {
	t, _, _ := pGetWindowThreadProcess.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return uint32(t), pid
}

func KeyboardLayout(tid uint32) uintptr {
	h, _, _ := pGetKeyboardLayout.Call(uintptr(tid))
	return h
}

// ToUnicode translates a key press without touching the keyboard state
// (flag 4, Windows 10 1607+), so dead keys still compose in the application.
// n < 0 means the key is a dead key.
func ToUnicode(vk, scan uint32, state *[256]byte, layout uintptr) (out []uint16, n int) {
	var buf [8]uint16
	r, _, _ := pToUnicodeEx.Call(uintptr(vk), uintptr(scan), uintptr(unsafe.Pointer(&state[0])),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 4, layout)
	n = int(int32(r))
	if n > 0 {
		out = append(out, buf[:min(n, len(buf))]...)
	} else if n < 0 {
		out = append(out, buf[0])
	}
	return out, n
}

// KeyDown reports whether the key is physically down right now.
func KeyDown(vk int) bool {
	r, _, _ := pGetAsyncKeyState.Call(uintptr(vk))
	return uint16(r)&0x8000 != 0
}

// KeyToggled reports the toggle state (Caps Lock, Num Lock).
func KeyToggled(vk int) bool {
	r, _, _ := pGetKeyState.Call(uintptr(vk))
	return uint16(r)&1 != 0
}

// SendInput injects the events as one uninterrupted batch.
func SendInput(in []Input) int {
	if len(in) == 0 {
		return 0
	}
	r, _, _ := pSendInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), inputSize)
	return int(r)
}

// KeyEvent builds a virtual-key press or release tagged with Magic.
func KeyEvent(vk uint16, scan uint16, up bool) Input {
	f := uint32(0)
	if up {
		f = KeyEventKeyUp
	}
	return Input{Type: InputKeyboard, Ki: KeybdInput{Vk: vk, Scan: scan, Flags: f, ExtraInfo: Magic}}
}

// UnicodeEvent builds a press or release that types one UTF-16 unit.
func UnicodeEvent(unit uint16, up bool) Input {
	f := uint32(KeyEventUnicode)
	if up {
		f |= KeyEventKeyUp
	}
	return Input{Type: InputKeyboard, Ki: KeybdInput{Scan: unit, Flags: f, ExtraInfo: Magic}}
}

func ClassName(hwnd uintptr) string {
	var buf [256]uint16
	n, _, _ := pGetClassName.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf[:n])
}

// WindowText returns the title of a top-level window.
func WindowText(hwnd uintptr) string {
	var buf [512]uint16
	n, _, _ := pGetWindowText.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf[:n])
}

// FocusedControl returns the control with keyboard focus in hwnd's thread.
func FocusedControl(tid uint32) uintptr {
	gi := GUIThreadInfo{}
	gi.Size = uint32(unsafe.Sizeof(gi))
	if r, _, _ := pGetGUIThreadInfo.Call(uintptr(tid), uintptr(unsafe.Pointer(&gi))); r == 0 {
		return 0
	}
	return gi.Focus
}

// IsPasswordEdit reports whether hwnd is a classic Edit control with ES_PASSWORD.
func IsPasswordEdit(hwnd uintptr) bool {
	if hwnd == 0 || ClassName(hwnd) != "Edit" {
		return false
	}
	const gwlStyle = ^uintptr(15) // GWL_STYLE = -16
	style, _, _ := pGetWindowLongPtr.Call(hwnd, gwlStyle)
	return style&esPassword != 0
}

// ProcessName returns the lowercase executable name owning pid ("" if unknown).
func ProcessName(pid uint32) string {
	const processQueryLimitedInformation = 0x1000
	h, _, _ := pOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if h == 0 {
		return ""
	}
	defer syscall.CloseHandle(syscall.Handle(h))
	var buf [520]uint16
	n := uint32(len(buf))
	if r, _, _ := pQueryFullProcessImageName.Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); r == 0 {
		return ""
	}
	return strings.ToLower(filepath.Base(syscall.UTF16ToString(buf[:n])))
}

// CreateMutex creates a named mutex. alreadyExists is true when another
// process holds it: the way the program keeps a single instance per user.
func CreateMutex(name string) (alreadyExists bool, err error) {
	n, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return false, err
	}
	h, _, e := pCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(n)))
	if h == 0 {
		return false, e
	}
	const errorAlreadyExists = syscall.Errno(183)
	return e == errorAlreadyExists, nil // the handle stays open for the process lifetime
}

// Window helpers.

func RegisterClass(wc *WndClassEx) bool {
	wc.Size = uint32(unsafe.Sizeof(*wc))
	r, _, _ := pRegisterClassEx.Call(uintptr(unsafe.Pointer(wc)))
	return r != 0
}

// CreateHiddenWindow creates a never-shown top-level window of the class.
func CreateHiddenWindow(class string) uintptr {
	c, _ := syscall.UTF16PtrFromString(class)
	h, _, _ := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(c)),
		0, 0, 0, 0, 0, 0, 0, ModuleHandle(), 0)
	return h
}

func DefWindowProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	r, _, _ := pDefWindowProc.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

func DestroyWindow(hwnd uintptr) { pDestroyWindow.Call(hwnd) }
func PostMessage(hwnd uintptr, msg uint32, wp, lp uintptr) {
	pPostMessage.Call(hwnd, uintptr(msg), wp, lp)
}

// FindWindow looks up a top-level window by class name.
func FindWindow(class string) uintptr {
	c, _ := syscall.UTF16PtrFromString(class)
	h, _, _ := pFindWindow.Call(uintptr(unsafe.Pointer(c)), 0)
	return h
}

func RegisterHotKey(hwnd uintptr, id int, mods, vk uint32) bool {
	r, _, _ := pRegisterHotKey.Call(hwnd, uintptr(id), uintptr(mods), uintptr(vk))
	return r != 0
}

func UnregisterHotKey(hwnd uintptr, id int) { pUnregisterHotKey.Call(hwnd, uintptr(id)) }

func RegisterWindowMessage(name string) uint32 {
	n, _ := syscall.UTF16PtrFromString(name)
	r, _, _ := pRegisterWindowMessage.Call(uintptr(unsafe.Pointer(n)))
	return uint32(r)
}

// Menu helpers.

func CreatePopupMenu() uintptr {
	h, _, _ := pCreatePopupMenu.Call()
	return h
}

func AppendMenu(menu uintptr, flags uint32, id uintptr, text string) {
	t, _ := syscall.UTF16PtrFromString(text)
	pAppendMenu.Call(menu, uintptr(flags), id, uintptr(unsafe.Pointer(t)))
}

// TrackMenu shows the menu at the cursor and returns the chosen command (0 = none).
func TrackMenu(menu, hwnd uintptr) uintptr {
	var pt Point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pSetForegroundWindow.Call(hwnd) // required so the menu closes on outside click
	cmd, _, _ := pTrackPopupMenu.Call(menu, TPMRightButton|TPMReturnCmd, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	PostMessage(hwnd, 0, 0, 0) // WM_NULL, per the TrackPopupMenu docs
	return cmd
}

func DestroyMenu(menu uintptr) { pDestroyMenu.Call(menu) }

// Tray.

func TrayNotify(msg uint32, d *NotifyIconData) bool {
	d.Size = uint32(unsafe.Sizeof(*d))
	r, _, _ := pShellNotifyIcon.Call(uintptr(msg), uintptr(unsafe.Pointer(d)))
	return r != 0
}

// CreateIcon builds a 16x16 icon from top-down BGRA pixels.
func CreateIcon(bgra []byte, w, h int) uintptr {
	color, _, _ := pCreateBitmap.Call(uintptr(w), uintptr(h), 1, 32, uintptr(unsafe.Pointer(&bgra[0])))
	mask := make([]byte, (w+15)/16*2*h)
	m, _, _ := pCreateBitmap.Call(uintptr(w), uintptr(h), 1, 1, uintptr(unsafe.Pointer(&mask[0])))
	ii := IconInfo{Icon: 1, Mask: m, Color: color}
	ic, _, _ := pCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	pDeleteObject.Call(color)
	pDeleteObject.Call(m)
	return ic
}

func DestroyIcon(h uintptr) { pDestroyIcon.Call(h) }

// OpenPath opens a file or folder with its default handler.
func OpenPath(path string) {
	verb, _ := syscall.UTF16PtrFromString("open")
	p, _ := syscall.UTF16PtrFromString(path)
	pShellExecute.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(p)), 0, 0, swShowNormal)
}

// AttachParentConsole lets a GUI-subsystem exe print to the terminal that
// launched it. It reports whether a console was attached.
func AttachParentConsole() bool {
	r, _, _ := pAttachConsole.Call(uintptr(attachParent))
	return r != 0
}
