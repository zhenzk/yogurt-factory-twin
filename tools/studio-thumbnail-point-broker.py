#!/usr/bin/env python3
"""Synthetic loopback integration: actual executable restarts, no factory network.
Usage: python tools/studio-local-config-restart-smoke.py /absolute/path/to/twin
Uses only its own temporary directory, free ports and child process; remove temp on success.
"""
import contextlib, http.server, json, os, pathlib, signal, socket, socketserver, subprocess, sys, tempfile, threading, time, urllib.error, urllib.request

ROOT = pathlib.Path(__file__).resolve().parents[1]
BIN = pathlib.Path('.')
AI_TOKEN = 'fixture-ai-key-a8-c1-test'
MQ_USER = 'fixture-mqtt-user'
MQ_PASS = 'fixture-mqtt-password-a8-c1-test'
ADMIN = 'fixture-local-admin-22'
VIEW = 'fixture-view-only-77'
results=[]

def check(label):
    results.append(label); print('PASS', label, flush=True)

def free_port():
    with socket.socket() as s:
        s.bind(('127.0.0.1',0)); return s.getsockname()[1]

def wait(f, desc, timeout=12):
    end=time.monotonic()+timeout
    while time.monotonic()<end:
        try:
            if f(): return
        except (OSError, urllib.error.URLError): pass
        time.sleep(.08)
    raise AssertionError('timeout '+desc)

class MockAI(http.server.BaseHTTPRequestHandler):
    requests=[]
    def log_message(self,*a): pass
    def do_POST(self):
        data=json.loads(self.rfile.read(int(self.headers['Content-Length'])))
        ok=self.path=='/v1/chat/completions' and self.headers.get('Authorization')=='Bearer '+AI_TOKEN
        self.requests.append((ok,data.get('model')))
        body=json.dumps({'choices':[{'message':{'content':'OK'},'finish_reason':'stop'}]}).encode()
        self.send_response(200 if ok else 401);self.send_header('Content-Type','application/json');self.send_header('Content-Length',str(len(body)));self.end_headers();self.wfile.write(body)

def exact(s,n):
    out=b''
    while len(out)<n:
        b=s.recv(n-len(out))
        if not b: raise EOFError()
        out+=b
    return out

def packet(s):
    h=exact(s,1)[0]; multiplier=1; length=0
    for _ in range(4):
        b=exact(s,1)[0];length+=(b&127)*multiplier
        if b<128:return h>>4,exact(s,length)
        multiplier*=128
    raise ValueError('bad packet')

def field(data,offset):
    n=int.from_bytes(data[offset:offset+2],'big'); return data[offset+2:offset+2+n],offset+2+n

class MockBroker(socketserver.ThreadingTCPServer):
    allow_reuse_address=True; daemon_threads=True
    def __init__(self):
        super().__init__(('127.0.0.1',0),BrokerHandler); self.accepts=0;self.subs=0;self.publishes=0;self.invalid=0
class BrokerHandler(socketserver.BaseRequestHandler):
    def handle(self):
        s=self.request; s.settimeout(8); srv=self.server; srv.accepts+=1
        try:
            typ,d=packet(s); protocol,off=field(d,0);flags=d[off+1];off+=4;_,off=field(d,off)
            if flags&4: _,off=field(d,off);_,off=field(d,off)
            user,off=field(d,off) if flags&128 else (b'',off); pw,off=field(d,off) if flags&64 else (b'',off)
            if typ!=1 or protocol!=b'MQTT' or user!=MQ_USER.encode() or pw!=MQ_PASS.encode(): srv.invalid+=1;s.sendall(b'\x20\x02\x00\x04');return
            s.sendall(b'\x20\x02\x00\x00')
            typ,d=packet(s);topic,_=field(d,2)
            if typ!=8 or topic!=b'fixture/+/telemetry':srv.invalid+=1;return
            srv.subs+=1;s.sendall(b'\x90\x03'+d[:2]+b'\x01')
            topic=b'fixture/line/telemetry';payload=json.dumps({'clientid':'fixture-device','time':int(time.time()),'group-A':{' x.y':23.75},'group-B':{' x.y':56.78}}).encode();body=len(topic).to_bytes(2,'big')+topic+payload
            n=len(body);rem=bytearray()
            while True:
                b=n%128;n//=128;rem.append(b|(128 if n else 0))
                if not n:break
            s.sendall(b'\x30'+bytes(rem)+body)
            while True:
                typ,d=packet(s)
                if typ==3:srv.publishes+=1
                if typ==12:s.sendall(b'\xd0\x00')
                if typ==14:break
        except (EOFError,ConnectionError,TimeoutError):pass


broker=MockBroker();print(broker.server_address[1],flush=True);broker.serve_forever()
