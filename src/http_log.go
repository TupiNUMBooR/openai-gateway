// http_log.go
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"syscall"
)

func httpOutcome(status int, err error) string {
	if status != 0 {
		if err != nil {
			return fmt.Sprintf("HTTP %d (%s)", status, httpOutcome(0, err))
		}
		return fmt.Sprintf("HTTP %d", status)
	}
	var dns *net.DNSError
	var failure net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return "request canceled"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &failure) && failure.Timeout():
		return "timeout"
	case errors.As(err, &dns):
		return "DNS lookup failed"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.Is(err, syscall.ECONNRESET):
		return "connection reset"
	case errors.Is(err, errLimit):
		return "response too large"
	default:
		return "network or protocol error"
	}
}

func logCost(cost float64) string {
	return strings.TrimRight(strings.TrimRight(strconv.FormatFloat(cost, 'f', 12, 64), "0"), ".")
}

func upstreamErrorDetails(body []byte) string {
	var payload struct {
		Error struct {
			Code  string `json:"code"`
			Param string `json:"param"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return ""
	}
	details := ""
	if payload.Error.Code != "" {
		details += " error.code=" + strconv.Quote(payload.Error.Code)
	}
	if payload.Error.Param != "" {
		details += " error.param=" + strconv.Quote(payload.Error.Param)
	}
	return details
}
