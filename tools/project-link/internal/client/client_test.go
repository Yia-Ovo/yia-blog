package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"yia-link/internal/protocol"
)

func TestHTTPClientAllEightDeviceEndpointsAndEnvelope(t *testing.T) {
	const secretToken = "dev_secret_token_999999"
	seenPaths := make(map[string]int)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if gotAuth := r.Header.Get("Authorization"); gotAuth != "Bearer "+secretToken {
			t.Errorf("expected Bearer token, got %q", gotAuth)
		}
		seenPaths[r.URL.Path]++

		var data any
		switch r.URL.Path {
		case "/api/blog/v1/device/ai/link/register":
			data = protocol.LinkView{LinkID: "lnk_0123456789abcdef", Enabled: true, SwitchEpoch: 1}
		case "/api/blog/v1/device/ai/link/disable":
			data = protocol.LinkView{LinkID: "lnk_0123456789abcdef", Enabled: false}
		case "/api/blog/v1/device/ai/link/heartbeat":
			data = protocol.LinkView{LinkID: "lnk_0123456789abcdef", Online: true, WriterState: protocol.WriterIdle}
		case "/api/blog/v1/device/ai/link/input/mirror":
			data = protocol.InputView{RequestID: "req_0123456789abcdef", Sequence: 1, Status: protocol.InputRunning}
		case "/api/blog/v1/device/ai/link/claim":
			data = protocol.ClaimResp{
				Input:      &protocol.InputView{RequestID: "req_0123456789abcdef", Sequence: 2},
				Lease:      "lease_abc",
				LeaseUntil: time.Now().UTC().Add(2 * time.Minute),
			}
		case "/api/blog/v1/device/ai/link/report":
			data = protocol.ReportResp{
				Input:         protocol.InputView{RequestID: "req_0123456789abcdef", Status: protocol.InputCompleted},
				StaleArchived: false,
			}
		case "/api/blog/v1/device/ai/link/ledger":
			data = protocol.SessionLedgerView{LedgerID: "ldg_0123456789abcdef", LedgerSeq: 1}
		case "/api/blog/v1/device/ai/link/handoff/ack-stop":
			data = protocol.AckStopResp{
				Handoff: protocol.HandoffView{HandoffID: "hoff_0123456789abcdef", Stage: protocol.HandoffActivated},
				Link:    protocol.LinkView{LinkID: "lnk_0123456789abcdef", SwitchEpoch: 2, Engine: protocol.EngineSol},
			}
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(protocol.Envelope[any]{
			Code:   protocol.CodeOK,
			Msg:    "OK",
			ErrMsg: "",
			Data:   data,
		})
	}))
	defer srv.Close()

	c, err := NewHTTPClient(srv.URL, secretToken, srv.Client())
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	ctx := context.Background()

	if v, err := c.Register(ctx, protocol.RegisterReq{ProjectID: "yia-blog"}); err != nil || v.LinkID != "lnk_0123456789abcdef" {
		t.Fatalf("Register failed: v=%+v err=%v", v, err)
	}
	if v, err := c.Disable(ctx, protocol.DeviceDisableReq{LinkID: "lnk_0123456789abcdef"}); err != nil || v.Enabled {
		t.Fatalf("Disable failed: v=%+v err=%v", v, err)
	}
	if v, err := c.Heartbeat(ctx, protocol.HeartbeatReq{LinkID: "lnk_0123456789abcdef", SwitchEpoch: 1}); err != nil || !v.Online {
		t.Fatalf("Heartbeat failed: v=%+v err=%v", v, err)
	}
	if v, err := c.MirrorInput(ctx, protocol.MirrorInputReq{LinkID: "lnk_0123456789abcdef", RequestID: "req_0123456789abcdef"}); err != nil || v.Sequence != 1 {
		t.Fatalf("MirrorInput failed: v=%+v err=%v", v, err)
	}
	if v, err := c.Claim(ctx, protocol.ClaimReq{LinkID: "lnk_0123456789abcdef", SwitchEpoch: 1}); err != nil || v.Lease != "lease_abc" {
		t.Fatalf("Claim failed: v=%+v err=%v", v, err)
	}
	if v, err := c.Report(ctx, protocol.ReportReq{LinkID: "lnk_0123456789abcdef", Phase: protocol.InputCompleted}); err != nil || v.Input.Status != protocol.InputCompleted {
		t.Fatalf("Report failed: v=%+v err=%v", v, err)
	}
	if v, err := c.UploadLedger(ctx, protocol.LedgerReq{LedgerID: "ldg_0123456789abcdef"}); err != nil || v.LedgerSeq != 1 {
		t.Fatalf("UploadLedger failed: v=%+v err=%v", v, err)
	}
	if v, err := c.AckStopHandoff(ctx, protocol.AckStopReq{HandoffID: "hoff_0123456789abcdef", SolReady: true}); err != nil || v.Link.SwitchEpoch != 2 {
		t.Fatalf("AckStopHandoff failed: v=%+v err=%v", v, err)
	}

	if len(seenPaths) != 8 {
		t.Fatalf("expected all 8 device endpoints hit, got %d: %v", len(seenPaths), seenPaths)
	}
}

func TestHTTPClientNon200BusinessCodeAndTokenRedaction(t *testing.T) {
	const secretToken = "top_secret_bearer_xyz123"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(protocol.Envelope[any]{
			Code:   409,
			Msg:    "conflict echoing " + secretToken,
			ErrMsg: "",
			Data:   nil,
		})
	}))
	defer srv.Close()

	c, err := NewHTTPClient(srv.URL, secretToken, srv.Client())
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	_, err = c.Claim(context.Background(), protocol.ClaimReq{LinkID: "lnk_0123456789abcdef"})
	if err == nil {
		t.Fatal("expected APIError for code=409")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected *APIError, got %T: %v", err, err)
	}
	if apiErr.Code != 409 {
		t.Fatalf("expected Code=409, got %d", apiErr.Code)
	}
	if strings.Contains(err.Error(), secretToken) {
		t.Fatalf("error leaked bearer token: %s", err.Error())
	}
}
