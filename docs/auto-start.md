# Auto Start

Creating a character resets your Timer and starts a new Run. Auto Start is on
by default; turn it off with `-autostart=false`.

## Offline Characters

The Run starts as soon as the character is created, with Game Time paused. Game
Time starts when the Loading Screen after creation ends.

## Online Characters

Creating an Online Character takes you to the lobby, so no Run starts yet. Wait
there as long as you like and click Play: the Run starts at that Loading
Screen, and Game Time starts when it ends. Lobby time never counts.

Until then, the next Loading Screen d2r-igt sees starts the Run, even if you
join with another character. If you create an Offline Character instead, its
Run starts and the Online Character no longer starts one. Restarting d2r-igt
also forgets it.

## What starts nothing

- Characters that are already there when d2r-igt starts.
- Three or more Online Characters appearing at the same moment, as on your
  first login on a computer.
- Shared stash tabs.

One limit: if your account has only one or two Online Characters, your first
login on a computer (or after wiping the Save Folder) looks like creating them.
The next Loading Screen then starts a Run; to avoid that, restart d2r-igt after
logging in and before you click Play. In Real Time mode the Run starts at once.

## During a Run

Creating any character, a mule too, ends the current Run: an Offline Character
at once, an Online Character at the next Loading Screen.

## Save Folder

d2r-igt looks for new characters by listing the names in your Save Folder; it
never opens the files. It finds the usual Save Folders by itself. If yours is
elsewhere, name it with `-saves`.
