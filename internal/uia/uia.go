//go:build windows

// Package uia asks Windows UI Automation whether the focused control is a
// password field. This works across Win32, WPF, UWP, Electron and browsers
// (Chromium and Firefox expose <input type=password> as a password element).
//
// Queries run on a private thread: they are cross-process calls that can be
// slow, and the keyboard hook must never wait for them.
package uia

import (
	"runtime"
	"sync/atomic"
	"syscall"
	"unsafe"

	"autocorrector-es/internal/winapi"
)

var (
	ole32    = winapi.SystemDLL("ole32.dll")
	oleaut32 = winapi.SystemDLL("oleaut32.dll")

	pCoInitializeEx   = ole32.NewProc("CoInitializeEx")
	pCoCreateInstance = ole32.NewProc("CoCreateInstance")
	pVariantClear     = oleaut32.NewProc("VariantClear")
)

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	clsidCUIAutomation = guid{0xff48dba4, 0x60ef, 0x4201, [8]byte{0xaa, 0x87, 0x54, 0x10, 0x3e, 0xef, 0x59, 0x4e}}
	iidIUIAutomation   = guid{0x30cbe57d, 0xd9d0, 0x452a, [8]byte{0xab, 0x13, 0x7a, 0xc5, 0xac, 0x48, 0x25, 0xee}}
)

const (
	coinitMultithreaded     = 0
	clsctxInprocServer      = 1
	uiaIsPasswordPropertyID = 30019
	vtBool                  = 11

	// vtable slots
	slotRelease                 = 2
	slotGetFocusedElement       = 8  // IUIAutomation
	slotGetCurrentPropertyValue = 10 // IUIAutomationElement
)

// Result is the answer to one Request.
type Result struct {
	Seq      uint64 // the Request this answers
	Password bool   // the focused control is a password field
	OK       bool   // false: the app does not expose the information
}

// Watcher answers "is the focused control a password field?" asynchronously.
type Watcher struct {
	req    chan uint64
	latest atomic.Pointer[Result]
	seq    uint64
}

// NewWatcher starts the worker lazily on the first Request.
func NewWatcher() *Watcher {
	return &Watcher{req: make(chan uint64, 1)}
}

// Request asks for a fresh answer and returns its sequence number. If a
// request is already waiting it is reused (the worker will answer both).
func (w *Watcher) Request() uint64 {
	if w.seq == 0 {
		go w.run()
	}
	w.seq++
	// Never block: the caller is the keyboard hook. Drop a request nobody has
	// picked up yet and queue the newer one; if the queue is full again the
	// worker is already about to answer something at least as recent.
	select {
	case <-w.req:
	default:
	}
	select {
	case w.req <- w.seq:
	default:
	}
	return w.seq
}

// Latest returns the most recent answer (nil before the first one).
func (w *Watcher) Latest() *Result { return w.latest.Load() }

func (w *Watcher) run() {
	runtime.LockOSThread() // COM state is per thread; this goroutine keeps it
	pCoInitializeEx.Call(0, coinitMultithreaded)
	c := newChecker()
	for seq := range w.req {
		r := &Result{Seq: seq}
		if c != nil {
			r.Password, r.OK = c.focusedIsPassword()
		}
		w.latest.Store(r)
	}
}

// checker keeps the COM objects and scratch buffers on the heap, because the
// addresses passed to COM must not move while a call is in flight.
type checker struct {
	automation uintptr
	element    uintptr
	variant    [3]uint64 // VARIANT is 24 bytes on 64-bit Windows
}

func newChecker() *checker {
	c := &checker{}
	hr, _, _ := pCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidCUIAutomation)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIUIAutomation)), uintptr(unsafe.Pointer(&c.automation)))
	if int32(hr) < 0 || c.automation == 0 {
		return nil
	}
	return c
}

// readPtr dereferences a COM pointer.
func readPtr(addr uintptr) uintptr {
	return *(*uintptr)(*(*unsafe.Pointer)(unsafe.Pointer(&addr)))
}

// call invokes method number slot of the COM object obj.
//
// An address of Go memory passed in args has already been converted to a
// uintptr by the caller, so the compiler does not keep its target alive or
// in place during the call. That holds here only because the target is a
// field of a heap-allocated *checker (the Go heap never moves objects) and
// the caller keeps that checker alive with runtime.KeepAlive.
func call(obj uintptr, slot int, args ...uintptr) uintptr {
	vtbl := readPtr(obj)
	fn := readPtr(vtbl + uintptr(slot)*unsafe.Sizeof(uintptr(0)))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

func (c *checker) focusedIsPassword() (password, ok bool) {
	// COM writes into c.element and c.variant through plain uintptr addresses:
	// c must stay reachable until every call below has returned.
	defer runtime.KeepAlive(c)
	c.element = 0
	if hr := call(c.automation, slotGetFocusedElement, uintptr(unsafe.Pointer(&c.element))); int32(hr) < 0 || c.element == 0 {
		return false, false
	}
	defer call(c.element, slotRelease)

	c.variant = [3]uint64{}
	hr := call(c.element, slotGetCurrentPropertyValue, uiaIsPasswordPropertyID, uintptr(unsafe.Pointer(&c.variant[0])))
	if int32(hr) < 0 {
		return false, false
	}
	defer pVariantClear.Call(uintptr(unsafe.Pointer(&c.variant[0])))
	if uint16(c.variant[0]) != vtBool {
		return false, false
	}
	return int16(c.variant[1]) != 0, true // VARIANT_TRUE is -1
}
