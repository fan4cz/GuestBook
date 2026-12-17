package main

import (
	"context"
	_ "embed"
	"os"
	"strings"
)

//go:embed index.html
var htmlTemplate string

type Response struct {
	StatusCode int               `json:"statusCode"`
	Headers    map[string]string `json:"headers"`
	Body       string            `json:"body"`
}

func Handler(ctx context.Context) (*Response, error) {
	version := os.Getenv("FRONTEND_VERSION")
	if version == "" {
		version = "dev"
	}

	body := strings.ReplaceAll(htmlTemplate, "__FRONTEND_VERSION__", version)

	return &Response{
		StatusCode: 200,
		Headers: map[string]string{
			"Content-Type":  "text/html; charset=utf-8",
			"Cache-Control": "no-store",
		},
		Body: body,
	}, nil
}
