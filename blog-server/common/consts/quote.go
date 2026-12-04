package consts

import "time"

const (
	QuoteReady               = "ready"
	QuoteUnavailable         = "unavailable"
	QuoteReasonDisabled      = "disabled"
	QuoteReasonUnavailable   = "quote_unavailable"
	QuoteReasonBusy          = "busy"
	QuoteRequestTimeout      = 3 * time.Second
	QuoteLoadTimeout         = 2500 * time.Millisecond
	QuoteHTTPTimeout         = 2 * time.Second
	QuoteCacheTTL            = 10 * time.Minute
	QuoteFailureTTL          = 30 * time.Second
	QuoteCacheEntries        = 64
	QuoteMaxFlights          = 8
	QuoteMaxResponseBytes    = 32 * 1024
	QuoteHeaderInternalToken = "X-Internal-Token"
)
