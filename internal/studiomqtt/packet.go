package studiomqtt

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"sync"
)

// Paho v1.5.1 MQTT3.1.1 decoder allocates from advertised remaining length.
// Limit at transport *before* its packet decoder receives the header.
const maxIncomingPacket = MaxPayloadBytes + MaxTopicBytes + 16

type boundedConn struct {
	net.Conn
	in                  *bufio.Reader
	header              [5]byte
	pos, num, remaining int
	closeOnce           sync.Once
	stop                func() bool
}

func newBoundedConn(ctx context.Context, c net.Conn) *boundedConn {
	b := &boundedConn{Conn: c, in: bufio.NewReaderSize(c, 8192)}
	// Use raw socket in cancellation callback, avoiding a race initializing stop.
	b.stop = context.AfterFunc(ctx, func() { _ = c.Close() })
	return b
}
func (b *boundedConn) Close() error {
	var err error
	b.closeOnce.Do(func() {
		if b.stop != nil {
			b.stop()
		}
		err = b.Conn.Close()
	})
	return err
}
func (b *boundedConn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if b.pos == b.num && b.remaining == 0 {
		v, e := b.in.ReadByte()
		if e != nil {
			return 0, e
		}
		b.header[0] = v
		b.pos = 0
		b.num = 1
		remaining, mul := 0, 1
		for i := 0; i < 4; i++ {
			x, e := b.in.ReadByte()
			if e != nil {
				return 0, e
			}
			b.header[b.num] = x
			b.num++
			remaining += int(x&127) * mul
			if x&128 == 0 {
				if i > 0 && x == 0 || remaining > maxIncomingPacket {
					_ = b.Close()
					return 0, errors.New("mqtt_incoming_packet_limit")
				}
				b.remaining = remaining
				break
			}
			if i == 3 {
				_ = b.Close()
				return 0, errors.New("mqtt_malformed_packet_length")
			}
			mul *= 128
		}
	}
	if b.pos < b.num {
		n := copy(p, b.header[b.pos:b.num])
		b.pos += n
		return n, nil
	}
	if len(p) > b.remaining {
		p = p[:b.remaining]
	}
	n, e := b.in.Read(p)
	b.remaining -= n
	if n == 0 && e == nil {
		return 0, io.ErrNoProgress
	}
	return n, e
}
