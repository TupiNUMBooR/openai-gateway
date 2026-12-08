package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/tupinumboor/go-logger"
)

var version = "dev"

func run() error {
	key := os.Getenv("OPENAI_API_KEY")
	if key == "" {
		return errors.New("OPENAI_API_KEY is required")
	}
	pricePath := os.Getenv("OPENAI_PRICES_FILE")
	if pricePath == "" {
		pricePath = "/model-prices.json"
	}
	prices, err := loadPrices(pricePath)
	if err != nil {
		return err
	}
	gateway := &gateway{
		base: "https://api.openai.com", key: key, prices: prices,
		textModel:    envDefault("OPENAI_TEXT_MODEL", "gpt-6-luna"),
		audioModel:   envDefault("OPENAI_TRANSCRIBE_MODEL", "gpt-transcribe"),
		imageModel:   envDefault("OPENAI_IMAGE_MODEL", "gpt-image-2.5-sunburst"),
		imageQuality: envDefault("OPENAI_IMAGE_QUALITY", "low"),
		client: &http.Client{
			Timeout:       5 * time.Minute,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	server := &http.Server{
		Handler: gateway.routes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 2 * time.Minute,
		IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10,
	}
	listener, err := net.Listen("tcp", ":8080")
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	done := make(chan error, 1)
	logger.Info("Starting openai-gateway (version=%s)", version)
	go func() { done <- server.Serve(listener) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		logger.Info("Shutting down openai-gateway (version=%s)", version)
		shutdown, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return err
		}
		return nil
	}
}

func main() {
	if err := run(); err != nil {
		logger.Error("%v", err)
		os.Exit(1)
	}
}

func envDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
