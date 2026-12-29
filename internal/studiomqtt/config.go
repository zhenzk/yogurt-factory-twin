package studiomqtt

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultRecords = 75000
	defaultStreams = 256
)

type Config struct {
	SourceID                  string        `json:"sourceID"`
	Broker                    string        `json:"broker"` // mqtt/tcp or mqtts/ssl; exact host:port, no URI credentials
	Filters                   []string      `json:"filters"`
	ClientID                  string        `json:"clientID,omitempty"` // subscriber ID, not payload clientid
	Username                  string        `json:"-"`
	Password                  string        `json:"-"`
	RootCAPEM                 []byte        `json:"-"` // optional additional trust root (not a file path)
	AllowPlaintextCredentials bool          `json:"allowPlaintextCredentials,omitempty"`
	AllowBroadFilter          bool          `json:"allowBroadFilter,omitempty"`
	AllowRetained             bool          `json:"allowRetained,omitempty"`
	StaleAfter                time.Duration `json:"-"`
	MaxPastAge                time.Duration `json:"-"`
	FutureSkew                time.Duration `json:"-"`
	Retention                 time.Duration `json:"-"`
	MaxRecords                int           `json:"maxRecords,omitempty"`
	MaxStreams                int           `json:"maxStreams,omitempty"`
}
type endpoint struct {
	addr, hostname, uri string
	tls                 *tls.Config
}

func normalise(cfg Config) (Config, endpoint, error) {
	var ep endpoint
	bad := errors.New("invalid MQTT source configuration")
	if !safeText(cfg.SourceID, 64) || len(cfg.Filters) < 1 || len(cfg.Filters) > MaxFilters {
		return cfg, ep, bad
	}
	seen := map[string]bool{}
	for _, f := range cfg.Filters {
		if !validFilter(f, cfg.AllowBroadFilter) || seen[f] {
			return cfg, ep, errors.New("invalid or unconfirmed broad MQTT filter")
		}
		seen[f] = true
	}
	cfg.Filters = append([]string(nil), cfg.Filters...)
	if cfg.Username != "" && !safeText(cfg.Username, 512) || cfg.Password != "" && !safeText(cfg.Password, 1024) || cfg.Password != "" && cfg.Username == "" || cfg.ClientID != "" && !safeText(cfg.ClientID, 128) {
		return cfg, ep, bad
	}
	u, e := url.Parse(cfg.Broker)
	if e != nil || u == nil || len(cfg.Broker) > 1024 || strings.TrimSpace(cfg.Broker) != cfg.Broker || u.User != nil || u.Host == "" || u.Opaque != "" || (u.Path != "" && u.Path != "/") || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(cfg.Broker, "\\%#") {
		return cfg, ep, errors.New("MQTT broker must be an exact host and port")
	}
	secure := false
	switch strings.ToLower(u.Scheme) {
	case "mqtt", "tcp":
	case "mqtts", "ssl", "tls":
		secure = true
	default:
		return cfg, ep, errors.New("MQTT broker scheme unsupported")
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	pn, e := strconv.Atoi(port)
	if e != nil || pn < 1 || pn > 65535 || strconv.Itoa(pn) != port || host == "" || strings.HasSuffix(host, ".") || blockedName(host) {
		return cfg, ep, bad
	}
	if ip, e := netip.ParseAddr(host); e == nil {
		if !allowedAddress(ip) {
			return cfg, ep, errors.New("MQTT broker address prohibited")
		}
		host = ip.String()
	} else {
		for _, label := range strings.Split(host, ".") {
			if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
				return cfg, ep, bad
			}
			for _, c := range label {
				if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
					return cfg, ep, bad
				}
			}
		}
		if strings.Trim(host, "0123456789.") == "" || len(host) > 253 {
			return cfg, ep, bad
		}
	}
	ep.hostname = host
	ep.addr = net.JoinHostPort(host, port)
	scheme := "tcp"
	if secure {
		scheme = "ssl"
	}
	ep.uri = scheme + "://" + ep.addr
	cfg.Broker = ep.uri
	if !secure && (cfg.Username != "" || cfg.Password != "") && !cfg.AllowPlaintextCredentials {
		return cfg, ep, errors.New("plaintext MQTT credentials require explicit approval")
	}
	if !secure && len(cfg.RootCAPEM) > 0 {
		return cfg, ep, errors.New("CA certificate requires MQTT TLS")
	}
	if len(cfg.RootCAPEM) > 64<<10 {
		return cfg, ep, bad
	}
	cfg.RootCAPEM = append([]byte(nil), cfg.RootCAPEM...)
	if secure {
		roots, e := x509.SystemCertPool()
		if e != nil || roots == nil {
			roots = x509.NewCertPool()
		}
		if len(cfg.RootCAPEM) > 0 && !roots.AppendCertsFromPEM(cfg.RootCAPEM) {
			return cfg, ep, errors.New("invalid MQTT CA certificate")
		}
		ep.tls = &tls.Config{MinVersion: tls.VersionTLS12, ServerName: host, RootCAs: roots}
	}
	if cfg.StaleAfter == 0 {
		cfg.StaleAfter = time.Minute
	}
	if cfg.MaxPastAge == 0 {
		cfg.MaxPastAge = 10 * time.Minute
	}
	if cfg.FutureSkew == 0 {
		cfg.FutureSkew = 30 * time.Second
	}
	if cfg.Retention == 0 {
		cfg.Retention = 24 * time.Hour
	}
	if cfg.StaleAfter < time.Second || cfg.StaleAfter > time.Hour || cfg.MaxPastAge < cfg.StaleAfter || cfg.MaxPastAge > 24*time.Hour || cfg.FutureSkew < 0 || cfg.FutureSkew > 5*time.Minute || cfg.Retention < cfg.MaxPastAge || cfg.Retention > 7*24*time.Hour {
		return cfg, ep, bad
	}
	if cfg.MaxRecords == 0 {
		cfg.MaxRecords = defaultRecords
	}
	if cfg.MaxStreams == 0 {
		cfg.MaxStreams = defaultStreams
	}
	if cfg.MaxRecords < 1 || cfg.MaxRecords > 100000 || cfg.MaxStreams < 1 || cfg.MaxStreams > 512 {
		return cfg, ep, bad
	}
	if cfg.ClientID == "" {
		id, e := randomClientID()
		if e != nil {
			return cfg, ep, errors.New("MQTT client ID unavailable")
		}
		cfg.ClientID = id
	}
	return cfg, ep, nil
}
func randomClientID() (string, error) {
	b := make([]byte, 8)
	if _, e := rand.Read(b); e != nil {
		return "", e
	}
	return "studio-" + hex.EncodeToString(b), nil
}
func blockedName(h string) bool {
	return h == "metadata" || h == "instance-data" || strings.HasPrefix(h, "metadata.") || strings.HasPrefix(h, "instance-data.") || h == "metadata.google.internal"
}
func allowedAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.Zone() != "" || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return false
	}
	if ip == netip.MustParseAddr("100.100.100.200") || ip == netip.MustParseAddr("168.63.129.16") || ip == netip.MustParseAddr("fd00:ec2::254") {
		return false
	}
	return ip.IsGlobalUnicast() || ip.IsLoopback()
}

// Resolve the explicitly configured endpoint only, reject forbidden DNS answers,
// connect to one of its resolved IPs directly (no environment proxy / redirects),
// and preserve the original hostname for TLS certificate verification.
func (ep endpoint) dial(ctx context.Context) (net.Conn, error) {
	var ips []netip.Addr
	if ip, e := netip.ParseAddr(ep.hostname); e == nil {
		ips = []netip.Addr{ip}
	} else {
		list, e := net.DefaultResolver.LookupNetIP(ctx, "ip", ep.hostname)
		if e != nil || len(list) == 0 || len(list) > 8 {
			return nil, errors.New("mqtt_dns_failed")
		}
		ips = list
	}
	for _, ip := range ips {
		if !allowedAddress(ip) {
			return nil, errors.New("mqtt_address_prohibited")
		}
	}
	_, port, _ := net.SplitHostPort(ep.addr)
	d := net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	for _, ip := range ips {
		addr := net.JoinHostPort(ip.String(), port)
		conn, e := d.DialContext(ctx, "tcp", addr)
		if e != nil {
			if ctx.Err() != nil {
				break
			}
			continue
		}
		if ep.tls != nil {
			t := tls.Client(conn, ep.tls.Clone())
			if e = t.HandshakeContext(ctx); e != nil {
				conn.Close()
				if ctx.Err() != nil {
					break
				}
				continue
			}
			return t, nil
		}
		return conn, nil
	}
	return nil, errors.New("mqtt_connect_failed")
}

// Prevent accidental diagnostic formatting from printing credentials.
func (Config) String() string   { return "MQTT configuration (credentials redacted)" }
func (Config) GoString() string { return "MQTT configuration (credentials redacted)" }
