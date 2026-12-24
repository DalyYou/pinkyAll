from dataclasses import dataclass, field
from datetime import datetime, timedelta, timezone
from threading import Lock
from typing import Any
from uuid import uuid4


@dataclass
class Session:
    session_id: str
    token: str
    target_host: str
    created_at: datetime
    expires_at: datetime
    state: str = "created"
    offer_sdp: dict[str, Any] | None = None
    answer_sdp: dict[str, Any] | None = None
    ice_candidates: list[dict[str, Any]] = field(default_factory=list)


class SessionManager:
    def __init__(self, ttl_minutes: int = 30):
        self._ttl = ttl_minutes
        self._items: dict[str, Session] = {}
        self._lock = Lock()

    def create(self, token: str, target_host: str) -> Session:
        now = datetime.now(timezone.utc)
        session = Session(
            session_id=str(uuid4()),
            token=token,
            target_host=target_host,
            created_at=now,
            expires_at=now + timedelta(minutes=self._ttl),
        )
        with self._lock:
            self._items[session.session_id] = session
        return session

    def get(self, session_id: str) -> Session | None:
        with self._lock:
            return self._items.get(session_id)

    def set_offer(self, session_id: str, offer: dict[str, Any]) -> None:
        with self._lock:
            session = self._items[session_id]
            session.offer_sdp = offer
            session.state = "connecting"

    def set_answer(self, session_id: str, answer: dict[str, Any]) -> None:
        with self._lock:
            session = self._items[session_id]
            session.answer_sdp = answer
            session.state = "connected"

    def add_ice(self, session_id: str, candidate: dict[str, Any]) -> None:
        with self._lock:
            session = self._items[session_id]
            session.ice_candidates.append(candidate)

    def close(self, session_id: str) -> None:
        with self._lock:
            session = self._items.get(session_id)
            if session:
                session.state = "closed"

    def cleanup_expired(self) -> int:
        now = datetime.now(timezone.utc)
        with self._lock:
            expired = [sid for sid, s in self._items.items() if s.expires_at < now]
            for sid in expired:
                del self._items[sid]
        return len(expired)
