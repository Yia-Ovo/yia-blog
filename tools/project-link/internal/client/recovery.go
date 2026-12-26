package client

import (
	"context"
	"yia-link/internal/protocol"
)

// InputReceiptReader is optional for older clients; absent proof never unblocks a local unknown turn.
type InputReceiptReader interface {
	InputStatus(context.Context, protocol.InputStatusReq) (*protocol.InputView, error)
}

func (c *HTTPClient) InputStatus(ctx context.Context, req protocol.InputStatusReq) (*protocol.InputView, error) {
	var out protocol.InputView
	if err := c.postJSON(ctx, "/input/status", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
