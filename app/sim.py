# -*- coding: utf-8 -*-
"""服务端模拟 MQTT broker（真 MQTT 3.1.1 over WebSocket，数据明确模拟）。

持续按设备 topic 发布多点位消息：yogurt/factory/{workshop}/{deviceId}
payload {"sim":true,"ts":...,"seq":n,"data":{pointCode:value}}，前端按绑定表截取。
不是真实 broker、不是真实工厂数据；接真实源时改 datasource 配置指向现场 broker。
"""
import base64
import hashlib
import json
import random
import socket as _socket
import struct
import threading
import time

from .bindings import read_bindings

SIM = {"seq": 0, "published": 0, "clients": 0, "values": {}, "snapshot": None, "snapshot_at": 0}
SIM_LOCK = threading.Lock()


def sim_snapshot():
    """每秒生成一帧全厂模拟值（多客户端共享同一帧，避免各看各的）。"""
    now = int(time.time())
    with SIM_LOCK:
        if SIM["snapshot"] is not None and SIM["snapshot_at"] == now:
            return SIM["snapshot"]
        SIM["seq"] += 1
        groups = {}
        for b in read_bindings():
            if b.get("enabled") in (0, False):
                continue
            pid = b["pointId"]
            code = pid.split(".")[-1]
            topic = f"yogurt/factory/{b['workshop']}/{b['deviceId']}"
            v = SIM["values"].get(pid)
            if b.get("behavior") == "status" or code in ("RUN", "M01_RUN", "FAN01"):
                if v is None or random.random() < 0.015:
                    r = random.random()
                    v = 1 if r < 0.85 else (2 if r < 0.95 else 0)
            elif "ALARM" in code or "ESTOP" in code:
                v = 0
            else:
                lo = b["min"] if b["min"] is not None else 0
                hi = b["max"] if b["max"] is not None else 100
                if v is None:
                    v = lo + (hi - lo) * (0.35 + random.random() * 0.3)
                else:
                    v += (random.random() - 0.5) * (hi - lo) * 0.02
                v = round(max(lo, min(hi, v)), 2)
            SIM["values"][pid] = v
            groups.setdefault(topic, {})[code] = v
        msgs = [(t, json.dumps({"sim": True, "ts": now * 1000, "seq": SIM["seq"], "data": d},
                                ensure_ascii=False).encode()) for t, d in sorted(groups.items())]
        SIM["snapshot"], SIM["snapshot_at"] = msgs, now
        return msgs


def _mqtt_packet(ptype, body):
    out = bytearray([ptype])
    n = len(body)
    while True:
        d = n % 128
        n //= 128
        if n:
            d |= 0x80
        out.append(d)
        if not n:
            break
    return bytes(out) + body


def _ws_send(sock, payload, opcode=2):
    head = bytearray([0x80 | opcode])
    n = len(payload)
    if n < 126:
        head.append(n)
    elif n < 65536:
        head.append(126)
        head += struct.pack(">H", n)
    else:
        head.append(127)
        head += struct.pack(">Q", n)
    sock.sendall(bytes(head) + payload)


def _read_exact(rfile, n):
    buf = b""
    while len(buf) < n:
        chunk = rfile.read(n - len(buf))
        if not chunk:
            raise ConnectionError("closed")
        buf += chunk
    return buf


def _ws_recv(rfile):
    """读一帧客户端 WebSocket（处理掩码/分片长度）；返回 (opcode, payload)。"""
    b1, b2 = _read_exact(rfile, 2)
    opcode, masked, n = b1 & 0x0F, b2 & 0x80, b2 & 0x7F
    if n == 126:
        n = struct.unpack(">H", _read_exact(rfile, 2))[0]
    elif n == 127:
        n = struct.unpack(">Q", _read_exact(rfile, 8))[0]
    mask = _read_exact(rfile, 4) if masked else b"\0\0\0\0"
    data = bytearray(_read_exact(rfile, n)) if n else bytearray()
    for i in range(len(data)):
        data[i] ^= mask[i % 4]
    return opcode, bytes(data)


def sim_status():
    return {"ok": True, "simulated": True, "broker": "server-sim-mqtt",
            "seq": SIM["seq"], "published": SIM["published"], "clients": SIM["clients"],
            "note": "服务端模拟MQTT持续发布，非真实broker/工厂数据"}


def serve_sim_mqtt(handler):
    """WebSocket 升级 + 最小 MQTT broker：CONNECT/SUBSCRIBE/PING，订阅后每秒持续发布模拟消息。"""
    key = handler.headers.get("Sec-WebSocket-Key")
    if not key:
        return handler.send_json({"ok": False, "error": "websocket required"}, 400)
    accept = base64.b64encode(hashlib.sha1(
        (key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").encode()).digest()).decode()
    handler.send_response(101)
    handler.send_header("Upgrade", "websocket")
    handler.send_header("Connection", "Upgrade")
    handler.send_header("Sec-WebSocket-Accept", accept)
    if "mqtt" in (handler.headers.get("Sec-WebSocket-Protocol") or ""):
        handler.send_header("Sec-WebSocket-Protocol", "mqtt")
    handler.end_headers()
    handler.close_connection = True
    sock = handler.connection
    sock.settimeout(2)
    with SIM_LOCK:
        SIM["clients"] += 1
    buf, subscribed, last_pub = b"", False, 0.0
    try:
        while True:
            try:
                opcode, data = _ws_recv(handler.rfile)
            except (TimeoutError, _socket.timeout):
                opcode, data = None, b""
            if opcode == 8:
                break
            if opcode == 9:
                _ws_send(sock, data, opcode=10)
            elif opcode in (1, 2):
                buf += data
                while len(buf) >= 2:  # 解析 MQTT 包（可能粘包）
                    ln, mult, i = 0, 1, 1
                    while i < len(buf):
                        d = buf[i]
                        i += 1
                        ln += (d & 127) * mult
                        mult *= 128
                        if not d & 128:
                            break
                    if len(buf) < i + ln:
                        break
                    ptype, body = buf[0] >> 4, buf[i:i + ln]
                    buf = buf[i + ln:]
                    if ptype == 1:    # CONNECT -> CONNACK
                        _ws_send(sock, _mqtt_packet(0x20, b"\x00\x00"))
                    elif ptype == 8:  # SUBSCRIBE -> SUBACK，开始持续发布
                        pid = body[:2] if len(body) >= 2 else b"\x00\x01"
                        _ws_send(sock, _mqtt_packet(0x90, pid + b"\x00"))
                        subscribed = True
                    elif ptype == 12:  # PINGREQ -> PINGRESP
                        _ws_send(sock, _mqtt_packet(0xD0, b""))
                    elif ptype == 14:
                        return
            if subscribed and time.time() - last_pub >= 1.0:
                last_pub = time.time()
                for topic, payload in sim_snapshot():
                    tb = topic.encode()
                    _ws_send(sock, _mqtt_packet(0x30, struct.pack(">H", len(tb)) + tb + payload))
                    with SIM_LOCK:
                        SIM["published"] += 1
    except Exception:
        pass
    finally:
        with SIM_LOCK:
            SIM["clients"] = max(0, SIM["clients"] - 1)
