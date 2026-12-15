//go:build windows

// Command autocorrector fixes Spanish typos system-wide while you type.
//
// It is fully local: no network code is linked in, no ports are opened and
// keystrokes are never stored. Build without a console window:
//
//	go build -trimpath -ldflags "-s -w -H=windowsgui" -o autocorrector.exe ./cmd/autocorrector
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"autocorrector-es/internal/app"
	"autocorrector-es/internal/autostart"
	"autocorrector-es/internal/config"
	"autocorrector-es/internal/dict"
	"autocorrector-es/internal/dictfmt"
	"autocorrector-es/internal/winapi"
)

func main() {
	var (
		doInstall   = flag.Bool("install", false, "copiar a %LOCALAPPDATA%, iniciar con Windows y arrancar")
		doUninstall = flag.Bool("uninstall", false, "quitar el inicio automático y cerrar el programa")
		doStop      = flag.Bool("stop", false, "cerrar la instancia en ejecución")
		check       = flag.String("check", "", "mostrar cómo se corregiría una palabra y salir")
	)
	flag.Parse()

	var err error
	switch {
	case *doInstall:
		attachConsole()
		err = install()
	case *doUninstall:
		attachConsole()
		err = uninstall()
	case *doStop:
		attachConsole()
		err = stop()
	case *check != "":
		attachConsole()
		err = checkWord(*check)
	default:
		err = run()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// attachConsole lets this GUI-subsystem program print to the terminal that
// started it.
func attachConsole() {
	if !winapi.AttachParentConsole() {
		return
	}
	if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout, os.Stderr = f, f
	}
}

func run() error {
	// One instance per user session. A named mutex is not a network port.
	exists, err := winapi.CreateMutex(`Local\AutocorrectorES`)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	d, err := dict.Load()
	if err != nil {
		return err
	}
	dir, err := config.Dir()
	if err != nil {
		return err
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	ign, err := config.LoadIgnored(dir)
	if err != nil {
		return err
	}
	return app.Run(d, cfg, ign, dir)
}

func checkWord(w string) error {
	d, err := dict.Load()
	if err != nil {
		return err
	}
	w = strings.ToLower(w)
	switch c, ok := d.Correct(w); {
	case d.Has(w):
		fmt.Printf("%s: correcta\n", w)
	case d.IsEnglish(w):
		fmt.Printf("%s: protegida (inglés/técnica), no se corrige\n", w)
	case ok:
		out := c.Word
		if c.Mode == dictfmt.ModeTitle { // proper noun: the engine capitalizes it
			r, n := utf8.DecodeRuneInString(out)
			out = string(unicode.ToUpper(r)) + out[n:]
		}
		fmt.Printf("%s → %s\n", w, out)
	default:
		fmt.Printf("%s: sin corrección segura\n", w)
	}
	return nil
}

func installedExe() (string, error) {
	dir, err := app.InstallDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "autocorrector.exe"), nil
}

func install() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	dst, err := installedExe()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	if err := stop(); err != nil {
		return err
	}
	if !strings.EqualFold(self, dst) {
		if err := copyFile(self, dst); err != nil {
			return err
		}
	}
	if err := autostart.Enable(dst); err != nil {
		return err
	}
	cmd := exec.Command(dst)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000008} // DETACHED_PROCESS
	if err := cmd.Start(); err != nil {
		return err
	}
	fmt.Println("instalado en", dst)
	fmt.Println("se iniciará con Windows; icono verde «ñ» en la bandeja del sistema")
	return nil
}

func uninstall() error {
	if err := stop(); err != nil {
		return err
	}
	if err := autostart.Disable(); err != nil {
		return err
	}
	if dst, err := installedExe(); err == nil {
		os.Remove(dst)
	}
	dir, _ := config.Dir()
	fmt.Println("desinstalado; tu configuración sigue en", dir)
	return nil
}

// stop closes a running instance and waits until it is gone.
func stop() error {
	hwnd := winapi.FindWindow(app.ClassName)
	if hwnd == 0 {
		return nil
	}
	winapi.PostMessage(hwnd, winapi.WMClose, 0, 0)
	for range 40 {
		time.Sleep(100 * time.Millisecond)
		if winapi.FindWindow(app.ClassName) == 0 {
			return nil
		}
	}
	return fmt.Errorf("la instancia en ejecución no se cerró")
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
