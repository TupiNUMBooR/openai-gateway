package main

import (
	"context"
	"errors"
	"net"
	"net/url"
	"syscall"
	"testing"
)

func TestHTTPOutcomeSanitizesErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		err    error
		want   string
	}{
		{"status", 404, nil, "HTTP 404"},
		{"status with oversized body", 200, errLimit, "HTTP 200 (response too large)"},
		{"canceled", 0, context.Canceled, "request canceled"},
		{"deadline", 0, context.DeadlineExceeded, "timeout"},
		{"network timeout", 0, &net.DNSError{IsTimeout: true}, "timeout"},
		{"DNS failure", 0, &net.DNSError{Name: "private.example.test"}, "DNS lookup failed"},
		{"refused", 0, syscall.ECONNREFUSED, "connection refused"},
		{"reset", 0, syscall.ECONNRESET, "connection reset"},
		{"wrapped error", 0, &url.Error{Op: "Get", URL: "https://private.example.test", Err: errors.New("private detail")}, "network or protocol error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := httpOutcome(tc.status, tc.err); got != tc.want {
				t.Errorf("httpOutcome = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLogCost(t *testing.T) {
	for _, tc := range []struct {
		cost float64
		want string
	}{
		{0, "0"},
		{0.00451, "0.00451"},
		{0.00029417500000000004, "0.000294175"},
	} {
		if got := logCost(tc.cost); got != tc.want {
			t.Errorf("logCost(%g) = %q, want %q", tc.cost, got, tc.want)
		}
	}
}

func TestUpstreamErrorDetails(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{`{"error":{"code":"invalid_value","param":"size","message":"private detail"}}`, ` error.code="invalid_value" error.param="size"`},
		{`{"error":{"code":"rate_limit_exceeded","param":null}}`, ` error.code="rate_limit_exceeded"`},
		{`{"error":{"code":null,"param":"input\nexample"}}`, ` error.param="input\nexample"`},
		{`{"error":{"message":"private detail"}}`, ""},
		{"bad gateway", ""},
	} {
		if got := upstreamErrorDetails([]byte(tc.body)); got != tc.want {
			t.Errorf("upstreamErrorDetails(%q) = %q, want %q", tc.body, got, tc.want)
		}
	}
}
