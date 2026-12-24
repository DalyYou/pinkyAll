import argparse
import base64
import json
import logging
import locale
from pathlib import Path
import shlex
import socketserver
import subprocess
from dataclasses import dataclass
from datetime import datetime, timezone


@dataclass
class ServerConfig:
    host: str
    port: int
    token: str
    exec_timeout: int
    max_command_length: int
    max_file_size: int
    upload_root: str


class CommandTCPServer(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True

    def __init__(self, server_address, handler_cls, config: ServerConfig):
        super().__init__(server_address, handler_cls)
        self.config = config


class CommandHandler(socketserver.StreamRequestHandler):
    def handle(self) -> None:
        client = f"{self.client_address[0]}:{self.client_address[1]}"
        logging.info("Connected: %s", client)

        while True:
            line = self.rfile.readline()
            if not line:
                logging.info("Disconnected: %s", client)
                return

            try:
                request = json.loads(line.decode("utf-8"))
            except json.JSONDecodeError:
                self._send_response(
                    {
                        "ok": False,
                        "error": "Invalid JSON payload",
                        "ts": self._now(),
                    }
                )
                continue

            response = self._process_request(request)
            self._send_response(response)

    def _process_request(self, request: dict) -> dict:
        token = str(request.get("token", ""))
        action = str(request.get("action", "exec")).strip().lower()
        command = str(request.get("command", "")).strip()
        file_path = str(request.get("path", "")).strip()

        if token != self.server.config.token:
            return {
                "ok": False,
                "error": "Authentication failed",
                "ts": self._now(),
            }

        if action == "get_file":
            return self._get_file(file_path)

        if action == "put_file":
            return self._put_file(file_path, str(request.get("content_b64", "")))

        if action != "exec":
            return {
                "ok": False,
                "error": f"Unsupported action: {action}",
                "ts": self._now(),
            }

        if not command:
            return {
                "ok": False,
                "error": "Command is empty",
                "ts": self._now(),
            }

        if len(command) > self.server.config.max_command_length:
            return {
                "ok": False,
                "error": "Command too long",
                "ts": self._now(),
            }

        if command.lower() == "exit":
            return {
                "ok": True,
                "exit": True,
                "message": "Session close requested",
                "ts": self._now(),
            }

        logging.info("Executing command: %s", command)
        return self._run_command(command)

    def _run_command(self, command: str) -> dict:
        try:
            completed = subprocess.run(
                command,
                shell=True,
                capture_output=True,
                timeout=self.server.config.exec_timeout,
            )
            return {
                "ok": True,
                "exit_code": completed.returncode,
                "stdout": self._decode_output(completed.stdout),
                "stderr": self._decode_output(completed.stderr),
                "timed_out": False,
                "ts": self._now(),
            }
        except subprocess.TimeoutExpired as exc:
            return {
                "ok": False,
                "error": f"Command timed out after {self.server.config.exec_timeout}s",
                "exit_code": None,
                "stdout": self._decode_output(exc.stdout),
                "stderr": self._decode_output(exc.stderr),
                "timed_out": True,
                "ts": self._now(),
            }
        except Exception as exc:  # noqa: BLE001
            return {
                "ok": False,
                "error": f"Execution failed: {exc}",
                "ts": self._now(),
            }

    def _resolve_upload_path(self, file_path: str) -> Path:
        root = Path(self.server.config.upload_root).expanduser().resolve()
        candidate = Path(file_path).expanduser()
        if not candidate.is_absolute():
            candidate = root / candidate
        resolved = candidate.resolve()
        try:
            resolved.relative_to(root)
        except ValueError as exc:
            raise ValueError(
                f"Upload path is outside allowed root: {self.server.config.upload_root}"
            ) from exc
        return resolved

    def _put_file(self, file_path: str, content_b64: str) -> dict:
        if not file_path:
            return {
                "ok": False,
                "error": "File path is empty",
                "ts": self._now(),
            }

        if not content_b64:
            return {
                "ok": False,
                "error": "File content is empty",
                "ts": self._now(),
            }

        try:
            target = self._resolve_upload_path(file_path)
        except ValueError as exc:
            return {
                "ok": False,
                "error": str(exc),
                "ts": self._now(),
            }

        try:
            content = base64.b64decode(content_b64, validate=True)
        except Exception:  # noqa: BLE001
            return {
                "ok": False,
                "error": "Invalid base64 content",
                "ts": self._now(),
            }

        size = len(content)
        if size > self.server.config.max_file_size:
            return {
                "ok": False,
                "error": (
                    f"File too large: {size} bytes exceeds max "
                    f"{self.server.config.max_file_size} bytes"
                ),
                "ts": self._now(),
            }

        try:
            target.parent.mkdir(parents=True, exist_ok=True)
            temp_path = target.with_name(target.name + ".part")
            temp_path.write_bytes(content)
            temp_path.replace(target)
            logging.info("Uploaded file: %s (%d bytes)", target, size)
            return {
                "ok": True,
                "action": "put_file",
                "path": str(target),
                "file_name": target.name,
                "size": size,
                "ts": self._now(),
            }
        except Exception as exc:  # noqa: BLE001
            return {
                "ok": False,
                "error": f"Write file failed: {exc}",
                "ts": self._now(),
            }

    def _get_file(self, file_path: str) -> dict:
        if not file_path:
            return {
                "ok": False,
                "error": "File path is empty",
                "ts": self._now(),
            }

        try:
            target = Path(file_path)
            if not target.exists() or not target.is_file():
                return {
                    "ok": False,
                    "error": f"File not found: {target}",
                    "ts": self._now(),
                }

            size = target.stat().st_size
            if size > self.server.config.max_file_size:
                return {
                    "ok": False,
                    "error": (
                        f"File too large: {size} bytes exceeds max "
                        f"{self.server.config.max_file_size} bytes"
                    ),
                    "ts": self._now(),
                }

            content_b64 = base64.b64encode(target.read_bytes()).decode("ascii")
            return {
                "ok": True,
                "action": "get_file",
                "path": str(target),
                "file_name": target.name,
                "size": size,
                "content_b64": content_b64,
                "ts": self._now(),
            }
        except Exception as exc:  # noqa: BLE001
            return {
                "ok": False,
                "error": f"Read file failed: {exc}",
                "ts": self._now(),
            }

    @staticmethod
    def _decode_output(data: bytes | str | None) -> str:
        if data is None:
            return ""
        if isinstance(data, str):
            return data

        preferred = locale.getpreferredencoding(False) or "utf-8"
        for encoding in ("utf-8", preferred, "gbk", "cp936", "latin-1"):
            try:
                return data.decode(encoding)
            except UnicodeDecodeError:
                continue
        return data.decode("utf-8", errors="replace")

    def _send_response(self, data: dict) -> None:
        payload = (json.dumps(data, ensure_ascii=False) + "\n").encode("utf-8")
        self.wfile.write(payload)
        self.wfile.flush()

    @staticmethod
    def _now() -> str:
        return datetime.now(timezone.utc).isoformat()


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(
        description="Simple command execution server for trusted internal networks"
    )
    parser.add_argument("--host", default="0.0.0.0", help="Bind host, default: 0.0.0.0")
    parser.add_argument("--port", type=int, default=5000, help="Bind port, default: 5000")
    parser.add_argument(
        "--token",
        required=True,
        help="Shared token used by clients for authentication",
    )
    parser.add_argument(
        "--exec-timeout",
        type=int,
        default=30,
        help="Command timeout in seconds, default: 30",
    )
    parser.add_argument(
        "--max-command-length",
        type=int,
        default=2048,
        help="Maximum accepted command length, default: 2048",
    )
    parser.add_argument(
        "--max-file-size",
        type=int,
        default=20 * 1024 * 1024,
        help="Maximum transferable file size in bytes, default: 20971520 (20MB)",
    )
    parser.add_argument(
        "--upload-root",
        default=str(Path.cwd() / "incoming"),
        help="Directory that upload paths must stay within, default: ./incoming",
    )
    parser.add_argument(
        "--log-level",
        default="INFO",
        choices=["DEBUG", "INFO", "WARNING", "ERROR"],
        help="Logging level",
    )
    return parser.parse_args()


def main() -> None:
    args = parse_args()
    logging.basicConfig(
        level=getattr(logging, args.log_level),
        format="%(asctime)s %(levelname)s %(message)s",
    )

    config = ServerConfig(
        host=args.host,
        port=args.port,
        token=args.token,
        exec_timeout=args.exec_timeout,
        max_command_length=args.max_command_length,
        max_file_size=args.max_file_size,
        upload_root=args.upload_root,
    )

    safe_addr = shlex.quote(f"{config.host}:{config.port}")
    logging.info("Starting server on %s", safe_addr)
    with CommandTCPServer((config.host, config.port), CommandHandler, config) as server:
        server.serve_forever()


if __name__ == "__main__":
    main()
