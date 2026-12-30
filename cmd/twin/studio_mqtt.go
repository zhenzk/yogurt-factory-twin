package main

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"yogurt-factory-twin/internal/studiomqtt"
)

const studioMQTTSourceID = "main"

// Production connections use an encrypted, instance-local record when a
// private store is installed. No telemetry or connection status is persisted.
// Public demo never uses this adapter, and nil-store fixtures remain ephemeral.
type studioMQTTConfigInput struct {
	SourceID, Broker, ClientID                                 string
	Username, Password, RootCAPEM                              string
	Filters                                                    []string
	AllowPlaintextCredentials, AllowBroadFilter, AllowRetained bool
	StaleSec                                                   int
	AutoConnect                                                bool
	ClearUsername, ClearPassword, ClearRootCA                  bool
}
type studioMQTTConfigView struct {
	SourceID, Broker, ClientID                                 string
	Filters                                                    []string
	HasUsername, HasPassword, HasRootCA                        bool
	AllowPlaintextCredentials, AllowBroadFilter, AllowRetained bool
	StaleSec                                                   int
	AutoConnect                                                bool
}
type studioMQTTSnapshot struct {
	Configured                   bool
	Config                       studioMQTTConfigView
	Status                       studiomqtt.Status
	LastTest                     *studiomqtt.Status
	RestartRequiresConfiguration bool
	Persistence                  string
	PersistenceError             string `json:",omitempty"`
	StartupError                 string `json:",omitempty"`
}
type studioMQTTState struct {
	mu                             sync.Mutex
	client                         *studiomqtt.Client
	config                         studioMQTTConfigView
	saved                          studioMQTTConfigInput
	store                          *studioLocalConfigStore
	persistenceError, startupError string
	restoreFailed                  bool
	lastTest                       *studiomqtt.Status
	busy, closing                  bool
	cancelTest                     context.CancelFunc
}

func (in studioMQTTConfigInput) view() studioMQTTConfigView {
	return studioMQTTConfigView{SourceID: in.SourceID, Broker: in.Broker, ClientID: in.ClientID,
		Filters: append([]string(nil), in.Filters...), HasUsername: in.Username != "",
		HasPassword: in.Password != "", HasRootCA: in.RootCAPEM != "",
		AllowPlaintextCredentials: in.AllowPlaintextCredentials, AllowBroadFilter: in.AllowBroadFilter,
		AllowRetained: in.AllowRetained, StaleSec: in.StaleSec, AutoConnect: in.AutoConnect}
}
func (in studioMQTTConfigInput) newClient() (*studiomqtt.Client, error) {
	if in.SourceID != studioMQTTSourceID || in.StaleSec < 1 || in.StaleSec > 3600 {
		return nil, errors.New("Invalid MQTT source ID or staleness period")
	}
	return studiomqtt.New(studiomqtt.Config{SourceID: in.SourceID, Broker: in.Broker, ClientID: in.ClientID,
		Username: in.Username, Password: in.Password, Filters: in.Filters, RootCAPEM: []byte(in.RootCAPEM),
		AllowPlaintextCredentials: in.AllowPlaintextCredentials, AllowBroadFilter: in.AllowBroadFilter,
		AllowRetained: in.AllowRetained, StaleAfter: time.Duration(in.StaleSec) * time.Second, MaxPastAge: time.Hour})
}

// Only a previously authenticated, explicitly saved policy may cause an
// asynchronous connection on server restart. New() never connects; invalid or
// unreadable records are not replaced, and never permit auto connection.
func (s *Server) restoreLocalMQTTConfig(store *studioLocalConfigStore) {
	if store == nil || !s.studioMQTTAllowed() {
		return
	}
	m := &s.studioMQTT
	m.mu.Lock()
	defer m.mu.Unlock()
	m.store = store
	var in studioMQTTConfigInput
	found, err := store.Load("mqtt", &in)
	if err != nil {
		m.restoreFailed = true
		m.persistenceError = "无法安全读取本机 MQTT 设置；未自动连接。请检查本地密钥或明确清除旧设置。"
		return
	}
	if !found {
		return
	}
	// Never treat write-only action flags as durable settings.
	if in.ClearUsername || in.ClearPassword || in.ClearRootCA {
		m.restoreFailed = true
		m.persistenceError = "本机 MQTT 设置无效；未自动连接。请明确清除旧设置。"
		return
	}
	c, err := in.newClient()
	if err != nil {
		m.restoreFailed = true
		m.persistenceError = "本机 MQTT 设置无效；未自动连接。请明确清除旧设置。"
		return
	}
	m.client, m.saved, m.config = c, in, in.view()
	if in.AutoConnect {
		if adminToken() == "" {
			m.startupError = "未设置独立实例管理员恢复口令，MQTT 自动连接已阻止。"
			return
		}
		if err := c.Start(); err != nil {
			m.startupError = "MQTT 自动连接未启动；请手动开始采集。"
		}
	}
}

func (m *studioMQTTState) saveLocked(in studioMQTTConfigInput) error {
	if m.store == nil {
		return nil
	}
	if m.restoreFailed {
		return errors.New("请明确清除无法读取的旧 MQTT 设置")
	}
	if err := m.store.Save("mqtt", in); err != nil {
		m.persistenceError = "无法安全保存本机 MQTT 设置；请检查本地密钥和目录权限。"
		return errors.New("MQTT 设置未保存")
	}
	m.persistenceError = ""
	return nil
}

func (m *studioMQTTState) snapshotLocked() studioMQTTSnapshot {
	out := studioMQTTSnapshot{Configured: m.client != nil, Config: m.config, LastTest: m.lastTest,
		RestartRequiresConfiguration: m.store == nil || m.client == nil || m.restoreFailed,
		Persistence:                  "session", PersistenceError: m.persistenceError, StartupError: m.startupError,
		Status: studiomqtt.Status{SourceID: studioMQTTSourceID, State: "stopped"}}
	if m.store != nil {
		out.Persistence = "local-encrypted"
	}
	if m.client != nil {
		out.Status = m.client.Status()
	} else {
		out.Config = studioMQTTConfigView{SourceID: studioMQTTSourceID, Filters: []string{}, StaleSec: 60}
	}
	return out
}
func (m *studioMQTTState) snapshot() studioMQTTSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshotLocked()
}
func (m *studioMQTTState) current() *studiomqtt.Client {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.client
}
func (m *studioMQTTState) close() {
	m.mu.Lock()
	m.closing = true
	c := m.client
	cancel := m.cancelTest
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if c != nil {
		ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
		defer stop()
		_ = c.Stop(ctx)
	}
}
func (s *Server) studioMQTTAllowed() bool { return !s.studioDemo && !isRender() }
func studioMQTTAuth(r *http.Request) bool {
	who, e := checkWrite(r)
	return e == nil && who != "anonymous-local" && who != ""
}
func studioMQTTCanReadTelemetry(r *http.Request) bool {
	if !studioAccountActive(r) {
		return false
	}
	if _, ok := studioAccountWho(r); ok {
		return true
	}
	token := extractToken(r)
	return match(token, adminToken()) || match(token, viewToken())
}
func mqttTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

type studioMQTTDiscovered struct {
	studiomqtt.PointKey
	Quality      string                `json:"quality"`
	SourceTime   string                `json:"sourceTime"`
	ReceivedAt   string                `json:"receivedAt"`
	Value        *float64              `json:"value"`
	IoTDBMapping studiomqtt.IoTDBField `json:"iotdbMapping"`
}

func (s *Server) studioMQTTRoute(w http.ResponseWriter, r *http.Request, p string) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.studioMQTTAllowed() {
		errJSON(w, 403, "MQTT disabled in public demonstration or demo mode")
		return
	}
	if !studioMQTTAuth(r) {
		errJSON(w, 403, "MQTT source requires an authenticated maintenance account or administrator token")
		return
	}
	m := &s.studioMQTT
	switch {
	case p == "mqtt" && r.Method == http.MethodGet:
		writeJSON(w, 200, m.snapshot())
		return
	case p == "mqtt" && r.Method == http.MethodPut:
		var in studioMQTTConfigInput
		if e := studioReadJSON(w, r, &in); e != nil {
			errJSON(w, 400, "Invalid MQTT source configuration")
			return
		}
		if !studioApprovedAccountTransport(r) {
			errJSON(w, 403, "MQTT 配置仅允许本机直连或已批准的 HTTPS")
			return
		}
		if in.SourceID == "" {
			in.SourceID = studioMQTTSourceID
		}
		if in.StaleSec == 0 {
			in.StaleSec = 60
		}
		if (in.ClearUsername && in.Username != "") || (in.ClearPassword && in.Password != "") || (in.ClearRootCA && in.RootCAPEM != "") {
			errJSON(w, 400, "不能同时填写和清除同一 MQTT 凭据")
			return
		}
		m.mu.Lock()
		if m.closing || m.busy || (m.client != nil && m.client.Status().Started) {
			m.mu.Unlock()
			errJSON(w, 409, "Stop MQTT acquisition before replacing configuration")
			return
		}
		if m.restoreFailed {
			m.mu.Unlock()
			errJSON(w, 409, "无法读取旧 MQTT 设置；请明确清除后重新配置")
			return
		}
		if in.AutoConnect && m.store == nil {
			m.mu.Unlock()
			errJSON(w, 400, "当前实例不支持保存 MQTT 自动连接策略")
			return
		}
		// Avoid accidentally sending an old credential or trusting the previous
		// certificate for a different endpoint. Empty fields preserve secrets
		// only when the endpoint has not changed; retyping/clear is explicit.
		preserveUser := in.Username == "" && !in.ClearUsername && m.saved.Username != ""
		preservePass := in.Password == "" && !in.ClearPassword && m.saved.Password != ""
		preserveCA := in.RootCAPEM == "" && !in.ClearRootCA && m.saved.RootCAPEM != ""
		if m.saved.Broker != "" && m.saved.Broker != in.Broker && (preserveUser || preservePass || preserveCA) {
			m.mu.Unlock()
			errJSON(w, 400, "Broker 已更改；请重新输入或明确清除原有用户名、密码和 CA")
			return
		}
		if preserveUser {
			in.Username = m.saved.Username
		}
		if preservePass {
			in.Password = m.saved.Password
		}
		if preserveCA {
			in.RootCAPEM = m.saved.RootCAPEM
		}
		in.ClearUsername, in.ClearPassword, in.ClearRootCA = false, false, false
		c, e := in.newClient()
		if e != nil {
			m.mu.Unlock()
			errJSON(w, 400, "Invalid MQTT configuration: "+e.Error())
			return
		}
		grant, valid := studioAccountAction(r)
		if !valid {
			m.mu.Unlock()
			errJSON(w, 403, errStudioAccountRevoked.Error())
			return
		}
		if e := m.saveLocked(in); e != nil {
			grant()
			m.mu.Unlock()
			errJSON(w, 503, e.Error())
			return
		}
		m.client, m.saved, m.config = c, in, in.view()
		m.lastTest, m.startupError = nil, ""
		out := m.snapshotLocked()
		grant()
		m.mu.Unlock()
		writeJSON(w, 200, out)
		return
	case p == "mqtt" && r.Method == http.MethodDelete:
		var empty struct{}
		if e := studioReadJSON(w, r, &empty); e != nil {
			errJSON(w, 400, "Expected an empty JSON object")
			return
		}
		m.mu.Lock()
		if m.closing || m.busy || (m.client != nil && m.client.Status().Started) {
			m.mu.Unlock()
			errJSON(w, 409, "Stop MQTT acquisition before clearing configuration")
			return
		}
		grant, valid := studioAccountAction(r)
		if !valid {
			m.mu.Unlock()
			errJSON(w, 403, errStudioAccountRevoked.Error())
			return
		}
		if m.store != nil {
			if e := m.store.Delete("mqtt"); e != nil {
				m.persistenceError = "无法安全清除本机 MQTT 设置；请检查本地密钥和目录权限。"
				grant()
				m.mu.Unlock()
				errJSON(w, 503, "MQTT 设置未清除")
				return
			}
		}
		m.client, m.lastTest = nil, nil
		m.saved, m.config = studioMQTTConfigInput{}, studioMQTTConfigView{}
		m.restoreFailed = false
		m.persistenceError, m.startupError = "", ""
		out := m.snapshotLocked()
		grant()
		m.mu.Unlock()
		writeJSON(w, 200, out)
		return
	case p == "mqtt/discover" && r.Method == http.MethodGet:
		q := r.URL.Query()
		limit, offset := 1000, 0
		if raw := q.Get("limit"); raw != "" {
			n, e := strconv.Atoi(raw)
			if e != nil || n < 1 || n > 2000 {
				errJSON(w, 400, "Discover limit must be 1–2000")
				return
			}
			limit = n
		}
		if raw := q.Get("offset"); raw != "" {
			n, e := strconv.Atoi(raw)
			if e != nil || n < 0 || n > 100000 {
				errJSON(w, 400, "Discover offset must be 0–100000")
				return
			}
			offset = n
		}
		filter := studiomqtt.DiscoverFilter{SourceID: q.Get("sourceID"), Topic: q.Get("topic"), ClientID: q.Get("clientID"), Group: q.Get("group"), Query: q.Get("q")}
		if len(filter.Query) > 256 || len(filter.SourceID) > 64 || len(filter.Topic) > 512 || len(filter.ClientID) > 256 || len(filter.Group) > 256 {
			errJSON(w, 400, "Discover filter too long")
			return
		}
		groupOnly := q.Get("groups") == "1"
		c := m.current()
		points := []studioMQTTDiscovered{}
		groups := []studiomqtt.GroupInfo{}
		total, groupTotal := 0, 0
		status := studiomqtt.Status{SourceID: studioMQTTSourceID, State: "stopped"}
		if c != nil {
			if groupOnly {
				groups, total = c.GroupsPage(filter, offset, limit)
				groupTotal = total
			} else {
				keys, n := c.DiscoverPage(filter, offset, limit)
				total = n
				for _, k := range keys {
					v := c.Lookup(k)
					points = append(points, studioMQTTDiscovered{PointKey: k, Quality: v.Quality, SourceTime: mqttTime(v.SourceTime), ReceivedAt: mqttTime(v.ReceivedAt), Value: v.Value, IoTDBMapping: studiomqtt.IoTDBMapping(k.Group, k.Key)})
				}
				// Legacy clients get a bounded first page of groups.
				if offset == 0 {
					groups, groupTotal = c.GroupsPage(filter, 0, min(limit, 512))
				}
			}
			status = c.Status()
		}
		writeJSON(w, 200, map[string]any{"Points": points, "Groups": groups, "Status": status, "Total": total, "GroupTotal": groupTotal, "Offset": offset, "Limit": limit})
		return
	case (p == "mqtt/test" || p == "mqtt/start" || p == "mqtt/stop") && r.Method == http.MethodPost:
		var empty struct{}
		if e := studioReadJSON(w, r, &empty); e != nil {
			errJSON(w, 400, "Expected an empty JSON object")
			return
		}
		m.mu.Lock()
		c := m.client
		if m.closing || m.busy {
			m.mu.Unlock()
			errJSON(w, 409, "MQTT operation already in progress")
			return
		}
		if c == nil {
			m.mu.Unlock()
			errJSON(w, 409, "Configure MQTT before connecting")
			return
		}
		if p == "mqtt/start" {
			// Start is explicit, but does not require a successful test or claim data is flowing.
			grant, valid := studioAccountAction(r)
			if !valid {
				m.mu.Unlock()
				errJSON(w, 403, errStudioAccountRevoked.Error())
				return
			}
			if e := c.Start(); e != nil {
				grant()
				m.mu.Unlock()
				errJSON(w, 409, "MQTT acquisition already active or unavailable")
				return
			}
			m.startupError = ""
			out := m.snapshotLocked()
			grant()
			m.mu.Unlock()
			writeJSON(w, 200, out)
			return
		}
		if p == "mqtt/test" && c.Status().Started {
			m.mu.Unlock()
			errJSON(w, 409, "Stop MQTT acquisition before testing")
			return
		}
		grant, valid := studioAccountAction(r)
		if !valid {
			m.mu.Unlock()
			errJSON(w, 403, errStudioAccountRevoked.Error())
			return
		}
		var policyErr error
		if p == "mqtt/stop" && m.saved.AutoConnect {
			// Save the disabled policy before stopping. If disk persistence
			// fails, still stop live reads but explicitly report that the
			// old policy remains on disk; never pretend restart is safe.
			disabled := m.saved
			disabled.AutoConnect = false
			if policyErr = m.saveLocked(disabled); policyErr == nil {
				m.saved, m.config = disabled, disabled.view()
			} else {
				m.persistenceError = "已请求停止当前采集，但磁盘上的自动连接策略未关闭；请修复本地设置后再次停止，或确认清除旧设置再重启。"
			}
		}
		m.busy = true
		timeout := 8 * time.Second
		if p == "mqtt/test" {
			timeout = 18 * time.Second
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		m.cancelTest = cancel
		grant()
		m.mu.Unlock()
		defer cancel()
		// Revocation cancels the one-off network test, not a separately
		// authorized persistent subscription or the stop operation.
		if p == "mqtt/test" {
			stopGuard := context.AfterFunc(studioAccountJobContext(r), cancel)
			defer stopGuard()
		}
		var result *studiomqtt.Status
		var e error
		if p == "mqtt/test" {
			v, err := c.Test(ctx)
			result = &v
			e = err
		} else {
			e = c.Stop(ctx)
		}
		m.mu.Lock()
		m.busy = false
		m.cancelTest = nil
		if result != nil {
			m.lastTest = result
		}
		out := m.snapshotLocked()
		m.mu.Unlock()
		if policyErr != nil {
			errJSON(w, 503, "MQTT 自动连接策略未保存为关闭；请修复后再次停止，或明确清除旧设置再重启")
			return
		}
		if e != nil {
			if p == "mqtt/test" {
				errJSON(w, 502, "MQTT connection or subscription test failed; see status")
			} else {
				errJSON(w, 503, "MQTT acquisition still stopping; retry status")
			}
			return
		}
		writeJSON(w, 200, out)
		return
	default:
		errJSON(w, 404, "MQTT route or method not found")
	}
}

func studioMQTTHasTuple(p StudioPoint) bool {
	return p.SourceID != "" || p.Topic != "" || p.ClientID != "" || p.Group != "" || p.Key != ""
}
func studioMQTTText(v string, n int) bool {
	if v == "" || len(v) > n || !utf8.ValidString(v) {
		return false
	}
	for _, r := range v {
		if unicode.IsControl(r) || r == unicode.ReplacementChar {
			return false
		}
	}
	return true
}
func validateStudioMQTTPoint(p StudioPoint) error {
	if !studioMQTTHasTuple(p) {
		return nil
	}
	if p.Source != "mqtt" || p.SourceID != studioMQTTSourceID || !studioMQTTText(p.Topic, studiomqtt.MaxTopicBytes) || strings.ContainsAny(p.Topic, "+#") || !studioMQTTText(p.ClientID, studiomqtt.MaxKeyBytes) || !studioMQTTText(p.Group, studiomqtt.MaxKeyBytes) || !studioMQTTText(p.Key, studiomqtt.MaxKeyBytes) {
		return errors.New("Invalid exact MQTT source/topic/client/group/key binding")
	}
	if p.AlarmEnabled && (math.IsNaN(p.AlarmLow) || math.IsNaN(p.AlarmHigh) || math.IsInf(p.AlarmLow, 0) || math.IsInf(p.AlarmHigh, 0) || p.AlarmLow >= p.AlarmHigh) {
		return errors.New("Invalid MQTT alarm thresholds")
	}
	return nil
}
func stripStudioMQTTBinding(p *StudioPoint) {
	p.SourceID, p.Topic, p.ClientID, p.Group, p.Key = "", "", "", "", ""
}
func studioFactoryHasMQTT(f StudioFactory) bool {
	for _, w := range f.Workshops {
		for _, p := range w.Points {
			if p.Source == "mqtt" && studioMQTTHasTuple(p) {
				return true
			}
		}
		for _, d := range w.Devices {
			for _, p := range d.Points {
				if p.Source == "mqtt" && studioMQTTHasTuple(p) {
					return true
				}
			}
		}
	}
	return false
}

func (s *Server) productionMQTTTile(t StudioTile) StudioSample {
	sample := productionStudioTile(t)
	if !s.studioMQTTAllowed() {
		return sample
	}
	c := s.studioMQTT.current()
	if c == nil {
		return sample
	}
	state := &sample.State
	var latest time.Time
	for i, p := range t.Points {
		if p.Source != "mqtt" || !studioMQTTHasTuple(p) || validateStudioMQTTPoint(p) != nil {
			continue
		}
		v := c.Lookup(studiomqtt.PointKey{SourceID: p.SourceID, Topic: p.Topic, ClientID: p.ClientID, Group: p.Group, Key: p.Key})
		r := &sample.Readings[i]
		r.At = mqttTime(v.SourceTime)
		r.CollectedAt = mqttTime(v.ReceivedAt)
		next := "unconnected"
		switch v.Quality {
		case studiomqtt.QualityOnline:
			if v.Value != nil {
				r.Value = v.Value
				r.Quality = "online"
				state.ValidCount++
				next = "normal"
				if p.AlarmEnabled && (*v.Value < p.AlarmLow || *v.Value > p.AlarmHigh) {
					r.Alarm = true
					state.AlarmCount++
					next = "alarm"
				}
			} else {
				r.Quality = "unconnected"
			}
		case studiomqtt.QualityStale:
			r.Quality = "stale"
			next = "stale"
		case studiomqtt.QualityOffline:
			r.Quality = "offline"
			next = "offline"
		default:
			r.Quality = "unconnected"
		}
		if statePriority(next) > statePriority(state.State) {
			state.State = next
		}
		if v.SourceTime.After(latest) {
			latest = v.SourceTime
		}
	}
	state.At = mqttTime(latest)
	return sample
}

// This is transport health, not a claim about any individual sample. No
// broker details or telemetry are included on the public health endpoint.
func (s *Server) studioAcquisition(r *http.Request) string {
	if s.studioDemo {
		if s.studioMock != nil {
			return "synthetic-http-mock"
		}
		return "synthetic-local"
	}
	if s.studioMQTTAllowed() {
		if c := s.studioMQTT.current(); c != nil {
			if !studioMQTTCanReadTelemetry(r) {
				return "unknown"
			}
			st := c.Status()
			if st.State == "stopped" || st.State == "stopping" {
				return "mqtt-stopped"
			}
			if st.Connected {
				return "mqtt-connected"
			}
			return "mqtt-disconnected"
		}
	}
	return "unconnected"
}
