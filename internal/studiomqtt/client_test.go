package studiomqtt

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eclipse/paho.mqtt.golang/packets"
)

type mockMQTTConn struct {
	conn net.Conn
	mu   sync.Mutex
	acks atomic.Uint64
}

func (m *mockMQTTConn) write(p packets.ControlPacket) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	_ = m.conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	return p.Write(m.conn)
}
func (m *mockMQTTConn) send(topic string, payload []byte, qos byte, id uint16, retained bool) error {
	p := packets.NewControlPacket(packets.Publish).(*packets.PublishPacket)
	p.TopicName = topic
	p.Payload = payload
	p.Qos = qos
	p.MessageID = id
	p.Retain = retained
	return m.write(p)
}

type mockMQTTBroker struct {
	listener            net.Listener
	ready               chan *mockMQTTConn
	accepted, published atomic.Uint64
	deny                bool
	filters             []string
	username, password  string
	mu                  sync.Mutex
	connections         []*mockMQTTConn
	acceptDone          chan struct{}
	wg                  sync.WaitGroup
}

func mockBroker(t *testing.T, tlsConfig *tls.Config, deny bool, filters []string, username, password string) *mockMQTTBroker {
	t.Helper()
	ln, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	if tlsConfig != nil {
		ln = tls.NewListener(ln, tlsConfig)
	}
	b := &mockMQTTBroker{listener: ln, ready: make(chan *mockMQTTConn, 16), deny: deny, filters: filters, username: username, password: password, acceptDone: make(chan struct{})}
	go func() {
		defer close(b.acceptDone)
		for {
			conn, e := ln.Accept()
			if e != nil {
				return
			}
			b.accepted.Add(1)
			m := &mockMQTTConn{conn: conn}
			b.mu.Lock()
			b.connections = append(b.connections, m)
			b.mu.Unlock()
			b.wg.Add(1)
			go func() { defer b.wg.Done(); defer conn.Close(); b.serve(t, m) }()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		<-b.acceptDone
		b.mu.Lock()
		for _, c := range b.connections {
			_ = c.conn.Close()
		}
		b.mu.Unlock()
		b.wg.Wait()
	})
	return b
}
func (b *mockMQTTBroker) serve(t *testing.T, m *mockMQTTConn) {
	_ = m.conn.SetReadDeadline(time.Now().Add(6 * time.Second))
	p, e := packets.ReadPacket(m.conn)
	if e != nil {
		return
	} // untrusted TLS handshake can fail
	c, ok := p.(*packets.ConnectPacket)
	if !ok {
		t.Error("expected MQTT CONNECT")
		return
	}
	if c.ProtocolVersion != 4 || !c.CleanSession || c.WillFlag || !strings.HasPrefix(c.ClientIdentifier, "studio-") || c.Username != b.username || string(c.Password) != b.password {
		t.Error("unexpected MQTT CONNECT configuration")
		return
	}
	ack := packets.NewControlPacket(packets.Connack).(*packets.ConnackPacket)
	ack.ReturnCode = 0
	if m.write(ack) != nil {
		return
	}
	p, e = packets.ReadPacket(m.conn)
	if e != nil {
		return
	}
	sub, ok := p.(*packets.SubscribePacket)
	if !ok {
		t.Error("expected MQTT SUBSCRIBE")
		return
	}
	if len(sub.Topics) != len(b.filters) {
		t.Error("unexpected filters")
		return
	}
	wanted := map[string]bool{}
	for _, f := range b.filters {
		wanted[f] = true
	}
	for i, f := range sub.Topics {
		if !wanted[f] || sub.Qoss[i] != 1 {
			t.Error("unapproved subscription")
			return
		}
	}
	sa := packets.NewControlPacket(packets.Suback).(*packets.SubackPacket)
	sa.MessageID = sub.MessageID
	for range sub.Topics {
		code := byte(1)
		if b.deny {
			code = 0x80
		}
		sa.ReturnCodes = append(sa.ReturnCodes, code)
	}
	if m.write(sa) != nil {
		return
	}
	select {
	case b.ready <- m:
	default:
		t.Error("too many broker sessions")
		return
	}
	_ = m.conn.SetReadDeadline(time.Time{})
	for {
		p, e := packets.ReadPacket(m.conn)
		if e != nil {
			return
		}
		switch p.(type) {
		case *packets.PublishPacket:
			b.published.Add(1)
			t.Error("read-only client sent MQTT PUBLISH")
		case *packets.PubackPacket:
			m.acks.Add(1)
		case *packets.PingreqPacket:
			if m.write(packets.NewControlPacket(packets.Pingresp)) != nil {
				return
			}
		case *packets.DisconnectPacket:
			return
		default:
			t.Error("unexpected outgoing MQTT packet")
			return
		}
	}
}
func (b *mockMQTTBroker) next(t *testing.T) *mockMQTTConn {
	t.Helper()
	select {
	case c := <-b.ready:
		return c
	case <-time.After(5 * time.Second):
		t.Fatal("no actual broker subscription")
		return nil
	}
}
func waitFor(t *testing.T, desc string, fn func() bool) {
	t.Helper()
	until := time.Now().Add(5 * time.Second)
	for time.Now().Before(until) {
		if fn() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timeout: " + desc)
}
func TestLocalMQTTReadOnlyReconnect(t *testing.T) {
	filter := "fixture/+/telemetry"
	b := mockBroker(t, nil, false, []string{filter}, "fixture-user", "fixture-password")
	cfg := Config{SourceID: "fixture-source", Broker: "mqtt://" + b.listener.Addr().String(), Filters: []string{filter}, Username: "fixture-user", Password: "fixture-password", AllowPlaintextCredentials: true, StaleAfter: 2 * time.Second}
	c, e := New(cfg)
	if e != nil {
		t.Fatal(e)
	}
	if b.accepted.Load() != 0 || c.Status().State != "stopped" || len(c.Discover(10)) != 0 {
		t.Fatal("New opened connection")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	res, e := c.Test(ctx)
	if e != nil || !res.TestOK || res.Connected || res.Started || c.Status().Records != 0 {
		t.Fatal(res, e)
	}
	_ = b.next(t)
	if b.accepted.Load() != 1 {
		t.Fatal("Test made unexpected connections")
	}
	if e = c.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if e := c.Stop(ctx); e != nil {
			t.Error(e)
		}
	}()
	conn := b.next(t)
	waitFor(t, "subscribed", func() bool { return c.Status().Connected })
	if e = c.Start(); e == nil {
		t.Fatal("duplicate Start")
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	topic := "fixture/line/telemetry"
	key := PointKey{cfg.SourceID, topic, "fixture-client", "Division_Factory_Line_Stage_Device00", " literal.metric_009"} // replaced below with exact key
	key.Key = "literal.metric_009"
	if e = conn.send(topic, syntheticReport(t, now.UnixMilli()), 1, 1, false); e != nil {
		t.Fatal(e)
	}
	waitFor(t, "381 live points and protocol ACK", func() bool { return c.Status().Records == 381 && conn.acks.Load() == 1 })
	r := c.Lookup(key)
	if r.Quality != QualityOnline || r.Value == nil || !r.SourceTime.Equal(now) {
		t.Fatal(r)
	}
	sample := c.Lookup(PointKey{cfg.SourceID, topic, "fixture-client", "Division_Factory_Line_Stage_Device00", " same"})
	if sample.Value != nil {
		t.Fatal("invented trimmed key")
	}
	if len(c.Groups(20)) != 11 || len(c.Discover(500)) != 381 {
		t.Fatal("discovery")
	}
	if e = conn.send("different/line/telemetry", syntheticReport(t, now.UnixMilli()), 0, 0, false); e != nil {
		t.Fatal(e)
	}
	time.Sleep(75 * time.Millisecond)
	if c.Status().Records != 381 {
		t.Fatal("unconfirmed topic ingested")
	}
	if e = conn.send(topic, syntheticReport(t, now.UnixMilli()), 1, 2, false); e != nil {
		t.Fatal(e)
	}
	waitFor(t, "duplicate deduplicated", func() bool { return c.Status().DuplicatePackets == 1 && conn.acks.Load() == 2 })
	if !c.Lookup(key).ReceivedAt.Equal(r.ReceivedAt) {
		t.Fatal("duplicate changed receive timestamp")
	}
	_ = conn.conn.Close()
	waitFor(t, "offline after socket drop", func() bool { return !c.Status().Connected })
	if got := c.Lookup(key); got.Quality != QualityOffline || got.Value != nil || got.LastValue == nil {
		t.Fatal(got)
	}
	conn2 := b.next(t)
	waitFor(t, "resubscribed", func() bool { return c.Status().Connected })
	if got := c.Lookup(key); got.Quality != QualityStale || got.Value != nil {
		t.Fatal("old sample treated live", got)
	}
	if e = conn2.send(topic, syntheticReport(t, now.UnixMilli()), 0, 0, false); e != nil {
		t.Fatal(e)
	}
	waitFor(t, "reconnected duplicate remains stale", func() bool { return c.Status().DuplicatePackets == 2 })
	fresh := time.Now().UTC().Truncate(time.Millisecond)
	if e = conn2.send(topic, syntheticReport(t, fresh.UnixMilli()), 1, 3, false); e != nil {
		t.Fatal(e)
	}
	waitFor(t, "fresh source data after reconnect", func() bool {
		r := c.Lookup(key)
		return r.Quality == QualityOnline && r.SourceTime.Equal(fresh) && conn2.acks.Load() == 1
	})
	waitFor(t, "stale by age", func() bool { return c.Lookup(key).Quality == QualityStale })
	stopCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	if e = c.Stop(stopCtx); e != nil {
		t.Fatal(e)
	}
	count := b.accepted.Load()
	time.Sleep(1200 * time.Millisecond)
	if c.Status().State != "stopped" || c.Lookup(key).Value != nil || b.accepted.Load() != count || b.published.Load() != 0 {
		t.Fatal(c.Status(), count, b.accepted.Load(), b.published.Load())
	}
}
func testTLSCertificate(t *testing.T) (*tls.Config, []byte) {
	t.Helper()
	priv, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fixture loopback"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature, BasicConstraintsValid: true, IsCA: true, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}}
	der, e := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if e != nil {
		t.Fatal(e)
	}
	key, e := x509.MarshalPKCS8PrivateKey(priv)
	if e != nil {
		t.Fatal(e)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key})
	cert, e := tls.X509KeyPair(certPEM, keyPEM)
	if e != nil {
		t.Fatal(e)
	}
	return &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}, certPEM
}
func TestLocalTLSAndDeniedSubscription(t *testing.T) {
	tlsConfig, cert := testTLSCertificate(t)
	b := mockBroker(t, tlsConfig, false, []string{"fixture/#"}, "", "")
	cfg := Config{SourceID: "tls-fixture", Broker: "mqtts://" + b.listener.Addr().String(), Filters: []string{"fixture/#"}}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	c, e := New(cfg)
	if e != nil {
		t.Fatal(e)
	}
	if s, e := c.Test(ctx); e == nil || s.TestOK {
		t.Fatal("untrusted TLS accepted")
	}
	cfg.RootCAPEM = cert
	c, e = New(cfg)
	if e != nil {
		t.Fatal(e)
	}
	if s, e := c.Test(ctx); e != nil || !s.TestOK {
		t.Fatal(s, e)
	}
	_ = b.next(t)
	denied := mockBroker(t, nil, true, []string{"fixture/#"}, "", "")
	c, e = New(Config{SourceID: "denied", Broker: "tcp://" + denied.listener.Addr().String(), Filters: []string{"fixture/#"}})
	if e != nil {
		t.Fatal(e)
	}
	if s, e := c.Test(ctx); e == nil || s.TestOK || s.LastErrorCode != "mqtt_subscription_denied" {
		t.Fatal(s, e)
	}
	if denied.published.Load() != 0 || b.published.Load() != 0 {
		t.Fatal("unexpected MQTT publish")
	}
}
func TestConfigSecurityNoDial(t *testing.T) {
	valid := Config{SourceID: "cfg", Broker: "mqtt://127.0.0.1:1883", Filters: []string{"fixture/#"}}
	bad := []Config{}
	for _, broker := range []string{"http://127.0.0.1:1883", "mqtt://user:pw@127.0.0.1:1883", "mqtt://127.0.0.1:1883/path", "mqtt://127.0.0.1:1883?x=y", "mqtt://169.254.169.254:1883", "mqtt://metadata.google.internal:1883", "mqtt://100.100.100.200:1883", "mqtt://0.0.0.0:1883", "mqtt://127.0.0.1"} {
		c := valid
		c.Broker = broker
		bad = append(bad, c)
	}
	for _, f := range []string{"#", "+/+", "fixture/#/bad", "fixture/a+", "$share/group/fixture/#"} {
		c := valid
		c.Filters = []string{f}
		bad = append(bad, c)
	}
	c := valid
	c.Username = "fake"
	c.Password = "fake"
	bad = append(bad, c)
	for i, c := range bad {
		if _, e := New(c); e == nil {
			t.Errorf("accepted invalid configuration %d", i)
		}
	}
	c = valid
	c.Filters = []string{"#"}
	c.AllowBroadFilter = true
	if _, e := New(c); e != nil {
		t.Fatal(e)
	}
	_ = fmt.Sprint("only synthetic configuration")
}

func TestStopCancelsStalledHandshake(t *testing.T) {
	ln, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer ln.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		c, e := ln.Accept()
		if e == nil {
			accepted <- c
		}
	}()
	c, e := New(Config{SourceID: "stalled", Broker: "tcp://" + ln.Addr().String(), Filters: []string{"fixture/#"}})
	if e != nil {
		t.Fatal(e)
	}
	if e = c.Start(); e != nil {
		t.Fatal(e)
	}
	var conn net.Conn
	select {
	case conn = <-accepted:
		defer conn.Close()
	case <-time.After(2 * time.Second):
		t.Fatal("no handshake")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if e = c.Stop(ctx); e != nil || c.Status().State != "stopped" {
		t.Fatal(e, c.Status())
	}
	if c.Status().Connected || c.Status().Records != 0 {
		t.Fatal(c.Status())
	}
}
func TestCredentialsFormattingRedaction(t *testing.T) {
	cfg := Config{SourceID: "source", Username: "fixture-hidden-user", Password: "fixture-hidden-password", RootCAPEM: []byte("fixture-hidden-ca")}
	b, e := json.Marshal(cfg)
	if e != nil {
		t.Fatal(e)
	}
	for _, x := range []string{string(b), fmt.Sprintf("%+v", cfg), fmt.Sprintf("%#v", cfg)} {
		if strings.Contains(x, "fixture-hidden") {
			t.Fatal("diagnostic credential exposure")
		}
	}
}
