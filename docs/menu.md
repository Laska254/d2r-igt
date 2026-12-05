# Menu

A Menu is the character screen you reach through save & exit. With
`-menu-pause` (off by default) Game Time is paused while it is shown. After a
crash, or after the game was closed, d2r-igt also waits to see it before the rejoin's Loading Screen ends the
pause. Only 16:9 is checked.

## Known limit

At some window sizes d2r-igt does not recognise the character screen and treats
it as play. Then `-menu-pause` does not pause there, and after a crash Game Time
can stay paused although you have rejoined. A Run waiting for its Loading Screen
(a new Online Character) does not start if the crash came in between.

Cases found in tests on resized screenshots (other sizes may be affected too):

- With the default `-step`: a 960x540 game without a window border, with a long
  character list.
- With `-step 3`: 1600x900 Fullscreen with five to nine characters; 1664x936 and
  1728x972 Fullscreen; 960x540 in a window with a border.
- With `-step 4`: further sizes.

If this happens, leave `-step` at its default or use a lower value. At
1920x1080 Fullscreen the tested character screens are recognised at the default
`-step` and at `-step 3`.
