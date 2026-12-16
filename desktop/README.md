# HomeFlix desktop app

A native desktop app for HomeFlix, built with [Tauri 2](https://tauri.app) (Rust).
It opens your HomeFlix web app in its own dark, chrome-free window and adds what
a browser tab can't: it finds the server by itself, sits in the menu bar, posts
notifications for new titles, and answers the keyboard's media keys.

The app ships no HomeFlix screens of its own. It loads the live web app from your
server, so every web change (and the server's automatic updates) shows up in the
app at once, with no app update.

## What you get

| Feature | How it works |
| --- | --- |
| Finds the server | Tries the last address, then broadcasts `HOMEFLIX_DISCOVER_V1` to UDP 8253 like the TV app ([docs/LAN_DISCOVERY.md](../docs/LAN_DISCOVERY.md)). One server answers: it connects. Several: you pick. None: you type the address. |
| Native window | macOS: no title bar, the window buttons sit over the page, drag the window from the top bar, double-click it to zoom. Dark from the first frame, no white flash. Size, position and full screen are remembered. |
| Branded launch | A HomeFlix splash while it connects, and a server picker with the HomeFlix look. |
| Menus (macOS) | HomeFlix, Edit, View, Go, Playback and Window menus. See the shortcuts below. |
| Menu bar / tray icon | Open HomeFlix, Play/Pause, Search, New Arrivals, Continue Watching, alert and media-key switches, Change Server, Quit. Closing the window keeps HomeFlix in the menu bar; Quit ends it. |
| New-title alerts | Every minute it checks `/api/library/version`; when it changes (and every 10 minutes anyway, for ISP arrivals) it reads `/api/notifications` and posts a notification for each new movie or episode. A fresh install stays quiet about what's already there. |
| Media keys and Now Playing | Play/pause, next (+10 s) and previous (−10 s) control the video that's playing. The page also gives the system's media controls (Now Playing on macOS, the media overlay on Windows) the title and position, where the system web view passes them on. |
| Desktop look | Scrollbars hidden and room made for the window buttons, by a small script the app adds to each page. The web app itself is unchanged. |

### Keyboard shortcuts (macOS)

| Shortcut | Action |
| --- | --- |
| ⌘F | Search |
| ⌘, | Settings |
| ⌘1 to ⌘8 | Home, Movies, TV Shows, New & Popular, My List, Library, Trailers, Live TV |
| ⇧⌘N | Notifications |
| ⌘[ / ⌘] | Back / Forward |
| ⌘R | Reload |
| ⌃⌘F | Full screen |
| ⇧⌘S | Change server |
| ⌘0 | Show the HomeFlix window |
| ⌘H / ⌘Q | Hide / Quit |

## Build and run on a Mac

You need macOS 11 or later.

1. Install Apple's command line tools (skip if you already have Xcode):

   ```sh
   xcode-select --install
   ```

2. Install Rust, then add both Mac chip types so you can make one app for Apple silicon and Intel:

   ```sh
   curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh
   source "$HOME/.cargo/env"
   rustup target add aarch64-apple-darwin x86_64-apple-darwin
   ```

3. Install Node.js 18 or later (for the Tauri command line tool), for example with `brew install node`.

4. Get the code and install the Tauri tool:

   ```sh
   git clone https://github.com/azad25/homeflix-wifi.git
   cd homeflix-wifi
   git checkout claude/project-thread-oj17we
   cd desktop
   npm install
   ```

5. Try it without building an app (opens the window straight away):

   ```sh
   npm run dev
   ```

6. Build the app:

   ```sh
   npm run build:mac      # one app for Apple silicon and Intel
   # or: npm run build    # just this Mac's chip, faster
   ```

   The app and an installer disk image end up in
   `src-tauri/target/universal-apple-darwin/release/bundle/` (`macos/HomeFlix.app` and `dmg/HomeFlix_0.1.0_universal.dmg`).
   With plain `npm run build` they're in `src-tauri/target/release/bundle/`.

7. Drag **HomeFlix.app** into **Applications** and open it.

The first time it runs, macOS asks two things. Say **Allow** to both:

- **Find devices on your local network**: needed to find the server.
- **Notifications**: needed for new-title alerts.

If the media keys don't respond, open **System Settings > Privacy & Security > Accessibility**
(or **Input Monitoring**), and turn HomeFlix on.

If it doesn't find the server by itself, type `192.168.0.109:3008` on the connect screen.
To switch servers later: **HomeFlix > Change Server…** (⇧⌘S) or the menu bar icon.

### Signing

- **As built:** the app is ad-hoc signed (`"signingIdentity": "-"` in `src-tauri/tauri.conf.json`).
  It runs on the Mac that built it with no extra steps.
- **With your own Apple ID:** add your Apple ID in **Xcode > Settings > Accounts** and create an
  "Apple Development" certificate there. Then build with it:

  ```sh
  security find-identity -v -p codesigning      # copy the "Apple Development: …" name
  APPLE_SIGNING_IDENTITY="Apple Development: Your Name (TEAMID)" npm run build:mac
  ```

- **For other people's Macs without warnings:** that needs a paid Apple Developer Program
  membership, a "Developer ID Application" certificate and notarization. Tauri does both when
  `APPLE_SIGNING_IDENTITY`, `APPLE_ID`, `APPLE_PASSWORD` (an app-specific password) and
  `APPLE_TEAM_ID` are set. See [Tauri's macOS signing guide](https://v2.tauri.app/distribute/sign/macos/).

### Ready-made build from GitHub

`.github/workflows/desktop-app.yml` builds the universal disk image (Apple silicon and Intel,
macOS 11 or later) on GitHub's Mac machines for every push that changes `desktop/`, and puts it
on the prerelease `desktop-v<version>`:
<https://github.com/azad25/homeflix-wifi/releases/tag/desktop-v0.1.0>. The same file is also
attached to each run under **Actions** as **HomeFlix-macOS**.

Install: open the `.dmg` and drag HomeFlix to Applications. The app is ad-hoc signed, not
notarized, so macOS blocks the first launch:

- **macOS 15 Sequoia or later:** open HomeFlix, choose **Done** on the warning, then go to
  **System Settings > Privacy & Security**, scroll to Security, click **Open Anyway** next to
  HomeFlix, and confirm with your password.
- **macOS 14 or earlier:** right-click HomeFlix in Applications, choose **Open**, then **Open**.
- Either way, this also works from Terminal:

  ```sh
  xattr -dr com.apple.quarantine /Applications/HomeFlix.app
  ```

After that it opens normally. On the first connect macOS asks to let HomeFlix find devices on
the local network (say **Allow**, or discovery and playback fail), and later asks about
notifications.

## Windows and Linux

The same code builds there with `npm run build` (on Linux, install the
[Tauri system packages](https://v2.tauri.app/start/prerequisites/#linux) first). The window keeps
the normal title bar, the tray icon carries the menu, and there's no app menu bar.
On Linux under X11 the media keys can't be grabbed, so they do nothing there; the menu and tray Play/Pause still work.

## How it fits together

```
desktop/
  ui/                    connect screen: splash, server picker, address field
  src-tauri/
    src/lib.rs           window, connect commands, media keys, startup
    src/discovery.rs     UDP 8253 discovery (same protocol as the TV app)
    src/watcher.rs       new-title alerts
    src/menus.rs         macOS menus and the tray icon
    src/config.rs        settings.json (server address, switches)
    desktop.js           added to every page: desktop look, window dragging, media controls
    Info.plist           allows plain http on the home network; Local Network prompt text
    tauri.conf.json      window, bundle and icon settings
```

- Settings live in `~/Library/Application Support/com.homeflix.desktop/settings.json` on macOS.
- Pages from the server can only drag and zoom the window. They can't reach anything else in the
  app; the connect commands work only on the built-in connect screen.
- Plain `http://` is allowed for home-network addresses (`NSAllowsLocalNetworking`). A public
  `http://` domain would be blocked on macOS; use https there.
- The app checks for new titles by polling. It doesn't join the cast WebSocket, because the server
  lists every connection there as a TV you can cast to.
- The HomeFlix server has no sign-in, so the app is exactly as open as a browser on the same network.

## Checks

```sh
cd desktop/src-tauri
cargo test      # discovery reply parsing + a loopback UDP round trip, address handling, alert parsing
```
