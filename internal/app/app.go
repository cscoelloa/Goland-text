//go:build windows

// Package app wires the Windows keyboard hook to the correction engine.
//
// Everything runs on one OS thread (the one that pumps messages), so no
// locking is needed. The program opens no sockets and writes no keystrokes
// anywhere: only the token being typed lives in memory.
package app

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"autocorrector-es/internal/autostart"
	"autocorrector-es/internal/config"
	"autocorrector-es/internal/dict"
	"autocorrector-es/internal/engine"
	"autocorrector-es/internal/uia"
	"autocorrector-es/internal/winapi"
)

// ClassName is the window class of the hidden main window; -stop finds it.
const ClassName = "AutocorrectorES.Main"

const (
	wmTray   = winapi.WMApp + 1
	hotkeyID = 1

	idToggle    = 1
	idAutostart = 2
	idFolder    = 3
	idQuit      = 4

	trayID = 1
)

var terminalClasses = map[string]bool{
	"ConsoleWindowClass":            true,
	"CASCADIA_HOSTING_WINDOW_CLASS": true,
	"mintty":                        true,
	"VirtualConsoleClass":           true,
	"org.wezfurlong.wezterm":        true,
	"Alacritty":                     true,
}

var terminalProcs = map[string]bool{
	"windowsterminal.exe": true, "conhost.exe": true, "cmd.exe": true,
	"powershell.exe": true, "pwsh.exe": true, "wezterm-gui.exe": true,
	"alacritty.exe": true, "mintty.exe": true,
}

// window caches what we know about the foreground window.
type window struct {
	tid      uint32
	terminal bool
	excluded bool
}

// App is the running autocorrector.
type App struct {
	cfg *config.Config
	eng *engine.Engine
	dir string
	exe string

	enabled bool
	hwnd    uintptr
	kbHook  uintptr
	msHook  uintptr

	iconOn, iconOff uintptr
	taskbarCreated  uint32

	fg        uintptr
	fgInfo    window
	swallowUp [256]bool
	dead      rune // pending dead key (´ ¨ ` ^ ~), composed by us
	state     [256]byte

	// Password-field detection through UI Automation (see passwordBlocked).
	pw      *uia.Watcher
	pwReq   uint64    // sequence number of the last request
	pwAt    time.Time // when it was made
	pwStale bool      // focus may have moved: ask again on the next character
}

// pwRefresh is how often, while typing, the focused control is re-checked.
const pwRefresh = 1500 * time.Millisecond

// Run installs the hooks and blocks in the message loop until Quit.
func Run(d *dict.Dict, cfg *config.Config, ign *config.Ignored, dir string) error {
	runtime.LockOSThread() // hooks and window must live on this thread

	exe, _ := os.Executable()
	eng := engine.New(d, ign)
	eng.Capitalize = cfg.CapitalizeSentences
	a := &App{cfg: cfg, eng: eng, dir: dir, exe: exe, enabled: true,
		pw: uia.NewWatcher(), pwStale: true}

	cls, _ := syscall.UTF16PtrFromString(ClassName)
	wc := winapi.WndClassEx{
		WndProc:   syscall.NewCallback(a.wndProc),
		Instance:  winapi.ModuleHandle(),
		ClassName: cls,
	}
	if !winapi.RegisterClass(&wc) {
		return errors.New("no se pudo registrar la ventana")
	}
	if a.hwnd = winapi.CreateHiddenWindow(ClassName); a.hwnd == 0 {
		return errors.New("no se pudo crear la ventana")
	}
	a.taskbarCreated = winapi.RegisterWindowMessage("TaskbarCreated")
	a.iconOn, a.iconOff = makeIcon(true), makeIcon(false)
	a.updateTray(winapi.NIMAdd)
	winapi.RegisterHotKey(a.hwnd, hotkeyID, winapi.ModControl|winapi.ModAlt|winapi.ModNoRepeat, winapi.VKF9)

	if a.kbHook = winapi.SetHook(winapi.WHKeyboardLL, syscall.NewCallback(a.keyProc)); a.kbHook == 0 {
		return errors.New("no se pudo instalar el hook de teclado")
	}
	a.msHook = winapi.SetHook(winapi.WHMouseLL, syscall.NewCallback(a.mouseProc))

	var m winapi.Msg
	for winapi.GetMessage(&m) {
		winapi.TranslateMessage(&m)
		winapi.DispatchMessage(&m)
	}

	winapi.Unhook(a.kbHook)
	winapi.Unhook(a.msHook)
	winapi.UnregisterHotKey(a.hwnd, hotkeyID)
	winapi.DestroyIcon(a.iconOn)
	winapi.DestroyIcon(a.iconOff)
	return nil
}

// hookData turns the LPARAM of a low-level keyboard hook into its struct.
func hookData(lParam uintptr) *winapi.KbdLLHook {
	return (*winapi.KbdLLHook)(*(*unsafe.Pointer)(unsafe.Pointer(&lParam)))
}

func (a *App) keyProc(code, wParam, lParam uintptr) (ret uintptr) {
	// A panic here must never break the user's typing.
	defer func() {
		if recover() != nil {
			a.reset()
			ret = winapi.CallNextHook(int32(code), wParam, lParam)
		}
	}()
	if int32(code) == 0 && a.onKey(hookData(lParam), uint32(wParam)) {
		return 1
	}
	return winapi.CallNextHook(int32(code), wParam, lParam)
}

func (a *App) mouseProc(code, wParam, lParam uintptr) uintptr {
	if int32(code) == 0 {
		switch uint32(wParam) {
		case winapi.WMLButtonDown, winapi.WMRButtonDown, winapi.WMMButtonDown, winapi.WMXButtonDown:
			a.reset() // the caret moved: the rest of the word is unknown
		}
	}
	return winapi.CallNextHook(int32(code), wParam, lParam)
}

func (a *App) reset() {
	a.eng.Reset()
	a.dead = 0
	a.pwStale = true // focus may be on another field now
}

// onKey handles one keyboard event and reports whether to swallow it.
func (a *App) onKey(kb *winapi.KbdLLHook, msg uint32) bool {
	if kb.ExtraInfo == winapi.Magic {
		return false // our own injected input
	}
	vk := kb.VkCode & 0xFF

	switch msg {
	case winapi.WMKeyUp, winapi.WMSysKeyUp:
		if a.swallowUp[vk] {
			a.swallowUp[vk] = false
			return true
		}
		return false
	case winapi.WMKeyDown, winapi.WMSysKeyDown:
	default:
		return false
	}
	a.swallowUp[vk] = false
	if !a.enabled {
		return false
	}

	switch vk {
	case winapi.VKShift, winapi.VKLShift, winapi.VKRShift, winapi.VKControl, winapi.VKLCtrl,
		winapi.VKRCtrl, winapi.VKMenu, winapi.VKLMenu, winapi.VKRMenu, winapi.VKCapital,
		winapi.VKNumLock, 0x91 /* scroll lock */ :
		return false // modifiers alone never change the token
	case winapi.VKLWin, winapi.VKRWin:
		a.reset()
		return false
	}

	if fg := winapi.ForegroundWindow(); fg != a.fg {
		a.setForeground(fg)
	}
	if a.fgInfo.excluded {
		return false
	}

	ctrl, alt := winapi.KeyDown(winapi.VKControl), winapi.KeyDown(winapi.VKMenu)
	if winapi.KeyDown(winapi.VKLWin) || winapi.KeyDown(winapi.VKRWin) || ctrl != alt {
		a.reset() // Ctrl+x / Alt+x shortcuts (Ctrl+Alt is AltGr, which types text)
		return false
	}

	if vk == winapi.VKBack {
		a.dead = 0
		ed, ok := a.eng.Backspace()
		if !ok {
			return false
		}
		a.inject(ed, 0, 0)
		a.swallowUp[vk] = true
		return true
	}

	var units []uint16
	var n int
	if vk == winapi.VKPacket { // text injected by another program
		units, n = []uint16{uint16(kb.ScanCode)}, 1
	} else {
		a.fillState(ctrl && alt)
		units, n = winapi.ToUnicode(kb.VkCode, kb.ScanCode, &a.state, winapi.KeyboardLayout(a.fgInfo.tid))
	}
	switch {
	case n < 0: // dead key: remember it, the next key composes with it
		a.dead = rune(units[0])
		return false
	case n == 0: // arrows, Home/End, F-keys, Delete...: the caret moved
		a.reset()
		return false
	}

	var out []rune
	for _, r := range utf16.Decode(units) {
		if d := a.dead; d != 0 {
			a.dead = 0
			if c, ok := compose(d, r); ok {
				out = append(out, c)
				continue
			}
			out = append(out, d) // not composable: both characters are typed
			if r == ' ' {
				continue // dead key + space types just the accent
			}
		}
		out = append(out, r)
	}

	for i, r := range out {
		switch {
		case r == ' ' || r == '\r' || r == '\n':
			if r == '\r' {
				r = '\n'
			}
			if i == len(out)-1 {
				return a.onDelimiter(kb, r)
			}
			a.typed(r)
		case r < 0x20 || r == 0x7F: // Tab, Escape, control codes
			a.reset()
		default:
			a.typed(r)
		}
	}
	return false
}

// onDelimiter runs when Space or Enter ends a token. If the word needs
// fixing, the key is swallowed and replaced by: backspaces, the corrected
// text, then the key itself.
func (a *App) onDelimiter(kb *winapi.KbdLLHook, delim rune) bool {
	if a.passwordBlocked() {
		a.reset()
		return false
	}
	ed, ok := a.eng.Delimiter(delim, a.fgInfo.terminal)
	if !ok {
		return false
	}
	a.inject(ed, uint16(kb.VkCode), uint16(kb.ScanCode))
	a.swallowUp[kb.VkCode&0xFF] = true
	return true
}

// typed feeds a character to the engine and, if the focus may have moved
// since the last check, asks UI Automation again whether this is a password
// field. The answer is only read later, when a word is about to be fixed.
func (a *App) typed(r rune) {
	if a.pwStale || time.Since(a.pwAt) > pwRefresh {
		a.pwReq = a.pw.Request()
		a.pwAt = time.Now()
		a.pwStale = false
	}
	a.eng.Char(r)
}

// passwordBlocked reports whether the focused control may hold a password,
// in which case nothing is ever changed. It fails safe: if the answer from
// UI Automation has not arrived yet, the word is left alone.
func (a *App) passwordBlocked() bool {
	if winapi.IsPasswordEdit(winapi.FocusedControl(a.fgInfo.tid)) {
		return true
	}
	if a.sensitiveTitle() {
		return true
	}
	r := a.pw.Latest()
	if r == nil || r.Seq < a.pwReq {
		return true
	}
	return r.OK && r.Password
}

// sensitiveTitle matches login-like window titles ("Iniciar sesión - ...").
// It covers apps that do not report password fields.
func (a *App) sensitiveTitle() bool {
	title := strings.ToLower(winapi.WindowText(a.fg))
	for _, w := range a.cfg.SensitiveTitleWords {
		if strings.Contains(title, w) {
			return true
		}
	}
	return false
}

// inject types the edit. If delimVK is non-zero that key is pressed last.
func (a *App) inject(ed engine.Edit, delimVK, delimScan uint16) {
	text := utf16.Encode([]rune(ed.Insert))
	in := make([]winapi.Input, 0, 2*(ed.Backspaces+len(text))+2)
	for range ed.Backspaces {
		in = append(in, winapi.KeyEvent(winapi.VKBack, 0x0E, false), winapi.KeyEvent(winapi.VKBack, 0x0E, true))
	}
	for _, u := range text {
		in = append(in, winapi.UnicodeEvent(u, false), winapi.UnicodeEvent(u, true))
	}
	if delimVK != 0 {
		in = append(in, winapi.KeyEvent(delimVK, delimScan, false), winapi.KeyEvent(delimVK, delimScan, true))
	}
	if winapi.SendInput(in) == 0 && delimVK != 0 {
		// Blocked (e.g. an elevated window): never lose the user's own key.
		winapi.SendInput(in[len(in)-2:])
	}
}

// fillState builds the keyboard-state array ToUnicodeEx needs.
func (a *App) fillState(altGr bool) {
	clear(a.state[:])
	set := func(vk int, on bool) {
		if on {
			a.state[vk] = 0x80
		}
	}
	shift := winapi.KeyDown(winapi.VKShift)
	set(winapi.VKShift, shift)
	set(winapi.VKLShift, winapi.KeyDown(winapi.VKLShift))
	set(winapi.VKRShift, winapi.KeyDown(winapi.VKRShift))
	if altGr {
		set(winapi.VKControl, true)
		set(winapi.VKMenu, true)
		set(winapi.VKLCtrl, true)
		set(winapi.VKRMenu, true)
	}
	if winapi.KeyToggled(winapi.VKCapital) {
		a.state[winapi.VKCapital] = 1
	}
	if winapi.KeyToggled(winapi.VKNumLock) {
		a.state[winapi.VKNumLock] = 1
	}
}

func (a *App) setForeground(fg uintptr) {
	a.fg = fg
	a.reset()
	tid, pid := winapi.WindowThreadProcess(fg)
	name := winapi.ProcessName(pid)
	w := window{tid: tid}
	w.terminal = terminalClasses[winapi.ClassName(fg)] || terminalProcs[name]
	w.excluded = a.cfg.IsExcluded(name) || (w.terminal && !a.cfg.CorrectInTerminals)
	a.fgInfo = w
}

// compose combines a dead key with the next character ("´" + "a" = "á").
func compose(dead, r rune) (rune, bool) {
	table := map[rune]string{
		'´': "aáeéiíoóuúAÁEÉIÍOÓUÚyýYÝ",
		'¨': "aäeëiïoöuüAÄEËIÏOÖUÜyÿ",
		'`': "aàeèiìoòuùAÀEÈIÌOÒUÙ",
		'^': "aâeêiîoôuûAÂEÊIÎOÔUÛ",
		'~': "nñNÑaãAÃoõOÕ",
	}
	pairs := []rune(table[dead])
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i] == r {
			return pairs[i+1], true
		}
	}
	return 0, false
}

// Tray, menu and window procedure.

func (a *App) wndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch uint32(msg) {
	case wmTray:
		switch uint32(lParam) {
		case winapi.WMRButtonUp, winapi.WMContextMenu:
			a.showMenu()
		case winapi.WMLButtonDblClk:
			a.toggle()
		}
		return 0
	case winapi.WMHotKey:
		a.toggle()
		return 0
	case winapi.WMCommand:
		a.command(int(wParam & 0xFFFF))
		return 0
	case a.taskbarCreated:
		if a.taskbarCreated != 0 {
			a.updateTray(winapi.NIMAdd) // Explorer restarted
			return 0
		}
	case winapi.WMDestroy:
		a.updateTray(winapi.NIMDelete)
		winapi.PostQuit()
		return 0
	}
	return winapi.DefWindowProc(hwnd, uint32(msg), wParam, lParam)
}

func (a *App) toggle() {
	a.enabled = !a.enabled
	a.reset()
	a.updateTray(winapi.NIMModify)
}

func (a *App) command(id int) {
	switch id {
	case idToggle:
		a.toggle()
	case idAutostart:
		if autostart.Enabled() {
			autostart.Disable()
		} else {
			autostart.Enable(a.exe)
		}
	case idFolder:
		winapi.OpenPath(a.dir)
	case idQuit:
		winapi.DestroyWindow(a.hwnd)
	}
}

func (a *App) showMenu() {
	m := winapi.CreatePopupMenu()
	defer winapi.DestroyMenu(m)
	checked := func(on bool) uint32 {
		if on {
			return winapi.MFString | winapi.MFChecked
		}
		return winapi.MFString
	}
	winapi.AppendMenu(m, checked(a.enabled), idToggle, "Activo\tCtrl+Alt+F9")
	winapi.AppendMenu(m, checked(autostart.Enabled()), idAutostart, "Iniciar con Windows")
	winapi.AppendMenu(m, winapi.MFString, idFolder, "Abrir carpeta de configuración")
	winapi.AppendMenu(m, winapi.MFSeparator, 0, "")
	winapi.AppendMenu(m, winapi.MFString, idQuit, "Salir")
	if cmd := winapi.TrackMenu(m, a.hwnd); cmd != 0 {
		a.command(int(cmd))
	}
}

func (a *App) updateTray(op uint32) {
	nd := winapi.NotifyIconData{
		Wnd:             a.hwnd,
		ID:              trayID,
		Flags:           winapi.NIFMessage | winapi.NIFIcon | winapi.NIFTip,
		CallbackMessage: wmTray,
		Icon:            a.iconOn,
	}
	tip := "Autocorrector ES: activo (Ctrl+Alt+F9 pausa)"
	if !a.enabled {
		nd.Icon = a.iconOff
		tip = "Autocorrector ES: en pausa (Ctrl+Alt+F9 reanuda)"
	}
	copy(nd.Tip[:], utf16.Encode([]rune(tip)))
	winapi.TrayNotify(op, &nd)
}

// glyph is a 5x7 "ñ" drawn in the tray icon.
var glyph = [7]string{
	".##.#",
	"#.##.",
	".....",
	"####.",
	"#...#",
	"#...#",
	"#...#",
}

// makeIcon draws a 16x16 round icon: green when active, grey when paused.
func makeIcon(active bool) uintptr {
	const size = 16
	bg := [3]byte{0x43, 0xA0, 0x2E} // BGR
	if !active {
		bg = [3]byte{0x80, 0x80, 0x80}
	}
	px := make([]byte, size*size*4)
	for y := range size {
		for x := range size {
			dx, dy := float64(x)-7.5, float64(y)-7.5
			if dx*dx+dy*dy > 7.6*7.6 {
				continue // fully transparent
			}
			c := bg
			if gx, gy := x-5, y-4; gx >= 0 && gx < 5 && gy >= 0 && gy < 7 && glyph[gy][gx] == '#' {
				c = [3]byte{0xFF, 0xFF, 0xFF}
			}
			i := (y*size + x) * 4
			px[i], px[i+1], px[i+2], px[i+3] = c[0], c[1], c[2], 0xFF
		}
	}
	return winapi.CreateIcon(px, size, size)
}

// InstallDir is where -install copies the executable.
func InstallDir() (string, error) {
	base, err := os.UserCacheDir() // %LOCALAPPDATA%
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "autocorrector-es"), nil
}
