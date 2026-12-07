package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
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

func TestLoggedResponseRecordsFirstStatus(t *testing.T) {
	t.Run("implicit status", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		response := &loggedResponse{ResponseWriter: recorder}
		n, err := response.Write([]byte("hello"))
		if n != 5 || err != nil || response.status != http.StatusOK ||
			recorder.Code != http.StatusOK || recorder.Body.String() != "hello" {
			t.Fatalf("wrote %d bytes, err=%v, logged=%d, response=%d %q", n, err, response.status, recorder.Code, recorder.Body)
		}
	})
	t.Run("explicit status", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		response := &loggedResponse{ResponseWriter: recorder}
		response.WriteHeader(http.StatusCreated)
		response.WriteHeader(http.StatusInternalServerError)
		_, _ = response.Write([]byte("created"))
		if response.status != http.StatusCreated || recorder.Code != http.StatusCreated || recorder.Body.String() != "created" {
			t.Fatalf("logged=%d, response=%d %q", response.status, recorder.Code, recorder.Body)
		}
	})
}
