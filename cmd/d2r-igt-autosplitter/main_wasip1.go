//go:build wasip1

package main

import (
	"time"
	"unsafe"
)

//go:wasmimport env timer_get_state
func timerGetState() uint32

//go:wasmimport env timer_start
func timerStart()

//go:wasmimport env timer_reset
func timerReset()

//go:wasmimport env timer_pause_game_time
func timerPauseGameTime()

//go:wasmimport env timer_resume_game_time
func timerResumeGameTime()

//go:wasmimport env runtime_set_tick_rate
func runtimeSetTickRate(ticksPerSec float64)

//go:wasmimport env runtime_print_message
func runtimePrintMessage(ptr unsafe.Pointer, length uint32)

type runtimeTimer struct{}

func (runtimeTimer) State() TimerState { return TimerState(timerGetState()) }
func (runtimeTimer) Start()            { timerStart() }
func (runtimeTimer) Reset()            { timerReset() }
func (runtimeTimer) PauseGameTime()    { timerPauseGameTime() }
func (runtimeTimer) ResumeGameTime()   { timerResumeGameTime() }
func (runtimeTimer) Log(msg string) {
	if msg == "" {
		return
	}
	runtimePrintMessage(unsafe.Pointer(unsafe.StringData(msg)), uint32(len(msg)))
}

var (
	splitter = &Splitter{}
	reader   = NewStateReader("/mnt")
	timer    runtimeTimer
	started  bool
)

// update is called by the runtime on every tick.
//
//go:wasmexport update
func update() {
	if !started {
		// d2r-igt checks the game 20 times a second; 60 ticks keeps the added
		// delay under 17 ms without busy reading.
		runtimeSetTickRate(60)
		timer.Log("d2r-igt Auto Splitter started")
		started = true
	}
	splitter.Update(timer, reader.Read(time.Now(), timer.Log))
}

// main is never called: the module is built with -buildmode=c-shared, and the
// plugin calls the exported functions instead.
func main() {}
