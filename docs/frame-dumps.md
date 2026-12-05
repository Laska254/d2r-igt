# Recording and replaying Checks

A screenshot rarely catches every step of a Loading Screen. d2r-igt can record
what each Check saw and replay the recording later without the game.

## Record

```sh
d2r-igt -save-frames /tmp/dump
```

Play through the part you want to catch, then stop d2r-igt with Ctrl-C. Load
Removal works as usual while it records. `d2r-igt launch` takes
`-save-frames` too.

The folder holds:

- one PNG per Check (`000001.png`, ...): the grey picture the Check judged,
  the red channel of the Game Window scaled to at most 160 pixels a side;
- `checks.csv`: one line per Check with its number, time, frame size and
  answer (`Loading Screen`, `Menu` or `playing`). A Menu is listed even
  without `-menu-pause`.

A failed Check leaves a gap in the numbers.

Recording reads the whole frame at every Check, so it makes Checks costly: use
it to tune detection, not for ranked Runs. It also fills the disk, with about
20 frames a second at the default `-interval`.

d2r-igt never overwrites a recording. Give each recording its own folder.

- A folder that already holds a `checks.csv` is refused: d2r-igt stops with
  exit code 1 before it does anything else, so a d2r-igt already running goes
  on and the game is not started.
- A frame file that is already there (left by a recording whose `checks.csv`
  you moved or deleted) is left as it is. That Check is not recorded, the log
  warns that the frame cannot be saved, and Load Removal goes on.
- If d2r-igt stops without having recorded a Check, it removes the
  `checks.csv` it created, so the same command works again.

## Replay

```sh
d2r-igt -replay-frames /tmp/dump
```

This runs the detection of the d2r-igt you start over the recorded frames and
prints the first Check, then each Check where the answer changes:

```text
Check 1 at 2026-12-04T10:00:00+01:00: playing
Check 2 at 2026-12-04T10:00:00.05+01:00: Loading Screen
Check 5 at 2026-12-04T10:00:00.2+01:00: playing
```

After a change to the detection, build d2r-igt again and replay the same
folder to see what it answers now. The `screen` column of `checks.csv` keeps
what was answered while recording. A missing or broken recording ends with an
error and exit code 1.

## Turn a frame into a test screenshot

A recorded PNG can be used as a test screenshot as it is: scaling it for a
Check changes nothing.

1. Find the Check that was answered wrongly, by its number or time.
2. Copy its frame under a name that starts with its size and says what it
   shows:

   ```sh
   cp /tmp/dump/000123.png internal/detect/testdata/160x90-door-opening.png
   ```

3. Add the file to `internal/detect/testdata/README.md`: what it shows, the
   graphics, and where you recorded it. Say that it is a logical frame from a
   frame dump, so the size in its name is not the size of the Game Window, and
   give the Game Window size (the log's `found the Game Window` line) and the
   Display Mode you recorded it at.
4. Add a test for it in `internal/detect`, for example in a new file
   `dumped_test.go`, with the answer it should give (`LoadingScreen`, `Menu`
   or `Playing`):

   ```go
   package detect

   import "testing"

   func TestClassifyDoorOpening(t *testing.T) {
   	frame := downscale(t, loadRed(t, "160x90-door-opening.png"))
   	if got := Classify(frame); got != LoadingScreen {
   		t.Errorf("Classify = %v, want LoadingScreen", got)
   	}
   }
   ```

5. Run it:

   ```sh
   go test ./internal/detect/ -run TestClassifyDoorOpening
   ```

The checks that count how many pixels a Check reads are meant for full-size
screenshots: do not run a recorded frame through them (`classifyShot`).
