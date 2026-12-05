# Test data

## `dump/`

A frame dump as `-save-frames` writes it: `checks.csv` and one 8-bit grey PNG
per Check (`000001.png`, ...), each the logical frame of a Check: the red
values of the Game Window scaled to `detect.LogicalSize`, read at `-step 2`.

The frames were made from the reference screenshots in
`internal/detect/testdata` (same licences as there), by reading each through a
`detect.SampledFrame` at step 2. Check 4 is left out, as a failed Check is.

| Check | Frame | Made from | Shows |
|---|---|---|---|
| 1, 5, 7 | 160x90 | `1280x720-dark.png` | playing |
| 2 | 160x90 | `1280x720-logo.png` | Loading Screen (logo) |
| 3 | 160x90 | `1280x720-door.png` | Loading Screen (door) |
| 6 | 160x90 | `1920x1080-menu-select.png` | Menu |
| 8 | 160x94 | `1292x758-windowed-town-1.png` | playing, Windowed |
| 9 | 160x94 | `1292x758-windowed-menu.png` | Menu, Windowed |
| 10 | 160x90 | `1280x720-legacy.png` | Loading Screen (legacy graphics) |

The times are made up, 50 ms apart, as at the default `-interval`.
