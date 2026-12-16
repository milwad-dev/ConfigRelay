package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/xtls/xray-core/app/dispatcher"
	"github.com/xtls/xray-core/app/proxyman"
	_ "github.com/xtls/xray-core/app/proxyman/outbound"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/proxy/vless"
	"github.com/xtls/xray-core/proxy/vless/outbound"
	"github.com/xtls/xray-core/transport/internet"
	"github.com/xtls/xray-core/transport/internet/grpc"
	"github.com/xtls/xray-core/transport/internet/httpupgrade"
	"github.com/xtls/xray-core/transport/internet/reality"
	"github.com/xtls/xray-core/transport/internet/splithttp"
	"github.com/xtls/xray-core/transport/internet/tcp"
	xtls "github.com/xtls/xray-core/transport/internet/tls"
	"github.com/xtls/xray-core/transport/internet/websocket"
)

// Full Xray instances share a process-wide dialer and gRPC connection pool.
// Isolate each one in this executable, with a private stdin pipe and no inbound.
type workerInput struct {
	Link, Host     string
	Deadline       time.Time
	AllowPlaintext bool
}

func (p httpsProbe) worker(ctx context.Context, u *url.URL, allowPlaintext bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	deadline, _ := ctx.Deadline()
	data, err := json.Marshal(workerInput{Link: u.String(), Host: p.host, Deadline: deadline, AllowPlaintext: allowPlaintext})
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, exe, "internal-xray-check")
	cmd.Stdin = strings.NewReader(string(data))
	if err := cmd.Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() >= int(unknownFailure) && exit.ExitCode() < len(failureLabels) {
			return failure(exit.ExitCode())
		}
		return workerFailure
	}
	return nil
}

func runXrayWorker(input io.Reader) int {
	var job workerInput
	if json.NewDecoder(io.LimitReader(input, 256<<10)).Decode(&job) != nil || !valid(job.Link) || (job.Host != defaultProbe.host && job.Host != alternateHost) || !job.Deadline.After(time.Now()) {
		return int(workerFailure)
	}
	u, _ := url.Parse(job.Link)
	options := checkOptions{AllowPlaintext: job.AllowPlaintext}
	config, reason := options.xrayConfig(u)
	if reason != "" {
		return int(workerFailure)
	}
	ctx, cancel := context.WithDeadline(context.Background(), job.Deadline)
	defer cancel()
	if err := (httpsProbe{host: job.Host}).throughXray(ctx, config); err != nil {
		return int(classify(err, proxyFailure))
	}
	return 0
}

func (p httpsProbe) throughXray(ctx context.Context, config *core.Config) error {
	instance, err := core.NewWithContext(ctx, config)
	if err != nil {
		return err
	}
	defer instance.Close()
	if err := instance.Start(); err != nil {
		return err
	}
	conn, err := core.Dial(ctx, instance, xnet.TCPDestination(xnet.DomainAddress(p.host), 443))
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	return p.request(ctx, conn)
}

// Construct only typed client settings. Never accept arbitrary Xray JSON,
// file paths, listeners or routing instructions from a subscription.
func xrayConfig(u *url.URL) (*core.Config, string) {
	return checkOptions{}.xrayConfig(u)
}

func (o checkOptions) xrayConfig(u *url.URL) (*core.Config, string) {
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, "invalid transport options"
	}
	network := q.Get("type")
	if network == "" || network == "raw" {
		network = "tcp"
	}
	if network == "ws" {
		network = "websocket"
	}
	if network == "xhttp" {
		network = "splithttp"
	}
	for key, values := range q {
		if len(values) != 1 || strings.ContainsAny(values[0], "\r\n\x00") {
			return nil, "invalid or repeated transport option"
		}
		switch key {
		case "type", "security", "encryption", "sni", "flow", "fp", "headerType":
		case "alpn":
			if q.Get("security") != "tls" {
				return nil, "ALPN requires TLS"
			}
		case "insecure", "allowInsecure":
			if q.Get("security") != "tls" || (values[0] != "0" && values[0] != "false") {
				return nil, "TLS verification cannot be disabled"
			}
		case "pcs", "pinSHA256":
			if q.Get("security") != "tls" {
				return nil, "certificate pinning requires TLS"
			}
		case "extra":
			if network != "splithttp" {
				return nil, "extra requires XHTTP"
			}
		case "host", "path":
			// Some exporters include a Host header even for raw REALITY TCP.
			// Without an HTTP header only the explicit SNI is used.
			if key == "host" && network == "tcp" && q.Get("security") == "reality" && q.Get("headerType") == "none" {
				continue
			}
			if network != "websocket" && network != "splithttp" && network != "httpupgrade" {
				return nil, "host and path require WebSocket, HTTPUpgrade or XHTTP"
			}
		case "mode":
			if network != "grpc" && network != "splithttp" {
				return nil, "mode requires gRPC or XHTTP"
			}
		case "serviceName", "authority":
			if network != "grpc" {
				return nil, "invalid gRPC options"
			}
		case "pbk", "sid", "spx":
			if q.Get("security") != "reality" {
				return nil, "invalid REALITY options"
			}
		default:
			return nil, "unrecognized transport option"
		}
	}
	account := &vless.Account{Id: u.User.Username(), Encryption: "none", Flow: q.Get("flow")}
	if enc := q.Get("encryption"); enc != "" && enc != "none" {
		if network != "splithttp" && network != "tcp" {
			return nil, "VLESS encryption requires TCP or XHTTP"
		}
		client, reason := parseEncryption(enc)
		if reason != "" {
			return nil, reason
		}
		// Xray's outbound consumes the key and handshake mode separately.
		account.Encryption = base64.RawURLEncoding.EncodeToString(client.NfsPKeysBytes[0])
		account.Seconds = client.Seconds
	}
	if header := q.Get("headerType"); header != "" && header != "none" {
		return nil, "HTTP header requires the basic TCP profile"
	}
	flow := q.Get("flow")
	if flow != "" && (flow != "xtls-rprx-vision" || network != "tcp") {
		return nil, "unsupported VLESS flow"
	}
	name := q.Get("sni")
	if name == "" {
		name = u.Hostname()
	}
	if !validHost(name) {
		return nil, "invalid server name"
	}
	fp := q.Get("fp")
	if fp != "" && xtls.GetFingerprint(fp) == nil {
		return nil, "unknown TLS fingerprint"
	}
	var security, settings *serial.TypedMessage
	switch q.Get("security") {
	case "", "none":
		if (network != "websocket" && network != "httpupgrade") || fp != "" || flow != "" {
			return nil, "transport requires TLS or REALITY"
		}
		if !o.AllowPlaintext {
			return nil, plaintextDisabled
		}
		// Some HTTPUpgrade exporters include SNI even without TLS. Only
		// the HTTP host is sent when the link specifies no security.
	case "tls":
		tlsConfig := &xtls.Config{ServerName: name, MinVersion: "1.2", Fingerprint: fp}
		if q.Has("pcs") || q.Has("pinSHA256") {
			value := q.Get("pcs")
			if !q.Has("pcs") {
				value = q.Get("pinSHA256")
			} else if q.Has("pinSHA256") && !strings.EqualFold(value, q.Get("pinSHA256")) {
				return nil, "conflicting certificate pins"
			}
			pin, err := hex.DecodeString(value)
			if err != nil || len(pin) != sha256.Size {
				return nil, "invalid SHA-256 certificate pin"
			}
			tlsConfig.PinnedPeerCertSha256 = [][]byte{pin}
		}
		if q.Get("alpn") != "" {
			tlsConfig.NextProtocol = strings.Split(q.Get("alpn"), ",")
		}
		security = serial.ToTypedMessage(tlsConfig)
	case "reality":
		if network != "tcp" && network != "grpc" && network != "splithttp" {
			return nil, "REALITY requires TCP, XHTTP or gRPC"
		}
		key, err := base64.RawURLEncoding.Strict().DecodeString(q.Get("pbk"))
		if err != nil || len(key) != 32 || q.Get("sni") == "" {
			return nil, "invalid REALITY key or missing SNI"
		}
		sid, err := hex.DecodeString(q.Get("sid"))
		if err != nil || len(sid) > 8 {
			return nil, "invalid REALITY short ID"
		}
		id := make([]byte, 8)
		copy(id, sid)
		path := q.Get("spx")
		if path == "" {
			path = "/"
		}
		if !strings.HasPrefix(path, "/") {
			return nil, "invalid REALITY path"
		}
		if fp == "" {
			fp = "chrome"
		}
		security = serial.ToTypedMessage(&reality.Config{ServerName: name, PublicKey: key, ShortId: id, Fingerprint: fp, SpiderX: path, SpiderY: make([]int64, 10)})
	default:
		return nil, "transport requires TLS or REALITY"
	}
	switch network {
	case "tcp":
		settings = serial.ToTypedMessage(&tcp.Config{})
	case "splithttp":
		host, path, mode := q.Get("host"), q.Get("path"), q.Get("mode")
		var padding *splithttp.RangeConfig
		if q.Has("extra") {
			var extra map[string]string
			if json.Unmarshal([]byte(q.Get("extra")), &extra) != nil || extra == nil {
				return nil, "invalid XHTTP extra"
			}
			for key, value := range extra {
				switch key {
				case "mode":
					if mode != "" && mode != value {
						return nil, "conflicting XHTTP modes"
					}
					mode = value
				case "xPaddingBytes":
					lo, hi, _ := strings.Cut(value, "-")
					from, err1 := strconv.ParseUint(lo, 10, 16)
					to, err2 := strconv.ParseUint(hi, 10, 16)
					if err1 != nil || err2 != nil || from == 0 || from > to || to > 4096 {
						return nil, "invalid XHTTP padding range"
					}
					padding = &splithttp.RangeConfig{From: int32(from), To: int32(to)}
				default:
					return nil, "unsupported XHTTP extra option"
				}
			}
		}
		if host != "" && !validHost(host) {
			return nil, "invalid XHTTP host"
		}
		if path == "" {
			path = "/"
		}
		if _, err := url.ParseRequestURI(path); err != nil || !strings.HasPrefix(path, "/") || strings.ContainsAny(path, " \t") {
			return nil, "invalid XHTTP path"
		}
		switch mode {
		case "":
			mode = "auto"
		case "auto", "packet-up", "stream-up", "stream-one":
		default:
			return nil, "unsupported XHTTP mode"
		}
		switch q.Get("alpn") {
		case "", "h2", "http/1.1", "h2,http/1.1":
		default:
			return nil, "unsupported XHTTP ALPN"
		}
		settings = serial.ToTypedMessage(&splithttp.Config{
			Host: host, Path: path, Mode: mode, XPaddingBytes: padding,
			UplinkHTTPMethod: "POST", SessionIDPlacement: "path", SeqPlacement: "path",
			UplinkDataPlacement: "auto", UplinkDataKey: "X-Data",
			XPaddingKey: "x_padding", XPaddingHeader: "X-Padding",
			XPaddingPlacement: "queryInHeader", XPaddingMethod: "repeat-x",
		})
	case "websocket", "httpupgrade":
		host, path := q.Get("host"), q.Get("path")
		if host != "" && !validHost(host) || path != "" && !strings.HasPrefix(path, "/") {
			return nil, "invalid WebSocket or HTTPUpgrade host or path"
		}
		if network == "httpupgrade" {
			settings = serial.ToTypedMessage(&httpupgrade.Config{Host: host, Path: path})
		} else {
			settings = serial.ToTypedMessage(&websocket.Config{Host: host, Path: path})
		}
	case "grpc":
		mode := q.Get("mode")
		if mode != "" && mode != "gun" && mode != "multi" {
			return nil, "unsupported gRPC mode"
		}
		settings = serial.ToTypedMessage(&grpc.Config{ServiceName: q.Get("serviceName"), Authority: q.Get("authority"), MultiMode: mode == "multi"})
	default:
		return nil, "unsupported transport"
	}
	stream := &internet.StreamConfig{
		ProtocolName: network, TransportSettings: []*internet.TransportConfig{{ProtocolName: network, Settings: settings}},
	}
	if security != nil {
		stream.SecurityType = security.Type
		stream.SecuritySettings = []*serial.TypedMessage{security}
	}
	port, _ := strconv.ParseUint(u.Port(), 10, 16)
	endpoint := &protocol.ServerEndpoint{Address: xnet.NewIPOrDomain(xnet.ParseAddress(u.Hostname())), Port: uint32(port), User: &protocol.User{Account: serial.ToTypedMessage(account)}}
	return &core.Config{
		App: []*serial.TypedMessage{serial.ToTypedMessage(&dispatcher.Config{}), serial.ToTypedMessage(&proxyman.OutboundConfig{})},
		Outbound: []*core.OutboundHandlerConfig{{
			SenderSettings: serial.ToTypedMessage(&proxyman.SenderConfig{StreamSettings: stream}),
			ProxySettings:  serial.ToTypedMessage(&outbound.Config{Vnext: endpoint}),
		}},
	}, ""
}
