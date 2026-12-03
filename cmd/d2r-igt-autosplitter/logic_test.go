package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

type fakeTimer struct {
	state TimerState
	calls []string
	logs  []string
}

func (f *fakeTimer) State() TimerState { return f.state }
func (f *fakeTimer) Start() {
	f.calls = append(f.calls, "start")
	if f.state == NotRunning {
		f.state = Running
	}
}
func (f *fakeTimer) Reset() {
	f.calls = append(f.calls, "reset")
	f.state = NotRunning
}
func (f *fakeTimer) PauseGameTime()  { f.calls = append(f.calls, "pause") }
func (f *fakeTimer) ResumeGameTime() { f.calls = append(f.calls, "resume") }
func (f *fakeTimer) Log(msg string)  { f.logs = append(f.logs, msg) }

func (f *fakeTimer) take() []string {
	c := f.calls
	f.calls = nil
	return c
}

func expectCalls(t *testing.T, ft *fakeTimer, want ...string) {
	t.Helper()
	if got := ft.take(); !reflect.DeepEqual(got, want) && !(len(got) == 0 && len(want) == 0) {
		t.Fatalf("calls = %v, want %v", got, want)
	}
}

// live is a state from a running d2r-igt that has not started any run.
func live(loading bool) State { return State{Live: true, Loading: loading} }

func TestSplitterFollowsLoading(t *testing.T) {
	ft := &fakeTimer{state: NotRunning}
	s := &Splitter{}

	s.Update(ft, live(true))
	expectCalls(t, ft) // no Run, nothing to do

	ft.state = Running
	s.Update(ft, live(false))
	expectCalls(t, ft, "pause", "resume") // initialise game time
	s.Update(ft, live(false))
	expectCalls(t, ft)

	s.Update(ft, live(true))
	expectCalls(t, ft, "pause")
	s.Update(ft, live(true))
	expectCalls(t, ft)
	s.Update(ft, live(false))
	expectCalls(t, ft, "resume")

	ft.state = Paused // timer paused by the runner: game time still tracked
	s.Update(ft, live(true))
	expectCalls(t, ft, "pause")
}

func TestSplitterNewRunStartingOnLoadingScreen(t *testing.T) {
	ft := &fakeTimer{state: Running}
	s := &Splitter{}
	s.Update(ft, live(true))
	expectCalls(t, ft, "pause")

	ft.state = NotRunning // reset
	s.Update(ft, live(true))
	expectCalls(t, ft)

	ft.state = Running // next Run, still loading
	s.Update(ft, live(true))
	expectCalls(t, ft, "pause")
	s.Update(ft, live(false))
	expectCalls(t, ft, "resume")
}

func TestSplitterIgnoresEndedRun(t *testing.T) {
	ft := &fakeTimer{state: Running}
	s := &Splitter{}
	s.Update(ft, live(false))
	ft.take()

	ft.state = Ended
	s.Update(ft, live(true))
	expectCalls(t, ft)
}

func TestSplitterStartsRunForNewCharacter(t *testing.T) {
	ft := &fakeTimer{state: Running}
	s := &Splitter{}

	// A run ID present when the splitter first sees d2r-igt is old news.
	s.Update(ft, State{Live: true, Run: 100})
	expectCalls(t, ft, "pause", "resume")

	s.Update(ft, State{Live: true, Loading: true, Run: 200})
	expectCalls(t, ft, "reset", "start", "pause")
	s.Update(ft, State{Live: true, Loading: true, Run: 200})
	expectCalls(t, ft)
	s.Update(ft, State{Live: true, Run: 200})
	expectCalls(t, ft, "resume")

	// d2r-igt restarted: run ID back to 0, which never starts a run.
	s.Update(ft, State{Live: true, Run: 0})
	expectCalls(t, ft)
	s.Update(ft, State{Live: true, Loading: true, Run: 300})
	expectCalls(t, ft, "reset", "start", "pause")

	// Real-time mode: d2r-igt starts the run without pausing game time.
	s.Update(ft, State{Live: true, Run: 400})
	expectCalls(t, ft, "reset", "start", "pause", "resume")
	s.Update(ft, State{Live: true, Run: 400})
	expectCalls(t, ft)
}

func TestSplitterWithoutD2RIGT(t *testing.T) {
	ft := &fakeTimer{state: Running}
	s := &Splitter{}
	s.Update(ft, State{})
	expectCalls(t, ft, "pause", "resume") // Game Time runs normally
	s.Update(ft, State{})
	expectCalls(t, ft)
}

func TestParseState(t *testing.T) {
	for in, want := range map[string]State{
		"loading\nrun=1764490000123\n": {Live: true, Loading: true, Run: 1764490000123},
		"playing\nrun=0\n":             {Live: true},
		"playing\n":                    {Live: true}, // older d2r-igt
		"":                             {Live: true},
	} {
		if got := parseState(in); got != want {
			t.Errorf("parseState(%q) = %+v, want %+v", in, got, want)
		}
	}
}

func writeState(t *testing.T, path, content string, mod time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}

func TestStateReader(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "run", "user", "1000", "d2r-igt", "state")
	var logs []string
	log := func(m string) { logs = append(logs, m) }
	now := time.Now()

	r := NewStateReader(root)
	if st := r.Read(now, log); st != (State{}) {
		t.Fatalf("state without a state file = %+v", st)
	}

	writeState(t, path, "loading\nrun=5\n", now)
	// Rescans are rate limited.
	if st := r.Read(now.Add(time.Second), log); st.Live {
		t.Fatal("found the file before the rescan interval")
	}
	if st := r.Read(now.Add(rescanEvery), log); st != (State{Live: true, Loading: true, Run: 5}) {
		t.Fatalf("state after the file appeared = %+v", st)
	}

	writeState(t, path, "playing\nrun=5\n", now.Add(rescanEvery))
	if st := r.Read(now.Add(rescanEvery), log); st.Loading {
		t.Fatal("loading after state changed to playing")
	}

	writeState(t, path, "loading\nrun=5\n", now)
	if st := r.Read(now.Add(staleAfter+time.Second), log); st != (State{}) {
		t.Fatalf("stale state file = %+v, want State{}", st)
	}

	want := []string{
		"waiting for d2r-igt (no state file found)",
		"following d2r-igt state at " + path,
		"d2r-igt stopped updating its state; Game Time runs normally",
	}
	if !reflect.DeepEqual(logs, want) {
		t.Errorf("logs = %q, want %q", logs, want)
	}
}

func TestStateReaderPicksNewestFile(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	old := filepath.Join(root, "tmp", "d2r-igt", "state")
	fresh := filepath.Join(root, "run", "user", "1000", "d2r-igt", "state")
	writeState(t, old, "playing\n", now.Add(-time.Second))
	writeState(t, fresh, "loading\n", now)

	r := NewStateReader(root)
	if !r.Read(now, func(string) {}).Loading {
		t.Fatal("did not follow the newest state file")
	}
	if r.path != fresh {
		t.Errorf("path = %s, want %s", r.path, fresh)
	}
}

func TestStateReaderUnreadableFileIsMissing(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	// A directory where the file should be: Stat works, ReadFile fails.
	if err := os.MkdirAll(filepath.Join(root, "tmp", "d2r-igt", "state"), 0o755); err != nil {
		t.Fatal(err)
	}
	var logs []string
	r := NewStateReader(root)
	if st := r.Read(now, func(m string) { logs = append(logs, m) }); st != (State{}) {
		t.Fatalf("state = %+v, want State{}", st)
	}
	if len(logs) != 1 || logs[0] != "waiting for d2r-igt (no state file found)" {
		t.Errorf("logs = %q", logs)
	}
}

func TestStateReaderFileRemovedWhileFollowing(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "tmp", "d2r-igt", "state")
	now := time.Now()
	writeState(t, path, "loading\n", now)
	r := NewStateReader(root)
	if !r.Read(now, func(string) {}).Loading {
		t.Fatal("not following the file")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if st := r.Read(now, func(string) {}); st != (State{}) {
		t.Fatalf("state after removal = %+v", st)
	}
	writeState(t, path, "loading\n", now)
	if !r.Read(now.Add(rescanEvery), func(string) {}).Loading {
		t.Fatal("did not find the file again after the rescan interval")
	}
}

func TestSplitterResumesGameTimeWhenD2RIGTGoesAwayMidRun(t *testing.T) {
	ft := &fakeTimer{state: Running}
	s := &Splitter{}
	s.Update(ft, live(false))
	s.Update(ft, live(true))
	expectCalls(t, ft, "pause", "resume", "pause") // paused on a Loading Screen

	// The state goes stale or missing while Game Time is paused.
	s.Update(ft, State{})
	expectCalls(t, ft, "resume")
	s.Update(ft, State{})
	expectCalls(t, ft)
}

func TestSplitterKeepsTimerWhenD2RIGTReturnsWithSameRun(t *testing.T) {
	ft := &fakeTimer{state: Running}
	s := &Splitter{}
	s.Update(ft, State{Live: true, Run: 100})
	s.Update(ft, State{Live: true, Loading: true, Run: 200})
	ft.take()

	s.Update(ft, State{}) // d2r-igt goes away
	expectCalls(t, ft, "resume")
	s.Update(ft, State{Live: true, Run: 200}) // back with the same Run ID
	expectCalls(t, ft)                        // no reset, no start
	s.Update(ft, State{Live: true, Loading: true, Run: 200})
	expectCalls(t, ft, "pause")
}
