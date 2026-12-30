package terminal

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

func (h *Hub) checkAuth(w http.ResponseWriter, r *http.Request) bool {
	got := r.Header.Get(headerSecret)
	if subtle.ConstantTimeCompare([]byte(got), []byte(h.secret)) != 1 {
		writeJSONError(w, http.StatusUnauthorized, "unauthorized")
		return false
	}
	return true
}

func (h *Hub) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !h.checkAuth(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, h.snapshot())
}

func (h *Hub) handleSend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !h.checkAuth(w, r) {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxSendBodyBytes+1))
	if err != nil || len(raw) > maxSendBodyBytes {
		writeJSONError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	var req SendRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	h.mu.Lock()
	submit := h.cfg.Submit
	h.mu.Unlock()
	if submit == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "worker submit handler not ready")
		return
	}
	resp, err := submit(r.Context(), req.Content)
	if err != nil {
		code := http.StatusConflict
		if errors.Is(err, ErrInvalidInput) {
			code = http.StatusBadRequest
		} else if errors.Is(err, ErrQueueFull) {
			code = http.StatusTooManyRequests
		}
		writeJSONError(w, code, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Hub) handleEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !h.checkAuth(w, r) {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	ch := make(chan Event, subscriberBufferSize)
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		writeJSONError(w, http.StatusServiceUnavailable, "terminal hub closed")
		return
	}
	h.subscribers[ch] = struct{}{}
	snap := h.snapshotLocked()
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		if _, exists := h.subscribers[ch]; exists {
			delete(h.subscribers, ch)
		}
		h.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	if err := writeSSEFrame(w, Event{
		Type:     EventSnapshot,
		TS:       h.cfg.Now().UTC(),
		Snapshot: &snap,
	}); err != nil {
		return
	}
	flusher.Flush()

	keepalive := time.NewTicker(20 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			if err := writeSSEFrame(w, ev); err != nil {
				return
			}
			flusher.Flush()
		case <-keepalive.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeSSEFrame(w io.Writer, ev Event) error {
	raw, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, string(raw))
	return err
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func isLoopbackAddress(addr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
