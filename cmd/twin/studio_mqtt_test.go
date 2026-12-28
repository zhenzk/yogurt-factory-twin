package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eclipse/paho.mqtt.golang/packets"
)

func TestStudioMQTTHTTPRealLoopback(t *testing.T) {
	s := onboardingFixture(t)
	ln, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	var accepted, published atomic.Int32
	var connsMu sync.Mutex
	var conns []net.Conn
	ready := make(chan net.Conn, 4)
	done := make(chan struct{})
	var wg sync.WaitGroup
	go func() {
		defer close(done)
		for {
			conn, e := ln.Accept()
			if e != nil {
				return
			}
			accepted.Add(1)
			connsMu.Lock()
			conns = append(conns, conn)
			connsMu.Unlock()
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
				p, e := packets.ReadPacket(conn)
				if e != nil {
					return
				}
				c, ok := p.(*packets.ConnectPacket)
				if !ok || c.Username != "synthetic-user" || string(c.Password) != "synthetic-secret" {
					t.Error("Unexpected CONNECT")
					return
				}
				if e = packets.NewControlPacket(packets.Connack).Write(conn); e != nil {
					return
				}
				p, e = packets.ReadPacket(conn)
				if e != nil {
					return
				}
				sub, ok := p.(*packets.SubscribePacket)
				if !ok || len(sub.Topics) != 1 || sub.Topics[0] != "fixture/+/telemetry" {
					t.Error("Unexpected SUBSCRIBE")
					return
				}
				a := packets.NewControlPacket(packets.Suback).(*packets.SubackPacket)
				a.MessageID = sub.MessageID
				a.ReturnCodes = []byte{1}
				if a.Write(conn) != nil {
					return
				}
				ready <- conn
				for {
					p, e = packets.ReadPacket(conn)
					if e != nil {
						return
					}
					switch p.(type) {
					case *packets.PublishPacket:
						published.Add(1)
						t.Error("Unexpected PUBLISH")
					case *packets.PingreqPacket:
						_ = packets.NewControlPacket(packets.Pingresp).Write(conn)
					case *packets.DisconnectPacket:
						return
					}
				}
			}()
		}
	}()
	t.Cleanup(func() {
		s.studioMQTT.close()
		_ = ln.Close()
		<-done
		connsMu.Lock()
		for _, c := range conns {
			_ = c.Close()
		}
		connsMu.Unlock()
		wg.Wait()
	})
	srv := httptest.NewServer(http.HandlerFunc(s.route))
	defer srv.Close()
	client := srv.Client()
	client.Timeout = 20 * time.Second
	call := func(method, path, token string, body, dst any, want int) string {
		t.Helper()
		var data []byte
		if body != nil {
			data, _ = json.Marshal(body)
		}
		req, e := http.NewRequest(method, srv.URL+path, bytes.NewReader(data))
		if e != nil {
			t.Fatal(e)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("X-Twin-Token", token)
		}
		resp, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		raw, e := io.ReadAll(resp.Body)
		if e != nil || resp.StatusCode != want {
			t.Fatalf("%s %s status=%d want=%d %s", method, path, resp.StatusCode, want, raw)
		}
		if dst != nil {
			if e = json.Unmarshal(raw, dst); e != nil {
				t.Fatal(e)
			}
		}
		return string(raw)
	}
	const api = "/api/studio/mqtt"
	admin, viewer := "onboard-admin", "onboard-view"
	var st studioMQTTSnapshot
	call("GET", api, "", nil, nil, 403)
	call("GET", api, viewer, nil, nil, 403)
	call("GET", api, admin, nil, &st, 200)
	if st.Configured || !st.RestartRequiresConfiguration {
		t.Fatal(st)
	}
	in := studioMQTTConfigInput{SourceID: "main", Broker: "mqtt://" + ln.Addr().String(), Username: "synthetic-user", Password: "synthetic-secret", Filters: []string{"fixture/+/telemetry"}, AllowPlaintextCredentials: true, StaleSec: 1}
	raw := call("PUT", api, admin, in, &st, 200)
	if accepted.Load() != 0 || !st.Configured || !st.Config.HasPassword || strings.Contains(raw, in.Password) || strings.Contains(raw, in.Username) {
		t.Fatal("configuration leaked or auto-connected")
	}
	call("POST", api+"/start", viewer, map[string]any{}, nil, 403)
	call("POST", api+"/test", admin, map[string]any{}, &st, 200)
	if st.LastTest == nil || !st.LastTest.TestOK || st.Status.Connected || st.Status.Records != 0 {
		t.Fatal(st)
	}
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("test subscription missing")
	}
	call("POST", api+"/start", admin, map[string]any{}, &st, 200)
	var conn net.Conn
	select {
	case conn = <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("live subscription missing")
	}
	call("PUT", api, admin, in, nil, 409)
	// Actual MQTT broker → subscriber → discovery → exact full tuple in normal
	// factory draft → explicit runtime publish. Zero is a legitimate online value.
	send := func(value float64) {
		payload, _ := json.Marshal(map[string]any{"clientid": "fixture-client", "time": time.Now().UTC().UnixMilli(), "车间.原组": map[string]any{" 压力.原点": value}})
		p := packets.NewControlPacket(packets.Publish).(*packets.PublishPacket)
		p.TopicName = "fixture/line/telemetry"
		p.Payload = payload
		if e := p.Write(conn); e != nil {
			t.Fatal(e)
		}
	}
	wait := func(desc string, fn func() bool) {
		t.Helper()
		until := time.Now().Add(5 * time.Second)
		for time.Now().Before(until) {
			if fn() {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("timeout " + desc)
	}
	send(0)
	var d struct{ Points []studioMQTTDiscovered }
	wait("discovery", func() bool {
		call("GET", api+"/discover", admin, nil, &d, 200)
		return len(d.Points) == 1 && d.Points[0].Value != nil
	})
	v := d.Points[0]
	if v.Key != " 压力.原点" || v.Group != "车间.原组" || v.ClientID != "fixture-client" || v.SourceTime == "" || v.ReceivedAt == "" || *v.Value != 0 {
		t.Fatal(v)
	}
	p := StudioPoint{ID: "real-pressure", Name: "测试压力", Unit: "bar", Source: "mqtt", SourceID: v.SourceID, Topic: v.Topic, ClientID: v.ClientID, Group: v.Group, Key: v.Key, AlarmEnabled: true, AlarmLow: -1, AlarmHigh: 10}
	if e := validateStudioPoint(p); e != nil {
		t.Fatal(e)
	}
	bad := p
	bad.Key = ""
	if validateStudioPoint(bad) == nil {
		t.Fatal("partial tuple accepted")
	}
	legacy := StudioPoint{ID: "legacy", Name: "Legacy address", Source: "mqtt", Address: "old-topic"}
	if validateStudioPoint(legacy) != nil {
		t.Fatal("legacy point rejected")
	}
	var created studioOnboardingResponse
	call("POST", "/api/studio/onboarding", admin, studioOnboardingRequest{Mode: "sample", Name: "Synthetic MQTT fixture", CellSize: 10, RequestID: strings.Repeat("b", 32)}, &created, 201)
	f := created.Factory
	f.Workshops[0].Devices[0].Points = []StudioPoint{p}
	call("PUT", "/api/studio/factories/"+f.ID, admin, f, &f, 200)
	call("POST", "/api/studio/releases/"+f.ID, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: f.Revision, ExpectedGeneration: 0}, nil, 200)
	runtime := "/api/studio/runtime/" + f.ID
	tile := f.Workshops[0].Devices[0].ID
	raw = call("GET", runtime, viewer, nil, nil, 200)
	for _, secret := range []string{p.Topic, p.ClientID, p.Group, p.Key, in.Password, in.Username} {
		if strings.Contains(raw, secret) {
			t.Fatalf("runtime leaked binding %s", secret)
		}
	}
	testPoint := runtime + "/points?version=1&tile=" + tile
	var points StudioSample
	read := func() { call("GET", testPoint, viewer, nil, &points, 200) }
	send(21)
	wait("fresh value", func() bool {
		read()
		return len(points.Readings) == 1 && points.Readings[0].Value != nil && *points.Readings[0].Value == 21
	})
	if points.State.State != "alarm" || !points.Readings[0].Alarm || points.Readings[0].Quality != "online" || points.Readings[0].At == "" || points.Readings[0].CollectedAt == "" {
		t.Fatal(points)
	}
	var summary struct{ States []StudioState }
	call("GET", runtime+"/summary?version=1&workshop="+f.Workshops[0].ID, viewer, nil, &summary, 200)
	if len(summary.States) == 0 || summary.States[0].State != "alarm" || summary.States[0].At != points.State.At {
		t.Fatal(summary)
	}
	t.Setenv("TWIN_VIEW_TOKEN", "")
	call("GET", runtime, "", nil, nil, 200)
	call("GET", testPoint, "", nil, nil, 403)
	call("GET", runtime+"/summary?version=1", "", nil, nil, 403)
	call("GET", api, "", nil, nil, 403)
	t.Setenv("TWIN_VIEW_TOKEN", viewer)
	wait("stale no value", func() bool { read(); return len(points.Readings) == 1 && points.Readings[0].Quality == "stale" })
	if points.Readings[0].Value != nil || points.Readings[0].Alarm || points.State.State != "stale" {
		t.Fatal(points)
	}
	_ = conn.Close()
	wait("broker disconnected", func() bool { read(); return points.State.State == "offline" })
	if points.Readings[0].Value != nil || points.Readings[0].Alarm {
		t.Fatal(points)
	}
	call("POST", api+"/stop", admin, map[string]any{}, &st, 200)
	read()
	if points.Readings[0].Value != nil || points.Readings[0].Alarm || points.State.State != "unconnected" {
		t.Fatal(points)
	}
	if accepted.Load() != 2 || published.Load() != 0 {
		t.Fatal(accepted.Load(), published.Load())
	}
	// Ordinary named maintenance account uses the same route without the recovery token.
	call("POST", "/api/studio/account/users", admin, map[string]any{"Action": "create", "Username": "fixtureworker", "Name": "Synthetic maintainer", "Password": "fixture-account-password"}, nil, 200)
	jar, _ := cookiejar.New(nil)
	client.Jar = jar
	call("POST", "/api/studio/account/login", "", map[string]any{"Username": "fixtureworker", "Password": "fixture-account-password"}, nil, 200)
	call("GET", api, "", nil, nil, 200)
	call("POST", "/api/studio/account/users", admin, map[string]any{"Action": "enable", "Username": "fixtureworker", "Enabled": false}, nil, 200)
	call("GET", api, "", nil, nil, 403)
	client.Jar = nil
	s.studioDemo = true
	call("GET", api, admin, nil, nil, 403)
	s.studioDemo = false
	t.Setenv("RENDER", "true")
	call("GET", api, admin, nil, nil, 403)
	fresh := &Server{}
	if fresh.studioMQTT.snapshot().Configured || fresh.productionMQTTTile(f.Workshops[0].Devices[0]).Readings[0].Value != nil {
		t.Fatal("configuration persisted or synthetic value used")
	}
}
