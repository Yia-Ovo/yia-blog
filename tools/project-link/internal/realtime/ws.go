package realtime

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

	OpcodeContinuation byte = 0x0
	OpcodeText         byte = 0x1
	OpcodeClose        byte = 0x8
	OpcodePing         byte = 0x9
	OpcodePong         byte = 0xA

	wsMaxTextBytes   = 64 << 10
	wsMaxFragments   = 1024
	wsDefaultReadTO  = 45 * time.Second
	wsDefaultWriteTO = 8 * time.Second
	wsDefaultDialTO  = 10 * time.Second
)

// ErrCloseReceived 表示对端已发送合法 Close 控制帧。
var ErrCloseReceived = errors.New("websocket close frame received")

// Conn 是纯 Go 标准库实现的 RFC 6455 客户端 WebSocket 连接：
// - 所有客户端上行帧严格使用 4 字节加密随机掩码（RFC 6455 §5.1 / §5.3）；
// - 支持文本分片重组、控制帧穿插（Ping/Pong/Close）与 UTF-8 校验；
// - 写操作受 writeMu 串行保护，读操作由单一读循环拥有。
type Conn struct {
	conn    net.Conn
	reader  *bufio.Reader
	writeMu sync.Mutex

	fragmented    bool
	fragments     int
	fragment      []byte
	receivedClose bool
	closed        bool
	closeMu       sync.Mutex
}

// Dial 建立 RFC 6455 客户端 WebSocket 连接，支持 ws:// / wss://（自动兼容 http:// / https://）。
func Dial(ctx context.Context, rawURL string, headers http.Header) (*Conn, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("parse websocket url: %w", err)
	}
	useTLS := false
	switch strings.ToLower(u.Scheme) {
	case "ws", "http":
		useTLS = false
	case "wss", "https":
		useTLS = true
	default:
		return nil, fmt.Errorf("unsupported websocket scheme %q", u.Scheme)
	}
	if u.Host == "" {
		return nil, errors.New("websocket url missing host")
	}

	hostPort := u.Host
	if _, _, splitErr := net.SplitHostPort(hostPort); splitErr != nil {
		if useTLS {
			hostPort = net.JoinHostPort(u.Host, "443")
		} else {
			hostPort = net.JoinHostPort(u.Host, "80")
		}
	}

	dialer := &net.Dialer{Timeout: wsDefaultDialTO}
	rawConn, err := dialer.DialContext(ctx, "tcp", hostPort)
	if err != nil {
		return nil, fmt.Errorf("dial websocket tcp %s: %w", hostPort, err)
	}

	conn := rawConn
	if useTLS {
		serverName := u.Hostname()
		tlsConn := tls.Client(rawConn, &tls.Config{
			ServerName: serverName,
			MinVersion: tls.VersionTLS12,
		})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = rawConn.Close()
			return nil, fmt.Errorf("websocket tls handshake: %w", err)
		}
		conn = tlsConn
	}

	var keyBytes [16]byte
	if _, err := rand.Read(keyBytes[:]); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("generate websocket key: %w", err)
	}
	secKey := base64.StdEncoding.EncodeToString(keyBytes[:])

	reqURI := u.RequestURI()
	if reqURI == "" {
		reqURI = "/"
	}

	var reqBuf strings.Builder
	reqBuf.WriteString("GET " + reqURI + " HTTP/1.1\r\n")
	reqBuf.WriteString("Host: " + u.Host + "\r\n")
	reqBuf.WriteString("Upgrade: websocket\r\n")
	reqBuf.WriteString("Connection: Upgrade\r\n")
	reqBuf.WriteString("Sec-WebSocket-Version: 13\r\n")
	reqBuf.WriteString("Sec-WebSocket-Key: " + secKey + "\r\n")
	for k, vals := range headers {
		lower := strings.ToLower(k)
		if lower == "host" || lower == "upgrade" || lower == "connection" ||
			lower == "sec-websocket-version" || lower == "sec-websocket-key" {
			continue
		}
		for _, v := range vals {
			reqBuf.WriteString(k + ": " + v + "\r\n")
		}
	}
	reqBuf.WriteString("\r\n")

	deadline, hasDeadline := ctx.Deadline()
	if !hasDeadline {
		deadline = time.Now().Add(wsDefaultDialTO)
	}
	if err := conn.SetDeadline(deadline); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := writeAll(conn, []byte(reqBuf.String())); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("write websocket upgrade request: %w", err)
	}

	br := bufio.NewReaderSize(conn, 8192)
	dummyReq, _ := http.NewRequest(http.MethodGet, "http://"+u.Host+reqURI, nil)
	resp, err := http.ReadResponse(br, dummyReq)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("read websocket upgrade response: %w", err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		_ = resp.Body.Close()
		_ = conn.Close()
		return nil, fmt.Errorf("websocket upgrade rejected with HTTP %d", resp.StatusCode)
	}
	if !strings.EqualFold(strings.TrimSpace(resp.Header.Get("Upgrade")), "websocket") ||
		!headerHasToken(resp.Header.Values("Connection"), "upgrade") {
		_ = conn.Close()
		return nil, errors.New("invalid websocket upgrade response headers")
	}
	expectedAccept := computeAcceptKey(secKey)
	if strings.TrimSpace(resp.Header.Get("Sec-WebSocket-Accept")) != expectedAccept {
		_ = conn.Close()
		return nil, errors.New("invalid Sec-WebSocket-Accept digest")
	}

	_ = conn.SetDeadline(time.Time{})
	return &Conn{
		conn:   conn,
		reader: br,
	}, nil
}

// ReadFrame 读取一个完整的文本消息（已自动重组分片）或单个控制帧（Ping / Pong / Close）。
func (c *Conn) ReadFrame(timeout time.Duration) (byte, []byte, error) {
	if c.receivedClose {
		return 0, nil, ErrCloseReceived
	}
	if timeout <= 0 {
		timeout = wsDefaultReadTO
	}

	for {
		if err := c.conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
			return 0, nil, err
		}
		var header [2]byte
		if _, err := io.ReadFull(c.reader, header[:]); err != nil {
			return 0, nil, err
		}
		fin := header[0]&0x80 != 0
		rsv := header[0] & 0x70
		opcode := header[0] & 0x0f
		masked := header[1]&0x80 != 0
		if rsv != 0 {
			return 0, nil, errors.New("websocket frame has non-zero RSV bits")
		}
		if masked {
			return 0, nil, errors.New("websocket server frame must not be masked")
		}
		if opcode != OpcodeContinuation && opcode != OpcodeText && opcode != OpcodeClose && opcode != OpcodePing && opcode != OpcodePong {
			return 0, nil, fmt.Errorf("unsupported websocket opcode %d", opcode)
		}

		length := uint64(header[1] & 0x7f)
		switch length {
		case 126:
			var ext [2]byte
			if _, err := io.ReadFull(c.reader, ext[:]); err != nil {
				return 0, nil, err
			}
			length = uint64(binary.BigEndian.Uint16(ext[:]))
			if length < 126 {
				return 0, nil, errors.New("noncanonical websocket frame length")
			}
		case 127:
			var ext [8]byte
			if _, err := io.ReadFull(c.reader, ext[:]); err != nil {
				return 0, nil, err
			}
			length = binary.BigEndian.Uint64(ext[:])
			if length <= 65535 || length>>63 != 0 {
				return 0, nil, errors.New("invalid websocket 64-bit frame length")
			}
		}

		control := opcode >= 8
		if control && (!fin || length > 125) {
			return 0, nil, errors.New("invalid websocket control frame")
		}
		if !control {
			if (opcode == OpcodeContinuation && !c.fragmented) || (opcode == OpcodeText && c.fragmented) {
				return 0, nil, errors.New("invalid websocket continuation sequence")
			}
			if length > wsMaxTextBytes || length+uint64(len(c.fragment)) > wsMaxTextBytes {
				return 0, nil, errors.New("websocket text message exceeds limit")
			}
		}

		payload := make([]byte, int(length))
		if _, err := io.ReadFull(c.reader, payload); err != nil {
			return 0, nil, err
		}

		if control {
			if opcode == OpcodeClose {
				if !validClosePayload(payload) {
					return 0, nil, errors.New("invalid websocket close payload")
				}
				c.receivedClose = true
			}
			return opcode, payload, nil
		}

		if opcode == OpcodeText && fin {
			if !utf8.Valid(payload) {
				return 0, nil, errors.New("websocket text payload is not valid UTF-8")
			}
			return OpcodeText, payload, nil
		}

		c.fragment = append(c.fragment, payload...)
		c.fragmented = true
		c.fragments++
		if c.fragments > wsMaxFragments {
			return 0, nil, errors.New("websocket text message exceeds max fragment count")
		}
		if fin {
			assembled := c.fragment
			c.fragment, c.fragmented, c.fragments = nil, false, 0
			if !utf8.Valid(assembled) {
				return 0, nil, errors.New("assembled websocket text is not valid UTF-8")
			}
			return OpcodeText, assembled, nil
		}
	}
}

// WriteFrame 按 RFC 6455 写入带 4 字节随机掩码的客户端 FIN 帧（并发安全）。
func (c *Conn) WriteFrame(opcode byte, payload []byte, timeout time.Duration) error {
	if opcode != OpcodeText && opcode != OpcodeClose && opcode != OpcodePing && opcode != OpcodePong {
		return fmt.Errorf("unsupported websocket client output opcode %d", opcode)
	}
	if opcode == OpcodeText && (len(payload) > wsMaxTextBytes || !utf8.Valid(payload)) {
		return errors.New("invalid websocket text payload")
	}
	if opcode >= 8 && (len(payload) > 125 || (opcode == OpcodeClose && !validClosePayload(payload))) {
		return errors.New("invalid websocket control payload")
	}
	if timeout <= 0 {
		timeout = wsDefaultWriteTO
	}

	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		return fmt.Errorf("generate websocket mask: %w", err)
	}

	header := make([]byte, 0, 14)
	header = append(header, 0x80|opcode)
	switch {
	case len(payload) <= 125:
		header = append(header, 0x80|byte(len(payload)))
	case len(payload) <= 65535:
		header = append(header, 0x80|126, byte(len(payload)>>8), byte(len(payload)))
	default:
		header = append(header, 0x80|127)
		var ext [8]byte
		binary.BigEndian.PutUint64(ext[:], uint64(len(payload)))
		header = append(header, ext[:]...)
	}
	header = append(header, mask[:]...)

	frame := make([]byte, len(header)+len(payload))
	copy(frame, header)
	for i := range payload {
		frame[len(header)+i] = payload[i] ^ mask[i%4]
	}

	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	if err := c.conn.SetWriteDeadline(time.Now().Add(timeout)); err != nil {
		return err
	}
	return writeAll(c.conn, frame)
}

func (c *Conn) WriteText(payload []byte, timeout time.Duration) error {
	return c.WriteFrame(OpcodeText, payload, timeout)
}

func (c *Conn) WritePing(payload []byte, timeout time.Duration) error {
	return c.WriteFrame(OpcodePing, payload, timeout)
}

func (c *Conn) WritePong(payload []byte, timeout time.Duration) error {
	return c.WriteFrame(OpcodePong, payload, timeout)
}

func (c *Conn) WriteClose(code uint16, reason string, timeout time.Duration) error {
	payload := make([]byte, 2+len(reason))
	binary.BigEndian.PutUint16(payload[:2], code)
	copy(payload[2:], reason)
	if len(payload) > 125 {
		payload = payload[:125]
	}
	return c.WriteFrame(OpcodeClose, payload, timeout)
}

func (c *Conn) Close() error {
	c.closeMu.Lock()
	if c.closed {
		c.closeMu.Unlock()
		return nil
	}
	c.closed = true
	c.closeMu.Unlock()
	return c.conn.Close()
}

func computeAcceptKey(secKey string) string {
	sum := sha1.Sum([]byte(secKey + wsGUID))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func headerHasToken(values []string, expected string) bool {
	for _, val := range values {
		for _, tok := range strings.Split(val, ",") {
			if strings.EqualFold(strings.TrimSpace(tok), expected) {
				return true
			}
		}
	}
	return false
}

func validClosePayload(payload []byte) bool {
	if len(payload) == 0 {
		return true
	}
	if len(payload) == 1 {
		return false
	}
	code := binary.BigEndian.Uint16(payload[:2])
	validCode := (code >= 1000 && code <= 1014 && code != 1004 && code != 1005 && code != 1006) || (code >= 3000 && code <= 4999)
	return validCode && utf8.Valid(payload[2:])
}

func writeAll(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}
