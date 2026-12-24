import ctypes
from typing import Any


MOUSEEVENTF_MOVE = 0x0001
MOUSEEVENTF_LEFTDOWN = 0x0002
MOUSEEVENTF_LEFTUP = 0x0004
MOUSEEVENTF_RIGHTDOWN = 0x0008
MOUSEEVENTF_RIGHTUP = 0x0010
MOUSEEVENTF_MIDDLEDOWN = 0x0020
MOUSEEVENTF_MIDDLEUP = 0x0040
MOUSEEVENTF_WHEEL = 0x0800
KEYEVENTF_KEYUP = 0x0002
KEYEVENTF_UNICODE = 0x0004

VK_SHIFT = 0x10
VK_CONTROL = 0x11
VK_MENU = 0x12
VK_LWIN = 0x5B


SPECIAL_VK_MAP = {
    "Enter": 0x0D,
    "Tab": 0x09,
    "Escape": 0x1B,
    "Backspace": 0x08,
    "Delete": 0x2E,
    "ArrowUp": 0x26,
    "ArrowDown": 0x28,
    "ArrowLeft": 0x25,
    "ArrowRight": 0x27,
    "Home": 0x24,
    "End": 0x23,
    "PageUp": 0x21,
    "PageDown": 0x22,
}


class InputBridge:
    """Translate browser input events into local input actions.

    This is a minimal skeleton. Replace print statements with your preferred
    injector (winapp ui send-keys, pywinauto, Win32 SendInput, etc.).
    """

    def handle_event(self, event: dict[str, Any]) -> None:
        event_type = event.get("type")
        if event_type == "mouse_move":
            self._handle_mouse_move(event)
        elif event_type == "mouse_click":
            self._handle_mouse_click(event)
        elif event_type == "mouse_wheel":
            self._handle_mouse_wheel(event)
        elif event_type == "key":
            self._handle_key(event)
        elif event_type == "text":
            self._handle_text(event)

    @staticmethod
    def _get_target_bounds(event: dict[str, Any]) -> tuple[int, int, int, int]:
        screen_w = ctypes.windll.user32.GetSystemMetrics(0)
        screen_h = ctypes.windll.user32.GetSystemMetrics(1)

        capture_left = int(event.get("capture_left", 0) or 0)
        capture_top = int(event.get("capture_top", 0) or 0)
        capture_width = int(event.get("capture_width", screen_w) or screen_w)
        capture_height = int(event.get("capture_height", screen_h) or screen_h)

        if capture_width <= 0:
            capture_width = screen_w
        if capture_height <= 0:
            capture_height = screen_h

        capture_left = max(0, min(capture_left, screen_w - 1))
        capture_top = max(0, min(capture_top, screen_h - 1))
        capture_width = max(1, min(capture_width, screen_w - capture_left))
        capture_height = max(1, min(capture_height, screen_h - capture_top))
        return capture_left, capture_top, capture_width, capture_height

    def _ratio_to_absolute(self, event: dict[str, Any]) -> tuple[int, int]:
        x_ratio = float(event.get("x_ratio", 0.0))
        y_ratio = float(event.get("y_ratio", 0.0))
        x_ratio = max(0.0, min(1.0, x_ratio))
        y_ratio = max(0.0, min(1.0, y_ratio))

        left, top, width, height = self._get_target_bounds(event)
        x = left + min(int(width * x_ratio), width - 1)
        y = top + min(int(height * y_ratio), height - 1)
        return x, y

    def _handle_mouse_move(self, event: dict[str, Any]) -> None:
        x, y = self._ratio_to_absolute(event)
        ctypes.windll.user32.SetCursorPos(x, y)

    def _handle_mouse_click(self, event: dict[str, Any]) -> None:
        button = str(event.get("button", "left")).lower()
        count = int(event.get("count", 1))

        x, y = self._ratio_to_absolute(event)
        ctypes.windll.user32.SetCursorPos(x, y)

        down_flag, up_flag = self._mouse_flags(button)
        for _ in range(max(1, count)):
            ctypes.windll.user32.mouse_event(down_flag, 0, 0, 0, 0)
            ctypes.windll.user32.mouse_event(up_flag, 0, 0, 0, 0)

    def _handle_mouse_wheel(self, event: dict[str, Any]) -> None:
        delta_y = int(event.get("delta_y", 0))
        if delta_y == 0:
            return
        # Browser positive delta_y means scroll down; Windows wheel expects opposite.
        wheel_data = -120 if delta_y > 0 else 120
        ctypes.windll.user32.mouse_event(MOUSEEVENTF_WHEEL, 0, 0, wheel_data, 0)

    def _handle_key(self, event: dict[str, Any]) -> None:
        key = str(event.get("key", ""))
        event_type = str(event.get("event", "down")).lower()
        if not key:
            return

        if event_type == "up":
            return

        modifiers = []
        if bool(event.get("ctrl")):
            modifiers.append(VK_CONTROL)
        if bool(event.get("alt")):
            modifiers.append(VK_MENU)
        if bool(event.get("shift")):
            modifiers.append(VK_SHIFT)
        if bool(event.get("meta")):
            modifiers.append(VK_LWIN)

        for vk in modifiers:
            self._key_event(vk, is_up=False)

        self._send_key(key)

        for vk in reversed(modifiers):
            self._key_event(vk, is_up=True)

    def _handle_text(self, event: dict[str, Any]) -> None:
        text = str(event.get("text", ""))
        if not text:
            return
        for ch in text:
            codepoint = ord(ch)
            ctypes.windll.user32.keybd_event(0, codepoint, KEYEVENTF_UNICODE, 0)
            ctypes.windll.user32.keybd_event(0, codepoint, KEYEVENTF_UNICODE | KEYEVENTF_KEYUP, 0)

    @staticmethod
    def _mouse_flags(button: str) -> tuple[int, int]:
        if button == "right":
            return MOUSEEVENTF_RIGHTDOWN, MOUSEEVENTF_RIGHTUP
        if button == "middle":
            return MOUSEEVENTF_MIDDLEDOWN, MOUSEEVENTF_MIDDLEUP
        return MOUSEEVENTF_LEFTDOWN, MOUSEEVENTF_LEFTUP

    def _send_key(self, key: str) -> None:
        vk = SPECIAL_VK_MAP.get(key)
        if vk is not None:
            self._key_event(vk, is_up=False)
            self._key_event(vk, is_up=True)
            return

        if len(key) == 1:
            vk_scan = ctypes.windll.user32.VkKeyScanW(ord(key))
            if vk_scan == -1:
                return
            vk = vk_scan & 0xFF
            shift_state = (vk_scan >> 8) & 0xFF
            temp_modifiers: list[int] = []
            if shift_state & 0x01:
                temp_modifiers.append(VK_SHIFT)
            if shift_state & 0x02:
                temp_modifiers.append(VK_CONTROL)
            if shift_state & 0x04:
                temp_modifiers.append(VK_MENU)

            for mod in temp_modifiers:
                self._key_event(mod, is_up=False)
            self._key_event(vk, is_up=False)
            self._key_event(vk, is_up=True)
            for mod in reversed(temp_modifiers):
                self._key_event(mod, is_up=True)

    @staticmethod
    def _key_event(vk: int, is_up: bool) -> None:
        flags = KEYEVENTF_KEYUP if is_up else 0
        ctypes.windll.user32.keybd_event(vk, 0, flags, 0)
