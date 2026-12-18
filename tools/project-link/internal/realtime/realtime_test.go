package realtime

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeWSServer 使用标准库 net/http Hijack 模拟 blog-server 的严格 RFC 6455 服务端：
// - 强制要求所有客户端帧带 4 字节掩码；
// - 使用 json.Decoder.DisallowUnknownFields() 校验 1:1 帧合同。
type fakeWSServer struct {
	mu           sync.Mutex
	connections  int
	lastQuery    string
	lastAuth     string
	received     []Event
	receivedPong int
	activeConn   net.Conn
	activeWriter *bufio.Writer
	writeMu      sync.Mutex
	onConn       func(connIdx int, s *fakeWSServer)
}

func (s *fakeWSServer) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != deviceWSPath {
			http.NotFound(w, r)
			return
		}
		key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
		if key == "" || !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			http.Error(w, "bad upgrade", http.StatusBadRequest)
			return
		}
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "no hijack", http.StatusInternalServerError)
			return
		}
		conn, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		defer conn.Close()

		sum := sha1.Sum([]byte(key + wsGUID))
		accept := base64.StdEncoding.EncodeToString(sum[:])
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + accept + "\r\n\r\n")
		_ = rw.Flush()

		s.mu.Lock()
		s.connections++
		connIdx := s.connections
		s.lastQuery = r.URL.RawQuery
		s.lastAuth = r.Header.Get("Authorization")
		s.activeConn = conn
		s.activeWriter = rw.Writer
		onConn := s.onConn
		s.mu.Unlock()

		if onConn != nil {
			go onConn(connIdx, s)
		}

		for {
			op, payload, err := readMaskedClientFrame(rw.Reader)
			if err != nil {
				return
			}
			switch op {
			case OpcodePing:
				_ = s.writeServerFrame(true, OpcodePong, payload)
			case OpcodePong:
				s.mu.Lock()
				s.receivedPong++
				s.mu.Unlock()
			case OpcodeClose:
				_ = s.writeServerFrame(true, OpcodeClose, payload)
				return
			case OpcodeText:
				var ev Event
				dec := json.NewDecoder(bytes.NewReader(payload))
				dec.DisallowUnknownFields()
				if err := dec.Decode(&ev); err != nil {
					_ = s.writeServerFrame(true, OpcodeClose, []byte{0x03, 0xF0}) // 1008 policy violation
					return
				}
				s.mu.Lock()
				s.received = append(s.received, ev)
				s.mu.Unlock()
			}
		}
	})
}

func (s *fakeWSServer) writeServerFrame(fin bool, opcode byte, payload []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	w := s.activeWriter
	s.mu.Unlock()
	if w == nil {
		return errors.New("no active writer")
	}
	b0 := opcode
	if fin {
		b0 |= 0x80
	}
	header := []byte{b0}
	switch {
	case len(payload) <= 125:
		header = append(header, byte(len(payload)))
	case len(payload) <= 65535:
		header = append(header, 126, byte(len(payload)>>8), byte(len(payload)))
	default:
		header = append(header, 127)
		var ext [8]byte
		binary.BigEndian.PutUint64(ext[:], uint64(len(payload)))
		header = append(header, ext[:]...)
	}
	if _, err := w.Write(header); err != nil {
		return err
	}
	if len(payload) > 0 {
		if _, err := w.Write(payload); err != nil {
			return err
		}
	}
	return w.Flush()
}

func (s *fakeWSServer) dropActiveConn() {
	s.mu.Lock()
	c := s.activeConn
	s.mu.Unlock()
	if c != nil {
		_ = c.Close()
	}
}

func readMaskedClientFrame(r *bufio.Reader) (byte, []byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, nil, err
	}
	if hdr[0]&0x70 != 0 || hdr[1]&0x80 == 0 {
		return 0, nil, errors.New("client frame MUST be masked with zero RSV bits")
	}
	op := hdr[0] & 0x0f
	length := uint64(hdr[1] & 0x7f)
	if length == 126 {
		var ext [2]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	} else if length == 127 {
		var ext [8]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	var mask [4]byte
	if _, err := io.ReadFull(r, mask[:]); err != nil {
		return 0, nil, err
	}
	payload := make([]byte, int(length))
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, nil, err
	}
	for i := range payload {
		payload[i] ^= mask[i%4]
	}
	return op, payload, nil
}

func waitCond(t *testing.T, timeout time.Duration, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func TestRFC6455FragmentationPingPongAndReconnectWithoutReplay(t *testing.T) {
	const (
		linkID     = "lnk_ws_test_00000001"
		instanceID = "inst_ws_test_0000001"
		token      = "dev_secret_token_xyz"
	)

	var gotEventsMu sync.Mutex
	var gotEvents []Event
	var disconnectCount atomic.Int32

	srv := &fakeWSServer{}
	srv.onConn = func(connIdx int, s *fakeWSServer) {
		if connIdx == 1 {
			// 发送一个分片文本帧（在两片之间穿插一个 Ping 控制帧），验证分片重组 + 自动掩码 Pong。
			ev := Event{
				Type:        EventHandoffRequested,
				LinkID:      linkID,
				SwitchEpoch: 1,
				TS:          time.Now().UTC(),
				HandoffID:   "hoff_ws_test_000001",
				ToSessionID: "codex_thread_target1",
			}
			raw, _ := json.Marshal(ev)
			mid := len(raw) / 2
			_ = s.writeServerFrame(false, OpcodeText, raw[:mid])
			_ = s.writeServerFrame(true, OpcodePing, []byte("hb1"))
			_ = s.writeServerFrame(true, OpcodeContinuation, raw[mid:])
		} else if connIdx == 2 {
			// 重连后下发 input_queued 验证新连接正常工作。
			ev := Event{
				Type:        EventInputQueued,
				LinkID:      linkID,
				SwitchEpoch: 1,
				TS:          time.Now().UTC(),
				RequestID:   "req_ws_after_reconn1",
			}
			raw, _ := json.Marshal(ev)
			_ = s.writeServerFrame(true, OpcodeText, raw)
		}
	}

	ts := httptest.NewServer(srv.handler())
	defer ts.Close()

	tunnel, err := NewTunnel(TunnelConfig{
		BaseURL: ts.URL,
		Token:   token,
		BindingProvider: func() BindingInfo {
			return BindingInfo{LinkID: linkID, InstanceID: instanceID, SwitchEpoch: 1}
		},
		OnEvent: func(ev Event) {
			gotEventsMu.Lock()
			gotEvents = append(gotEvents, ev)
			gotEventsMu.Unlock()
		},
		OnDisconnect: func(error) {
			disconnectCount.Add(1)
		},
		InitialBackoff: 30 * time.Millisecond,
		MaxBackoff:     120 * time.Millisecond,
		PingInterval:   5 * time.Second,
		ReadTimeout:    2 * time.Second,
		WriteTimeout:   2 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewTunnel: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		tunnel.Run(ctx)
	}()

	// 1. 等待首次连接收到重组后的 handoff_requested 及服务端收到客户端 Pong。
	waitCond(t, 2*time.Second, func() bool {
		gotEventsMu.Lock()
		n := len(gotEvents)
		gotEventsMu.Unlock()
		srv.mu.Lock()
		pongs := srv.receivedPong
		srv.mu.Unlock()
		return n >= 1 && pongs >= 1
	})

	srv.mu.Lock()
	if srv.lastAuth != "Bearer "+token {
		t.Fatalf("unexpected Authorization header: %q", srv.lastAuth)
	}
	if !strings.Contains(srv.lastQuery, "link_id="+linkID) ||
		!strings.Contains(srv.lastQuery, "instance_id="+instanceID) ||
		!strings.Contains(srv.lastQuery, "switch_epoch=1") {
		t.Fatalf("unexpected WS query: %q", srv.lastQuery)
	}
	srv.mu.Unlock()

	gotEventsMu.Lock()
	if gotEvents[0].Type != EventHandoffRequested || gotEvents[0].HandoffID != "hoff_ws_test_000001" || gotEvents[0].ToSessionID != "codex_thread_target1" {
		t.Fatalf("unexpected reassembled event: %+v", gotEvents[0])
	}
	gotEventsMu.Unlock()

	// 2. 验证客户端上行掩码帧与严格字段合同。
	ok := tunnel.SendBestEffort(Event{
		Type:        EventStreamDelta,
		LinkID:      linkID,
		SwitchEpoch: 1,
		TS:          time.Now().UTC(),
		RequestID:   "req_ws_stream_00001",
		Delta:       "hello // world",
	})
	if !ok {
		t.Fatal("expected SendBestEffort to succeed while connected")
	}
	waitCond(t, 2*time.Second, func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return len(srv.received) == 1
	})

	// 3. 模拟断线：在断连期间尝试发送事件必须被丢弃且绝不在重连后重放。
	srv.dropActiveConn()
	waitCond(t, 2*time.Second, func() bool {
		return disconnectCount.Load() >= 1
	})
	// 立即尝试在断连窗口发送一条绝不应重放的 approval_request（若恰好已重连则用独立未连接隧道再测一次）。
	unconnected, _ := NewTunnel(TunnelConfig{
		BaseURL: ts.URL,
		Token:   token,
		BindingProvider: func() BindingInfo {
			return BindingInfo{LinkID: linkID, InstanceID: instanceID, SwitchEpoch: 1}
		},
	})
	if err := unconnected.SendImmediate(context.Background(), Event{Type: EventApprovalRequest}); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("expected ErrNotConnected on disconnected tunnel, got %v", err)
	}
	if unconnected.SendBestEffort(Event{Type: EventStreamDelta, Delta: "must-not-replay"}) {
		t.Fatal("SendBestEffort must return false and drop when disconnected")
	}

	// 4. 等待自动指数退避重连成功并收到第 2 条连接上的 input_queued，且服务端未收到重复回放帧。
	waitCond(t, 3*time.Second, func() bool {
		gotEventsMu.Lock()
		defer gotEventsMu.Unlock()
		return len(gotEvents) >= 2
	})
	srv.mu.Lock()
	if srv.connections < 2 {
		t.Fatalf("expected reconnect >= 2 connections, got %d", srv.connections)
	}
	if len(srv.received) != 1 {
		t.Fatalf("disconnected events must NEVER replay after reconnect, got %d server frames", len(srv.received))
	}
	srv.mu.Unlock()

	cancel()
	<-done
}

func TestSanitizeRealtimeFieldsStripsLocalPathsAndSecrets(t *testing.T) {
	rawSummary := `run_command D:\develop\yia-blog\secret.env \\filesrv\share\a /Users/alice/private/transcript.jsonl ../parent/x ~/ssh/id_rsa Bearer supersecret123 sk-1234567890abcdef eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.signature12345`
	cleaned := SanitizeToolSummary(rawSummary)

	for _, forbidden := range []string{
		`D:\develop`,
		`\\filesrv`,
		`/Users/alice`,
		`.jsonl`,
		`../`,
		`~/`,
		`supersecret123`,
		`sk-1234567890abcdef`,
		`eyJhbGciOiJIUzI1NiJ9`,
		`\`,
	} {
		if strings.Contains(cleaned, forbidden) {
			t.Fatalf("SanitizeToolSummary leaked %q in %q", forbidden, cleaned)
		}
	}

	if name := SanitizeToolName("run command / bad!@#"); name != "run_command___bad" {
		t.Fatalf("unexpected SanitizeToolName: %q", name)
	}

	delta := SanitizeDelta("code // comment api_key=topsecret999 ok")
	if !strings.Contains(delta, "// comment") || strings.Contains(delta, "topsecret999") {
		t.Fatalf("unexpected SanitizeDelta: %q", delta)
	}

	formatted := FormatToolSummary("read_file", json.RawMessage(`{"Path":"D:\\develop\\yia-blog\\CLAUDE.md","api_key":"secret_val","StartLine":1}`))
	if strings.Contains(formatted, "develop") || strings.Contains(formatted, "secret_val") {
		t.Fatalf("FormatToolSummary leaked sensitive info: %q", formatted)
	}
}
