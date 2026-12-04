# d2r-igt

Load Removal and Auto Start for Diablo II: Resurrected speedruns. `d2r-igt`
watches the Game Window, pauses Game Time during every Loading Screen, and
starts a new Run when you create an Offline Character. Optionally
(`-menu-pause`, off by default) it also pauses Game Time on the character
screen after save & exit. If the game crashes or is closed, Game Time stays
paused until the next Loading Screen after you rejoin. It works with every
LiveSplit Timer: LiveSplit, LiveSplit One, and the LiveSplit One plugin in OBS.

**Status:** early development; nothing works yet.

Documentation: [`docs/`](docs/README.md).

Loading Screen detection is a port of
[Diablo.run's client](https://github.com/DiabloRun/diablorun-d2r-client)
(MIT, Copyright (c) Leede OÜ). License: [MIT](LICENSE).
