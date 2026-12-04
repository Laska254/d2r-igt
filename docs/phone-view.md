# Phone View

The Phone View shows the OBS Timer on a phone on the same network: the
picture of your LiveSplit One source, refreshed about once a second. It is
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

4. d2r-igt logs the address to open, like
   `http://192.168.1.20:16841/<token>/`. `d2r-igt launch` logs to
   `$XDG_RUNTIME_DIR/d2r-igt/d2r-igt.log` unless `-log` says otherwise.
5. Open that address on the phone. A bookmark keeps working: the token stays
   the same between starts.

## Flags

| Flag | Meaning |
|---|---|
| `-phone <address>` | Serve the Phone View on this address, such as `:16841`. Off by default. |
| `-obs-source <name>` | The OBS source to show. Default: the first LiveSplit One source. |

## Privacy

The address holds a random token, kept in `~/.config/d2r-igt/phone-token`.
Anyone on your network who has the address can see the picture, and the page
is plain HTTP, so use it on your home network only. To get a new address,
delete that file and restart d2r-igt.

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
  it found no LAN address, open the logged path at the computer's address.
- **The screen turns off**: tap the page once. Some browsers, or a power
  saving mode, only play the video that keeps the screen on after a tap.
