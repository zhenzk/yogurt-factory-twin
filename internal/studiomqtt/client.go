// Package studiomqtt is an explicitly started, read-only MQTT3.1.1 source.
// It never publishes application messages, subscribes only confirmed filters,
// never opens a connection from New, Lookup, Discover or Status, and does not
// expose the raw Paho client to callers. Credentials remain in server memory.
package studiomqtt

import (
	"context"
	"errors"
	"net"
	"net/url"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

const maxActiveSources = 16

var activeSources = make(chan struct{}, maxActiveSources)

type Client struct {
	cfg     Config
	ep      endpoint
	cache   *dataCache
	life    sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
	testing bool
}

func New(cfg Config) (*Client, error) {
	cfg, ep, e := normalise(cfg)
	if e != nil {
		return nil, e
	}
	return &Client{cfg: cfg, ep: ep, cache: newDataCache(cfg)}, nil
}
func (c *Client) Status() Status                { return c.cache.snapshot() }
func (c *Client) Lookup(k PointKey) Reading     { return c.cache.lookup(k, time.Now().UTC()) }
func (c *Client) Discover(limit int) []PointKey { return c.cache.discover(limit) }
func (c *Client) Groups(limit int) []GroupInfo  { return c.cache.groups(limit) }
func (c *Client) DiscoverPage(f DiscoverFilter, offset, limit int) ([]PointKey, int) {
	return c.cache.discoverPage(f, offset, limit)
}
func (c *Client) GroupsPage(f DiscoverFilter, offset, limit int) ([]GroupInfo, int) {
	return c.cache.groupsPage(f, offset, limit)
}

// Start is deliberately explicit (not called by construction or a read).
// The connection attempt/reconnect loop is asynchronous, with fixed bounds.
func (c *Client) Start() error {
	c.life.Lock()
	defer c.life.Unlock()
	if c.done != nil || c.testing {
		return errors.New("MQTT source already started or testing")
	}
	select {
	case activeSources <- struct{}{}:
	default:
		return errors.New("MQTT source concurrency limit")
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	c.done = make(chan struct{})
	done := c.done
	c.cache.setState("connecting", "")
	go c.run(ctx, done)
	return nil
}
func (c *Client) Stop(ctx context.Context) error {
	if ctx == nil {
		return errors.New("invalid stop context")
	}
	c.life.Lock()
	done := c.done
	if done == nil {
		c.life.Unlock()
		return nil
	}
	c.cache.setState("stopping", "")
	c.cancel()
	c.life.Unlock()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Test connects once, checks explicit subscriptions via SUBACK, and disconnects.
// No measurements are ingested or persisted. A successful test isn't a live
// subscribed source or proof the broker publishes the expected data.
func (c *Client) Test(ctx context.Context) (Status, error) {
	result := Status{SourceID: c.cfg.SourceID, State: "test_failed", TestedAt: time.Now().UTC()}
	if ctx == nil {
		return result, errors.New("invalid test context")
	}
	c.life.Lock()
	if c.done != nil || c.testing {
		c.life.Unlock()
		return result, errors.New("MQTT source already started or testing")
	}
	select {
	case activeSources <- struct{}{}:
	default:
		c.life.Unlock()
		return result, errors.New("MQTT source concurrency limit")
	}
	c.testing = true
	c.life.Unlock()
	defer func() { c.life.Lock(); c.testing = false; <-activeSources; c.life.Unlock() }()
	testCtx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	ss, code := c.open(testCtx, true)
	if ss != nil {
		ss.close()
	}
	result.TestedAt = time.Now().UTC()
	if code != "" {
		result.LastErrorCode = code
		return result, errors.New(code)
	}
	result.State = "tested"
	result.TestOK = true
	return result, nil
}

type incoming struct {
	topic    string
	body     []byte
	retained bool
	received time.Time
}
type session struct {
	cancel   context.CancelFunc
	client   mqtt.Client
	lost     chan struct{}
	lostOnce sync.Once
	mu       sync.Mutex
	cache    *dataCache
	epoch    uint64
	pending  []incoming
	closed   bool
}

func (s *session) got(_ mqtt.Client, m mqtt.Message) {
	p := m.Payload()
	// Guard before any buffer copy. Paho enforces protocol; application payload
	// is additionally bounded, and arbitrary/unconfirmed topics are never cached.
	topic := m.Topic()
	received := time.Now().UTC()
	retained := m.Retained()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if len(p) > MaxPayloadBytes || !matches(s.cache.cfg.Filters, topic) || retained && !s.cache.cfg.AllowRetained {
		s.cache.reject(s.epoch)
		return
	}
	if s.epoch == 0 {
		// Some brokers deliver immediately after SUBACK, before Test/Start caller
		// has observed the token. Queue at most eight bounded messages; never
		// mark a source online until all SUBACKs are accepted.
		if len(s.pending) < 8 {
			s.pending = append(s.pending, incoming{topic, append([]byte(nil), p...), retained, received})
		}
		return
	}
	_ = s.cache.ingest(s.epoch, topic, p, received, retained)
}
func (s *session) activate(epoch uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || epoch == 0 {
		return
	}
	s.epoch = epoch
	for _, m := range s.pending {
		_ = s.cache.ingest(epoch, m.topic, m.body, m.received, m.retained)
	}
	s.pending = nil
}
func (s *session) close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.closed = true
	s.pending = nil
	s.mu.Unlock()
	// Closing the actual network connection cancels handshake/read and keeps
	// stop bounded even if no CONNACK/SUBACK or DISCONNECT is served.
	s.cancel()
	if s.client != nil {
		s.client.Disconnect(250)
	}
}
func waitToken(ctx context.Context, t mqtt.Token) bool {
	select {
	case <-ctx.Done():
		return false
	case <-t.Done():
		return t.Error() == nil
	}
}
func (c *Client) open(parent context.Context, test bool) (*session, string) {
	ctx, cancel := context.WithCancel(parent)
	ss := &session{cancel: cancel, lost: make(chan struct{}), cache: c.cache}
	if ctx.Err() != nil {
		ss.close()
		return nil, "mqtt_cancelled"
	}
	opts := mqtt.NewClientOptions().AddBroker(c.ep.uri).SetClientID(c.cfg.ClientID).
		SetUsername(c.cfg.Username).SetPassword(c.cfg.Password).
		SetProtocolVersion(4).SetCleanSession(true).SetAutoReconnect(false).SetConnectRetry(false).
		SetOrderMatters(true).SetKeepAlive(15 * time.Second).SetPingTimeout(5 * time.Second).
		SetConnectTimeout(5 * time.Second).SetWriteTimeout(5 * time.Second)
	// No will, file store, Publish, websocket, alternate broker, proxy, or
	// redirect. Connect only the approved endpoint with TLS verification.
	opts.SetCustomOpenConnectionFn(func(u *url.URL, _ mqtt.ClientOptions) (net.Conn, error) {
		if u == nil || u.String() != c.ep.uri {
			return nil, errors.New("mqtt_endpoint_mismatch")
		}
		attempt, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		conn, e := c.ep.dial(attempt)
		if e != nil {
			return nil, e
		}
		return newBoundedConn(ctx, conn), nil
	})
	opts.SetConnectionLostHandler(func(_ mqtt.Client, _ error) { ss.lostOnce.Do(func() { close(ss.lost) }) })
	// Route even unsolicited messages to the same filter guard so QoS1 packets
	// cannot bypass policy through the library default handler. Test discards all.
	if test {
		opts.SetDefaultPublishHandler(func(mqtt.Client, mqtt.Message) {})
	} else {
		opts.SetDefaultPublishHandler(ss.got)
	}
	ss.client = mqtt.NewClient(opts)
	handshake, done := context.WithTimeout(ctx, 8*time.Second)
	if !waitToken(handshake, ss.client.Connect()) {
		done()
		ss.close()
		if ctx.Err() != nil {
			return nil, "mqtt_cancelled"
		}
		return nil, "mqtt_connect_failed"
	}
	done()
	filters := make(map[string]byte, len(c.cfg.Filters))
	for _, f := range c.cfg.Filters {
		filters[f] = 1
	}
	handler := mqtt.MessageHandler(ss.got)
	if test {
		handler = func(mqtt.Client, mqtt.Message) {}
	}
	subCtx, subDone := context.WithTimeout(ctx, 6*time.Second)
	sub := ss.client.SubscribeMultiple(filters, handler)
	if !waitToken(subCtx, sub) {
		subDone()
		ss.close()
		if ctx.Err() != nil {
			return nil, "mqtt_cancelled"
		}
		return nil, "mqtt_subscribe_failed"
	}
	subDone()
	token, ok := sub.(*mqtt.SubscribeToken)
	if !ok {
		ss.close()
		return nil, "mqtt_subscribe_failed"
	}
	results := token.Result()
	if len(results) != len(filters) {
		ss.close()
		return nil, "mqtt_subscribe_failed"
	}
	for f := range filters {
		q, ok := results[f]
		if !ok || q > 1 {
			ss.close()
			return nil, "mqtt_subscription_denied"
		}
	}
	if ctx.Err() != nil || !ss.client.IsConnectionOpen() {
		ss.close()
		return nil, "mqtt_connection_lost"
	}
	select {
	case <-ss.lost:
		ss.close()
		return nil, "mqtt_connection_lost"
	default:
	}
	return ss, ""
}
func (c *Client) run(ctx context.Context, done chan struct{}) {
	defer func() {
		c.life.Lock()
		c.cache.setState("stopped", "")
		c.cancel = nil
		c.done = nil
		<-activeSources
		close(done)
		c.life.Unlock()
	}()
	backoff := time.Second
	for ctx.Err() == nil {
		c.cache.beginAttempt()
		ss, code := c.open(ctx, false)
		if ss != nil {
			if ctx.Err() != nil {
				ss.close()
				return
			}
			started := time.Now()
			epoch := c.cache.connected()
			ss.activate(epoch)
			select {
			case <-ctx.Done():
				ss.close()
				return
			case <-ss.lost:
			}
			c.cache.setState("reconnecting", "mqtt_connection_lost")
			ss.close()
			if time.Since(started) > 30*time.Second {
				backoff = time.Second
			}
		} else {
			if ctx.Err() != nil {
				return
			}
			c.cache.setState("reconnecting", code)
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		if backoff < 30*time.Second {
			backoff *= 2
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
		}
	}
}
