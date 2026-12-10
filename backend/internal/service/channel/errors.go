package channel

import "errors"

var (
	ErrNoAvailableChannel   = errors.New("no available channel for this model")
	ErrAllChannelsFailed    = errors.New("all channels failed")
	ErrModelNotSupported    = errors.New("model not supported by any channel")
	ErrChannelNotHealthy    = errors.New("channel is not healthy")
	ErrFormatConversion     = errors.New("request/response format conversion failed")
	ErrUpstreamTimeout      = errors.New("upstream request timeout")
	ErrUpstreamError        = errors.New("upstream returned error")
)
