from collections import defaultdict
from dataclasses import dataclass
from datetime import datetime, timezone
from pathlib import Path
from typing import Any
import ipaddress
from uuid import uuid4

from fastapi import FastAPI, HTTPException, Request, WebSocket, WebSocketDisconnect
from fastapi.middleware.cors import CORSMiddleware
from fastapi.responses import FileResponse
from fastapi.staticfiles import StaticFiles
from pydantic import BaseModel

from session_manager import SessionManager


app = FastAPI(title="WebRTC Signaling Server")
app.add_middleware(
    CORSMiddleware,
    allow_origins=["*"],
    allow_credentials=True,
    allow_methods=["*"],
    allow_headers=["*"],
)

session_manager = SessionManager(ttl_minutes=30)
ws_rooms: dict[str, list[WebSocket]] = defaultdict(list)
ws_roles: dict[str, dict[WebSocket, str]] = defaultdict(dict)
ice_backlog: dict[str, list[dict[str, Any]]] = defaultdict(list)
agent_registry: dict[str, dict[str, Any]] = {}
agent_ws_by_session: dict[str, WebSocket] = {}
viewer_ws_by_session: dict[str, dict[str, WebSocket]] = defaultdict(dict)
viewer_state_by_session: dict[str, dict[str, dict[str, Any]]] = defaultdict(dict)


@dataclass
class AgentRecord:
    agent_id: str
    ip: str
    session_id: str
    device_name: str
    token: str
    created_at: datetime
    last_seen: datetime
    state: str = "online"


class CreateSessionRequest(BaseModel):
    token: str
    target_host: str = "windows-remote"


class CreateSessionResponse(BaseModel):
    session_id: str
    ws_url: str
    expires_at: str


class SdpRequest(BaseModel):
    session_id: str
    token: str
    sdp: dict[str, Any]


class IceRequest(BaseModel):
    session_id: str
    token: str
    candidate: dict[str, Any]
    sender: str = ""


class CloseRequest(BaseModel):
    session_id: str
    token: str


class AgentRegisterRequest(BaseModel):
    token: str
    device_name: str = "screen-agent"
    session_id: str | None = None


class AgentRegisterResponse(BaseModel):
    agent_id: str
    session_id: str
    ip: str
    device_name: str
    state: str


class AgentListItem(BaseModel):
    agent_id: str
    session_id: str
    ip: str
    device_name: str
    state: str
    last_seen: datetime


class AgentHeartbeatRequest(BaseModel):
    token: str
    session_id: str
    agent_id: str


class ViewerJoinRequest(BaseModel):
    session_id: str
    viewer_id: str


class SessionMessageRequest(BaseModel):
    session_id: str
    token: str
    viewer_id: str
    sdp: dict[str, Any] | None = None
    candidate: dict[str, Any] | None = None
    sender: str = ""


def _require_session(session_id: str):
    session = session_manager.get(session_id)
    if not session:
        raise HTTPException(status_code=404, detail="Session not found")
    return session


def _check_token(session_id: str, token: str) -> None:
    session = _require_session(session_id)
    if session.token != token:
        raise HTTPException(status_code=401, detail="Invalid token")


async def _broadcast(session_id: str, message: dict[str, Any]) -> None:
    clients = ws_rooms.get(session_id, [])
    for ws in list(clients):
        try:
            await ws.send_json(message)
        except Exception:
            clients.remove(ws)


async def _send_to_role(session_id: str, role: str, message: dict[str, Any]) -> None:
    clients = ws_rooms.get(session_id, [])
    role_map = ws_roles.get(session_id, {})
    for ws in list(clients):
        if role_map.get(ws) != role:
            continue
        try:
            await ws.send_json(message)
        except Exception:
            clients.remove(ws)
            role_map.pop(ws, None)


async def _send_to_agent(session_id: str, message: dict[str, Any]) -> None:
    ws = agent_ws_by_session.get(session_id)
    if not ws:
        return
    try:
        await ws.send_json(message)
    except Exception:
        agent_ws_by_session.pop(session_id, None)


async def _send_to_viewer(session_id: str, viewer_id: str, message: dict[str, Any]) -> None:
    ws = viewer_ws_by_session.get(session_id, {}).get(viewer_id)
    if not ws:
        return
    try:
        await ws.send_json(message)
    except Exception:
        viewer_ws_by_session.get(session_id, {}).pop(viewer_id, None)


def _current_ip(request: Request) -> str:
    return request.client.host if request.client else "unknown"


def _create_or_get_agent_record(ip: str, token: str, device_name: str, session_id: str | None = None) -> AgentRecord:
    now = datetime.now(timezone.utc)
    existing = agent_registry.get(ip)
    if session_id is None and existing:
        session = session_manager.get(existing["session_id"])
        if session and session.state != "closed":
            existing["last_seen"] = now
            existing["state"] = session.state
            return AgentRecord(
                agent_id=existing["agent_id"],
                ip=ip,
                session_id=existing["session_id"],
                device_name=existing["device_name"],
                token=existing["token"],
                created_at=existing["created_at"],
                last_seen=now,
                state=existing["state"],
            )

    if session_id:
        session = session_manager.get(session_id)
        if not session:
            session = session_manager.create(token=token, target_host=device_name)
            session_id = session.session_id
    else:
        session = session_manager.create(token=token, target_host=device_name)
        session_id = session.session_id

    record = AgentRecord(
        agent_id=str(uuid4()),
        ip=ip,
        session_id=session_id,
        device_name=device_name,
        token=token,
        created_at=now,
        last_seen=now,
    )
    agent_registry[ip] = {
        "agent_id": record.agent_id,
        "ip": record.ip,
        "session_id": record.session_id,
        "device_name": record.device_name,
        "token": record.token,
        "created_at": record.created_at,
        "last_seen": record.last_seen,
        "state": record.state,
    }
    return record


def _touch_agent(session_id: str, agent_id: str) -> None:
    now = datetime.now(timezone.utc)
    for record in agent_registry.values():
        if record["session_id"] == session_id and record["agent_id"] == agent_id:
            record["last_seen"] = now
            session = session_manager.get(session_id)
            if session and session.state != "closed":
                record["state"] = session.state
            return


async def _replay_ice_for_role(session_id: str, role: str, target_ws: WebSocket) -> None:
    """Replay previously received ICE from the opposite role to a newly joined peer."""
    opposite = "agent" if role == "viewer" else "viewer"
    for item in ice_backlog.get(session_id, []):
        if item.get("sender") != opposite:
            continue
        try:
            await target_ws.send_json({"type": "ice", "candidate": item["candidate"]})
        except Exception:
            return


def _rewrite_mdns_candidate(candidate: dict[str, Any], client_host: str | None) -> dict[str, Any]:
    candidate_line = candidate.get("candidate", "")
    if not client_host or ".local" not in candidate_line.lower() or " typ host" not in candidate_line.lower():
        return candidate

    # Never rewrite to loopback; this breaks remote peers.
    try:
        if ipaddress.ip_address(client_host).is_loopback:
            return candidate
    except ValueError:
        if client_host.lower() in {"localhost", "::1"}:
            return candidate

    # Browsers behind some proxies may still present localhost in forwarded chains.
    if client_host.startswith("127."):
        return candidate

    parts = candidate_line.split()
    if len(parts) < 6:
        return candidate

    rewritten = dict(candidate)
    original_host = parts[4]
    parts[4] = client_host
    rewritten["candidate"] = " ".join(parts)
    rewritten["rewritten_from_mdns"] = True
    rewritten["original_host"] = original_host
    return rewritten


@app.post("/api/session/create", response_model=CreateSessionResponse)
def create_session(req: CreateSessionRequest):
    session = session_manager.create(token=req.token, target_host=req.target_host)
    return CreateSessionResponse(
        session_id=session.session_id,
        ws_url=f"/ws/session/{session.session_id}",
        expires_at=session.expires_at.isoformat(),
    )


@app.post("/api/agents/register", response_model=AgentRegisterResponse)
def register_agent(req: AgentRegisterRequest, request: Request):
    ip = _current_ip(request)
    record = _create_or_get_agent_record(ip=ip, token=req.token, device_name=req.device_name, session_id=req.session_id)
    return AgentRegisterResponse(
        agent_id=record.agent_id,
        session_id=record.session_id,
        ip=record.ip,
        device_name=record.device_name,
        state=record.state,
    )


@app.get("/api/agents/list", response_model=list[AgentListItem])
def list_agents():
    result: list[AgentListItem] = []
    for record in agent_registry.values():
        session = session_manager.get(record["session_id"])
        state = session.state if session else record["state"]
        result.append(
            AgentListItem(
                agent_id=record["agent_id"],
                session_id=record["session_id"],
                ip=record["ip"],
                device_name=record["device_name"],
                state=state,
                last_seen=record["last_seen"].isoformat() if hasattr(record["last_seen"], "isoformat") else str(record["last_seen"]),
            )
        )
    return result

@app.post("/api/agents/heartbeat")
def heartbeat_agent(req: AgentHeartbeatRequest):
    _check_token(req.session_id, req.token)
    _touch_agent(req.session_id, req.agent_id)
    return {"ok": True}


@app.post("/api/session/offer")
async def post_offer(req: SessionMessageRequest):
    _check_token(req.session_id, req.token)
    if not req.sdp:
        raise HTTPException(status_code=400, detail="sdp is required")
    session_manager.set_offer(req.session_id, req.sdp)
    viewer_state_by_session[req.session_id][req.viewer_id] = {
        "offer_sdp": req.sdp,
        "answer_sdp": None,
        "state": "offered",
    }
    await _send_to_agent(req.session_id, {"type": "offer", "viewer_id": req.viewer_id, "sdp": req.sdp})
    return {"ok": True}


@app.post("/api/session/answer")
async def post_answer(req: SessionMessageRequest):
    _check_token(req.session_id, req.token)
    if not req.sdp:
        raise HTTPException(status_code=400, detail="sdp is required")
    session_manager.set_answer(req.session_id, req.sdp)
    viewer_state = viewer_state_by_session[req.session_id].setdefault(req.viewer_id, {})
    viewer_state["answer_sdp"] = req.sdp
    viewer_state["state"] = "answered"
    await _send_to_viewer(req.session_id, req.viewer_id, {"type": "answer", "viewer_id": req.viewer_id, "sdp": req.sdp})
    return {"ok": True}


@app.post("/api/session/ice")
async def post_ice(req: SessionMessageRequest, request: Request):
    _check_token(req.session_id, req.token)
    if not req.candidate:
        raise HTTPException(status_code=400, detail="candidate is required")
    candidate = _rewrite_mdns_candidate(req.candidate, request.client.host if request.client else None)
    session_manager.add_ice(req.session_id, candidate)

    sender = (req.sender or "").lower()
    if sender in {"viewer", "agent"}:
        ice_backlog[req.session_id].append({"sender": sender, "viewer_id": req.viewer_id, "candidate": candidate})

    if sender == "viewer":
        await _send_to_agent(req.session_id, {"type": "ice", "viewer_id": req.viewer_id, "candidate": candidate})
    elif sender == "agent":
        await _send_to_viewer(req.session_id, req.viewer_id, {"type": "ice", "viewer_id": req.viewer_id, "candidate": candidate})
    else:
        await _broadcast(req.session_id, {"type": "ice", "candidate": candidate})
    return {"ok": True}


@app.get("/api/session/state")
def get_state(session_id: str):
    session = _require_session(session_id)
    return {
        "session_id": session.session_id,
        "state": session.state,
        "expires_at": session.expires_at.isoformat(),
    }


@app.post("/api/session/close")
async def close_session(req: CloseRequest):
    _check_token(req.session_id, req.token)
    session_manager.close(req.session_id)
    ice_backlog.pop(req.session_id, None)
    viewer_state_by_session.pop(req.session_id, None)
    await _broadcast(req.session_id, {"type": "closed"})
    await _send_to_agent(req.session_id, {"type": "closed"})
    return {"ok": True}


@app.websocket("/ws/session/{session_id}")
async def ws_session(websocket: WebSocket, session_id: str):
    _require_session(session_id)
    await websocket.accept()
    ws_rooms[session_id].append(websocket)

    try:
        while True:
            payload = await websocket.receive_json()
            if payload.get("type") == "agent_joined":
                ws_roles[session_id][websocket] = "agent"
                agent_ws_by_session[session_id] = websocket
                agent_id = payload.get("agent_id")
                if agent_id:
                    _touch_agent(session_id, agent_id)
                continue
            if payload.get("type") == "viewer_joined":
                viewer_id = payload.get("viewer_id")
                if not viewer_id:
                    continue
                ws_roles[session_id][websocket] = "viewer"
                viewer_ws_by_session[session_id][viewer_id] = websocket
                viewer_state = viewer_state_by_session[session_id].get(viewer_id)
                if viewer_state and viewer_state.get("answer_sdp"):
                    await websocket.send_json({"type": "answer", "viewer_id": viewer_id, "sdp": viewer_state["answer_sdp"]})
                continue
            continue
    except WebSocketDisconnect:
        pass
    finally:
        if websocket in ws_rooms[session_id]:
            ws_rooms[session_id].remove(websocket)
        role = ws_roles[session_id].pop(websocket, None)
        if role == "agent" and agent_ws_by_session.get(session_id) is websocket:
            agent_ws_by_session.pop(session_id, None)
        if role == "viewer":
            viewer_map = viewer_ws_by_session.get(session_id, {})
            for viewer_id, ws in list(viewer_map.items()):
                if ws is websocket:
                    viewer_map.pop(viewer_id, None)
                    viewer_state_by_session.get(session_id, {}).pop(viewer_id, None)
            # Viewers (web portal, Pinky) come and go on the same agent session.
            # Do not close the session when the last viewer disconnects: closing
            # it forced screen_agent.py to tear down all peers and re-register a
            # new session_id, stranding any other viewer on the old session and
            # making the remote desktop appear hung. Session lifetime is owned
            # by explicit /api/session/close and SessionManager TTL.


web_dir = Path(__file__).parent / "web"
if web_dir.exists():
    app.mount("/web", StaticFiles(directory=str(web_dir), html=True), name="web")


@app.get("/")
def index():
    index_file = web_dir / "index.html"
    if index_file.exists():
        return FileResponse(index_file)
    return {"ok": True, "message": "Web directory not found"}
