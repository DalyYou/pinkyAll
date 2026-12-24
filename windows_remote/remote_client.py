import base64
import json
import logging
from pathlib import Path
import socket
import subprocess
import threading
from datetime import datetime
log = logging.getLogger(__name__)

class RemoteClientError(Exception):
    pass


class RemoteCommandError(RemoteClientError):
    """Represents an error that occurred while executing a remote command."""
    def __init__(self, command: str, response: dict):
        self.command = command
        self.response = response
        error = response.get("error") or response.get("stderr") or "Remote command failed"
        super().__init__(f"{command}: {error}")


class RemoteClient:
    """A client for communicating with a remote server over TCP for Windows."""
    def __init__(self, address: str, token: str, timeout: int = 30, auto_connect: bool = True):
        self.host, self.port = self._parse_address(address)
        self.token = token
        self.timeout = timeout
        self._socket: socket.socket | None = None
        self._reader = None
        self._lock = threading.Lock()
        if auto_connect:
            self.connect()

    def connect(self) -> None:
        """Establish a TCP connection to the remote server."""
        if self.is_connected:
            return
        sock = socket.create_connection((self.host, self.port), timeout=self.timeout)
        sock.settimeout(self.timeout)
        self._socket = sock
        self._reader = sock.makefile("rb")

    def close(self) -> None:
        """Close the TCP connection to the remote server."""
        if self._reader is not None:
            self._reader.close()
            self._reader = None
        if self._socket is not None:
            self._socket.close()
            self._socket = None

    @property
    def is_connected(self) -> bool:
        """Check if the client is currently connected to the server."""
        return self._socket is not None and self._reader is not None

    def __enter__(self):
        """Enter the runtime context related to this object. This is used in a with statement to ensure that resources are properly managed."""
        self.connect()
        return self

    def __exit__(self, exc_type, exc, tb) -> None:
        """Exit the runtime context and close the connection."""
        self.close()

    def send_request(self, payload: dict, wait_output: bool = True) -> dict:
        """Send a JSON request; optionally return before reading remote output."""
        self.connect()
        safe_payload = {
            key: "<base64>" if key == "content_b64" else value
            for key, value in payload.items()
        }
        wire = json.dumps(payload, ensure_ascii=False) + "\n"

        with self._lock:
            try:
                assert self._socket is not None
                assert self._reader is not None
                self._socket.sendall(wire.encode("utf-8"))
                log.info("Sent request: %s", safe_payload)
                if not wait_output:
                    return {}
                line = self._reader.readline(64 * 1024 * 1024 + 1)
                if not line.endswith(b"\n") or len(line) > 64 * 1024 * 1024:
                    raise ValueError("Missing or oversized response")
            except (OSError, ValueError) as exc:
                self.close()
                raise RemoteClientError(
                    f"Remote request failed: {exc}; operation was not retried"
                ) from exc

        try:
            return json.loads(line.decode("utf-8"))
        except json.JSONDecodeError as exc:
            raise RemoteClientError(f"Invalid response from server: {exc}") from exc

    def execute(
        self,
        command: str,
        check: bool = True,
        json_output: bool = False,
        wait_output: bool = True,
    ):
        """Execute a remote command, optionally without waiting for output."""
        response = self.send_request(
            {"token": self.token, "action": "exec", "command": command},
            wait_output=wait_output,
        )
        if not wait_output:
            return {}
        if check and (not response.get("ok") or response.get("exit_code", 0) != 0):
            raise RemoteCommandError(command, response)
        if not json_output:
            return response

        stdout = (response.get("stdout") or "").strip()
        if not stdout:
            return response

        try:
            return json.loads(stdout)
        except json.JSONDecodeError as exc:
            raise RemoteClientError(f"Invalid JSON output from command: {exc}") from exc

    def get_file(self, remote_path: str, save_as: str | Path | None = None) -> Path:
        """Retrieve a file from the remote server and save it locally.
        If save_as is provided, the file will be saved to that path; otherwise, it will be saved with the same name as the remote file in the current directory."""
        response = self.send_request(
            {"token": self.token, "action": "get_file", "path": remote_path}
        )
        if not response.get("ok"):
            raise RemoteClientError(response.get("error", "Get file failed"))

        file_name = response.get("file_name") or Path(remote_path).name or "downloaded.bin"
        target = Path(save_as) if save_as else Path(file_name)
        target.parent.mkdir(parents=True, exist_ok=True)

        data = base64.b64decode(response.get("content_b64", ""))
        target.write_bytes(data)
        return target.resolve()

    def upload_bytes(self, remote_path: str, content: bytes) -> dict:
        """Upload bytes to a remote path via the put_file action."""
        response = self.send_request(
            {
                "token": self.token,
                "action": "put_file",
                "path": remote_path,
                "content_b64": base64.b64encode(content).decode("ascii"),
            }
        )
        if not response.get("ok"):
            raise RemoteClientError(response.get("error", "Upload failed"))
        return response

    def upload_file(self, local_path: str | Path, remote_path: str) -> dict:
        """Upload a local file to a remote path via the put_file action."""
        return self.upload_bytes(remote_path, Path(local_path).read_bytes())

    def run_winapp_ui(
        self,
        action: str,
        *positionals: str,
        app: str | None = None,
        window: int | None = None,
        json_output: bool = False,
        quiet: bool = False,
        verbose: bool = False,
        check: bool = True,
        extra_args: list[str] | None = None,
    ):
        """Run a winapp-ui command on the remote server with the specified parameters.
        The action parameter specifies the winapp-ui action to perform (e.g., 'status', 'inspect', 'search', etc.). Additional positional arguments can be provided as needed for the specific action."""
        parts = ["winapp", "ui", action]
        parts.extend(str(value) for value in positionals if value is not None and str(value) != "")

        if app:
            parts.extend(["--app", app])
        if window is not None:
            parts.extend(["--window", str(window)])
        if json_output:
            parts.append("--json")
        if quiet:
            parts.append("--quiet")
        if verbose:
            parts.append("--verbose")
        if extra_args:
            parts.extend(extra_args)

        command = subprocess.list2cmdline(parts)
        print(f"Executing command: {command}")
        log.info(f"Executing command: {command}")
        return self.execute(command, check=check, json_output=json_output)

    def status(self, app: str | None = None, window: int | None = None, json_output: bool = False):
        """Check the status of the winapp-ui on the remote server.
        If app is provided, the status will be checked for that specific application."""
        return self.run_winapp_ui("status", app=app, window=window, json_output=json_output)

    def inspect(
        self,
        selector: str | None = None,
        app: str | None = None,
        window: int | None = None,
        json_output: bool = False,
        depth: int | None = None,
        ancestors: bool = False,
        interactive: bool = False,
    ):
        """Inspect the UI elements of a Windows application on the remote server.
        If selector is provided, the inspection will be focused on that specific UI element."""
        args = (selector,) if selector else ()
        extra_args: list[str] = []
        if depth is not None:
            extra_args.extend(["--depth", str(depth)])
        if ancestors:
            extra_args.append("--ancestors")
        if interactive:
            extra_args.append("--interactive")
        return self.run_winapp_ui(
            "inspect",
            *args,
            app=app,
            window=window,
            json_output=json_output,
            extra_args=extra_args,
        )

    def search(
        self,
        selector: str | None = None,
        app: str | None = None,
        window: int | None = None,
        json_output: bool = False,
        max_results: int | None = None,
    ):
        """Search for UI elements in a Windows application on the remote server.
        If selector is provided, the search will be focused on that specific UI element."""
        extra_args = ["--max", str(max_results)] if max_results is not None else None
        args = (selector,) if selector else ()
        try:
            return self.run_winapp_ui(
                "search",
                *args,
                app=app,
                window=window,
                json_output=json_output,
                extra_args=extra_args,
            )
        except Exception as e:
            print(f"Error occurred: {e}")
            return None

    def get_property(
        self,
        selector: str | None = None,
        app: str | None = None,
        window: int | None = None,
        property_name: str | None = None,
        json_output: bool = False,
    ):
        """Get a property of a UI element in a Windows application on the remote server.
        If selector is provided, the property will be retrieved for that specific UI element."""
        extra_args = ["--property", property_name] if property_name else None
        args = (selector,) if selector else ()
        return self.run_winapp_ui(
            "get-property",
            *args,
            app=app,
            window=window,
            json_output=json_output,
            extra_args=extra_args,
        )

    def get_value(self, selector: str, app: str | None = None, window: int | None = None, json_output: bool = False):
        """Get the value of a UI element in a Windows application on the remote server.
        The selector parameter specifies the UI element to retrieve the value from."""
        return self.run_winapp_ui("get-value", selector, app=app, window=window, json_output=json_output)

    def screenshot(
        self,
        selector: str | None = None,
        app: str | None = None,
        window: int | None = None,
        save_as: str | Path | None = None,
        remote_output: str | None = None,
        capture_screen: bool = False,
        focus: bool = False,
    ) -> Path:
        """Take a screenshot of a UI element or the entire screen in a Windows application on the remote server.
        If selector is provided, the screenshot will be taken of that specific UI element."""
        timestamp = datetime.now().strftime("%Y%m%d_%H%M%S_%f")
        remote_file = remote_output or f"remote_screenshot_{timestamp}.png"

        extra_args = ["--output", remote_file]
        if capture_screen:
            extra_args.append("--capture-screen")
        if focus:
            extra_args.append("--focus")

        args = (selector,) if selector else ()
        result = self.run_winapp_ui(
            "screenshot",
            *args,
            app=app,
            window=window,
            json_output=True,
            extra_args=extra_args,
        )

        if isinstance(result, list) and result:
            remote_file = result[0].get("path", remote_file)
        elif isinstance(result, dict):
            remote_file = result.get("path", remote_file)

        target = Path(save_as) if save_as else Path(Path(remote_file).name)
        return self.get_file(remote_file, target)

    def invoke(self, selector: str, app: str | None = None, window: int | None = None, json_output: bool = False):
        """Invoke an action on a UI element in a Windows application on the remote server.
        The selector parameter specifies the UI element to invoke the action on."""
        return self.run_winapp_ui("invoke", selector, app=app, window=window, json_output=json_output)

    def click(
        self,
        selector: str,
        app: str | None = None,
        window: int | None = None,
        double: bool = False,
        right: bool = False,
        json_output: bool = False,
    ):
        """Click on a UI element in a Windows application on the remote server.
        The selector parameter specifies the UI element to click on."""
        extra_args: list[str] = []
        if double:
            extra_args.append("--double")
        if right:
            extra_args.append("--right")
        return self.run_winapp_ui(
            "click",
            selector,
            app=app,
            window=window,
            json_output=json_output,
            extra_args=extra_args,
        )

    def hover(
        self,
        selector: str,
        app: str | None = None,
        window: int | None = None,
        dwell: int | None = None,
        json_output: bool = False,
    ):
        """Hover over a UI element in a Windows application on the remote server.
        The selector parameter specifies the UI element to hover over."""
        extra_args = ["--dwell-time", str(dwell)] if dwell is not None else None
        return self.run_winapp_ui(
            "hover",
            selector,
            app=app,
            window=window,
            json_output=json_output,
            extra_args=extra_args,
        )

    def set_value(self, selector: str, value: str, app: str | None = None, window: int | None = None, json_output: bool = False):
        """Set the value of a UI element in a Windows application on the remote server.
        The selector parameter specifies the UI element to set the value for, and the value parameter specifies the new value to set."""
        return self.run_winapp_ui("set-value", selector, value, app=app, window=window, json_output=json_output)

    def focus(self, selector: str, app: str | None = None, window: int | None = None, json_output: bool = False):
        """Set focus to a UI element in a Windows application on the remote server.
        The selector parameter specifies the UI element to set focus to."""
        return self.run_winapp_ui("focus", selector, app=app, window=window, json_output=json_output)

    def scroll_into_view(self, selector: str, app: str | None = None, window: int | None = None, json_output: bool = False):
        """Scroll a UI element into view in a Windows application on the remote server.
        The selector parameter specifies the UI element to scroll into view."""
        return self.run_winapp_ui("scroll-into-view", selector, app=app, window=window, json_output=json_output)

    def scroll(
        self,
        selector: str,
        app: str | None = None,
        window: int | None = None,
        direction: str | None = None,
        to: str | None = None,
        json_output: bool = False,
    ):
        """Scroll a UI element in a Windows application on the remote server.
        The selector parameter specifies the UI element to scroll. The direction parameter can be 'up',"""
        extra_args: list[str] = []
        if direction:
            extra_args.extend(["--direction", direction])
        if to:
            extra_args.extend(["--to", to])
        return self.run_winapp_ui(
            "scroll",
            selector,
            app=app,
            window=window,
            json_output=json_output,
            extra_args=extra_args,
        )

    def wait_for(
        self,
        selector: str | None = None,
        app: str | None = None,
        window: int | None = None,
        timeout_ms: int | None = None,
        property_name: str | None = None,
        value: str | None = None,
        contains: bool = False,
        gone: bool = False,
        json_output: bool = False,
    ):
        """Wait for a UI element to meet certain conditions in a Windows application on the remote server.
        The selector parameter specifies the UI element to wait for. Additional parameters can be used to specify"""
        extra_args: list[str] = []
        if timeout_ms is not None:
            extra_args.extend(["--timeout", str(timeout_ms)])
        if property_name:
            extra_args.extend(["--property", property_name])
        if value is not None:
            extra_args.extend(["--value", value])
        if contains:
            extra_args.append("--contains")
        if gone:
            extra_args.append("--gone")
        args = (selector,) if selector else ()
        return self.run_winapp_ui(
            "wait-for",
            *args,
            app=app,
            window=window,
            json_output=json_output,
            extra_args=extra_args,
        )

    def list_windows(self, app: str | None = None, json_output: bool = False):
        """List all windows of a Windows application on the remote server.
        If app is provided, only windows of that specific application will be listed."""
        return self.run_winapp_ui("list-windows", app=app, json_output=json_output)

    def get_focused(self, app: str | None = None, window: int | None = None, json_output: bool = False):
        """Get the currently focused UI element in a Windows application on the remote server.
        If app is provided, the focused element will be retrieved for that specific application."""
        return self.run_winapp_ui("get-focused", app=app, window=window, json_output=json_output)

    def send_keys(
        self,
        keys: str,
        app: str | None = None,
        window: int | None = None,
        target: str | None = None,
        via: str | None = None,
        verbatim: bool = False,
        allow_system_keys: bool = False,
        json_output: bool = False,
    ):
        """Send keystrokes to a UI element in a Windows application on the remote server.
        The keys parameter specifies the keystrokes to send. The selector parameter specifies the UI element"""
        extra_args: list[str] = []
        if target:
            extra_args.extend(["--target", target])
        if via:
            extra_args.extend(["--via", via])
        if verbatim:
            extra_args.append("--verbatim")
        if allow_system_keys:
            extra_args.append("--allow-system-keys")

        return self.run_winapp_ui(
            "send-keys",
            keys,
            app=app,
            window=window,
            json_output=json_output,
            extra_args=extra_args,
        )

    def send_text(
        self,
        text: str,
        app: str | None = None,
        window: int | None = None,
        target: str | None = None,
        via: str | None = None,
        json_output: bool = False,
    ):
        """Send text input to a UI element in a Windows application on the remote server.
        The text parameter specifies the text to send. The selector parameter specifies the UI element to send"""
        return self.send_keys(
            keys=text,
            app=app,
            window=window,
            target=target,
            via=via,
            verbatim=True,
            allow_system_keys=False,
            json_output=json_output,
        )

    @staticmethod
    def _parse_address(address: str) -> tuple[str, int]:
        """Parse the address string in the format 'host:port' and return a tuple of (host, port)."""
        host, separator, port_text = address.rpartition(":")
        if not separator or not host or not port_text:
            raise ValueError("Address must be in host:port format")
        return host, int(port_text)
    

    def iter_elements(self, node):
        """Recursively iterate through the UI element tree and yield each element."""
        yield node
        for child in node.get("children", []):
            yield from self.iter_elements(child)

    def find_element(self, tree, automation_id=None, name=None, element_type=None):
        """Find a UI element in the given tree that matches the specified criteria.
        The search is performed recursively through the tree of UI elements."""
        for window in tree.get("windows", []):
            for element in self.iter_elements(window):
                if automation_id is not None and element.get("automationId") != automation_id:
                    continue
                if name is not None and element.get("name") != name:
                    continue
                if element_type is not None and element.get("type") != element_type:
                    continue
                return element
        return None