# Phone View

The Phone View shows the OBS Timer on a phone on the same network: the
picture of your LiveSplit One source, refreshed about 10 times a second. It is
view-only; nothing on the phone can change the Timer or a Run.

## Set up

1. In OBS, turn on the WebSocket server: **Tools > WebSocket Server
   Settings > Enable WebSocket server**. d2r-igt reads the port and password
   from OBS's own settings, so you type neither.
2. Have a LiveSplit One source in OBS.
3. Start d2r-igt with `-phone`:

   ```sh
   d2r-igt -phone :16841
   ```

   With One-Click Start, add `-phone :16841` to the arguments of
   `d2r-igt launch`, before the game command.

4. d2r-igt logs the address to open, like `http://192.168.1.20:16841/`.
   In a terminal it also draws a QR code of that address under the line.
   `d2r-igt launch` logs to `$XDG_RUNTIME_DIR/d2r-igt/d2r-igt.log` unless
   `-log` says otherwise; no QR code goes into a log file.
5. Scan the QR code with the phone's camera, or type the address into the
   phone's browser. Typing `192.168.1.20:16841` is enough: you can leave out
   `http://` and the last `/`. A bookmark keeps working as long as the
   computer keeps its address.
6. Tap the page once, where it says **Tap to keep the screen on**. The line
   goes away and the screen stays on while the page is open, so you can leave
   the phone alone for a whole Run. No phone setting needs changing, and no
   sound is played. Music or a podcast playing on the phone pauses while the
   page keeps the screen on.

## Flags

| Flag | Meaning |
|---|---|
| `-phone <address>` | Serve the Phone View on this address, such as `:16841`. Off by default. |
| `-obs-source <name>` | The OBS source to show. Default: the first LiveSplit One source. |

## Privacy

The address has no password: anyone on your network can see the picture, and
the page is plain HTTP, so use it on your home network only. d2r-igt answers
only clients with a loopback, private or link-local address; every other
client gets "404 Not Found". A VPN that gives the phone another kind of
address (such as Tailscale's `100.64.0.0/10`) gets that answer too.

The page must also be opened by an IP address, `localhost` or a name ending in
`.local` (such as `mypc.local:16841`, if your network resolves it). Any other
host name gets "404 Not Found", so that a web page cannot point its own name at
your computer to read the picture (DNS rebinding).

## When something is wrong

The page shows the reason as text, and d2r-igt logs it once.

- **OBS's WebSocket server is off**: turn it on (step 1).
- **Cannot read OBS WebSocket settings**: d2r-igt reads them from
  `~/.config/obs-studio`. An OBS installed as a Flatpak keeps them elsewhere
  and is not supported yet.
- **No source found**: add a LiveSplit One source, or name a source with
  `-obs-source`.
- **The phone cannot open the page**: check that it is on the same network and
  that a firewall on the computer lets the port through. If d2r-igt warns that
  it found no LAN address, open `http://<address>:16841/` with the computer's
  address and your port.
- **The phone shows "404 page not found"**: open the address d2r-igt logs. A
  host name works only if it ends in `.local`; a name from your router such as
  `mypc.lan` or `mypc.home` does not.
- **The QR code does not scan or looks broken**: widen the terminal window so
  no line of it wraps, or type the address instead.
- **The screen turns off**: if the page says **Tap to keep the screen on**,
  tap it once. A phone lets the page keep the screen on only after a tap, so
  the line comes back after the page is reloaded, and may come back after you
  leave the browser or lock the phone.
- **Music or a podcast on the phone stops**: music playing on the phone pauses
  while the page keeps the screen on. To the phone, the page is playing media,
  even though it makes no sound.
