package capture

import (
	"fmt"
	"image"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

// The Windows side of Game Window capture: plain Win32 calls through
// syscall (no cgo, no extra dependency). All branching logic is in gdi.go;
// this file only turns the winSystem and gdi seams into system calls.

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	gdi32  = syscall.NewLazyDLL("gdi32.dll")

	procEnumWindows      = user32.NewProc("EnumWindows")
	procGetWindowTextW   = user32.NewProc("GetWindowTextW")
	procIsWindowVisible  = user32.NewProc("IsWindowVisible")
	procIsIconic         = user32.NewProc("IsIconic")
	procGetDC            = user32.NewProc("GetDC")
	procReleaseDC        = user32.NewProc("ReleaseDC")
	procGetClientRect    = user32.NewProc("GetClientRect")
	procCreateCompatDC   = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC         = gdi32.NewProc("DeleteDC")
	procCreateDIBSection = gdi32.NewProc("CreateDIBSection")
	procSelectObject     = gdi32.NewProc("SelectObject")
	procDeleteObject     = gdi32.NewProc("DeleteObject")
	procBitBlt           = gdi32.NewProc("BitBlt")
	procGdiFlush         = gdi32.NewProc("GdiFlush")

	procSetDPIContext = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetDPIAware   = user32.NewProc("SetProcessDPIAware")
)

const (
	srccopy       = 0x00CC0020
	dibRGBColors  = 0
	windowTextMax = 512

	// dpiPerMonitorAwareV2 is DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4).
	dpiPerMonitorAwareV2 = ^uintptr(3)
)

var dpiOnce sync.Once

// declareDPIAware makes this process DPI aware, once. Without it, display
// scaling (125%, 150%) makes GetClientRect report a DPI-aware Game Window's
// size divided by the scale factor, while BitBlt reads physical pixels.
func declareDPIAware() {
	dpiOnce.Do(func() {
		if procSetDPIContext.Find() == nil {
			if ok, _, _ := procSetDPIContext.Call(dpiPerMonitorAwareV2); ok != 0 {
				return
			}
		}
		// Before Windows 10 1703, or when the context is already set.
		procSetDPIAware.Call()
	})
}

// open finds the Game Window titled title and opens it for reading.
func open(title string) (Window, error) {
	declareDPIAware()
	return openGDI(realSystem{}, title)
}

type realSystem struct{}

// enumWindowsCallback is created once: the runtime never frees a callback
// slot, so a callback made per call would exhaust them.
var (
	enumWindowsCallback = syscall.NewCallback(enumWindowsProc)
	enumMu              sync.Mutex // guards enumResult, filled during one EnumWindows call
	enumResult          []windowInfo
)

func enumWindowsProc(hwnd uintptr, _ uintptr) uintptr {
	buffer := make([]uint16, windowTextMax)
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buffer[0])), windowTextMax)
	visible, _, _ := procIsWindowVisible.Call(hwnd)
	iconic, _, _ := procIsIconic.Call(hwnd)
	enumResult = append(enumResult, windowInfo{
		Handle:    hwnd,
		Title:     syscall.UTF16ToString(buffer),
		Visible:   visible != 0,
		Minimized: iconic != 0,
	})
	return 1
}

// Windows lists every top-level window with its title and state.
func (realSystem) Windows() ([]windowInfo, error) {
	enumMu.Lock()
	defer enumMu.Unlock()
	enumResult = nil
	ok, _, err := procEnumWindows.Call(enumWindowsCallback, 0)
	windows := enumResult
	enumResult = nil
	if ok == 0 {
		return nil, fmt.Errorf("EnumWindows: %w", err)
	}
	return windows, nil
}

// withDC runs fn with the window's client-area device context (so reads
// never include the border or title bar). GetDC and ReleaseDC must run on
// the same OS thread, so the goroutine is pinned meanwhile.
func withDC(hwnd uintptr, fn func(hdc uintptr) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hdc, _, err := procGetDC.Call(hwnd)
	if hdc == 0 {
		return fmt.Errorf("GetDC: %w", err)
	}
	fnErr := fn(hdc)
	if ok, _, err := procReleaseDC.Call(hwnd, hdc); ok == 0 && fnErr == nil {
		return fmt.Errorf("ReleaseDC: %w", err)
	}
	return fnErr
}

// OpenGDI checks the window's device context can be had.
func (realSystem) OpenGDI(handle uintptr) (gdi, error) {
	if err := withDC(handle, func(uintptr) error { return nil }); err != nil {
		return nil, err
	}
	return &winGDI{hwnd: handle}, nil
}

// winGDI keeps one memory DC and one DIB section, grown to the largest
// rectangle asked, so a Check does not create and destroy them per rectangle.
type winGDI struct {
	hwnd           uintptr
	memory, bitmap uintptr
	old            uintptr
	bits           unsafe.Pointer
	width, height  int
}

func (api *winGDI) ClientSize() (int, int, error) {
	var rect [4]int32 // left, top, right, bottom
	if ok, _, err := procGetClientRect.Call(api.hwnd, uintptr(unsafe.Pointer(&rect[0]))); ok == 0 {
		return 0, 0, fmt.Errorf("GetClientRect: %w", err)
	}
	return int(rect[2] - rect[0]), int(rect[3] - rect[1]), nil
}

// ensure makes the DIB section at least width x height, selected into the
// memory DC.
func (api *winGDI) ensure(width, height int) error {
	if api.memory != 0 && width <= api.width && height <= api.height {
		return nil
	}
	width, height = max(width, api.width), max(height, api.height)
	if api.memory == 0 {
		memory, _, err := procCreateCompatDC.Call(0)
		if memory == 0 {
			return fmt.Errorf("CreateCompatibleDC: %w", err)
		}
		api.memory = memory
	}
	header := newBitmapInfoHeader(width, height)
	var bits unsafe.Pointer
	bitmap, _, err := procCreateDIBSection.Call(api.memory, uintptr(unsafe.Pointer(&header)), dibRGBColors,
		uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 || bits == nil {
		return fmt.Errorf("CreateDIBSection: %w", err)
	}
	old, _, _ := procSelectObject.Call(api.memory, bitmap)
	if api.bitmap != 0 {
		procDeleteObject.Call(api.bitmap) // the old one is no longer selected
	} else {
		api.old = old
	}
	api.bitmap, api.bits, api.width, api.height = bitmap, bits, width, height
	return nil
}

// ReadBGRA copies just rect through the DIB section, so a Check never grabs
// the whole frame.
func (api *winGDI) ReadBGRA(rect image.Rectangle) ([]byte, error) {
	width, height := rect.Dx(), rect.Dy()
	if err := api.ensure(width, height); err != nil {
		return nil, err
	}
	data := make([]byte, 4*width*height)
	err := withDC(api.hwnd, func(hdc uintptr) error {
		ok, _, err := procBitBlt.Call(api.memory, 0, 0, uintptr(width), uintptr(height),
			hdc, uintptr(rect.Min.X), uintptr(rect.Min.Y), srccopy)
		if ok == 0 {
			return fmt.Errorf("BitBlt: %w", err)
		}
		procGdiFlush.Call() // GDI may batch the BitBlt; the bits are stale until flushed
		// The section is api.width wide: rows are api.width*4 bytes apart.
		src := unsafe.Slice((*byte)(api.bits), 4*api.width*api.height)
		for row := range height {
			copy(data[4*width*row:4*width*(row+1)], src[4*api.width*row:])
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Close releases the memory DC and the DIB section.
func (api *winGDI) Close() error {
	if api.memory != 0 {
		procSelectObject.Call(api.memory, api.old)
		procDeleteObject.Call(api.bitmap)
		procDeleteDC.Call(api.memory)
		api.memory, api.bitmap, api.bits = 0, 0, nil
	}
	return nil
}
