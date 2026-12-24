# Python Remote Command Server/Client (Windows to Windows)

A simple and stable implementation using only Python standard library.

## 1. Files

- `server.py`: runs on remote Windows machine, executes commands from client.
- `client.py`: runs on another Windows machine, sends commands and prints results.
- `remote_client.py`: Python wrapper class for persistent remote connection and winapp UI operations.

## 2. Requirements

- Python 3.12+
- Network reachable between the two machines (IP + port)
- Open firewall port on server machine (default 5000)

## 3. Start Server (remote machine)

```powershell
cd d:\pinky\windows_remote
python server.py --host 0.0.0.0 --port 5000 --token "YourStrongToken"
```

Optional parameters:
- `--exec-timeout 30` command timeout seconds
- `--max-command-length 2048` max command length
- `--max-file-size 20971520` max downloadable file size in bytes (default 20MB)
- `--log-level INFO`

## 4. Use Client (local machine)

Interactive mode:

```powershell
cd cd d:\pinky\windows_remote
python client.py --host <SERVER_IP> --port 5000 --token "YourStrongToken"
```

Single command mode:

```powershell
python client.py --host <SERVER_IP> --port 5000 --token "YourStrongToken" --command ipconfig
```

Single command mode with parameters (no extra quoting needed):

```powershell
python client.py --host <SERVER_IP> --port 5000 --token "YourStrongToken" --command winapp ui list-windows
```

Pull file from server:

```powershell
python client.py --host <SERVER_IP> --port 5000 --token "YourStrongToken" --get-file "C:\\temp\\report.txt"
```

Pull file and save to a custom local path:

```powershell
python client.py --host <SERVER_IP> --port 5000 --token "YourStrongToken" --get-file "C:\\temp\\report.txt" --save-as ".\\downloads\\report_copy.txt"
```

## 5. Use RemoteClient in Python

```python
from remote_client import RemoteClient

win_client = RemoteClient("192.168.2.101:5005", token="YourStrongToken")

# Execute a raw remote command string
raw_result = win_client.execute(
  'winapp ui inspect pn-smartconnect-49ff -i --depth 12 --app "Smart Connect"'
)
print(raw_result["stdout"])

# Execute a raw command and parse stdout JSON automatically
json_result = win_client.execute(
  'python -c "import json; print(json.dumps({\"ok\": true, \"value\": 12}))"',
  json_output=True,
)
print(json_result["value"])

# Click UI element
win_client.click("Decline", app="Smart Connect")

# Send key combos / named keys
win_client.send_keys(
  "ctrl+a delete",
  app="Smart Connect",
  target="emailInput",
)

# Send plain text literally (no key token parsing)
win_client.send_text(
  "D:\\pinky\\windows_remote\\test.txt",
  app="Select files",
  target="File name:",
  via="send-input",
)

# Run any winapp ui command through the wrapper
result = win_client.list_windows(app="Smart Connect")
print(result["stdout"])

# Take screenshot on remote machine, then download it locally
image_path = win_client.screenshot(
  "Send Files",
  app="Smart Connect",
  save_as="./downloads/send_files.png",
)
print(image_path)

win_client.close()
```

Common methods:
- `execute(command, json_output=False)`
- `get_file(remote_path, save_as=None)`
- `click(selector, app=None, window=None)`
- `invoke(selector, app=None, window=None)`
- `set_value(selector, value, app=None, window=None)`
- `send_keys(keys, app=None, window=None, target=None, via=None, verbatim=False, allow_system_keys=False)`
- `send_text(text, app=None, window=None, target=None, via=None)`
- `wait_for(selector, app=None, timeout_ms=5000)`
- `list_windows(app=None)`
- `screenshot(selector=None, app=None, save_as=None)`

## 6. Protocol

- Request JSON:
  - Command execution: `{"token":"...","action":"exec","command":"..."}`
  - File download: `{"token":"...","action":"get_file","path":"C:\\path\\to\\file"}`
- Response JSON includes:
  - `ok`
  - `exit_code`
  - `stdout`
  - `stderr`
  - `timed_out`
  - `error`
  - `content_b64` (for `get_file` action)

## 7. Security Notice

This demo executes raw shell commands on server. Use only in trusted internal environments.

Recommended hardening for production:
- Restrict server bind address to specific interface.
- Use VPN or private network.
- Add IP allowlist.
- Replace plain TCP with TLS.
- Replace raw command execution with a predefined command whitelist.

## 8. WebRTC Device List Mode

The browser workflow is now device-driven:
- `screen_agent.py` auto-registers itself with the signaling server.
- The browser automatically polls the online device list.
- Clicking a device card creates or reuses the device's shared session.
- Multiple browsers can view the same device concurrently and share the same session.
- When the last browser disconnects, the shared session is closed and recycled.

New files:
- `signaling_server.py`: signaling API + WebSocket relay
- `screen_agent.py`: remote-side WebRTC agent skeleton
- `session_manager.py`: in-memory session lifecycle
- `input_bridge.py`: input event bridge skeleton
- `web/index.html`, `web/app.js`, `web/style.css`: minimal browser client
- `requirements-webrtc.txt`: dependencies

Install dependencies:

```powershell
cd d:\pinky\windows_remote
python -m pip install -r requirements-webrtc.txt
```

Start signaling server:

```powershell
cd d:\pinky\windows_remote
python -m uvicorn signaling_server:app --host 0.0.0.0 --port 8080
```

Create session (from any terminal):

```powershell
curl -X POST "http://127.0.0.1:8080/api/session/create" -H "Content-Type: application/json" -d "{\"token\":\"YourStrongToken\",\"target_host\":\"windows-remote\"}"
```

Start remote screen agent (remote Windows machine):

```powershell
cd d:\pinky\windows_remote
python screen_agent.py --signal http://<SIGNAL_HOST>:8080 --token YourStrongToken
```

If the browser showing the remote screen is on the same Windows desktop being captured, you will see a recursive "screen inside screen" effect. To avoid that, open the browser on a different machine, or capture a different monitor:

```powershell
python screen_agent.py --signal http://<SIGNAL_HOST>:8080 --token YourStrongToken --session-id <SESSION_ID> --monitor 2
```

Open browser client:

```text
http://<SIGNAL_HOST>:8080/web/index.html
```

Remote-machine connectivity checklist (important):
- Do not open browser with `http://127.0.0.1:8080` when agent runs on another machine. Use LAN IP, for example `http://10.98.84.164:8080/web/index.html`.
- Pure LAN mode (no STUN/TURN): set browser `ICE Servers (JSON)` to `[]`, and start agent without `--ice-server`.
- The device list shows `ip`, `session`, `state`, and `last heartbeat` so you can see whether the agent is alive.
- Ensure both machines can reach each other on UDP ports used by WebRTC (ephemeral high ports). If restricted, provide a TURN server.

Start agent in pure LAN mode:

```powershell
python screen_agent.py --signal http://<SIGNAL_HOST>:8080 --token YourStrongToken --session-id <SESSION_ID>
```

If you omit `--session-id`, the agent auto-registers and creates or reuses a shared session for the local device.

Start agent with explicit ICE servers (repeatable):

```powershell
python screen_agent.py --signal http://<SIGNAL_HOST>:8080 --token YourStrongToken --session-id <SESSION_ID> --ice-server stun:stun.l.google.com:19302 --ice-server stun:stun1.l.google.com:19302
```

If your network blocks peer-to-peer UDP, use TURN (replace with your own):

```powershell
python screen_agent.py --signal http://<SIGNAL_HOST>:8080 --token YourStrongToken --session-id <SESSION_ID> --ice-server turn:YOUR_TURN_HOST:3478
```

Current status of this MVP skeleton:
- Signaling routes are runnable.
- Browser page can create sessions and exchange signaling messages.
- Input events are sent to DataChannel and logged by `input_bridge.py`.
- Existing TCP features (`server.py`/`client.py`/`remote_client.py`) are untouched.

Next step to make full screen streaming work:
- Implement real video track capture/encoding in `screen_agent.py` using aiortc + screen capture source.
