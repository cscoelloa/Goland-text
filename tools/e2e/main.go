//go:build windows

// e2e drives the real, running autocorrector end to end. It types with
// SendInput like a user would and compares what the target received:
//
//  1. a text window of its own (Edit control),
//  2. a real console (PowerShell Read-Host) identified by a unique title.
//
// It refuses to type unless the intended window has the keyboard focus, so
// it never writes into anything else. Run scripts/e2e.ps1, which starts the
// program with an isolated configuration.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"autocorrector-es/internal/winapi"
)

var (
	user32              = winapi.SystemDLL("user32.dll")
	pCreateWindowEx     = user32.NewProc("CreateWindowExW")
	pPeekMessage        = user32.NewProc("PeekMessageW")
	pSetForeground      = user32.NewProc("SetForegroundWindow")
	pSetFocus           = user32.NewProc("SetFocus")
	pGetWindowText      = user32.NewProc("GetWindowTextW")
	pVkKeyScan          = user32.NewProc("VkKeyScanW")
	pMapVirtualKey      = user32.NewProc("MapVirtualKeyW")
	pDestroyWindow      = user32.NewProc("DestroyWindow")
	pAttachThreadInput  = user32.NewProc("AttachThreadInput")
	pBringToTop         = user32.NewProc("BringWindowToTop")
	pShowWindow         = user32.NewProc("ShowWindow")
	pSwitchToThis       = user32.NewProc("SwitchToThisWindow")
	pEnumWindows        = user32.NewProc("EnumWindows")
	pIsWindowVisible    = user32.NewProc("IsWindowVisible")
	pGetCurrentThreadID = winapi.SystemDLL("kernel32.dll").NewProc("GetCurrentThreadId")

	editStyle = uintptr(0x00CF0000 | 0x10000000 | 0x4 | 0x40) // overlapped, visible, multiline, autoscroll
	editWnd   uintptr
	pwWnd     uintptr // an Edit with ES_PASSWORD
	done      atomic.Bool

	errUnfocused = errors.New("la ventana de prueba perdió el foco; se aborta sin teclear")
	errNoKey     = errors.New("el layout actual no tiene esa tecla")
)

func windowText(h uintptr) string {
	buf := make([]uint16, 4096)
	n, _, _ := pGetWindowText.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf[:n])
}

func send(in ...winapi.Input) {
	for i := range in {
		in[i].Ki.ExtraInfo = 0 // behave like physical typing, not like our own injection
	}
	winapi.SendInput(in)
}

func key(vk uint16, up bool) winapi.Input {
	scan, _, _ := pMapVirtualKey.Call(uintptr(vk), 0)
	return winapi.KeyEvent(vk, uint16(scan), up)
}

func tap(vk uint16) { send(key(vk, false), key(vk, true)) }

// typeString presses the keys that produce s on the current layout. Before
// every key it checks ok(); if the window lost focus it tries to take it back
// and never types while it cannot.
func typeString(target uintptr, ok func() bool, s string) error {
	for _, r := range s {
		if !ok() && (!focus(target) || !ok()) {
			return errUnfocused
		}
		switch r {
		case '\r':
			tap(winapi.VKReturn)
		case '\b':
			tap(winapi.VKBack)
		default:
			res, _, _ := pVkKeyScan.Call(uintptr(r))
			vk, shift := uint16(res&0xFF), (res>>8)&1 != 0
			if vk == 0xFF {
				return errNoKey
			}
			if shift {
				send(key(winapi.VKShift, false))
			}
			tap(vk)
			if shift {
				send(key(winapi.VKShift, true))
			}
		}
		time.Sleep(8 * time.Millisecond)
	}
	time.Sleep(150 * time.Millisecond)
	return nil
}

// focus brings h to the foreground without sending any key: it briefly
// shares input state with the current foreground thread, which is what lets
// SetForegroundWindow succeed.
func focus(h uintptr) bool {
	me, _, _ := pGetCurrentThreadID.Call()
	for range 15 {
		fg := winapi.ForegroundWindow()
		if fg == h {
			return true
		}
		fgTid, _ := winapi.WindowThreadProcess(fg)
		attached := fgTid != 0 && uintptr(fgTid) != me
		if attached {
			pAttachThreadInput.Call(me, uintptr(fgTid), 1)
		}
		pShowWindow.Call(h, 9) // SW_RESTORE
		pBringToTop.Call(h)
		pSetForeground.Call(h)
		pSwitchToThis.Call(h, 1)
		pSetFocus.Call(h)
		if attached {
			pAttachThreadInput.Call(me, uintptr(fgTid), 0)
		}
		time.Sleep(80 * time.Millisecond)
	}
	return winapi.ForegroundWindow() == h
}

// findByTitle returns a visible top-level window whose title contains sub.
func findByTitle(sub string) (found uintptr) {
	cb := syscall.NewCallback(func(h, _ uintptr) uintptr {
		if v, _, _ := pIsWindowVisible.Call(h); v != 0 && strings.Contains(windowText(h), sub) {
			found = h
			return 0
		}
		return 1
	})
	pEnumWindows.Call(cb, 0)
	return found
}

type step struct {
	name, typed, want string
	needsDeadKey      bool
}

// runEdit types into the test window. Returns 0 on success.
func runEdit() int {
	steps := []step{
		{"tilde faltante", "tambien vamos a la playa ", "también vamos a la playa ", false},
		{"letra repetida", "holaa ", "hola ", false},
		{"deshacer con Backspace", "\b", "holaa ", false},
		{"palabra aprendida", "holaa ", "holaa ", false},
		{"Enter también corrige", "informacion\r", "información\r\n", false},
		{"nombre propio intacto", "Hoy vi a Kevin y tambien a Ana ", "Hoy vi a Kevin y también a Ana ", false},
		{"mayúscula inicial", "Tambien ", "También ", false},
		{"inglés/código intacto", "git status commit kubectl ", "git status commit kubectl ", false},
		{"número/ruta intactos", "var1 a/b archivo.txt ", "var1 a/b archivo.txt ", false},
		{"signos de puntuación", "pais, y mexico. ", "país, y México. ", false},
		{"corrige y conserva", "ya esta, vamos a la reunion. ", "ya esta, vamos a la reunión. ", false},
		{"letra omitida", "hablr conmigo ", "hablar conmigo ", false},
		{"dos letras omitidas", "tambn vamos a la reunin ", "también vamos a la reunión ", false},
		{"varias palabras con omisiones", "infrmcion del prgrma ", "información del programa ", false},
		{"tecla muerta ´ compone", "canci´on ", "canción ", true},
		{"tecla muerta + corrección", "pa´is ", "país ", true},
	}

	inEdit := func() bool { return winapi.ForegroundWindow() == editWnd }
	want := ""
	for _, s := range steps {
		if !focus(editWnd) {
			fmt.Println("no se pudo dar el foco a la ventana de prueba; se aborta")
			return 2
		}
		switch err := typeString(editWnd, inEdit, s.typed); {
		case errors.Is(err, errNoKey) && s.needsDeadKey:
			fmt.Printf("SKIP %-26s (este layout no tiene la tecla ´)\n", s.name)
			continue
		case err != nil:
			fmt.Println(err)
			return 2
		}
		if s.typed == "\b" {
			want = want[:len(want)-len("hola ")] + s.want // the correction being undone
		} else {
			want += s.want
		}
		got := windowText(editWnd)
		status := "OK  "
		if got != want {
			status = "FAIL"
		}
		fmt.Printf("%s %s\n", status, s.name)
		if got != want {
			fmt.Printf("     esperado: %q\n     obtenido: %q\n", want, got)
			return 1
		}
	}
	return 0
}

// runConsole opens a real console reading one line with PowerShell's
// Read-Host, types a sentence into it and checks the line it received.
func runConsole() int {
	marker := fmt.Sprintf("acE2E%d", time.Now().UnixNano()%1_000_000_000)
	out := filepath.Join(os.TempDir(), marker+".txt")
	ps1 := filepath.Join(os.TempDir(), marker+".ps1")
	script := fmt.Sprintf("$Host.UI.RawUI.WindowTitle = '%s'\r\n$x = Read-Host 'Escribe'\r\n[IO.File]::WriteAllText('%s', $x)\r\n", marker, out)
	if err := os.WriteFile(ps1, []byte(script), 0o600); err != nil {
		fmt.Println(err)
		return 2
	}
	defer os.Remove(ps1)
	defer os.Remove(out)

	powershell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	shell := exec.Command(powershell, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", ps1)
	shell.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x10} // CREATE_NEW_CONSOLE
	if err := shell.Start(); err != nil {
		fmt.Println(err)
		return 2
	}
	defer shell.Process.Kill()

	var con uintptr
	for range 100 { // wait up to 15 s for the console to show our title
		time.Sleep(150 * time.Millisecond)
		if con = findByTitle(marker); con != 0 {
			break
		}
	}
	if con == 0 {
		fmt.Println("SKIP consola: no apareció la ventana de prueba")
		return 0
	}
	time.Sleep(2 * time.Second) // let PowerShell reach Read-Host
	if !focus(con) {
		_, cpid := winapi.WindowThreadProcess(con)
		fmt.Printf("SKIP consola: no se pudo dar el foco (ventana %q de %s)\n", winapi.ClassName(con), winapi.ProcessName(cpid))
		return 0
	}
	inCon := func() bool {
		h := winapi.ForegroundWindow()
		return h == con && strings.Contains(windowText(h), marker)
	}
	if err := typeString(con, inCon, "ok tambien vamos a la reunion\r"); err != nil {
		fmt.Println(err)
		return 2
	}

	var got []byte
	for range 60 {
		time.Sleep(150 * time.Millisecond)
		if b, err := os.ReadFile(out); err == nil {
			got = b
			break
		}
	}
	want := "ok también vamos a la reunión"
	if strings.TrimSpace(string(got)) != want {
		fmt.Printf("FAIL consola real\n     esperado: %q\n     obtenido: %q\n", want, strings.TrimSpace(string(got)))
		return 1
	}
	fmt.Println("OK   consola real (Read-Host)")
	return 0
}

// runPasswordEdit types misspelled words into a classic Win32 password box.
// Nothing may change.
func runPasswordEdit() int {
	if !focus(pwWnd) {
		fmt.Println("no se pudo dar el foco a la caja de contraseña; se aborta")
		return 2
	}
	inPw := func() bool { return winapi.ForegroundWindow() == pwWnd }
	const typed = "tambien hablr informacion "
	if err := typeString(pwWnd, inPw, typed); err != nil {
		fmt.Println(err)
		return 2
	}
	if got := windowText(pwWnd); got != typed {
		fmt.Printf("FAIL contraseña (caja clásica)\n     esperado: %q\n     obtenido: %q\n", typed, got)
		return 1
	}
	fmt.Println("OK   contraseña (caja Win32 clásica) no se toca")
	return 0
}

// runBrowser opens a private Edge profile with a text field and a password
// field and checks that only the text field is corrected. This exercises
// password detection through UI Automation, the only way for browsers.
func runBrowser() int {
	edge := ""
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		p := filepath.Join(os.Getenv(env), "Microsoft", "Edge", "Application", "msedge.exe")
		if _, err := os.Stat(p); err == nil {
			edge = p
			break
		}
	}
	if edge == "" {
		fmt.Println("SKIP navegador: no se encontró Edge")
		return 0
	}
	const marker = "acE2Epw"
	page := filepath.Join(os.TempDir(), marker+".html")
	profile := filepath.Join(os.TempDir(), marker+"-profile")
	html := "<!doctype html><meta charset=utf-8><title>" + marker + "</title>" +
		"<input id=t autofocus><input id=p type=password>" +
		"<script>function u(){document.title='" + marker + "|t='+t.value+'|p='+p.value}" +
		"t.oninput=p.oninput=u</script>"
	if err := os.WriteFile(page, []byte(html), 0o600); err != nil {
		fmt.Println(err)
		return 2
	}
	defer os.Remove(page)
	defer os.RemoveAll(profile)

	br := exec.Command(edge, "--user-data-dir="+profile, "--no-first-run", "--no-default-browser-check",
		"--new-window", "file:///"+filepath.ToSlash(page))
	if err := br.Start(); err != nil {
		fmt.Println(err)
		return 2
	}
	defer br.Process.Kill()

	var win uintptr
	for range 130 { // up to ~20 s
		time.Sleep(150 * time.Millisecond)
		if win = findByTitle(marker); win != 0 {
			break
		}
	}
	if win == 0 {
		fmt.Println("SKIP navegador: no apareció la ventana")
		return 0
	}
	time.Sleep(2500 * time.Millisecond) // let the page load and autofocus
	if !focus(win) {
		fmt.Println("SKIP navegador: no se pudo dar el foco")
		return 0
	}
	inBrowser := func() bool {
		h := winapi.ForegroundWindow()
		return h == win && strings.Contains(windowText(h), marker)
	}
	// Each check types its parts with a pause between them, long enough for
	// UI Automation to answer, so a password field is recognised for real and
	// not merely skipped because the answer had not arrived yet.
	type check struct {
		name    string
		parts   []string
		wantSub string
	}
	if err := typeString(win, inBrowser, "ok "); err != nil { // wakes up browser accessibility
		fmt.Println(err)
		return 2
	}
	time.Sleep(1800 * time.Millisecond)
	for _, c := range []check{
		{"navegador: campo de texto corrige", []string{"tambien "}, "|t=ok también |p="},
		{"navegador: campo de contraseña intacto", []string{"\tzz ", "tambien hablr "}, "|p=zz tambien hablr "},
	} {
		for i, part := range c.parts {
			if i > 0 {
				time.Sleep(1800 * time.Millisecond)
			}
			if err := typeString(win, inBrowser, part); err != nil {
				fmt.Println(err)
				return 2
			}
		}
		time.Sleep(300 * time.Millisecond)
		if got := windowText(win); !strings.Contains(got, c.wantSub) {
			fmt.Printf("FAIL %s\n     se esperaba que el título contuviera %q\n     título: %q\n", c.name, c.wantSub, got)
			return 1
		}
		fmt.Println("OK  ", c.name)
	}
	return 0
}

func run() int {
	only := os.Getenv("E2E_ONLY") // e.g. "browser" to run a single part
	for _, part := range []struct {
		name string
		run  func() int
	}{{"edit", runEdit}, {"password", runPasswordEdit}, {"browser", runBrowser}} {
		if only != "" && !strings.Contains(only, part.name) {
			continue
		}
		if code := part.run(); code != 0 {
			return code
		}
	}
	if os.Getenv("E2E_CONSOLE") != "" { // opt-in: opens a console and needs focus
		return runConsole()
	}
	return 0
}

func main() {
	runtime.LockOSThread()
	cls, _ := syscall.UTF16PtrFromString("Edit")
	title, _ := syscall.UTF16PtrFromString("") // an Edit's window name is its initial text
	editWnd, _, _ = pCreateWindowEx.Call(0x8, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)),
		editStyle, 200, 200, 700, 300, 0, 0, winapi.ModuleHandle(), 0)
	pwWnd, _, _ = pCreateWindowEx.Call(0x8, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)),
		editStyle|0x20 /* ES_PASSWORD */, 260, 260, 700, 120, 0, 0, winapi.ModuleHandle(), 0)
	if editWnd == 0 || pwWnd == 0 {
		fmt.Println("no se pudo crear la ventana")
		os.Exit(2)
	}

	code := make(chan int, 1)
	go func() {
		code <- run()
		done.Store(true)
	}()

	var m winapi.Msg
	for !done.Load() {
		if r, _, _ := pPeekMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1); r != 0 {
			winapi.TranslateMessage(&m)
			winapi.DispatchMessage(&m)
		} else {
			time.Sleep(time.Millisecond)
		}
	}
	pDestroyWindow.Call(editWnd)
	os.Exit(<-code)
}
