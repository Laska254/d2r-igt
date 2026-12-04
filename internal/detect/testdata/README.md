# Test screenshots

The first seven PNGs are the reference screenshots from the test suite of
[diablorun-d2r-client](https://github.com/DiabloRun/diablorun-d2r-client),
the Diablo.run client. They are copied unchanged so Load Removal is checked
against the same cases Diablo.run uses.

License: MIT, Copyright (c) Leede OÜ; the full text is in the Diablo.run section of
[LICENSE](../../../LICENSE).

| File | Shows | Graphics |
|---|---|---|
| `1280x720-door.png` | Loading Screen | current |
| `1280x720-logo.png` | Loading Screen | current |
| `1280x720-legacy.png` | Loading Screen | legacy |
| `1280x720-dark.png` | playing | current |
| `2560x1440-4-tick-screen-space-door.png` | Loading Screen | current |
| `2560x1440-4-tick-screen-space-black-logo.png` | Loading Screen | current |
| `2560x1440-4-tick-screen-space-dark-area.png` | playing | current |

The file name starts with the size of the Game Window in pixels.

## d2r-lrt-windows captures

Six more 16:9 captures at 2560x1440 and 3840x2160, from the `test/` folder of
[d2r-lrt-windows](https://github.com/Diablo-Speedrunning-Tools/d2r-lrt-windows)
at commit `fe8f083`, copied unchanged.

License: MIT, Copyright (c) 2026 Diablo Speedrunning Tools contributors; the
full text is in the d2r-lrt-windows section of [LICENSE](../../../LICENSE).

| File | Shows | Graphics |
|---|---|---|
| `2560x1440-door.png` | Loading Screen | current |
| `2560x1440-logo.png` | Loading Screen | current |
| `3840x2160-door.png` | Loading Screen | current |
| `3840x2160-door-closed.png` | Loading Screen, first door frame (doorway still dark) | current |
| `3840x2160-legacy.png` | Loading Screen | legacy |
| `3840x2160-logo.png` | Loading Screen | current |

Their other test images are left out: the 1920x1080 ones are resizes of the
3840x2160 ones, the 1920x1200 and 2048x1536 ones are letterboxed by hand, and
the 1280x720 and `2560x1440-4-tick-*` ones are already above.

## Menu captures

The user's own captures of D2R 3.4.95032 at 1920x1080, current graphics.

| File | Shows | Graphics |
|---|---|---|
| `1920x1080-menu-empty.png` | Menu: character screen, empty Offline list | current |
| `1920x1080-menu-select.png` | Menu: character screen with a character selected (what a Run sees after save & exit) | current |

## Windowed captures

The user's own captures of D2R 3.4.95032 in Windowed mode under
Proton-CachyOS, current graphics, via the menutrap helper: the whole X11
window, the game inside Wine's own border and title bar. Each town capture was
once called a Menu by Classify while the player walked in town; the two
character screens are Menus.

| File | Shows | Graphics |
|---|---|---|
| `1292x758-windowed-town-1.png` to `-4.png` | playing: town, Windowed 1280x720 inside the Wine frame | current |
| `1612x938-windowed-town-1.png` to `-3.png` | playing: town, Windowed 1600x900 inside the Wine frame | current |
| `1292x758-windowed-menu.png` | Menu: character screen, Windowed 1280x720 inside the Wine frame; source: the user's capture via menushot, D2R 3.4.95032 under Proton-CachyOS | current |
| `1612x938-windowed-menu.png` | Menu: character screen, Windowed 1600x900 inside the Wine frame; source: the user's capture via menushot, D2R 3.4.95032 under Proton-CachyOS | current |
| `1292x758-windowed-menu-anim-1.png` to `-6.png` | Menu: character screen, Windowed 1280x720 inside the Wine frame, animated scene: six different moments of the idle animation, untouched Offline list with the character standing; source: the user's captures via `menutrap -keep missed` | current |
