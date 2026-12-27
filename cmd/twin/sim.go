package main

// 服务端模拟 MQTT broker（真 MQTT 3.1.1 over WebSocket，数据明确模拟）。
// 每秒按设备 topic 发布多点位：yogurt/factory/{workshop}/{deviceId}
// payload {"sim":true,"ts":...,"seq":n,"data":{pointCode:value}}
// 不是真实 broker、不是真实工厂数据。

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"math/rand"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type SimBroker struct {
	srv       *Server
	mu        sync.Mutex
	seq       int64
	published int64
	clients   int64
	values    map[string]float64
	snapshot  []simMsg
	snapAt    int64
	rng       *rand.Rand
}
type simMsg struct {
	topic   string
	payload []byte
}

func NewSimBroker(s *Server) *SimBroker {
	return &SimBroker{srv: s, values: map[string]float64{}, rng: rand.New(rand.NewSource(time.Now().UnixNano()))}
}
func (b *SimBroker) status() map[string]any {
	return map[string]any{"ok": true, "simulated": true, "broker": "server-sim-mqtt",
		"seq": atomic.LoadInt64(&b.seq), "published": atomic.LoadInt64(&b.published),
		"clients": atomic.LoadInt64(&b.clients),
		"note":    "服务端模拟MQTT持续发布，非真实broker/工厂数据"}
}

func (b *SimBroker) snapshotMsgs() []simMsg {
	now := time.Now().Unix()
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.snapshot != nil && b.snapAt == now {
		return b.snapshot
	}
	b.seq++
	atomic.StoreInt64(&b.seq, b.seq)
	groups := map[string]map[string]float64{}
	bindings, err := b.srv.readBindings()
	if err != nil {
		return nil
	}
	for _, bd := range bindings {
		if en, ok := toFloat(bd["enabled"]); ok && en == 0 {
			continue
		}
		pid := strOf(bd["pointId"])
		parts := strings.Split(pid, ".")
		code := parts[len(parts)-1]
		topic := "yogurt/factory/" + strOf(bd["workshop"]) + "/" + strOf(bd["deviceId"])
		v, exists := b.values[pid]
		switch {
		case strOf(bd["behavior"]) == "status" || code == "RUN" || code == "M01_RUN" || code == "FAN01":
			if !exists || b.rng.Float64() < 0.015 {
				r := b.rng.Float64()
				switch {
				case r < 0.85:
					v = 1
				case r < 0.95:
					v = 2
				default:
					v = 0
				}
			}
		case strings.Contains(code, "ALARM") || strings.Contains(code, "ESTOP"):
			v = 0
		default:
			lo, hi := 0.0, 100.0
			if f, ok := toFloat(bd["min"]); ok && bd["min"] != nil {
				lo = f
			}
			if f, ok := toFloat(bd["max"]); ok && bd["max"] != nil {
				hi = f
			}
			if !exists {
				v = lo + (hi-lo)*(0.35+b.rng.Float64()*0.3)
			} else {
				v += (b.rng.Float64() - 0.5) * (hi - lo) * 0.02
			}
			v = math.Round(math.Max(lo, math.Min(hi, v))*100) / 100
		}
		b.values[pid] = v
		if groups[topic] == nil {
			groups[topic] = map[string]float64{}
		}
		groups[topic][code] = v
	}
	topics := make([]string, 0, len(groups))
	for t := range groups {
		topics = append(topics, t)
	}
	sort.Strings(topics)
	msgs := make([]simMsg, 0, len(topics))
	for _, t := range topics {
		payload, _ := json.Marshal(map[string]any{
			"sim": true, "ts": now * 1000, "seq": b.seq, "data": groups[t],
		})
		msgs = append(msgs, simMsg{t, payload})
	}
	b.snapshot, b.snapAt = msgs, now
	return msgs
}

func mqttPacket(ptype byte, body []byte) []byte {
	out := []byte{ptype}
	n := len(body)
	for {
		d := byte(n % 128)
		n /= 128
		if n > 0 {
			d |= 0x80
		}
		out = append(out, d)
		if n == 0 {
			break
		}
	}
	return append(out, body...)
}

type wsConn struct {
	conn net.Conn
	r    *bufio.Reader
	wmu  sync.Mutex
}

func (c *wsConn) send(payload []byte, opcode byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	head := []byte{0x80 | opcode}
	n := len(payload)
	switch {
	case n < 126:
		head = append(head, byte(n))
	case n < 65536:
		head = append(head, 126, byte(n>>8), byte(n))
	default:
		head = append(head, 127)
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(n))
		head = append(head, b[:]...)
	}
	if _, err := c.conn.Write(head); err != nil {
		return err
	}
	_, err := c.conn.Write(payload)
	return err
}
func (c *wsConn) recv() (byte, []byte, error) {
	var h [2]byte
	if _, err := io.ReadFull(c.r, h[:]); err != nil {
		return 0, nil, err
	}
	opcode := h[0] & 0x0F
	masked := h[1]&0x80 != 0
	n := int64(h[1] & 0x7F)
	if n == 126 {
		var b [2]byte
		if _, err := io.ReadFull(c.r, b[:]); err != nil {
			return 0, nil, err
		}
		n = int64(binary.BigEndian.Uint16(b[:]))
	} else if n == 127 {
		var b [8]byte
		if _, err := io.ReadFull(c.r, b[:]); err != nil {
			return 0, nil, err
		}
		n = int64(binary.BigEndian.Uint64(b[:]))
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(c.r, mask[:]); err != nil {
			return 0, nil, err
		}
	}
	data := make([]byte, n)
	if n > 0 {
		if _, err := io.ReadFull(c.r, data); err != nil {
			return 0, nil, err
		}
	}
	if masked {
		for i := range data {
			data[i] ^= mask[i%4]
		}
	}
	return opcode, data, nil
}

func (b *SimBroker) serve(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("Sec-WebSocket-Key")
	if key == "" {
		errJSON(w, 400, "websocket required")
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		errJSON(w, 500, "hijack unsupported")
		return
	}
	sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	accept := base64.StdEncoding.EncodeToString(sum[:])
	conn, rw, err := hj.Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	resp := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + accept + "\r\n"
	if strings.Contains(r.Header.Get("Sec-WebSocket-Protocol"), "mqtt") {
		resp += "Sec-WebSocket-Protocol: mqtt\r\n"
	}
	resp += "\r\n"
	if _, err := conn.Write([]byte(resp)); err != nil {
		return
	}
	ws := &wsConn{conn: conn, r: rw.Reader}
	atomic.AddInt64(&b.clients, 1)
	defer atomic.AddInt64(&b.clients, -1)

	subscribed := make(chan struct{})
	var subOnce sync.Once
	done := make(chan struct{})
	// 发布 goroutine：订阅后每秒持续发布
	go func() {
		select {
		case <-subscribed:
		case <-done:
			return
		}
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		publish := func() bool {
			for _, m := range b.snapshotMsgs() {
				body := make([]byte, 2, 2+len(m.topic)+len(m.payload))
				binary.BigEndian.PutUint16(body, uint16(len(m.topic)))
				body = append(body, m.topic...)
				body = append(body, m.payload...)
				if err := ws.send(mqttPacket(0x30, body), 2); err != nil {
					return false
				}
				atomic.AddInt64(&b.published, 1)
			}
			return true
		}
		if !publish() {
			conn.Close()
			return
		}
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if !publish() {
					conn.Close()
					return
				}
			}
		}
	}()
	defer close(done)

	var buf []byte
	for {
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		opcode, data, err := ws.recv()
		if err != nil {
			return
		}
		switch opcode {
		case 8:
			return
		case 9:
			_ = ws.send(data, 10)
		case 1, 2:
			buf = append(buf, data...)
			for len(buf) >= 2 {
				ln, mult, i := 0, 1, 1
				for i < len(buf) {
					d := buf[i]
					i++
					ln += int(d&127) * mult
					mult *= 128
					if d&128 == 0 {
						break
					}
				}
				if len(buf) < i+ln {
					break
				}
				ptype := buf[0] >> 4
				body := buf[i : i+ln]
				buf = buf[i+ln:]
				switch ptype {
				case 1: // CONNECT -> CONNACK
					_ = ws.send(mqttPacket(0x20, []byte{0, 0}), 2)
				case 8: // SUBSCRIBE -> SUBACK
					pid := []byte{0, 1}
					if len(body) >= 2 {
						pid = body[:2]
					}
					_ = ws.send(mqttPacket(0x90, append(pid, 0)), 2)
					subOnce.Do(func() { close(subscribed) })
				case 12: // PINGREQ
					_ = ws.send(mqttPacket(0xD0, nil), 2)
				case 14:
					return
				}
			}
		}
	}
}
