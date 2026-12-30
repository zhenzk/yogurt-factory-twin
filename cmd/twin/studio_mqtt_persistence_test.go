package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eclipse/paho.mqtt.golang/packets"
)

const persistenceMQTTUsername = "fixture-only-reader"
const persistenceMQTTPassword = "fixture-only-password-61"

type persistenceMQTTBroker struct {
	addr      string
	accepted  atomic.Int32
	published atomic.Int32
	ready     chan net.Conn
}

func newPersistenceMQTTBroker(t *testing.T) *persistenceMQTTBroker {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	b := &persistenceMQTTBroker{addr: "mqtt://" + ln.Addr().String(), ready: make(chan net.Conn, 8)}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var conns []net.Conn
	acceptDone := make(chan struct{})
	go func() {
		defer close(acceptDone)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			b.accepted.Add(1)
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(20 * time.Second))
				p, err := packets.ReadPacket(c)
				if err != nil {
					return
				}
				connect, ok := p.(*packets.ConnectPacket)
				if !ok || connect.Username != persistenceMQTTUsername || string(connect.Password) != persistenceMQTTPassword {
					t.Error("restored CONNECT did not use fixture credentials")
					return
				}
				if packets.NewControlPacket(packets.Connack).Write(c) != nil {
					return
				}
				p, err = packets.ReadPacket(c)
				if err != nil {
					return
				}
				sub, ok := p.(*packets.SubscribePacket)
				if !ok || len(sub.Topics) != 1 || sub.Topics[0] != "fixture/+/reading" {
					t.Error("unexpected subscription")
					return
				}
				ack := packets.NewControlPacket(packets.Suback).(*packets.SubackPacket)
				ack.MessageID, ack.ReturnCodes = sub.MessageID, []byte{1}
				if ack.Write(c) != nil {
					return
				}
				b.ready <- c
				for {
					p, err = packets.ReadPacket(c)
					if err != nil {
						return
					}
					switch p.(type) {
					case *packets.PublishPacket:
						b.published.Add(1)
						t.Error("source published an application payload")
					case *packets.PingreqPacket:
						_ = packets.NewControlPacket(packets.Pingresp).Write(c)
					case *packets.DisconnectPacket:
						return
					}
				}
			}()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		<-acceptDone
		mu.Lock()
		for _, c := range conns {
			_ = c.Close()
		}
		mu.Unlock()
		wg.Wait()
	})
	return b
}
func (b *persistenceMQTTBroker) await(t *testing.T) net.Conn {
	t.Helper()
	select {
	case c := <-b.ready:
		return c
	case <-time.After(5 * time.Second):
		t.Fatal("missing loopback subscription")
	}
	return nil
}
func persistenceMQTTCall(t *testing.T, s *Server, method, suffix, token string, body any, want int) (studioMQTTSnapshot, string) {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(s.route))
	defer ts.Close()
	var data []byte
	if body != nil {
		data, _ = json.Marshal(body)
	}
	r, err := http.NewRequest(method, ts.URL+"/api/studio/mqtt"+suffix, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		r.Header.Set("X-Twin-Token", token)
	}
	resp, err := ts.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != want {
		t.Fatalf("%s %s expected %d; got %d: %s", method, suffix, want, resp.StatusCode, raw)
	}
	for _, credential := range []string{persistenceMQTTUsername, persistenceMQTTPassword} {
		if strings.Contains(string(raw), credential) {
			t.Fatal("response contains credential")
		}
	}
	var out studioMQTTSnapshot
	if want == 200 {
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
	}
	return out, string(raw)
}

func TestStudioMQTTPersistenceRestartAndStop(t *testing.T) {
	s := onboardingFixture(t)
	b := newPersistenceMQTTBroker(t)
	dbPath := filepath.Join(t.TempDir(), "synthetic.db")
	newServer := func() *Server {
		x := &Server{db: s.db, root: s.root}
		x.restoreLocalMQTTConfig(newStudioLocalConfigStore(dbPath))
		t.Cleanup(x.studioMQTT.close)
		return x
	}
	initial := newServer()
	admin := "onboard-admin"
	in := studioMQTTConfigInput{Broker: b.addr, Username: persistenceMQTTUsername, Password: persistenceMQTTPassword,
		Filters: []string{"fixture/+/reading"}, AllowPlaintextCredentials: true, StaleSec: 60}
	st, _ := persistenceMQTTCall(t, initial, "PUT", "", admin, in, 200)
	if st.Persistence != "local-encrypted" || st.RestartRequiresConfiguration || !st.Config.HasUsername || !st.Config.HasPassword || st.Config.AutoConnect || st.Status.Started {
		t.Fatal(st)
	}
	if b.accepted.Load() != 0 {
		t.Fatal("save opened a connection")
	}

	// The encrypted on-disk record cannot be grepped for credentials.
	files, err := os.ReadDir(dbPath + ".settings")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Join(dbPath+".settings", f.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte(persistenceMQTTUsername)) || bytes.Contains(raw, []byte(persistenceMQTTPassword)) {
			t.Fatal("credentials in plaintext")
		}
	}
	initial.studioMQTT.close()
	noAuto := newServer()
	st, _ = persistenceMQTTCall(t, noAuto, "GET", "", admin, nil, 200)
	if !st.Configured || st.RestartRequiresConfiguration || st.Config.AutoConnect || st.Status.Started || st.LastTest != nil || b.accepted.Load() != 0 {
		t.Fatal(st)
	}
	// Blank password/username keeps unchanged credentials. A different broker
	// cannot receive them inadvertently. The bad edit leaves the record intact.
	in.Username, in.Password = "", ""
	changed := in
	changed.Broker = "mqtt://127.0.0.1:1"
	persistenceMQTTCall(t, noAuto, "PUT", "", admin, changed, 400)
	in.AutoConnect = true
	st, _ = persistenceMQTTCall(t, noAuto, "PUT", "", admin, in, 200)
	if !st.Config.AutoConnect || !st.Config.HasPassword || st.Status.Started || b.accepted.Load() != 0 {
		t.Fatal(st)
	}
	noAuto.studioMQTT.close()

	// Disabling private access must not permit unattended connection, even if a
	// prior private configuration asked for auto start.
	t.Setenv("TWIN_ADMIN_TOKEN", "")
	noAuth := newServer()
	if st := noAuth.studioMQTT.snapshot(); st.Status.Started || st.StartupError == "" || !st.Config.AutoConnect {
		t.Fatal(st)
	}
	noAuth.studioMQTT.close()
	t.Setenv("TWIN_ADMIN_TOKEN", admin)

	// A new server and new key-store object restore the same selected policy.
	auto := newServer()
	conn := b.await(t)
	st, _ = persistenceMQTTCall(t, auto, "GET", "", admin, nil, 200)
	if !st.Config.AutoConnect || !st.Status.Started || st.LastTest != nil {
		t.Fatal(st)
	}
	payload, _ := json.Marshal(map[string]any{"clientid": "fixture-publisher", "time": time.Now().UTC().UnixMilli(), "fixture": map[string]any{"level": 37.5}})
	pub := packets.NewControlPacket(packets.Publish).(*packets.PublishPacket)
	pub.TopicName, pub.Payload = "fixture/a/reading", payload
	if err := pub.Write(conn); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	got := false
	for time.Now().Before(deadline) {
		_, raw := persistenceMQTTCall(t, auto, "GET", "/discover", admin, nil, 200)
		if strings.Contains(raw, "\"value\":37.5") {
			got = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !got {
		t.Fatal("restored subscription did not accept synthetic reading")
	}
	st, _ = persistenceMQTTCall(t, auto, "POST", "/stop", admin, struct{}{}, 200)
	if st.Status.Started || st.Config.AutoConnect || st.PersistenceError != "" {
		t.Fatal(st)
	}
	auto.studioMQTT.close()
	afterStop := newServer()
	st, _ = persistenceMQTTCall(t, afterStop, "GET", "", admin, nil, 200)
	if st.Config.AutoConnect || st.Status.Started || !st.Configured || st.LastTest != nil {
		t.Fatal(st)
	}
	time.Sleep(150 * time.Millisecond)
	if b.accepted.Load() != 1 || b.published.Load() != 0 {
		t.Fatal("unexpected network activity")
	}

	// Explicit credential clearing remains durable. Clear old username and
	// password together to avoid a password without its username.
	in.AutoConnect = false
	in.ClearUsername, in.ClearPassword = true, true
	st, _ = persistenceMQTTCall(t, afterStop, "PUT", "", admin, in, 200)
	if st.Config.HasUsername || st.Config.HasPassword {
		t.Fatal(st)
	}
	afterStop.studioMQTT.close()
	cleared := newServer()
	st, _ = persistenceMQTTCall(t, cleared, "GET", "", admin, nil, 200)
	if st.Config.HasUsername || st.Config.HasPassword || st.Status.Started {
		t.Fatal(st)
	}
	persistenceMQTTCall(t, cleared, "DELETE", "", admin, struct{}{}, 200)
	cleared.studioMQTT.close()
	deleted := newServer()
	if st := deleted.studioMQTT.snapshot(); st.Configured || st.Status.Started {
		t.Fatal(st)
	}
}

func TestStudioMQTTPersistenceFailClosed(t *testing.T) {
	s := onboardingFixture(t)
	admin := "onboard-admin"
	dbPath := filepath.Join(t.TempDir(), "synthetic.db")
	store := newStudioLocalConfigStore(dbPath)
	// Syntactically encrypted but invalid MQTT configuration must never start.
	if err := store.Save("mqtt", studioMQTTConfigInput{SourceID: "main", Broker: "mqtt://invalid", StaleSec: 60, AutoConnect: true}); err != nil {
		t.Fatal(err)
	}
	s.restoreLocalMQTTConfig(store)
	t.Cleanup(s.studioMQTT.close)
	st, _ := persistenceMQTTCall(t, s, "GET", "", admin, nil, 200)
	if st.Configured || st.PersistenceError == "" || st.Status.Started {
		t.Fatal(st)
	}
	in := studioMQTTConfigInput{Broker: "mqtt://127.0.0.1:1", Filters: []string{"fixture/reading"}}
	persistenceMQTTCall(t, s, "PUT", "", admin, in, 409)
	persistenceMQTTCall(t, s, "DELETE", "", admin, struct{}{}, 200)
	st, _ = persistenceMQTTCall(t, s, "PUT", "", admin, in, 200)
	if !st.Configured || st.PersistenceError != "" || st.Status.Started {
		t.Fatal(st)
	}

	// A demo server ignores even an existing approved local source record.
	in.SourceID = "main"
	in.StaleSec = 60
	in.AutoConnect = true
	if err := store.Save("mqtt", in); err != nil {
		t.Fatal(err)
	}
	demo := &Server{studioDemo: true}
	demo.restoreLocalMQTTConfig(store)
	if demo.studioMQTT.snapshot().Configured {
		t.Fatal("demo restored private source")
	}
	t.Setenv("RENDER", "true")
	remote := &Server{}
	remote.restoreLocalMQTTConfig(store)
	if remote.studioMQTT.snapshot().Configured {
		t.Fatal("Render restored private source")
	}
}

// When a durable policy cannot be updated, a live stop still cancels the
// subscription, but the operation may not advertise restart safety.
func TestStudioMQTTPersistenceStopWriteFailure(t *testing.T) {
	s := onboardingFixture(t)
	b := newPersistenceMQTTBroker(t)
	dbPath := filepath.Join(t.TempDir(), "synthetic.db")
	s.restoreLocalMQTTConfig(newStudioLocalConfigStore(dbPath))
	t.Cleanup(s.studioMQTT.close)
	admin := "onboard-admin"
	in := studioMQTTConfigInput{Broker: b.addr, Username: persistenceMQTTUsername, Password: persistenceMQTTPassword,
		Filters: []string{"fixture/+/reading"}, AllowPlaintextCredentials: true, StaleSec: 60, AutoConnect: true}
	persistenceMQTTCall(t, s, "PUT", "", admin, in, 200)
	persistenceMQTTCall(t, s, "POST", "/start", admin, struct{}{}, 200)
	b.await(t)
	// Simulate key loss in a disposable, isolated directory. The old
	// encrypted record still exists, so it must not be silently overwritten.
	keyPath := filepath.Join(dbPath+".settings", studioKeyFile)
	if err := os.Remove(keyPath); err != nil {
		t.Fatal(err)
	}
	persistenceMQTTCall(t, s, "POST", "/stop", admin, struct{}{}, 503)
	st, _ := persistenceMQTTCall(t, s, "GET", "", admin, nil, 200)
	if st.Status.Started || !st.Config.AutoConnect || st.PersistenceError == "" {
		t.Fatal(st)
	}
	s.studioMQTT.close()
	next := &Server{root: s.root, db: s.db}
	next.restoreLocalMQTTConfig(newStudioLocalConfigStore(dbPath))
	t.Cleanup(next.studioMQTT.close)
	st, _ = persistenceMQTTCall(t, next, "GET", "", admin, nil, 200)
	if st.Configured || st.Status.Started || st.PersistenceError == "" {
		t.Fatal(st)
	}
	time.Sleep(100 * time.Millisecond)
	if b.accepted.Load() != 1 {
		t.Fatal("unreadable policy opened a new connection")
	}
}
