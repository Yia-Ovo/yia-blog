package handler

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

const (
	projectLinkWebSocketMaxText      = 64 << 10
	projectLinkWebSocketMaxFragments = 1024
	projectLinkWebSocketReadTimeout  = 45 * time.Second
	projectLinkWebSocketWriteTimeout = 8 * time.Second
)

// projectLinkWebSocket 仅处理 RFC 6455 帧；业务鉴权和审批规则由 App / Domain 执行。
// 一个 goroutine 读帧、业务主循环串行写帧，Close 可用于取消阻塞中的读取。
type projectLinkWebSocket struct {
	conn          net.Conn
	reader        *bufio.Reader
	fragmented    bool
	fragments     int
	fragment      []byte
	receivedClose bool
}

func projectLinkWebSocketHeaderToken(values []string, expected string) bool {
	for _, value := range values {
		for _, token := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(token), expected) {
				return true
			}
		}
	}
	return false
}

// validateProjectLinkWebSocket 只验证 HTTP 升级协议，不读取或改变设备业务状态。
func validateProjectLinkWebSocket(c *gin.Context) error {
	if c == nil || c.Request == nil {
		return errors.New("missing WebSocket request")
	}
	req := c.Request
	if req.Method != http.MethodGet || req.ProtoMajor != 1 || req.ProtoMinor < 1 || req.Host == "" {
		return errors.New("WebSocket upgrade requires HTTP/1.1 GET")
	}
	if len(req.Header.Values("Upgrade")) != 1 || !strings.EqualFold(strings.TrimSpace(req.Header.Get("Upgrade")), "websocket") || !projectLinkWebSocketHeaderToken(req.Header.Values("Connection"), "upgrade") {
		return errors.New("invalid WebSocket upgrade headers")
	}
	if len(req.Header.Values("Sec-WebSocket-Version")) != 1 || strings.TrimSpace(req.Header.Get("Sec-WebSocket-Version")) != "13" {
		return errors.New("unsupported WebSocket version")
	}
	if len(req.Header.Values("Sec-WebSocket-Key")) != 1 {
		return errors.New("invalid WebSocket key")
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(req.Header.Get("Sec-WebSocket-Key")))
	if err != nil || len(key) != 16 {
		return errors.New("invalid WebSocket key")
	}
	if origins := req.Header.Values("Origin"); len(origins) > 0 {
		if len(origins) != 1 {
			return errors.New("invalid WebSocket origin")
		}
		origin, err := url.Parse(origins[0])
		if err != nil || (origin.Scheme != "http" && origin.Scheme != "https") || !strings.EqualFold(origin.Host, req.Host) || origin.User != nil || (origin.Path != "" && origin.Path != "/") || origin.RawQuery != "" || origin.Fragment != "" {
			return errors.New("WebSocket origin does not match the request host")
		}
	}
	return nil
}

// upgradeProjectLinkWebSocket 通过 Gin 的 Hijack 保留预读字节；不协商压缩扩展。
func upgradeProjectLinkWebSocket(c *gin.Context) (*projectLinkWebSocket, error) {
	if err := validateProjectLinkWebSocket(c); err != nil {
		return nil, err
	}
	conn, stream, err := c.Writer.Hijack()
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(c.GetHeader("Sec-WebSocket-Key"))
	digest := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	accept := base64.StdEncoding.EncodeToString(digest[:])
	if err = conn.SetWriteDeadline(time.Now().Add(projectLinkWebSocketWriteTimeout)); err == nil {
		_, err = stream.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + accept + "\r\nCache-Control: no-store\r\n\r\n")
	}
	if err == nil {
		err = stream.Flush()
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &projectLinkWebSocket{conn: conn, reader: stream.Reader}, nil
}

func validProjectLinkWebSocketClose(payload []byte) bool {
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

// ReadFrame 返回完整文本或单个控制帧；分片间的 Ping / Pong 不丢失正在组装的正文。
func (ws *projectLinkWebSocket) ReadFrame() (byte, []byte, error) {
	if ws.receivedClose {
		return 0, nil, io.EOF
	}
	for {
		if err := ws.conn.SetReadDeadline(time.Now().Add(projectLinkWebSocketReadTimeout)); err != nil {
			return 0, nil, err
		}
		var header [2]byte
		if _, err := io.ReadFull(ws.reader, header[:]); err != nil {
			return 0, nil, err
		}
		fin, opcode := header[0]&0x80 != 0, header[0]&0x0f
		if header[0]&0x70 != 0 || header[1]&0x80 == 0 {
			return 0, nil, errors.New("WebSocket client frame must be masked with no reserved bits")
		}
		if opcode != 0 && opcode != 1 && opcode != 8 && opcode != 9 && opcode != 10 {
			return 0, nil, errors.New("unsupported WebSocket opcode")
		}
		length := uint64(header[1] & 0x7f)
		switch length {
		case 126:
			var extended [2]byte
			if _, err := io.ReadFull(ws.reader, extended[:]); err != nil {
				return 0, nil, err
			}
			length = uint64(binary.BigEndian.Uint16(extended[:]))
			if length < 126 {
				return 0, nil, errors.New("noncanonical WebSocket frame length")
			}
		case 127:
			var extended [8]byte
			if _, err := io.ReadFull(ws.reader, extended[:]); err != nil {
				return 0, nil, err
			}
			length = binary.BigEndian.Uint64(extended[:])
			if length <= 65535 || length>>63 != 0 {
				return 0, nil, errors.New("invalid WebSocket frame length")
			}
		}
		control := opcode >= 8
		if control && (!fin || length > 125) {
			return 0, nil, errors.New("invalid WebSocket control frame")
		}
		if !control {
			if (opcode == 0 && !ws.fragmented) || (opcode == 1 && ws.fragmented) {
				return 0, nil, errors.New("invalid WebSocket continuation sequence")
			}
			if length > projectLinkWebSocketMaxText || length+uint64(len(ws.fragment)) > projectLinkWebSocketMaxText {
				return 0, nil, errors.New("WebSocket text exceeds the message limit")
			}
		}
		var mask [4]byte
		if _, err := io.ReadFull(ws.reader, mask[:]); err != nil {
			return 0, nil, err
		}
		payload := make([]byte, int(length))
		if _, err := io.ReadFull(ws.reader, payload); err != nil {
			return 0, nil, err
		}
		for i := range payload {
			payload[i] ^= mask[i%len(mask)]
		}
		if control {
			if opcode == 8 {
				if !validProjectLinkWebSocketClose(payload) {
					return 0, nil, errors.New("invalid WebSocket close code or reason")
				}
				ws.receivedClose = true
			}
			return opcode, payload, nil
		}
		if opcode == 1 && fin {
			if !utf8.Valid(payload) {
				return 0, nil, errors.New("WebSocket text must be valid UTF-8")
			}
			return 1, payload, nil
		}
		ws.fragment = append(ws.fragment, payload...)
		ws.fragmented = true
		ws.fragments++
		if ws.fragments > projectLinkWebSocketMaxFragments {
			return 0, nil, errors.New("WebSocket text has too many fragments")
		}
		if fin {
			text := ws.fragment
			ws.fragment, ws.fragmented, ws.fragments = nil, false, 0
			if !utf8.Valid(text) {
				return 0, nil, errors.New("WebSocket text must be valid UTF-8")
			}
			return 1, text, nil
		}
	}
}

// WriteFrame 写入一个不带掩码的 FIN 帧，由业务主循环串行调用。
func (ws *projectLinkWebSocket) WriteFrame(opcode byte, payload []byte) error {
	if opcode != 1 && opcode != 8 && opcode != 9 && opcode != 10 {
		return errors.New("unsupported WebSocket output opcode")
	}
	if opcode == 1 && (len(payload) > projectLinkWebSocketMaxText || !utf8.Valid(payload)) {
		return errors.New("invalid WebSocket output text")
	}
	if opcode >= 8 && (len(payload) > 125 || (opcode == 8 && !validProjectLinkWebSocketClose(payload))) {
		return errors.New("invalid WebSocket output control frame")
	}
	header := []byte{0x80 | opcode}
	switch {
	case len(payload) <= 125:
		header = append(header, byte(len(payload)))
	case len(payload) <= 65535:
		header = append(header, 126, byte(len(payload)>>8), byte(len(payload)))
	default:
		header = append(header, 127)
		var extended [8]byte
		binary.BigEndian.PutUint64(extended[:], uint64(len(payload)))
		header = append(header, extended[:]...)
	}
	frame := make([]byte, len(header)+len(payload))
	copy(frame, header)
	copy(frame[len(header):], payload)
	if err := ws.conn.SetWriteDeadline(time.Now().Add(projectLinkWebSocketWriteTimeout)); err != nil {
		return err
	}
	for len(frame) > 0 {
		n, err := ws.conn.Write(frame)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		frame = frame[n:]
	}
	return nil
}

// Close 只关闭本次连接，不触碰项目执行者或其他实时订阅。
func (ws *projectLinkWebSocket) Close() {
	_ = ws.conn.Close()
}
