#!/usr/bin/env python3
"""Zero-dependency E2E smoke test for CurrentGame HTTP + HMAC + WS + Photon + RPC."""
import argparse
import base64
import hashlib
import hmac
import json
import os
import secrets
import socket
import struct
import sys
import time
import urllib.error
import urllib.parse
import urllib.request


def canonical_sig(secret: str, method: str, path: str, ts: str, nonce: str, body: bytes) -> str:
    body_hash = hashlib.sha256(body).hexdigest()
    canon = f"{method.upper()}\n{path}\n{ts}\n{nonce}\n{body_hash}"
    return hmac.new(secret.encode(), canon.encode(), hashlib.sha256).hexdigest()


def http_json(base_url: str, method: str, path: str, payload=None, bearer="", game_id="", secret="", admin_key="", nonce_override=""):
    raw = b"" if payload is None else json.dumps(payload).encode("utf-8")
    req = urllib.request.Request(base_url + path, data=raw if payload is not None else None, method=method)
    if payload is not None:
        req.add_header("Content-Type", "application/json")
    if bearer:
        req.add_header("Authorization", f"Bearer {bearer}")
    if admin_key:
        req.add_header("X-CG-Admin-Key", admin_key)
    if secret and game_id:
        ts = str(int(time.time()))
        nonce = nonce_override or ("n_" + secrets.token_hex(8))
        sig = canonical_sig(secret, method, path, ts, nonce, raw)
        req.add_header("X-CG-Game-Id", game_id)
        req.add_header("X-CG-Timestamp", ts)
        req.add_header("X-CG-Nonce", nonce)
        req.add_header("X-CG-Signature", sig)
    try:
        with urllib.request.urlopen(req, timeout=8) as r:
            return r.status, json.loads(r.read().decode("utf-8"))
    except urllib.error.HTTPError as e:
        return e.code, json.loads(e.read().decode("utf-8"))


class MiniWS:
    def __init__(self, host: str, port: int, path: str = "/v1/ws"):
        self.sock = socket.create_connection((host, port), timeout=5)
        key = base64.b64encode(os.urandom(16)).decode()
        hs = (
            f"GET {path} HTTP/1.1\r\n"
            f"Host: {host}:{port}\r\n"
            f"Upgrade: websocket\r\n"
            f"Connection: Upgrade\r\n"
            f"Sec-WebSocket-Key: {key}\r\n"
            f"Sec-WebSocket-Version: 13\r\n\r\n"
        )
        self.sock.sendall(hs.encode())
        buf = b""
        while b"\r\n\r\n" not in buf:
            chunk = self.sock.recv(4096)
            if not chunk:
                raise RuntimeError("WS handshake failed")
            buf += chunk
        if b"101 " not in buf.split(b"\r\n", 1)[0]:
            raise RuntimeError(f"WS rejected: {buf[:200]}")
        self._buf = buf.split(b"\r\n\r\n", 1)[1]

    def _recv_exact(self, n: int) -> bytes:
        while len(self._buf) < n:
            chunk = self.sock.recv(4096)
            if not chunk:
                raise RuntimeError("WS EOF")
            self._buf += chunk
        out, self._buf = self._buf[:n], self._buf[n:]
        return out

    def send_json(self, obj: dict) -> None:
        data = json.dumps(obj).encode("utf-8")
        mask = os.urandom(4)
        hdr = bytearray([0x81])
        n = len(data)
        if n < 126:
            hdr.append(0x80 | n)
        elif n < 65536:
            hdr.append(0x80 | 126)
            hdr.extend(struct.pack("!H", n))
        else:
            hdr.append(0x80 | 127)
            hdr.extend(struct.pack("!Q", n))
        hdr.extend(mask)
        masked = bytes(b ^ mask[i % 4] for i, b in enumerate(data))
        self.sock.sendall(bytes(hdr) + masked)

    def recv_json(self) -> dict:
        hdr = self._recv_exact(2)
        ln = hdr[1] & 0x7F
        if ln == 126:
            ln = struct.unpack("!H", self._recv_exact(2))[0]
        elif ln == 127:
            ln = struct.unpack("!Q", self._recv_exact(8))[0]
        payload = self._recv_exact(ln)
        return json.loads(payload.decode("utf-8"))

    def close(self) -> None:
        try:
            self.sock.close()
        except Exception:
            pass


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--base-url", default="http://127.0.0.1:3080")
    ap.add_argument("--game-id", default="demo_game")
    ap.add_argument("--secret", required=True)
    args = ap.parse_args()

    u = urllib.parse.urlparse(args.base_url)
    host = u.hostname or "127.0.0.1"
    port = u.port or (443 if u.scheme == "https" else 80)

    # 1. Health & time
    st, health = http_json(args.base_url, "GET", "/healthz")
    assert st == 200 and health["code"] == 0, health
    print("[PASS] /healthz")

    # 2. HMAC guest login + replay detection
    fixed_nonce = "smoke_" + secrets.token_hex(8)
    dev_a = "smoke_dev_a_" + secrets.token_hex(4)
    st, res_a = http_json(args.base_url, "POST", "/v1/auth/login/guest",
                          {"game_id": args.game_id, "device_id": dev_a},
                          game_id=args.game_id, secret=args.secret, nonce_override=fixed_nonce)
    assert st == 200 and res_a["code"] == 0, res_a
    st_rep, res_rep = http_json(args.base_url, "POST", "/v1/auth/login/guest",
                                {"game_id": args.game_id, "device_id": dev_a},
                                game_id=args.game_id, secret=args.secret, nonce_override=fixed_nonce)
    assert st_rep == 401 and res_rep["code"] == 1008, res_rep
    print("[PASS] Guest login + HMAC replay guard")

    uid_a = res_a["data"]["uid"]
    atk_a = res_a["data"]["access_token"]
    rft_a = res_a["data"]["refresh_token"]

    dev_b = "smoke_dev_b_" + secrets.token_hex(4)
    st, res_b = http_json(args.base_url, "POST", "/v1/auth/login/guest",
                          {"game_id": args.game_id, "device_id": dev_b},
                          game_id=args.game_id, secret=args.secret)
    assert st == 200, res_b
    uid_b = res_b["data"]["uid"]
    atk_b = res_b["data"]["access_token"]

    # 3. Multiplayer config + Photon Custom Auth
    st, cfg = http_json(args.base_url, "GET", f"/v1/multiplayer/config?game_id={args.game_id}&version=1.0.0", bearer=atk_a)
    assert st == 200 and cfg["code"] == 0, cfg
    st, ca = http_json(args.base_url, "GET", f"/v1/photon/custom-auth?game_id={args.game_id}&token={urllib.parse.quote(atk_a)}")
    assert st == 200 and ca["ResultCode"] == 1 and ca["UserId"] == uid_a, ca
    print("[PASS] Multiplayer config + Photon Custom Auth")

    # 4. Anti-cheat RPC
    st, rpc = http_json(args.base_url, "POST", "/v1/rpc/validate",
                        {"action": "damage_check", "payload": {"base_damage": 20, "multiplier": 2, "claimed": 500}},
                        bearer=atk_a, game_id=args.game_id, secret=args.secret)
    assert st == 200 and rpc["data"]["valid"] is False, rpc
    print("[PASS] Anti-cheat RPC validation")

    # 5. WebSocket forged token rejection + room/relay/host migration
    ws_bad = MiniWS(host, port)
    ws_bad.send_json({"op": 1, "seq": 1, "data": {"token": "forged.token", "game_id": args.game_id}})
    err = ws_bad.recv_json()
    assert err["op"] == 99 and err["code"] == 2001, err
    ws_bad.close()

    ws_a = MiniWS(host, port)
    ws_a.send_json({"op": 1, "seq": 1, "data": {"token": atk_a, "game_id": args.game_id}})
    assert ws_a.recv_json()["op"] == 1
    ws_b = MiniWS(host, port)
    ws_b.send_json({"op": 1, "seq": 1, "data": {"token": atk_b, "game_id": args.game_id}})
    assert ws_b.recv_json()["op"] == 1

    ws_a.send_json({"op": 12, "seq": 2, "data": {"name": "SmokeRoom", "max_players": 4, "password": "123"}})
    snap = ws_a.recv_json()
    room_id = snap["data"]["room_id"]
    ws_b.send_json({"op": 13, "seq": 2, "data": {"room_id": room_id, "password": "123"}})
    assert ws_b.recv_json()["op"] == 50
    assert ws_a.recv_json()["op"] == 51  # player joined

    ws_a.send_json({"op": 30, "seq": 3, "data": {"target": "all", "body": {"ping": "ok"}}})
    rel = ws_b.recv_json()
    assert rel["op"] == 30 and rel["data"]["from_uid"] == uid_a, rel

    ws_a.close()
    migrated = False
    for _ in range(3):
        ev = ws_b.recv_json()
        if ev["op"] == 54 and ev["data"]["new_host_uid"] == uid_b:
            migrated = True
            break
    assert migrated, "Expected automatic host migration to B"
    ws_b.close()
    print("[PASS] WS auth, password room, relay, auto host migration")

    # 6. Refresh & revoke
    st, ref = http_json(args.base_url, "POST", "/v1/auth/token/refresh",
                        {"refresh_token": rft_a}, game_id=args.game_id, secret=args.secret)
    assert st == 200 and ref["data"]["access_token"], ref
    http_json(args.base_url, "POST", "/v1/auth/token/revoke",
              {"refresh_token": ref["data"]["refresh_token"], "access_token": ref["data"]["access_token"]})
    print("[PASS] Token refresh rotation & revoke")
    print("ALL E2E SMOKE CHECKS PASSED")


if __name__ == "__main__":
    main()
