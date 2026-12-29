# Remote Windows notes

Pinky can mirror and operate a Windows PC on the same LAN through the Python services in `windows_remote/`. Pinky is a plain client: nothing extra is installed on the machine running Pinky, and its WebRTC viewer is pure Go (`pion/webrtc`) with no native WebRTC runtime or signaling server needed locally.

## How the two sides talk

| Side | Service | Protocol | Pinky uses it for |
| --- | --- | --- | --- |
| Control | `windows_remote/server.py --host 0.0.0.0 --port 5000 --token <token>` | TCP JSON-lines (`exec`, `get_file`, `put_file`), token plaintext | `Observe`, `Screenshot`, `Launch`, `RunWinApp` (`winapp ui` commands), and a fallback for `Tap`/`Type`/`Key` when WebRTC is not configured |
| Screen & input (preferred) | `windows_remote/signaling_server.py` + `windows_remote/screen_agent.py --signal http://<ip>:8080 --token <token>` | WebRTC (VP8 video + `"input"` DataChannel) through `internal/webrtcscreen` (pion/webrtc, pure Go) | `Stream` (complete VP8 frames) and pointer/keyboard/text input with video-relative coordinates |
| Screen (fallback) | `windows_remote/screen_agent.py --mjpeg-host 0.0.0.0 --mjpeg-port 9100` | HTTP `multipart/x-mixed-replace; boundary=frame` JPEG | `Stream` through `internal/mjpeg` when no signal URL is configured, and `Screenshot` fallback |

`screen_agent.py` serves both WebRTC and MJPEG by default (MJPEG on port 9100), so one invocation covers both paths. Pinky offers only VP8 in its SDP so aiortc answers with VP8 — the same codec the reference web viewer negotiates with Chrome. VP8 has no H.264 level limits or SPS/PPS reconfiguration: dynamic resolution changes carry their dimensions in the key frame, and decoding is software on Windows (no d3d11va artifacts). This was verified against a real `signaling_server` + `screen_agent` on the LAN.

## Preparing the remote Windows PC

1. Install `winapp` (Microsoft's Windows App Development CLI, `winget install Microsoft.winappcli`) on the PC, and make sure `winapp` is on `PATH` for the account that runs `server.py`. `winapp ui` uses UI Automation to inspect and drive the desktop. Without it, Pinky still reads the screen from the MJPEG stream (screenshots and x/y clicks work), but element trees, typing, keys and launching apps are unavailable.
2. Install Python dependencies from `windows_remote/requirements-webrtc.txt` (`aiortc`, `mss`, `numpy`, `av`, `websockets`, `fastapi`, `uvicorn`). The MJPEG path uses `mss` + `av` only.
3. Start the control server:

   ```powershell
   python server.py --host 0.0.0.0 --port 5000 --token "YourStrongToken"
   ```

4. Start the signaling server on one machine on the LAN:

   ```powershell
   python -m uvicorn signaling_server:app --host 0.0.0.0 --port 8080
   ```

5. Start the screen agent on each remote PC, pointing at the signaling server:

   ```powershell
   python screen_agent.py --signal http://<signal-host>:8080 --token "YourStrongToken"
   ```

   Use `--monitor 2` to pick another display, and `--mjpeg-port 0` to disable MJPEG. To run MJPEG-only without a signaling server, omit `--signal` and pass `--mjpeg-port 9100` instead.

## Adding the PC in Pinky

1. **Add phone › Add a remote Windows PC** (the link under the Android and iPhone tiles).
2. Fill in:
   - **Control address (host:port)**: `192.168.2.101:5000` — the address of `server.py`.
   - **Token**: the same `--token` passed to `server.py`.
   - **Signal URL (WebRTC screen & input)**: `http://192.168.2.101:8080` — the address of `signaling_server.py`. This enables the WebRTC mirror and DataChannel pointer/keyboard input with correct video-relative coordinates.
   - **Signal token (optional)**: leave blank to reuse the control token; set it only when the signaling server uses a different token.
   - **MJPEG screen URL (optional fallback)**: `http://192.168.2.101:9100` — only needed if you do not use a signal URL.
3. Click **Connect**. Pinky asks the PC for its hostname once and stores it as `hostname (host:port)` (falling back to `Windows PC (host:port)`), so several PCs stay distinguishable, and uses that hostname to match the right `screen_agent` in `/api/agents/list`. The entry is saved in `win-remote.json` next to Pinky's other data and comes back on restart; **Remove** deletes it, and the PC can be added back the same way. Repeat the steps to add another PC.

`WinRemoteConnector` (`internal/gateway/extras.go`), `cmd/pinky/providers.go` (`onlyWin` for `PINKY_DEVICES`), and `internal/driver/winremote` implement the provider side; gateway approval, policies, scopes and history apply as with any other device.

### Choosing the mirror's resolution

Pinky asks `screen_agent.py` for **1280x720** as the first control message when the WebRTC DataChannel opens for a PC that has no saved choice yet, and sends RTCP **REMB** bandwidth feedback so aiortc's VP8 encoder raises its bitrate from the 500 kbps default to 1.5 Mbps (its max). 1280x720 keeps capture, VP8 encoding and software decoding quick and fits within 1.5 Mbps, so clicks show up with less delay; a saved `1920x1080` (or another choice) from the **Stream resolution** menu still wins. To change the output size, open the **⋯** menu under the remote PC's mirror and pick **Stream resolution** (`Native (auto fit)`, `1920x1080`, `1600x900`, `1366x768`, `1280x720`, `1024x576`, `854x480`, `640x360`). Pinky sends `{"type":"control","action":"set_resolution","resolution":"…"}` over the WebRTC `"input"` DataChannel; `screen_agent.py` re-encodes at the chosen cap without a restart, and input coordinates stay aligned because they are relative to the video frame. The choice is saved per PC in `win-remote.json` and re-applied on reconnect and restart. This menu appears only for PCs added with a Signal URL (WebRTC), not for MJPEG-only or phones.

Note: `Native (auto fit)` resets the agent's preset to its `--max-width` cap (1280 by default), so pick `1920x1080` for full HD unless the agent was started with `--max-width 0`.

### Latency on the Windows mirror

- On the PC, `screen_agent.py` captures with `mss`, passes BGRA frames straight to PyAV (falling back to a BGR copy only if that path is unavailable), and encodes VP8 with an aiortc encoder tuned for real-time screen sharing: `VP8E_SET_CPUUSED=6`, 2 threads by default, optional `VPX_USAGE_REALTIME`. Override with environment variables `PINKY_VP8_CPU_USED` (`-16..16`, default `6`) and `PINKY_VP8_THREADS` (`1..16`, default `2`; 8 threads gave seconds-long encodes on a busy 16-core Windows VM with a second viewer, while 2 stayed around 12–22 ms/frame at 1280x720 and 1080p). `--fps` defaults to 30 and now really paces the WebRTC track (aiortc's base class hardcodes 30 fps); the MJPEG fallback stays at `min(--fps, 10)`.
- The agent logs `[Vp8Encoder] avg=…ms fps=… size=…x… cpu_used=… threads=…` and `[ScreenTrack] capture avg=…ms fps=… out=…x…` every 2 seconds, plus `[ScreenTrack] tuned VP8 encoder installed: …` at start-up, so its stdout shows whether capture or encoding is the bottleneck.
- In Pinky, the WebRTC viewer holds at most 8 frames ahead of the gateway and the gateway keeps a short queue (`vp8MaxQueueLen = 16`) for live VP8 viewers; when a viewer falls behind, the hub drops its queued pictures, waits for a key frame and asks the source through RTCP PLI. `internal/video.Player` still decodes older pictures (so VP8 references stay continuous) but skips converting or showing any packet that waited longer than `mirrorMaxAge = 200 ms` since its `driver.Packet.Arrived`, counting them in `Stats.Stale`. This keeps a click from being followed by a burst of stale frames, and queue delay is now part of what the player sees.

### Reconnects and the session race

`signaling_server.py` closes a session when its last viewer WebSocket disconnects, and `screen_agent.py` responds by closing all peers and re-registering under a new `session_id`. If a viewer's offer lands on a session the agent has just abandoned, the server accepts the offer but forwards nothing to the agent, so the viewer would otherwise hang until its open deadline with no answer and no `closed` message. `internal/webrtcscreen` watches `/api/agents/list` during the wait and fails fast when the agent's `session_id` changes; `Device.ensureViewer` then retries with a fresh session lookup. When a PC was added with only a Signal URL (no MJPEG fallback), `Stream` reports the WebRTC error directly instead of attempting to fetch an empty MJPEG URL.

### Reading the screen, replay, and the mouse wheel

- Once the WebRTC mirror is open, `Observe`, `Screenshot`, and the gateway's `FrameShooter` (`ScreenshotFromFrame`) reuse the live video frame and its dimensions instead of taking a slow `winapp ui screenshot` + `get_file` on every read. `winapp` whole-desktop capture stays as the fallback (cached Program Manager HWND, refreshed if stale) when no viewer is ready, and `Viewer.Snapshot` still answers when the control port is down. The cached frame's size matches the video-relative coordinates that `Touch`/`MouseClick`/`MouseScroll` use.
- Because Windows has no VP8 screen recording (below), replay shows step screenshots only. The first kept screenshot is shown on `phone_connect`, and a task that ends with `done` also shows a screenshot of its final screen on the `Finished: done` step (reusing the kept screenshot when the screen has not changed, otherwise one shot through `g.shotOf`). Android and iPhone have MP4 recordings and need no end screenshot.
- A mouse wheel or touchpad scroll on the Windows mirror sends a real `mouse_move` + `mouse_wheel` over the DataChannel (`MouseScroll`), with `wheelNotches` accumulating touchpad increments into whole notches. It never uses `TouchUp`, which on this driver is a left click and would otherwise hit buttons or switch apps. Phones keep the wheel-to-finger-swipe scroll.
- An agent can also right-click through `phone_tap` / `phone_batch` with `button:"right"` (MCP → `gateway.Action.Button` → `driver.MouseClicker.MouseClick`, the same DataChannel `mouse_click button:"right"` the person's right-click uses). `button` only accepts `"right"`, cannot be combined with `long_press` or `count`, and devices without `MouseClicker` return `driver.ErrUnsupported` rather than silently left-tapping. Approval and history describe it as "right-click" / "Right-clicked".

### Running `winapp ui` commands with `phone_winapp`

Agents can run `winapp ui` on the remote PC through one MCP tool, `phone_winapp { device?, args: string[] }`: `args` is the command and its options, one string per argument, without the leading `winapp ui`. The tool call goes through the normal gateway action pipeline (`gateway.Action{Tool: "winapp", WinApp: args}`), then `driver.WinAppRunner.RunWinApp` on the leased device, which `winremote.Device` implements. Each command is one `server.py` `exec` over a fresh TCP connection, as `Observe` and `Launch` are; nothing in the remote Python services changes.

Typical flow:

```json
phone_connect { "device": "10.184.36.12:5005", "task": "Open Smart Connect" }
phone_launch { "app": "C:\\Program Files\\Lenovo\\Ready For Assistant\\SmartConnect.exe" }
phone_winapp { "args": ["list-windows", "--json"] }
phone_winapp { "args": ["inspect", "-a", "Smart Connect"] }
phone_winapp { "args": ["click", "Name", "-a", "Smart Connect"] }
phone_release { "outcome": "done", "summary": "Clicked Name in Smart Connect." }
```

- **Opening apps** still uses `phone_launch`: `winapp ui` has no launch command. On a Windows PC `phone_apps` (`winremote.Device.Apps`) returns `driver.ErrUnsupported`; `resolveLaunch` first requires an absolute path with a drive letter (or UNC share) and refuses a bare display name with `invalid_argument` before touching the PC, so Windows never shows its "Windows cannot find …" dialog. The path is then passed as given; `Launch` runs `cmd /c start "" "<path>"` through `quoteCmd`, so a full `.exe` path with spaces works.
- **Finding the target.** Run `["list-windows", "--json"]` first: each window's `title` is the app name for `-a` and its `hwnd` is for `-w` (`-w` wins over `-a`). Pass a title with spaces as one argument exactly as it comes back, with no quote characters inside: `["click", "Name", "-a", "Smart Connect"]` becomes `winapp ui click Name -a "Smart Connect"` on the PC because `quoteCmd` wraps arguments that contain spaces or shell metacharacters in double quotes. Before clicking by `x,y` on the screen, call `["inspect", "-a", "<title>"]` to read the UIA control tree (control names, types and screen positions), so you aim at real controls instead of guessing from the picture; after a command changes the dialog or page, use `inspect` again. To bring a control into view use `["scroll-into-view", "<selector>", "-a", "<title>"]`, or `["scroll", "<selector>", "-a", "<title>", "--direction", "down"]` (`--to top|bottom`, `--wheel <n>`) to scroll an element; `phone_swipe` on Windows sends a mouse wheel with `direction` or `from`/`to` only and rejects `x`/`y` in its schema (`phone_tap` and `phone_pinch` take `x`/`y`).
- **Commands.** The 22 subcommands from `winapp ui --help` pass a whitelist check on the first argument. Read commands (allowed in read-only mode): `inspect`, `search`, `list-windows`, `get-focused`, `status`, `get-value`, `get-property`, `wait-for`, `screenshot`. Acting commands: `invoke`, `set-value`, `send-keys`, `click`, `focus`, `scroll`, `scroll-into-view`, `record`, `hover`, `drag`, `touch`, `pen`, `yield`. Other flags (`-a`/`--app`, `-w`/`--window`, `--json`, `--at`, `--root`, `--type`, `--class-name`, `--double`, `--right`, `--via send-input`, `--target`, `--verbatim`, `--direction`, `--to`, `--wheel`, `--wheel-horizontal`, `--duration-sec`, `--output`, …) pass through as `winapp ui` defines them. Argument combinations are checked by `winapp ui` itself: for example `wait-for` needs a `<selector>` (or `--type` / `--class-name`) before `-a <app>`, and its `--timeout` is in milliseconds (use `"5000"` for 5 s, kept under 30000); a missing selector returns `settled` with `winapp ui exited with code 1` and the CLI's stderr.
- **Validation** is shared in `internal/driver/winapp.go` (`ValidateWinApp`) and runs before the lease's device is touched: a known subcommand first; no `"`, `%`, NUL, CR or LF in any argument (cmd.exe would expand `%VAR%` inside quotes and does not treat `\"` as an escape); each argument at most 1024 characters; the whole command at most 1800 characters including the prefix and the quotes `quoteCmd` adds (the server's default `max_command_length` is 2048). `--allow-system-keys` (also `--allow-system-keys=…`, any case) is rejected: `send-keys --via send-input --allow-system-keys` could send `win+r` or `alt+f4` and leave the "only `winapp ui`" boundary.
- **Outcome.** The command's stdout is `Result.Output`, clipped at 64 KB on a UTF-8 boundary with `… (truncated)` appended; MCP renders it after the message and before the screen. A non-zero exit code is still a completed command (`settled`): the message says `winapp ui exited with code N`, and stderr is quoted (clipped at 2048 characters). When the remote server stops the command after its default 30 s `exec_timeout`, the partial stdout is still returned and the message says it timed out, with hints to keep `wait-for --timeout` under 30 s and give `record` a `--duration-sec`; files written by `screenshot` or `record` stay on the PC (Windows has no `phone_files`). A transport or auth failure is an ordinary action error (`uncertain` after the call may have started, or `unsupported` on phones).
- **Policy, approvals, history, screen.** The action is `policy.OpWinApp`; `policy.Input.WinAppRead` is set from `driver.WinAppReadOnly(args)`. In read-only mode acting commands return `blocked_by_policy` with rule `Read-only` (checked before an Ask rule could turn it into a question), while read commands run and still obey the person's rules. A rules.yaml entry `action: [winapp]` asks, and "Approve every action" covers `winapp`; the approval title is `Run winapp ui …?` and the digest includes the full argument list (`|args=[…]`), so an approval given for one command does not allow another. Because a Windows PC is `ScreenOnly`, every result still carries a screenshot of the screen, and history records the step as `phone_winapp` with text `Ran winapp ui click Name -a "Smart Connect"` and `{"args":[…]}` in its args.
- **Auth token for discovered PCs.** A PC found through signaling (not added by hand) uses the signaling token for its control connection too (`winremote.Provider.discover`); if `server.py --token` differs from the signaling token, `winapp ui` commands fail authentication. Add the PC by hand with its control token, or run both services with the same token.

### Device list and labels

The UI now calls the whole collection **devices** (zh-Hans 「设备」, en "Devices", ja 「デバイス」) rather than phones, since a Windows PC can be added alongside Android and iOS devices: "All devices", "Add device", "Which device?", and the Settings section intro "Devices this computer can reach." Breadcrumbs in instructions ("Settings › Devices", "Add device › …") follow the same names; phone-specific copy (Android/iPhone setup, virtual phones, PIN/Wi-Fi/restart) still says "phone". The entire **Web mirror / Web approvals** text family (`webMirror*` and `webApprovals*`, including the browser mirror and approval pages) also uses "device" ("Watch a device's screen", "Link for your device", "Which device is this browser on?", "Device screen · Pinky"), while keeping `iPhone`/`iPad`/`Android` proper names, `{phone}` placeholders and platform-specific browser instructions.

The device list is grouped by platform in sidebar, All devices, Settings, and the menu bar flyout, in order **Android → iOS → Windows** (`ui/group.go`: `deviceGroups`/`platformGroup`). iPhones and iPads are both in the iOS group, virtual devices follow their platform, empty groups are omitted, and a single platform still shows its heading. Each group has its own grid in All devices and a heading in the other views. `ask.go`'s native dropdown selector is ungrouped.

## What works and what does not

- **Works**: desktop mirror (no phone bezel, square corners, 16:9 until the stream reports its aspect), tap/click (left), right-click (context menu) and middle-click, mouse wheel and touchpad scrolling (real wheel gestures, no stray clicks), typing, keys, app launch by full `.exe` path (`phone_launch`), `winapp ui` commands through `phone_winapp` (`list-windows`, `inspect`, `click`, `invoke`, `set-value`, `send-keys`, `scroll`, …), screenshots, and agent control through the gateway's approval flow. With a signal URL, pointer/keyboard/text input travels over the WebRTC DataChannel using video-relative coordinates, so clicking the mirror lands on the right spot even when the video is scaled down from the monitor's native resolution. Right- and middle-click send a `mouse_click` with `button: "right"`/`"middle"` at the pointer (phones keep right-click = Back, middle-click = Home).
- **Not available**: `Swipe`/`Drag` from the agent is still mapped to a wheel gesture over the DataChannel (no true mouse-down drag on the Python side; horizontal wheel is not forwarded), app list (`phone_apps`), app install, logs, files (`driver.ErrUnsupported`), and Android/iOS navigation keys. `winapp ui` has no launch command: open apps with `phone_launch`.
- **WebRTC recording**: `internal/recording` accepts only Annex B H.264/HEVC, not VP8, so recording a Windows WebRTC screen is skipped with a warning. A task's step screenshots still work (the driver's `Screenshot` or `frameShot` decoding VP8 via `video.NewDecoder`).
- **Web mirror (VP8)**: `internal/webmirror` passes Windows WebRTC VP8 frames straight through to the browser's WebCodecs `VideoDecoder` (`codec: "vp8"`, no `description`), with key frame dimensions from `video.VP8FrameInfo`; H.264/HEVC devices keep their Annex B → length-prefixed path. So watching and controlling a Windows WebRTC device through Pinky's browser Web mirror works alongside iPhone/Android.
- `server.py`'s `exec` runs arbitrary shell commands with the shared token over plaintext TCP; the signaling server and MJPEG stream are plaintext HTTP. **Only run on a trusted LAN, use a strong token, and keep gateway approvals on.** The control token is stored in `win-remote.json` with `0600` permissions.

## Files

- `internal/driver/winremote/winremote.go` — provider, TCP JSON-lines client, `winapp ui` command mapping and `RunWinApp`, WebRTC/MJPEG `Stream`, `FrameShooter`, `Toucher`/`MouseClicker`/`MouseScroller`/`Tap`/`Type`/`Key` input, `Forgetter`.
- `internal/driver/winapp.go` — `winapp ui` subcommand whitelist, read-only classification, validation and command-line formatting shared by gateway and driver; `winapp_test.go` covers it.
- `internal/driver/driver.go` — shared `MouseClicker` and `MouseScroller` contracts, and `WinAppResult`/`WinAppRunner`; `internal/gateway/mouse.go` — gateway's desktop pointer and wheel input; `internal/gateway/rightclick_test.go` and `internal/mcp/rightclick_test.go` — agent right-click coverage.
- `internal/gateway/winapp.go`, `pipeline.go`, `winapp_test.go` — `phone_winapp` action: validation, `WinApp` action field, policy/approval/history wiring, output clipping and notes. `internal/policy/policy.go`, `engine.go`, `presets.go`, `winapp_test.go` — `winapp` op, read-only rule, approval presets. `internal/mcp/tools.go`, `render.go`, `winapp_test.go` — `phone_winapp` tool, output rendering and tests.
- `internal/webrtcscreen/` — pure Go pion/webrtc viewer, VP8 RTP depacketizer, key frame dimension parser, signaling client, DataChannel input.
- `internal/video/vp8.go` — shared `VP8FrameInfo` key frame / dimension parser used by `webrtcscreen` and `webmirror`.
- `internal/webmirror/codec.go` and `page.html` — H.264/HEVC Annex B conversion and VP8 pass-through for the browser Web mirror.
- `internal/mjpeg/mjpeg.go` — MJPEG multipart JPEG reader + `h264enc` encoder to Annex B H.264.
- `windows_remote/server.py`, `windows_remote/signaling_server.py`, `windows_remote/screen_agent.py` — the Python control, signaling and screen services.
- `ui/addwindows.go`, `ui/addphone.go`, `ui/pairing.go`, `ui/bezel.go`, `ui/format.go` — Add phone form, desktop bezel, Windows label.
- `ui/group.go` and `ui/group_test.go` — Android/iOS/Windows device grouping shared by the sidebar, All devices, Settings, and menu bar flyout.
