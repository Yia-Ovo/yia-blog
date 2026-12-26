package handler

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func projectLinkMaskedFrame(opcode byte, fin bool, payload []byte) []byte {
	first := opcode
	if fin {
		first |= 0x80
	}
	frame := []byte{first}
	switch {
	case len(payload) <= 125:
		frame = append(frame, 0x80|byte(len(payload)))
	case len(payload) <= 65535:
		frame = append(frame, 0x80|126, byte(len(payload)>>8), byte(len(payload)))
	default:
		frame = append(frame, 0x80|127)
		var extended [8]byte
		binary.BigEndian.PutUint64(extended[:], uint64(len(payload)))
		frame = append(frame, extended[:]...)
	}
	mask := []byte{1, 7, 19, 23}
	frame = append(frame, mask...)
	for i, b := range payload {
		frame = append(frame, b^mask[i%len(mask)])
	}
	return frame
}

func projectLinkSocketPipe(t *testing.T, frames []byte) *projectLinkWebSocket {
	t.Helper()
	server, client := net.Pipe()
	t.Cleanup(func() { _ = server.Close(); _ = client.Close() })
	go func() {
		_, _ = client.Write(frames)
		// 保持对端到测试清理，避免缓冲读完后协议控制帧遇到提前关闭的管道。
	}()
	return &projectLinkWebSocket{conn: server, reader: bufio.NewReader(server)}
}

func TestAIProjectLinkWebSocketHandshakeValidation(t *testing.T) {
	newContext := func() *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "http://example.test/ws", nil)
		c.Request.Header.Set("Connection", "keep-alive, Upgrade")
		c.Request.Header.Set("Upgrade", "websocket")
		c.Request.Header.Set("Sec-WebSocket-Version", "13")
		c.Request.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
		return c
	}
	for _, origin := range []string{"", "http://example.test", "https://example.test"} {
		c := newContext()
		if origin != "" {
			c.Request.Header.Set("Origin", origin)
		}
		if err := validateProjectLinkWebSocket(c); err != nil {
			t.Fatalf("valid origin %q rejected: %v", origin, err)
		}
	}
	for name, mutate := range map[string]func(*http.Request){
		"method":          func(r *http.Request) { r.Method = http.MethodPost },
		"HTTP2":           func(r *http.Request) { r.ProtoMajor = 2 },
		"missing-upgrade": func(r *http.Request) { r.Header.Del("Upgrade") },
		"missing-connect": func(r *http.Request) { r.Header.Del("Connection") },
		"old-version":     func(r *http.Request) { r.Header.Set("Sec-WebSocket-Version", "12") },
		"short-key":       func(r *http.Request) { r.Header.Set("Sec-WebSocket-Key", "aGVsbG8=") },
		"bad-key":         func(r *http.Request) { r.Header.Set("Sec-WebSocket-Key", "not-base64") },
		"duplicate-key":   func(r *http.Request) { r.Header.Add("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==") },
		"cross-origin":    func(r *http.Request) { r.Header.Set("Origin", "https://evil.test") },
		"opaque-origin":   func(r *http.Request) { r.Header.Set("Origin", "null") },
		"origin-userinfo": func(r *http.Request) { r.Header.Set("Origin", "http://secret@example.test") },
		"origin-path":     func(r *http.Request) { r.Header.Set("Origin", "http://example.test/private") },
		"duplicate-origin": func(r *http.Request) {
			r.Header.Add("Origin", "http://example.test")
			r.Header.Add("Origin", "http://example.test")
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := newContext()
			mutate(c.Request)
			if validateProjectLinkWebSocket(c) == nil {
				t.Fatal("invalid WebSocket handshake accepted")
			}
		})
	}
}

func TestAIProjectLinkWebSocketUpgradeKeepsBufferedFrames(t *testing.T) {
	engine := gin.New()
	errors := make(chan error, 1)
	engine.GET("/ws", func(c *gin.Context) {
		ws, err := upgradeProjectLinkWebSocket(c)
		if err != nil {
			errors <- err
			return
		}
		defer ws.Close()
		opcode, text, err := ws.ReadFrame()
		if err != nil || opcode != 1 {
			errors <- fmt.Errorf("read %d: %w", opcode, err)
			return
		}
		errors <- ws.WriteFrame(1, text)
	})
	server := httptest.NewServer(engine)
	defer server.Close()
	conn, err := net.DialTimeout("tcp", strings.TrimPrefix(server.URL, "http://"), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	request := "GET /ws HTTP/1.1\r\nHost: " + strings.TrimPrefix(server.URL, "http://") + "\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Extensions: permessage-deflate\r\n\r\n"
	packet := append([]byte(request), projectLinkMaskedFrame(1, true, []byte("hello"))...)
	if _, err := conn.Write(packet); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != 101 || response.Header.Get("Sec-WebSocket-Accept") != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" || response.Header.Get("Sec-WebSocket-Extensions") != "" {
		t.Fatalf("invalid upgrade response: %+v", response)
	}
	var frame [7]byte
	if _, err := io.ReadFull(reader, frame[:]); err != nil || frame[0] != 0x81 || frame[1] != 5 || string(frame[2:]) != "hello" {
		t.Fatalf("buffered input or unmasked reply lost: %v %v", frame, err)
	}
	if err := <-errors; err != nil {
		t.Fatal(err)
	}
}

func TestAIProjectLinkWebSocketFragmentsAndControl(t *testing.T) {
	text := []byte("你好")
	frames := projectLinkMaskedFrame(1, false, text[:1])
	frames = append(frames, projectLinkMaskedFrame(9, true, []byte("alive"))...)
	frames = append(frames, projectLinkMaskedFrame(10, true, []byte("pong"))...)
	frames = append(frames, projectLinkMaskedFrame(0, true, text[1:])...)
	frames = append(frames, projectLinkMaskedFrame(8, true, []byte{3, 232})...)
	ws := projectLinkSocketPipe(t, frames)
	for _, expected := range []struct {
		opcode byte
		text   string
	}{{9, "alive"}, {10, "pong"}, {1, "你好"}, {8, string([]byte{3, 232})}} {
		opcode, payload, err := ws.ReadFrame()
		if err != nil || opcode != expected.opcode || string(payload) != expected.text {
			t.Fatalf("got %d %q %v, want %+v", opcode, payload, err, expected)
		}
	}
	if _, _, err := ws.ReadFrame(); err != io.EOF {
		t.Fatalf("reading after Close must stop, got %v", err)
	}
}

func TestAIProjectLinkWebSocketRejectsInvalidFrames(t *testing.T) {
	rsv := projectLinkMaskedFrame(1, true, []byte("x"))
	rsv[0] |= 0x40
	large := []byte{0x81, 0xff, 0, 0, 0, 0, 0, 1, 0, 1}
	overlapping := append(projectLinkMaskedFrame(1, false, []byte("a")), projectLinkMaskedFrame(1, true, []byte("b"))...)
	aggregate := append(projectLinkMaskedFrame(1, false, []byte(strings.Repeat("a", 64000))), projectLinkMaskedFrame(0, true, []byte(strings.Repeat("b", 2000)))...)
	for name, packet := range map[string][]byte{
		"unmasked":       {0x81, 1, 'x'},
		"RSV":            rsv,
		"binary":         projectLinkMaskedFrame(2, true, []byte("x")),
		"unknown-opcode": projectLinkMaskedFrame(3, true, nil),
		"continuation":   projectLinkMaskedFrame(0, true, nil),
		"overlap":        overlapping,
		"control-frag":   projectLinkMaskedFrame(9, false, nil),
		"control-large":  projectLinkMaskedFrame(9, true, []byte(strings.Repeat("x", 126))),
		"short-close":    projectLinkMaskedFrame(8, true, []byte{3}),
		"reserved-close": projectLinkMaskedFrame(8, true, []byte{3, 237}),
		"bad-close-UTF8": projectLinkMaskedFrame(8, true, []byte{3, 232, 0xff}),
		"bad-text-UTF8":  projectLinkMaskedFrame(1, true, []byte{0xff}),
		"too-large":      large,
		"aggregate":      aggregate,
		"noncanon-126":   {0x81, 0xfe, 0, 1},
		"noncanon-127":   {0x81, 0xff, 0, 0, 0, 0, 0, 0, 0, 1},
	} {
		t.Run(name, func(t *testing.T) {
			ws := projectLinkSocketPipe(t, packet)
			if _, _, err := ws.ReadFrame(); err == nil {
				t.Fatal("invalid frame accepted")
			}
		})
	}
}

func TestAIProjectLinkWebSocketWriteLengthsAndValidation(t *testing.T) {
	for _, size := range []int{0, 1, 125, 126, 65535, 65536} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			server, client := net.Pipe()
			defer server.Close()
			defer client.Close()
			ws := &projectLinkWebSocket{conn: server}
			payload := []byte(strings.Repeat("a", size))
			result := make(chan error, 1)
			go func() { result <- ws.WriteFrame(1, payload) }()
			var header [2]byte
			if _, err := io.ReadFull(client, header[:]); err != nil || header[0] != 0x81 || header[1]&0x80 != 0 {
				t.Fatalf("invalid server frame header %v %v", header, err)
			}
			length := uint64(header[1])
			if length == 126 {
				var ext [2]byte
				if _, err := io.ReadFull(client, ext[:]); err != nil {
					t.Fatal(err)
				}
				length = uint64(binary.BigEndian.Uint16(ext[:]))
			} else if length == 127 {
				var ext [8]byte
				if _, err := io.ReadFull(client, ext[:]); err != nil {
					t.Fatal(err)
				}
				length = binary.BigEndian.Uint64(ext[:])
			}
			if length != uint64(size) {
				t.Fatalf("wrong encoded length %d", length)
			}
			actual := make([]byte, int(length))
			if _, err := io.ReadFull(client, actual); err != nil || string(actual) != string(payload) {
				t.Fatal("wrong output payload", err)
			}
			if err := <-result; err != nil {
				t.Fatal(err)
			}
		})
	}
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	ws := &projectLinkWebSocket{conn: server}
	for _, bad := range []struct {
		opcode  byte
		payload []byte
	}{{2, nil}, {1, []byte{0xff}}, {1, make([]byte, 65537)}, {9, make([]byte, 126)}, {8, []byte{3, 237}}} {
		if err := ws.WriteFrame(bad.opcode, bad.payload); err == nil {
			t.Fatal("invalid output frame accepted")
		}
	}
}
