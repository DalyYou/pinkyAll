from __future__ import annotations

import argparse
import asyncio
import base64
import json
import logging
import os
import re
import socket
import threading
import time
import urllib.request
from dataclasses import dataclass, field
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from typing import Any

import av
import numpy as np
from aiortc import RTCConfiguration, RTCIceCandidate, RTCIceServer, RTCPeerConnection, RTCSessionDescription
from aiortc import VideoStreamTrack
from aiortc.mediastreams import MediaStreamError, VIDEO_CLOCK_RATE, VIDEO_TIME_BASE
from aiortc.sdp import candidate_from_sdp
from mss import mss
from websockets import connect

from input_bridge import InputBridge

# Real-time VP8 settings for the remote screen track. aiortc 1.9.0 hardcodes
# VP8E_SET_CPUUSED = -6 (quality, slow) and too few encoder threads at 720p.
# screen_agent replaces its encoder with the same libvpx pipeline tuned for
# low latency. Two threads are enough for 1080p at cpu_used=6; more threads
# (8 on a 16-core Windows VM) made encode times jump to seconds when a second
# viewer connected or other processes were busy. Both settings can be
# overridden from the environment for A/B tests.
VP8_CPU_USED_DEFAULT = 6
VP8_THREADS_DEFAULT = 2
logger = logging.getLogger("pinky.screen_agent")
# Signaling is on the LAN. urllib on Windows reads the system/IE proxy from
# the registry, and a proxy that is not configured to bypass LAN addresses
# resets plain HTTP requests to the signaling server. Never proxy signaling.
_SIGNAL_OPENER = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def _env_int(name: str, default: int, lo: int, hi: int) -> int:
    raw = os.environ.get(name, "").strip()
    if not raw:
        return default
    try:
        return max(lo, min(hi, int(raw)))
    except ValueError:
        logger.warning("[ScreenTrack] ignoring invalid %s=%r", name, raw)
        return default


def install_tuned_vp8_encoder() -> bool:
    """Tune aiortc's VP8 encoder for low-latency screen sharing.

    Returns True when the replacement is installed. Any import or API mismatch
    leaves aiortc's original encoder in place so screen sharing still works.
    """
    try:
        import av as av_mod
        from aiortc import codecs as aiortc_codecs
        from aiortc.codecs import vpx as vpx
        from aiortc.mediastreams import convert_timebase
    except Exception as exc:  # noqa: BLE001
        logger.warning("[ScreenTrack] tuned VP8 encoder unavailable: %s", exc)
        return False

    cpu_used = _env_int("PINKY_VP8_CPU_USED", VP8_CPU_USED_DEFAULT, -16, 16)
    threads = _env_int("PINKY_VP8_THREADS", VP8_THREADS_DEFAULT, 1, 16)
    lib, ffi = vpx.lib, vpx.ffi
    realtime_usage = getattr(lib, "VPX_USAGE_REALTIME", None)

    def check(result: int) -> None:
        if result != lib.VPX_CODEC_OK:
            reason = ffi.string(lib.vpx_codec_err_to_string(result)).decode("utf8")
            raise Exception("libvpx error: " + reason)

    class TunedVp8Encoder(vpx.Vp8Encoder):
        def __init__(self) -> None:
            super().__init__()
            self._enc_frames = 0
            self._enc_ms = 0.0
            self._enc_since = time.monotonic()
            self._applied_kbps: int | None = None

        def encode(self, frame, force_keyframe: bool = False):
            started = time.perf_counter()
            assert isinstance(frame, av_mod.VideoFrame)
            if frame.format.name != "yuv420p":
                frame = frame.reformat(format="yuv420p")
            if self.codec and (frame.width != self.cfg.g_w or frame.height != self.cfg.g_h):
                lib.vpx_codec_destroy(self.codec)
                self.codec = None
            want_kbps = max(1, self.target_bitrate // 1000)
            if not self.codec:
                self.codec = ffi.new("vpx_codec_ctx_t *")
                self.cfg.g_timebase.num = 1
                self.cfg.g_timebase.den = VIDEO_CLOCK_RATE
                self.cfg.g_lag_in_frames = 0
                self.cfg.g_threads = threads
                self.cfg.g_w = frame.width
                self.cfg.g_h = frame.height
                if realtime_usage is not None:
                    self.cfg.g_usage = realtime_usage
                self.cfg.rc_resize_allowed = 0
                self.cfg.rc_end_usage = lib.VPX_CBR
                self.cfg.rc_min_quantizer = 2
                self.cfg.rc_max_quantizer = 56
                self.cfg.rc_undershoot_pct = 100
                self.cfg.rc_overshoot_pct = 15
                self.cfg.rc_buf_initial_sz = 500
                self.cfg.rc_buf_optimal_sz = 600
                self.cfg.rc_buf_sz = 1000
                self.cfg.rc_target_bitrate = want_kbps
                self.cfg.kf_mode = lib.VPX_KF_AUTO
                self.cfg.kf_max_dist = 3000
                check(lib.vpx_codec_enc_init(self.codec, self.cx, self.cfg, 0))
                lib.vpx_codec_control_(self.codec, lib.VP8E_SET_NOISE_SENSITIVITY, ffi.cast("int", 4))
                lib.vpx_codec_control_(self.codec, lib.VP8E_SET_STATIC_THRESHOLD, ffi.cast("int", 1))
                lib.vpx_codec_control_(self.codec, lib.VP8E_SET_CPUUSED, ffi.cast("int", cpu_used))
                lib.vpx_codec_control_(
                    self.codec, lib.VP8E_SET_TOKEN_PARTITIONS, ffi.cast("int", lib.VP8_ONE_TOKENPARTITION)
                )
                self.image = ffi.new("vpx_image_t *")
                lib.vpx_img_wrap(self.image, lib.VPX_IMG_FMT_I420, frame.width, frame.height, 1, ffi.cast("void*", 1))
                self._applied_kbps = want_kbps
            elif self._applied_kbps != want_kbps:
                self.cfg.rc_target_bitrate = want_kbps
                check(lib.vpx_codec_enc_config_set(self.codec, self.cfg))
                self._applied_kbps = want_kbps
            for p in range(3):
                self.image.planes[p] = ffi.cast("void*", frame.planes[p].buffer_ptr)
                self.image.stride[p] = frame.planes[p].line_size
            flags = lib.VPX_EFLAG_FORCE_KF if force_keyframe else 0
            check(
                lib.vpx_codec_encode(
                    self.codec, self.image, frame.pts, self.timestamp_increment, flags, lib.VPX_DL_REALTIME
                )
            )
            it = ffi.new("vpx_codec_iter_t *")
            length = 0
            while True:
                pkt = lib.vpx_codec_get_cx_data(self.codec, it)
                if not pkt:
                    break
                if pkt.kind == lib.VPX_CODEC_CX_FRAME_PKT:
                    if length + pkt.data.frame.sz > len(self.buffer):
                        new_buffer = bytearray(length + pkt.data.frame.sz)
                        new_buffer[0:length] = self.buffer[0:length]
                        self.buffer = new_buffer
                    self.buffer[length : length + pkt.data.frame.sz] = ffi.buffer(
                        pkt.data.frame.buf, pkt.data.frame.sz
                    )
                    length += pkt.data.frame.sz
            payloads = self._packetize(self.buffer[:length], self.picture_id)
            timestamp = convert_timebase(frame.pts, frame.time_base, VIDEO_TIME_BASE)
            self.picture_id = (self.picture_id + 1) % (1 << 15)
            elapsed_ms = (time.perf_counter() - started) * 1000.0
            self._enc_frames += 1
            self._enc_ms += elapsed_ms
            now = time.monotonic()
            if now - self._enc_since >= 2.0:
                logger.info(
                    "[Vp8Encoder] avg=%.1fms fps=%.1f size=%dx%d cpu_used=%d threads=%d",
                    self._enc_ms / self._enc_frames,
                    self._enc_frames / (now - self._enc_since),
                    frame.width,
                    frame.height,
                    cpu_used,
                    threads,
                )
                self._enc_frames = 0
                self._enc_ms = 0.0
                self._enc_since = now
            return payloads, timestamp

    aiortc_codecs.Vp8Encoder = TunedVp8Encoder
    vpx.Vp8Encoder = TunedVp8Encoder
    logger.info("[ScreenTrack] tuned VP8 encoder installed: cpu_used=%d threads=%d", cpu_used, threads)
    return True


@dataclass
class PeerContext:
    pc: RTCPeerConnection
    track: "ScreenTrack"
    ice_gathering_complete: asyncio.Event = field(default_factory=asyncio.Event)
    pending_remote_ice: list[RTCIceCandidate] = field(default_factory=list)
    last_offer_sdp: str | None = None
    upload_buffers: dict[str, dict[str, Any]] = field(default_factory=dict)


class ScreenAgent:
    """Auto-registering device agent with one peer connection per viewer."""

    def __init__(
        self,
        signaling_base: str,
        token: str,
        session_id: str | None = None,
        fps: int = 30,
        max_width: int = 1280,
        monitor_index: int = 1,
        trickle_ice: bool = False,
        ice_servers: list[str] | None = None,
        device_name: str | None = None,
    ):
        self.signaling_base = signaling_base.rstrip("/")
        self.token = token
        self.session_id = session_id or ""
        self.device_name = device_name or socket.gethostname()
        self.agent_id = ""
        self.trickle_ice = trickle_ice
        self._ice_servers = ice_servers or []
        self._peers: dict[str, PeerContext] = {}
        self._fps = fps
        self._max_width = max_width
        self._monitor_index = monitor_index
        self.input_bridge = InputBridge()

    @staticmethod
    def _build_peer_connection(ice_servers: list[str]) -> RTCPeerConnection:
        servers = [s.strip() for s in ice_servers if s and s.strip()]
        if not servers:
            print("[ScreenAgent] using ICE servers: [] (host-only LAN mode)")
            return RTCPeerConnection(configuration=RTCConfiguration(iceServers=[]))

        print(f"[ScreenAgent] using ICE servers: {servers}")
        config = RTCConfiguration(iceServers=[RTCIceServer(urls=s) for s in servers])
        return RTCPeerConnection(configuration=config)

    def _create_peer_context(self, viewer_id: str) -> PeerContext:
        pc = self._build_peer_connection(self._ice_servers)
        track = ScreenTrack(fps=self._fps, max_width=self._max_width, monitor_index=self._monitor_index)
        ctx = PeerContext(pc=pc, track=track)
        self._wire_peer_events(viewer_id, ctx)
        sender = pc.addTrack(track)
        print(f"[ScreenAgent] video sender created for {viewer_id}: {sender.kind}")
        self._peers[viewer_id] = ctx
        return ctx

    def _get_peer_context(self, viewer_id: str) -> PeerContext:
        ctx = self._peers.get(viewer_id)
        if ctx is None:
            ctx = self._create_peer_context(viewer_id)
        return ctx

    def _attach_capture_bounds(self, event: dict[str, Any], viewer_id: str | None = None) -> dict[str, Any]:
        track = None
        if viewer_id and viewer_id in self._peers:
            track = self._peers[viewer_id].track
        elif self._peers:
            track = next(iter(self._peers.values())).track

        if not track:
            return event

        bounds = track.capture_bounds
        event["capture_left"] = bounds["left"]
        event["capture_top"] = bounds["top"]
        event["capture_width"] = bounds["width"]
        event["capture_height"] = bounds["height"]
        return event

    def _wire_peer_events(self, viewer_id: str, ctx: PeerContext) -> None:
        @ctx.pc.on("datachannel")
        def on_datachannel(channel):
            @channel.on("message")
            def on_message(message):
                try:
                    payload = json.loads(message) if isinstance(message, str) else {}
                    if payload.get("type") == "input":
                        event = payload.get("event", {})
                        if isinstance(event, dict):
                            event = self._attach_capture_bounds(event, viewer_id)
                        self.input_bridge.handle_event(event)
                    elif payload.get("type") == "control":
                        action = str(payload.get("action", "")).strip().lower()
                        if action == "set_resolution":
                            resolution = str(payload.get("resolution", "native"))
                            ctx.track.set_output_resolution_preset(resolution)
                    elif payload.get("type") == "file":
                        self._handle_file_message(channel, viewer_id, ctx, payload)
                except Exception as exc:  # noqa: BLE001
                    print(f"[ScreenAgent] input parse failed[{viewer_id}]: {exc}")

        @ctx.pc.on("icecandidate")
        async def on_icecandidate(candidate):
            if candidate is None or not self.trickle_ice:
                return
            await self._post_ice(viewer_id, candidate)

        @ctx.pc.on("connectionstatechange")
        async def on_connectionstatechange():
            print(f"[ScreenAgent] connection state[{viewer_id}]: {ctx.pc.connectionState}")

        @ctx.pc.on("iceconnectionstatechange")
        async def on_iceconnectionstatechange():
            print(f"[ScreenAgent] ICE state[{viewer_id}]: {ctx.pc.iceConnectionState}")

        @ctx.pc.on("icegatheringstatechange")
        async def on_icegatheringstatechange():
            print(f"[ScreenAgent] ICE gathering[{viewer_id}]: {ctx.pc.iceGatheringState}")
            if ctx.pc.iceGatheringState == "complete":
                ctx.ice_gathering_complete.set()

    async def _register_agent(self) -> None:
        payload = json.dumps(
            {
                "token": self.token,
                "device_name": self.device_name,
                "session_id": self.session_id or None,
            }
        ).encode("utf-8")
        req = urllib.request.Request(
            url=f"{self.signaling_base}/api/agents/register",
            data=payload,
            headers={"Content-Type": "application/json"},
            method="POST",
        )
        with _SIGNAL_OPENER.open(req, timeout=20) as response:
            data = json.loads(response.read().decode("utf-8"))
        self.session_id = data["session_id"]
        self.agent_id = data.get("agent_id", "")
        print(f"[ScreenAgent] registered agent {self.agent_id} with session {self.session_id}")

    async def _close_all_peers(self) -> None:
        for viewer_id, ctx in list(self._peers.items()):
            for transfer_id, item in list(ctx.upload_buffers.items()):
                file_handle = item.get("file_handle")
                if file_handle is not None:
                    try:
                        file_handle.close()
                    except Exception:
                        pass
                ctx.upload_buffers.pop(transfer_id, None)
            try:
                await ctx.pc.close()
            except Exception:
                pass
            self._peers.pop(viewer_id, None)

    async def run(self) -> None:
        retry_delay = 1.0
        while True:
            try:
                if not self.session_id:
                    await self._register_agent()

                ws_url = self._to_ws_url(f"{self.signaling_base}/ws/session/{self.session_id}")
                print(f"[ScreenAgent] connect ws: {ws_url}")
                async with connect(
                    ws_url,
                    open_timeout=20,
                    ping_interval=20,
                    ping_timeout=120,
                    close_timeout=10,
                ) as ws:
                    retry_delay = 1.0
                    await ws.send(
                        json.dumps(
                            {
                                "type": "agent_joined",
                                "session_id": self.session_id,
                                "agent_id": self.agent_id,
                                "device_name": self.device_name,
                            }
                        )
                    )
                    while True:
                        raw = await ws.recv()
                        msg = json.loads(raw)
                        msg_type = msg.get("type")
                        if msg_type == "offer":
                            await self._handle_offer(msg.get("viewer_id", "default"), msg.get("sdp", {}))
                        elif msg_type == "ice":
                            viewer_id = msg.get("viewer_id", "default")
                            candidate = self._parse_ice_candidate(msg.get("candidate"))
                            if candidate is not None:
                                await self._handle_remote_ice(viewer_id, candidate)
                        elif msg_type == "closed":
                            print(f"[ScreenAgent] received: {msg_type}")
                            await self._close_all_peers()
                            self.session_id = ""
                            break
            except Exception as exc:  # noqa: BLE001
                print(f"[ScreenAgent] session loop error: {exc}")
                await self._close_all_peers()
                self.session_id = ""
                await asyncio.sleep(retry_delay)
                retry_delay = min(retry_delay * 2, 15.0)

    async def _handle_remote_ice(self, viewer_id: str, candidate: RTCIceCandidate) -> None:
        ctx = self._get_peer_context(viewer_id)
        if ctx.pc.remoteDescription is None:
            ctx.pending_remote_ice.append(candidate)
            print(f"[ScreenAgent] queued remote ICE[{viewer_id}] (offer not set yet)")
            return
        await self._add_remote_ice(viewer_id, candidate)

    async def _handle_offer(self, viewer_id: str, sdp: dict[str, Any]) -> None:
        ctx = self._get_peer_context(viewer_id)
        if sdp.get("sdp") == ctx.last_offer_sdp:
            print(f"[ScreenAgent] duplicate offer ignored for {viewer_id}")
            return

        print(f"[ScreenAgent] received offer[{viewer_id}]")
        offer = RTCSessionDescription(sdp=sdp["sdp"], type=sdp["type"])
        await ctx.pc.setRemoteDescription(offer)

        if ctx.pending_remote_ice:
            pending = ctx.pending_remote_ice
            ctx.pending_remote_ice = []
            for candidate in pending:
                await self._add_remote_ice(viewer_id, candidate)

        answer = await ctx.pc.createAnswer()
        await ctx.pc.setLocalDescription(answer)
        await self._wait_for_ice_gathering_complete(ctx)
        ctx.last_offer_sdp = sdp.get("sdp")
        print(f"[ScreenAgent] local answer created[{viewer_id}]")
        local = ctx.pc.localDescription
        await self._post_answer(viewer_id, {"type": local.type, "sdp": local.sdp})

    async def _add_remote_ice(self, viewer_id: str, candidate: RTCIceCandidate) -> None:
        ctx = self._peers.get(viewer_id)
        if not ctx:
            return
        try:
            await ctx.pc.addIceCandidate(candidate)
        except Exception as exc:  # noqa: BLE001
            print(f"[ScreenAgent] add remote ICE failed[{viewer_id}]: {exc}")

    async def _wait_for_ice_gathering_complete(self, ctx: PeerContext, timeout: float = 4.0) -> None:
        if ctx.pc.iceGatheringState == "complete":
            return
        try:
            await asyncio.wait_for(ctx.ice_gathering_complete.wait(), timeout=timeout)
        except asyncio.TimeoutError:
            print("[ScreenAgent] ICE gathering wait timed out, continue with current SDP")

    async def _post_answer(self, viewer_id: str, sdp: dict[str, Any]) -> None:
        payload = json.dumps(
            {
                "session_id": self.session_id,
                "token": self.token,
                "viewer_id": viewer_id,
                "sender": "agent",
                "sdp": sdp,
            }
        ).encode("utf-8")
        req = urllib.request.Request(
            url=f"{self.signaling_base}/api/session/answer",
            data=payload,
            headers={"Content-Type": "application/json"},
            method="POST",
        )
        with _SIGNAL_OPENER.open(req, timeout=10):
            pass

    async def _post_ice(self, viewer_id: str, candidate) -> None:
        import urllib.request

        payload = json.dumps(
            {
                "session_id": self.session_id,
                "token": self.token,
                "viewer_id": viewer_id,
                "sender": "agent",
                "candidate": {
                    "candidate": candidate.to_sdp(),
                    "sdpMid": candidate.sdpMid,
                    "sdpMLineIndex": candidate.sdpMLineIndex,
                },
            }
        ).encode("utf-8")
        req = urllib.request.Request(
            url=f"{self.signaling_base}/api/session/ice",
            data=payload,
            headers={"Content-Type": "application/json"},
            method="POST",
        )
        with _SIGNAL_OPENER.open(req, timeout=10):
            pass

    def _handle_file_message(self, channel, viewer_id: str, ctx: PeerContext, payload: dict[str, Any]) -> None:
        action = str(payload.get("action", "")).strip().lower()
        transfer_id = str(payload.get("transfer_id", "")).strip()
        if not transfer_id:
            return

        if action == "upload_cancel":
            item = ctx.upload_buffers.pop(transfer_id, None)
            if not item:
                channel.send(json.dumps({"type": "file", "action": "upload_canceled", "transfer_id": transfer_id}))
                return
            remote_path = str(item.get("remote_path", ""))
            file_handle = item.get("file_handle")
            if file_handle is not None:
                try:
                    file_handle.close()
                except Exception:
                    pass
            if remote_path:
                try:
                    os.remove(remote_path)
                except Exception:
                    pass
            channel.send(json.dumps({"type": "file", "action": "upload_canceled", "transfer_id": transfer_id}))
            print(f"[ScreenAgent] upload_cancel[{viewer_id}] {remote_path}")
            return

        if action == "upload_start":
            remote_path = str(payload.get("remote_path", "")).strip()
            filename = str(payload.get("filename", "")).strip()
            size = int(payload.get("size", 0) or 0)
            checksum = int(payload.get("checksum", 0) or 0)
            if not remote_path:
                channel.send(json.dumps({"type": "file", "action": "upload_error", "transfer_id": transfer_id, "error": "remote_path is empty"}))
                return
            try:
                os.makedirs(os.path.dirname(remote_path) or ".", exist_ok=True)
                file_handle = open(remote_path, "wb")
            except Exception as exc:  # noqa: BLE001
                channel.send(json.dumps({"type": "file", "action": "upload_error", "transfer_id": transfer_id, "error": str(exc)}))
                return

            ctx.upload_buffers[transfer_id] = {
                "remote_path": remote_path,
                "filename": filename,
                "size": size,
                "checksum": checksum,
                "received": 0,
                "checksum_actual": 0,
                "file_handle": file_handle,
            }
            print(f"[ScreenAgent] upload_start[{viewer_id}] {remote_path} size={size}")
            return

        if action == "upload_chunk":
            item = ctx.upload_buffers.get(transfer_id)
            if not item:
                channel.send(json.dumps({"type": "file", "action": "upload_error", "transfer_id": transfer_id, "error": "upload not initialized"}))
                return
            b64 = str(payload.get("data_b64", ""))
            if not b64:
                return
            try:
                raw = base64.b64decode(b64)
                item["file_handle"].write(raw)
                item["received"] += len(raw)
                item["checksum_actual"] = (int(item["checksum_actual"]) + sum(raw)) % 65536
            except Exception as exc:  # noqa: BLE001
                file_handle = item.get("file_handle")
                if file_handle is not None:
                    try:
                        file_handle.close()
                    except Exception:
                        pass
                ctx.upload_buffers.pop(transfer_id, None)
                channel.send(json.dumps({"type": "file", "action": "upload_error", "transfer_id": transfer_id, "error": str(exc)}))
            return

        if action == "upload_end":
            item = ctx.upload_buffers.pop(transfer_id, None)
            if not item:
                channel.send(json.dumps({"type": "file", "action": "upload_error", "transfer_id": transfer_id, "error": "upload not initialized"}))
                return
            try:
                file_handle = item.get("file_handle")
                if file_handle is not None:
                    file_handle.flush()
                    file_handle.close()
                checksum = int(item.get("checksum_actual", 0))
                expected = int(item.get("checksum", 0))
                if expected and checksum != expected:
                    raise ValueError("checksum mismatch")
                expected_size = int(item.get("size", 0))
                actual_size = int(item.get("received", 0))
                if expected_size and expected_size != actual_size:
                    raise ValueError(f"size mismatch: expected={expected_size}, actual={actual_size}")
                remote_path = item["remote_path"]
                channel.send(json.dumps({"type": "file", "action": "upload_ack", "transfer_id": transfer_id, "remote_path": remote_path, "size": actual_size}))
                print(f"[ScreenAgent] upload_end[{viewer_id}] wrote {remote_path} bytes={actual_size}")
            except Exception as exc:  # noqa: BLE001
                file_handle = item.get("file_handle")
                if file_handle is not None:
                    try:
                        file_handle.close()
                    except Exception:
                        pass
                remote_path = str(item.get("remote_path", ""))
                if remote_path:
                    try:
                        os.remove(remote_path)
                    except Exception:
                        pass
                channel.send(json.dumps({"type": "file", "action": "upload_error", "transfer_id": transfer_id, "error": str(exc)}))
            return

        if action == "download_request":
            remote_path = str(payload.get("remote_path", "")).strip()
            if not remote_path:
                channel.send(json.dumps({"type": "file", "action": "download_error", "transfer_id": transfer_id, "error": "remote_path is empty"}))
                return
            if not os.path.exists(remote_path):
                channel.send(json.dumps({"type": "file", "action": "download_error", "transfer_id": transfer_id, "error": f"file not found: {remote_path}"}))
                return
            try:
                with open(remote_path, "rb") as f:
                    content = f.read()
                filename = os.path.basename(remote_path) or "download.bin"
                channel.send(json.dumps({
                    "type": "file",
                    "action": "download_start",
                    "transfer_id": transfer_id,
                    "remote_path": remote_path,
                    "filename": filename,
                    "size": len(content),
                    "mime_type": "application/octet-stream",
                }))

                chunk_raw = 24 * 1024
                for offset in range(0, len(content), chunk_raw):
                    piece = content[offset: offset + chunk_raw]
                    channel.send(json.dumps({
                        "type": "file",
                        "action": "download_chunk",
                        "transfer_id": transfer_id,
                        "offset": offset,
                        "data_b64": base64.b64encode(piece).decode("ascii"),
                    }))

                channel.send(json.dumps({"type": "file", "action": "download_end", "transfer_id": transfer_id}))
                print(f"[ScreenAgent] download_end[{viewer_id}] {remote_path} bytes={len(content)}")
            except Exception as exc:  # noqa: BLE001
                channel.send(json.dumps({"type": "file", "action": "download_error", "transfer_id": transfer_id, "error": str(exc)}))

    @staticmethod
    def _parse_ice_candidate(candidate_payload: dict[str, Any] | None) -> RTCIceCandidate | None:
        if not candidate_payload:
            return None

        candidate_sdp = candidate_payload.get("candidate")
        if not candidate_sdp:
            return None
        if ".local" in candidate_sdp.lower() and " typ host" in candidate_sdp.lower():
            print(f"[ScreenAgent] skip mDNS ICE candidate: {candidate_sdp}")
            return None

        candidate = candidate_from_sdp(candidate_sdp)
        candidate.sdpMid = candidate_payload.get("sdpMid")
        candidate.sdpMLineIndex = candidate_payload.get("sdpMLineIndex")
        return candidate

    @staticmethod
    def _to_ws_url(url: str) -> str:
        if url.startswith("https://"):
            return "wss://" + url[len("https://"):]
        if url.startswith("http://"):
            return "ws://" + url[len("http://"):]
        return url


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Remote screen WebRTC + MJPEG agent")
    parser.add_argument(
        "--signal",
        default="",
        help="Signaling base URL, e.g. http://127.0.0.1:8080. Omit to serve MJPEG only.",
    )
    parser.add_argument("--token", default="", help="Shared token (required with --signal)")
    parser.add_argument(
        "--session-id",
        default="",
        help="Existing session ID to reuse. Leave empty to auto-register a new device session.",
    )
    parser.add_argument("--device-name", default=socket.gethostname(), help="Displayed device name")
    parser.add_argument("--fps", type=int, default=30, help="Capture frame rate, default: 30")
    parser.add_argument(
        "--max-width",
        type=int,
        default=1280,
        help="Maximum encoded width, default: 1280; use 0 for native resolution",
    )
    parser.add_argument(
        "--debug",
        action="store_true",
        help="Enable aiortc debug logs",
    )
    parser.add_argument(
        "--monitor",
        type=int,
        default=1,
        help="Monitor index from mss.monitors to capture, default: 1",
    )
    parser.add_argument(
        "--trickle-ice",
        action="store_true",
        help="Enable trickle ICE candidate POSTs. Disabled by default for stability.",
    )
    parser.add_argument(
        "--ice-server",
        action="append",
        default=[],
        help=(
            "ICE server URL, can be repeated. "
            "Example: --ice-server stun:stun.l.google.com:19302 "
            "--ice-server turn:10.0.0.10:3478"
        ),
    )
    parser.add_argument(
        "--mjpeg-host",
        default="0.0.0.0",
        help="HTTP MJPEG bind address, default: 0.0.0.0",
    )
    parser.add_argument(
        "--mjpeg-port",
        type=int,
        default=9100,
        help="HTTP MJPEG port for Pinky's screen sharing, default: 9100; 0 disables it",
    )
    return parser.parse_args()


class ScreenTrack(VideoStreamTrack):

    def __init__(self, fps: int = 30, max_width: int = 1280, monitor_index: int = 1):
        super().__init__()
        self._fps = max(1, int(fps or 30))
        self._max_width = max_width
        self._sct = mss()
        monitors = self._sct.monitors
        if len(monitors) <= 1:
            # Windows lock screen / non-interactive desktop can expose only virtual monitor 0.
            self._monitor_index = 0
            self._monitor = monitors[0]
            print("[ScreenTrack] no physical monitor detected; fallback to monitor 0")
        else:
            if monitor_index <= 0 or monitor_index >= len(monitors):
                available = list(range(1, len(monitors)))
                print(
                    f"[ScreenTrack] invalid --monitor {monitor_index}; fallback to monitor 1. Available: {available}"
                )
                monitor_index = 1
            self._monitor_index = monitor_index
            self._monitor = monitors[monitor_index]
        self._logged_first_frame = False
        self._logged_first_error = False
        self._sent_frames = 0
        self._capture_error_count = 0
        self._cap_frames = 0
        self._cap_ms = 0.0
        self._cap_since = time.monotonic()
        self._bgra_unavailable = False
        self._target_resolution: tuple[int, int] | None = None
        print(
            "[ScreenTrack] capture monitor "
            f"{self._monitor_index}: {self._monitor['width']}x{self._monitor['height']} "
            f"at ({self._monitor['left']}, {self._monitor['top']})"
        )

    def set_output_resolution_preset(self, preset: str) -> None:
        value = str(preset or "").strip().lower()
        if value in ("", "native", "auto"):
            self._target_resolution = None
            print("[ScreenTrack] output resolution set to native")
            return

        m = re.fullmatch(r"(\d{2,5})x(\d{2,5})", value)
        if not m:
            print(f"[ScreenTrack] ignore invalid resolution preset: {preset}")
            return

        width = max(2, int(m.group(1)))
        height = max(2, int(m.group(2)))
        width -= width % 2
        height -= height % 2
        self._target_resolution = (width, height)
        print(f"[ScreenTrack] output resolution set to {width}x{height}")

    @property
    def capture_bounds(self) -> dict[str, int]:
        return {
            "left": int(self._monitor.get("left", 0)),
            "top": int(self._monitor.get("top", 0)),
            "width": int(self._monitor.get("width", 0)),
            "height": int(self._monitor.get("height", 0)),
        }

    def _frame_from_raw(self, raw) -> av.VideoFrame:
        # mss exposes a BGRA buffer; wrapping it avoids copying the frame
        # twice (array -> BGR slice -> contiguous) before swscale.
        try:
            image = np.asarray(raw)
        except Exception:
            image = np.array(raw, dtype=np.uint8)
        if image.ndim == 3 and image.shape[2] == 4:
            if not self._bgra_unavailable:
                try:
                    return av.VideoFrame.from_ndarray(image, format="bgra")
                except Exception as exc:  # noqa: BLE001
                    self._bgra_unavailable = True
                    logger.warning("[ScreenTrack] BGRA frame path unavailable, falling back: %s", exc)
        frame_array = np.ascontiguousarray(image[:, :, :3])
        return av.VideoFrame.from_ndarray(frame_array, format="bgr24")

    def _reformat_output(self, frame: av.VideoFrame) -> av.VideoFrame:
        if self._target_resolution is not None:
            limit_w, limit_h = self._target_resolution
            scale = min(limit_w / frame.width, limit_h / frame.height)
            target_w = max(2, int(frame.width * scale))
            target_h = max(2, int(frame.height * scale))
            target_w -= target_w % 2
            target_h -= target_h % 2
            return frame.reformat(width=max(2, target_w), height=max(2, target_h), format="yuv420p")
        if self._max_width > 0 and frame.width > self._max_width:
            target_height = int(frame.height * self._max_width / frame.width)
            target_height -= target_height % 2
            return frame.reformat(width=self._max_width, height=target_height, format="yuv420p")
        return frame.reformat(format="yuv420p")

    def capture_frame(self):
        """Grab one screen frame as yuv420p, shared by WebRTC and MJPEG."""
        started = time.perf_counter()
        try:
            raw = self._sct.grab(self._monitor)
            frame = self._reformat_output(self._frame_from_raw(raw))
            if self._capture_error_count > 0:
                print("[ScreenTrack] capture recovered")
                self._capture_error_count = 0
        except Exception as exc:  # noqa: BLE001
            self._capture_error_count += 1
            if not self._logged_first_error:
                print(f"[ScreenTrack] capture failed: {exc}")
                self._logged_first_error = True
            if self._capture_error_count in (30, 120):
                print(
                    "[ScreenTrack] capture keeps failing; desktop may be locked or running in non-interactive session"
                )
            height = max(1, int(self._monitor.get("height", 720)))
            width = max(1, int(self._monitor.get("width", 1280)))
            fallback = np.zeros((height, width, 3), dtype=np.uint8)
            frame = av.VideoFrame.from_ndarray(fallback, format="bgr24")
            frame = self._reformat_output(frame)
        now = time.monotonic()
        self._cap_frames += 1
        self._cap_ms += (time.perf_counter() - started) * 1000.0
        if now - self._cap_since >= 2.0:
            logger.info(
                "[ScreenTrack] capture avg=%.1fms fps=%.1f out=%dx%d",
                self._cap_ms / self._cap_frames,
                self._cap_frames / (now - self._cap_since),
                frame.width,
                frame.height,
            )
            self._cap_frames = 0
            self._cap_ms = 0.0
            self._cap_since = now
        if not self._logged_first_frame:
            print(f"[ScreenTrack] first frame captured: {frame.width}x{frame.height} @ {self._fps}fps")
            self._logged_first_frame = True
        self._sent_frames += 1
        if self._sent_frames % max(1, self._fps) == 0:
            print(f"[ScreenTrack] sent frames: {self._sent_frames}")
        return frame

    async def next_timestamp(self):
        # aiortc's base pacing hardcodes 30 fps; honor --fps instead.
        if self.readyState != "live":
            raise MediaStreamError
        if hasattr(self, "_timestamp"):
            self._timestamp += max(1, int(VIDEO_CLOCK_RATE / self._fps))
            wait = self._start + (self._timestamp / VIDEO_CLOCK_RATE) - time.time()
            if wait > 0:
                await asyncio.sleep(wait)
        else:
            self._start = time.time()
            self._timestamp = 0
        return self._timestamp, VIDEO_TIME_BASE

    async def recv(self):
        pts, time_base = await self.next_timestamp()
        frame = self.capture_frame()
        frame.pts = pts
        frame.time_base = time_base
        return frame


class MJPEGScreenHandler(BaseHTTPRequestHandler):
    """Serves the screen as multipart/x-mixed-replace JPEG for Pinky's mjpegReader."""

    fps: int = 10
    max_width: int = 1280
    monitor_index: int = 1

    def log_message(self, fmt: str, *args: Any) -> None:
        print(f"[MJPEG] {self.address_string()} - {fmt % args}")

    def do_GET(self) -> None:
        from urllib.parse import urlsplit

        if urlsplit(self.path).path not in ("/", "/mjpeg"):
            self.send_error(404)
            return
        # One capture per client so mss() is never shared across threads.
        track = ScreenTrack(fps=self.fps, max_width=self.max_width, monitor_index=self.monitor_index)
        codec: av.CodecContext | None = None
        codec_size: tuple[int, int] | None = None
        interval = 1.0 / max(1, self.fps)
        self.send_response(200)
        self.send_header("Content-Type", "multipart/x-mixed-replace; boundary=frame")
        self.send_header("Cache-Control", "no-store")
        self.send_header("Pragma", "no-cache")
        self.send_header("Connection", "close")
        self.end_headers()
        try:
            while True:
                started = time.monotonic()
                frame = track.capture_frame().reformat(format="yuvj420p")
                size = (frame.width, frame.height)
                if codec is None or codec_size != size:
                    codec = av.CodecContext.create("mjpeg", "w")
                    codec.width, codec.height, codec.pix_fmt = size[0], size[1], "yuvj420p"
                    codec_size = size
                for packet in codec.encode(frame):
                    data = bytes(packet)
                    self.wfile.write(
                        b"--frame\r\n"
                        b"Content-Type: image/jpeg\r\n"
                        + f"Content-Length: {len(data)}\r\n\r\n".encode("ascii")
                        + data
                        + b"\r\n"
                    )
                self.wfile.flush()
                sleep = interval - (time.monotonic() - started)
                if sleep > 0:
                    time.sleep(sleep)
        except (BrokenPipeError, ConnectionResetError, OSError):
            pass


def start_mjpeg_server(host: str, port: int, fps: int, max_width: int, monitor_index: int) -> ThreadingHTTPServer:
    # libswscale warns once per frame that yuvj420p is deprecated; MJPEG's
    # encoder needs it for correct full-range JPEG, so silence that warning.
    av.logging.set_level(av.logging.ERROR)
    handler = type(
        "BoundMJPEGScreenHandler",
        (MJPEGScreenHandler,),
        {"fps": fps, "max_width": max_width, "monitor_index": monitor_index},
    )
    server = ThreadingHTTPServer((host, port), handler)
    server.daemon_threads = True
    thread = threading.Thread(target=server.serve_forever, daemon=True, name="mjpeg-server")
    thread.start()
    actual_port = server.server_address[1]
    print(f"[MJPEG] serving http://{host}:{actual_port}/ @ {fps}fps (max width {max_width})")
    return server


async def async_main(args: argparse.Namespace) -> None:
    agent = ScreenAgent(
        signaling_base=args.signal,
        token=args.token,
        session_id=args.session_id,
        fps=args.fps,
        max_width=args.max_width,
        monitor_index=args.monitor,
        trickle_ice=args.trickle_ice,
        ice_servers=args.ice_server,
        device_name=args.device_name,
    )
    try:
        await agent.run()
    finally:
        await agent._close_all_peers()


def main() -> None:
    args = parse_args()
    if args.signal and not args.token:
        raise SystemExit("--token is required when --signal is set")
    if not args.signal and args.mjpeg_port <= 0:
        raise SystemExit("provide --signal and/or --mjpeg-port")
    logging.basicConfig(
        level=logging.DEBUG if args.debug else logging.INFO,
        format="%(asctime)s %(levelname)s %(name)s %(message)s",
    )
    if not args.debug:
        logging.getLogger("aioice").setLevel(logging.WARNING)
        logging.getLogger("aiortc").setLevel(logging.WARNING)
    mjpeg_server = None
    if args.mjpeg_port > 0:
        # MJPEG fallback stays at most 10 fps; its JPEG encoding is heavy
        # next to the WebRTC VP8 path, which runs at args.fps.
        mjpeg_server = start_mjpeg_server(
            args.mjpeg_host, args.mjpeg_port, min(args.fps, 10), args.max_width, args.monitor
        )
    install_tuned_vp8_encoder()
    try:
        if args.signal:
            asyncio.run(async_main(args))
        else:
            print("[MJPEG] signaling disabled; press Ctrl+C to stop")
            try:
                while True:
                    time.sleep(1)
            except KeyboardInterrupt:
                pass
    finally:
        if mjpeg_server is not None:
            mjpeg_server.shutdown()
            mjpeg_server.server_close()


if __name__ == "__main__":
    main()
