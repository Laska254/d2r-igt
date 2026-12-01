package capture

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// gameTitle is the Game Window's title, as D2R sets it.
const gameTitle = "Diablo II: Resurrected"

// serverStartTimeout bounds how long Xvfb may take to start.
const serverStartTimeout = 10 * time.Second

// testServer is an Xvfb server of its own for one test, with a connection
// the test uses to make windows. $DISPLAY points at it for the test, so Open
// finds it.
type testServer struct {
	display string
	conn    *xgb.Conn
	setup   *xproto.SetupInfo
	screen  *xproto.ScreenInfo
}

// startServer starts Xvfb with one screen of the given size and depth, sets
// $DISPLAY to it and stops it when the test ends. The test is skipped when
// Xvfb is not installed.
func startServer(t *testing.T, width, height, depth int) *testServer {
	t.Helper()
	path, err := exec.LookPath("Xvfb")
	if err != nil {
		t.Skip("Xvfb is not installed; the X11 capture tests need it (CI installs it)")
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe for Xvfb's display number: %v", err)
	}
	defer reader.Close()
	screen := fmt.Sprintf("%dx%dx%d", width, height, depth)
	// -displayfd 3: Xvfb picks a free display and writes its number to fd 3.
	server := exec.Command(path, "-displayfd", "3", "-screen", "0", screen, "-nolisten", "tcp", "-noreset")
	server.ExtraFiles = []*os.File{writer}
	if err := server.Start(); err != nil {
		writer.Close()
		t.Fatalf("start Xvfb: %v", err)
	}
	writer.Close()
	t.Cleanup(func() {
		_ = server.Process.Kill() // the server is ours; it only has to stop
		_ = server.Wait()         // killed, so Wait reports the signal
	})

	number := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(reader).ReadString('\n') // empty on failure
		number <- strings.TrimSpace(line)
	}()
	var display string
	select {
	case display = <-number:
	case <-time.After(serverStartTimeout):
		t.Fatalf("Xvfb gave no display number within %v", serverStartTimeout)
	}
	if display == "" {
		t.Fatal("Xvfb exited without a display number")
	}
	display = ":" + display
	t.Setenv("DISPLAY", display)

	conn, err := xgb.NewConnDisplay(display)
	if err != nil {
		t.Fatalf("connect to Xvfb on %s: %v", display, err)
	}
	t.Cleanup(conn.Close)
	setup := xproto.Setup(conn)
	return &testServer{display: display, conn: conn, setup: setup, screen: setup.DefaultScreen(conn)}
}

// root returns the root window of the server's screen.
func (server *testServer) root() xproto.Window {
	return server.screen.Root
}

// createWindow makes an unmapped, untitled window at (0, 0) of parent.
func (server *testServer) createWindow(t *testing.T, parent xproto.Window, width, height int) xproto.Window {
	t.Helper()
	window, err := xproto.NewWindowId(server.conn)
	if err != nil {
		t.Fatalf("new window id: %v", err)
	}
	err = xproto.CreateWindowChecked(server.conn, xproto.WindowClassCopyFromParent, window, parent,
		0, 0, uint16(width), uint16(height), 0, xproto.WindowClassInputOutput, server.screen.RootVisual,
		xproto.CwBackPixel, []uint32{server.screen.BlackPixel}).Check()
	if err != nil {
		t.Fatalf("create window: %v", err)
	}
	return window
}

// setTitle sets the window's title in the property named property:
// "WM_NAME" (type STRING) or "_NET_WM_NAME" (type UTF8_STRING).
func (server *testServer) setTitle(t *testing.T, window xproto.Window, property, title string) {
	t.Helper()
	name := server.atom(t, property)
	kind := xproto.Atom(xproto.AtomString)
	if property == "_NET_WM_NAME" {
		kind = server.atom(t, "UTF8_STRING")
	}
	err := xproto.ChangePropertyChecked(server.conn, xproto.PropModeReplace, window, name, kind, 8,
		uint32(len(title)), []byte(title)).Check()
	if err != nil {
		t.Fatalf("set %s: %v", property, err)
	}
}

// atom interns the atom with the given name.
func (server *testServer) atom(t *testing.T, name string) xproto.Atom {
	t.Helper()
	reply, err := xproto.InternAtom(server.conn, false, uint16(len(name)), name).Reply()
	if err != nil {
		t.Fatalf("intern %s: %v", name, err)
	}
	return reply.Atom
}

// show maps the window.
func (server *testServer) show(t *testing.T, window xproto.Window) {
	t.Helper()
	if err := xproto.MapWindowChecked(server.conn, window).Check(); err != nil {
		t.Fatalf("map window: %v", err)
	}
}

// hide unmaps the window.
func (server *testServer) hide(t *testing.T, window xproto.Window) {
	t.Helper()
	if err := xproto.UnmapWindowChecked(server.conn, window).Check(); err != nil {
		t.Fatalf("unmap window: %v", err)
	}
}

// destroy destroys the window.
func (server *testServer) destroy(t *testing.T, window xproto.Window) {
	t.Helper()
	if err := xproto.DestroyWindowChecked(server.conn, window).Check(); err != nil {
		t.Fatalf("destroy window: %v", err)
	}
}

// resize changes the window's size.
func (server *testServer) resize(t *testing.T, window xproto.Window, width, height int) {
	t.Helper()
	err := xproto.ConfigureWindowChecked(server.conn, window,
		xproto.ConfigWindowWidth|xproto.ConfigWindowHeight, []uint32{uint32(width), uint32(height)}).Check()
	if err != nil {
		t.Fatalf("resize window: %v", err)
	}
}

// patternRed is the red value the test pattern has at (column, row). Green
// and blue differ from it at every pixel, so reading the wrong channel shows.
func patternRed(column, row int) uint8 {
	return uint8(column*3 + row*7 + 1)
}

// fill draws the test pattern over the whole of a mapped window. The server
// must use 32-bit little-endian pixels with red in bits 16-23, as Xvfb does
// at depth 24 on x86 and arm.
func (server *testServer) fill(t *testing.T, window xproto.Window, width, height int) {
	t.Helper()
	if server.setup.ImageByteOrder != xproto.ImageOrderLSBFirst {
		t.Fatalf("test pattern needs an LSB-first server, got byte order %d", server.setup.ImageByteOrder)
	}
	data := make([]byte, 0, width*height*4)
	for row := range height {
		for column := range width {
			red := patternRed(column, row)
			// Bytes of a little-endian 0x00RRGGBB pixel: blue, green, red, pad.
			data = append(data, red+128, ^red, red, 0)
		}
	}
	gc, err := xproto.NewGcontextId(server.conn)
	if err != nil {
		t.Fatalf("new graphics context id: %v", err)
	}
	if err := xproto.CreateGCChecked(server.conn, gc, xproto.Drawable(window), 0, nil).Check(); err != nil {
		t.Fatalf("create graphics context: %v", err)
	}
	defer xproto.FreeGC(server.conn, gc)
	err = xproto.PutImageChecked(server.conn, xproto.ImageFormatZPixmap, xproto.Drawable(window), gc,
		uint16(width), uint16(height), 0, 0, 0, server.screen.RootDepth, data).Check()
	if err != nil {
		t.Fatalf("draw test pattern: %v", err)
	}
}

// gameWindow makes a mapped Game Window of the given size, titled in both
// properties and filled with the test pattern.
func (server *testServer) gameWindow(t *testing.T, width, height int) xproto.Window {
	t.Helper()
	window := server.createWindow(t, server.root(), width, height)
	server.setTitle(t, window, "_NET_WM_NAME", gameTitle)
	server.setTitle(t, window, "WM_NAME", gameTitle)
	server.show(t, window)
	server.fill(t, window, width, height)
	return window
}

// openGame opens the Game Window through Open and closes it when the test
// ends.
func openGame(t *testing.T) Window {
	t.Helper()
	window, err := Open(gameTitle)
	if err != nil {
		t.Fatalf("Open(%q): %v", gameTitle, err)
	}
	if window == nil {
		t.Fatalf("Open(%q) gave no window and no error", gameTitle)
	}
	t.Cleanup(func() {
		if err := window.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return window
}

// wantNotFound fails the test unless err is ErrNotFound.
func wantNotFound(t *testing.T, window Window, err error) {
	t.Helper()
	if window != nil {
		_ = window.Close() // a found window is the failure; closing it is cleanup
		t.Errorf("Open gave a window, want none")
	}
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("Open error = %v, want ErrNotFound", err)
	}
}
