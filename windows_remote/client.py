import argparse
import base64
import json
from pathlib import Path
import socket
import subprocess


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Simple command client")
    parser.add_argument("--host", required=True, help="Server host or IP")
    parser.add_argument("--port", type=int, default=5000, help="Server port, default: 5000")
    parser.add_argument("--token", required=True, help="Shared auth token")
    parser.add_argument(
        "--timeout",
        type=int,
        default=30,
        help="Socket timeout in seconds, default: 30",
    )
    parser.add_argument(
        "--command",
        nargs=argparse.REMAINDER,
        default=None,
        help=(
            "Optional single command mode. Supports commands with arguments, "
            "for example: --command winapp ui list-windows"
        ),
    )
    parser.add_argument(
        "--get-file",
        default="",
        help="Download a file from server, e.g. --get-file C:\\temp\\a.txt",
    )
    parser.add_argument(
        "--save-as",
        default="",
        help="Local path to save downloaded file. Default: file name in current directory",
    )
    return parser.parse_args()


def send_request(host: str, port: int, payload: dict, timeout: int) -> dict:
    wire = json.dumps(payload, ensure_ascii=False) + "\n"
    with socket.create_connection((host, port), timeout=timeout) as sock:
        sock.settimeout(timeout)
        sock.sendall(wire.encode("utf-8"))

        buffer = b""
        while b"\n" not in buffer:
            chunk = sock.recv(4096)
            if not chunk:
                break
            buffer += chunk

    if not buffer:
        return {"ok": False, "error": "No response from server"}

    line = buffer.split(b"\n", 1)[0]
    return json.loads(line.decode("utf-8"))


def send_command(host: str, port: int, token: str, command: str, timeout: int) -> dict:
    return send_request(
        host,
        port,
        {"token": token, "action": "exec", "command": command},
        timeout,
    )


def pull_file(host: str, port: int, token: str, remote_path: str, timeout: int) -> dict:
    return send_request(
        host,
        port,
        {"token": token, "action": "get_file", "path": remote_path},
        timeout,
    )


def print_response(resp: dict) -> None:
    print("=" * 60)
    print(f"ok: {resp.get('ok')}")

    if "error" in resp:
        print(f"error: {resp.get('error')}")

    if "exit_code" in resp:
        print(f"exit_code: {resp.get('exit_code')}")

    if resp.get("stdout"):
        print("\n[stdout]")
        print(resp.get("stdout"), end="" if resp.get("stdout").endswith("\n") else "\n")

    if resp.get("stderr"):
        print("\n[stderr]")
        print(resp.get("stderr"), end="" if resp.get("stderr").endswith("\n") else "\n")

    if "timed_out" in resp:
        print(f"timed_out: {resp.get('timed_out')}")

    if not resp.get("stdout") and not resp.get("stderr") and "error" not in resp:
        print("(no stdout/stderr output)")

    print("=" * 60)


def run_interactive(args: argparse.Namespace) -> None:
    print("Connected mode: enter command and press Enter. Type exit to quit.")
    while True:
        command = input("cmd> ").strip()
        if not command:
            continue

        try:
            resp = send_command(
                args.host, args.port, args.token, command, args.timeout
            )
            print_response(resp)
            if command.lower() == "exit":
                break
        except (socket.timeout, ConnectionError) as exc:
            print(f"Network error: {exc}")
            break
        except json.JSONDecodeError as exc:
            print(f"Invalid response from server: {exc}")
            break


def save_downloaded_file(resp: dict, save_as: str) -> None:
    file_name = resp.get("file_name") or "downloaded.bin"
    target = Path(save_as) if save_as else Path(file_name)
    target.parent.mkdir(parents=True, exist_ok=True)

    raw = resp.get("content_b64", "")
    data = base64.b64decode(raw)
    target.write_bytes(data)
    print(f"Saved file to: {target.resolve()}")
    print(f"Bytes: {len(data)}")


def main() -> None:
    args = parse_args()
    # Preserve argument boundaries when rebuilding command text for server-side shell parsing.
    single_command = subprocess.list2cmdline(args.command).strip() if args.command else ""

    if args.get_file:
        try:
            resp = pull_file(args.host, args.port, args.token, args.get_file, args.timeout)
            if not resp.get("ok"):
                print_response(resp)
                return
            save_downloaded_file(resp, args.save_as)
        except (socket.timeout, ConnectionError) as exc:
            print(f"Network error: {exc}")
        except json.JSONDecodeError as exc:
            print(f"Invalid response from server: {exc}")
        except (OSError, ValueError) as exc:
            print(f"Save file failed: {exc}")
        return

    if single_command:
        try:
            resp = send_command(args.host, args.port, args.token, single_command, args.timeout)
            print_response(resp)
        except (socket.timeout, ConnectionError) as exc:
            print(f"Network error: {exc}")
        except json.JSONDecodeError as exc:
            print(f"Invalid response from server: {exc}")
        return

    run_interactive(args)


if __name__ == "__main__":
    main()
