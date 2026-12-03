//go:build !wasip1

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

// host imitates the LiveSplit auto-splitting runtime's timer.
type host struct {
	state    TimerState
	calls    []string
	logs     []string
	tickRate float64
}

func (h *host) take() []string {
	c := h.calls
	h.calls = nil
	return c
}

// TestWasmInRuntime builds the real auto splitter and runs it the way the
// auto-splitting runtime does: env imports for the timer, _initialize, then
// update every tick, with the host filesystem read-only at /mnt.
func TestWasmInRuntime(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a wasm module")
	}
	wasm := filepath.Join(t.TempDir(), "d2r-igt-autosplitter.wasm")
	build := exec.Command("go", "build", "-buildmode=c-shared", "-o", wasm, ".")
	build.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	code, err := os.ReadFile(wasm)
	if err != nil {
		t.Fatal(err)
	}

	root := t.TempDir() // stands in for the host's "/"
	statePath := filepath.Join(root, "run", "user", "1000", "d2r-igt", "state")
	setState := func(s string) {
		t.Helper()
		writeState(t, statePath, s+"\n", time.Now())
	}

	ctx := context.Background()
	r := wazero.NewRuntime(ctx)
	defer r.Close(ctx)
	wasi_snapshot_preview1.MustInstantiate(ctx, r)

	h := &host{}
	_, err = r.NewHostModuleBuilder("env").
		NewFunctionBuilder().WithFunc(func() uint32 { return uint32(h.state) }).Export("timer_get_state").
		NewFunctionBuilder().WithFunc(func() { h.calls = append(h.calls, "start"); h.state = Running }).Export("timer_start").
		NewFunctionBuilder().WithFunc(func() { h.calls = append(h.calls, "reset"); h.state = NotRunning }).Export("timer_reset").
		NewFunctionBuilder().WithFunc(func() { h.calls = append(h.calls, "pause") }).Export("timer_pause_game_time").
		NewFunctionBuilder().WithFunc(func() { h.calls = append(h.calls, "resume") }).Export("timer_resume_game_time").
		NewFunctionBuilder().WithFunc(func(r float64) { h.tickRate = r }).Export("runtime_set_tick_rate").
		NewFunctionBuilder().WithFunc(func(_ context.Context, m api.Module, ptr, n uint32) {
		b, _ := m.Memory().Read(ptr, n)
		h.logs = append(h.logs, string(b))
	}).Export("runtime_print_message").
		Instantiate(ctx)
	if err != nil {
		t.Fatal(err)
	}

	mod, err := r.InstantiateWithConfig(ctx, code, wazero.NewModuleConfig().
		WithStartFunctions("_initialize").
		WithFSConfig(wazero.NewFSConfig().WithReadOnlyDirMount(root, "/mnt")).
		WithSysWalltime().WithSysNanotime())
	if err != nil {
		t.Fatal(err)
	}
	if mod.ExportedMemory("memory") == nil {
		t.Fatal("no exported memory")
	}
	update := mod.ExportedFunction("update")
	if update == nil {
		t.Fatal("no exported update function")
	}
	tick := func() {
		t.Helper()
		if _, err := update.Call(ctx); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(want ...string) {
		t.Helper()
		if got := h.take(); !reflect.DeepEqual(got, want) && !(len(got) == 0 && len(want) == 0) {
			t.Fatalf("calls = %v, want %v", got, want)
		}
	}

	setState("playing\nrun=0")
	tick()
	if h.tickRate != 60 {
		t.Errorf("tick rate = %v, want 60", h.tickRate)
	}
	expect()

	h.state = Running
	tick()
	expect("pause", "resume")

	setState("loading\nrun=0")
	tick()
	expect("pause")
	setState("playing\nrun=0")
	tick()
	expect("resume")

	// d2r-igt saw a new character.
	setState("loading\nrun=1764490000123")
	tick()
	expect("reset", "start", "pause")
	setState("playing\nrun=1764490000123")
	tick()
	expect("resume")

	logs := strings.Join(h.logs, "\n")
	for _, want := range []string{"started", "following d2r-igt state at /mnt/run/user/1000/d2r-igt/state"} {
		if !strings.Contains(logs, want) {
			t.Errorf("logs missing %q:\n%s", want, logs)
		}
	}
}
