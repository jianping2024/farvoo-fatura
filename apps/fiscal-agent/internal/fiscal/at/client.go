// Package at talks to Autoridade Tributária Series SOAP (or mock).
package at

import (
	"context"
	"fmt"
	"os"
)

// Env is AT connectivity mode.
type Env string

const (
	EnvMock Env = "mock"
	EnvTest Env = "test"
	EnvProd Env = "prod"
)

// RegisterRequest is input for registarSerie.
type RegisterRequest struct {
	Username           string // NIF/nn
	Password           string
	SeriesCode         string // serie identifier without type prefix handling — full series_code
	DocumentType       string // FT
	FiscalYear         int
	Recovery           bool // tipoSerie R: numbers only recovered documents
	SoftwareCertNumber int
}

// RegisterResult holds AT validation code.
type RegisterResult struct {
	ValidationCode string
	RawMessage     string
}

// CloseRequest is input for CloseSeries.
type CloseRequest struct {
	Username, Password       string
	SeriesCode, DocumentType string
	ValidationCode           string
	LastNumber               int64 // 0: nothing was issued in it
	Reason                   string
}

// Client is the ONLY AT series client surface.
type Client interface {
	CloseSeries(ctx context.Context, req CloseRequest) error
	RegisterSeries(ctx context.Context, req RegisterRequest) (*RegisterResult, error)
	ConsultSeries(ctx context.Context, username, password, seriesCode string) (*RegisterResult, error)
}

// NewFromEnv builds client from FISCAL_AT_ENV (empty → mock; invalid → every call fails).
func NewFromEnv() Client {
	env, err := EnvFromProcess()
	if err != nil {
		return &misconfiguredClient{err: err}
	}
	switch env {
	case EnvTest, EnvProd:
		return &SOAPClient{Env: env}
	default:
		code := os.Getenv("FISCAL_MOCK_VALIDATION_CODE")
		if code == "" {
			code = "CSDF7T5H"
		}
		return &MockClient{ValidationCode: code}
	}
}

// MockClient returns a fixed 8-char validation code.
type MockClient struct {
	ValidationCode string
	Fail           bool
}

func (m *MockClient) RegisterSeries(ctx context.Context, req RegisterRequest) (*RegisterResult, error) {
	_ = ctx
	if m.Fail {
		return nil, fmt.Errorf("at: mock failure")
	}
	if req.Username == "" || req.Password == "" {
		return nil, fmt.Errorf("at: credentials required")
	}
	if len(m.ValidationCode) != 8 {
		return nil, fmt.Errorf("at: mock validation code must be 8 chars")
	}
	return &RegisterResult{ValidationCode: m.ValidationCode, RawMessage: "mock ok"}, nil
}

func (m *MockClient) ConsultSeries(ctx context.Context, username, password, seriesCode string) (*RegisterResult, error) {
	return m.RegisterSeries(ctx, RegisterRequest{Username: username, Password: password, SeriesCode: seriesCode})
}

func (m *MockClient) CloseSeries(_ context.Context, req CloseRequest) error {
	if m.Fail {
		return fmt.Errorf("at: mock failure")
	}
	if req.Username == "" || req.Password == "" || req.ValidationCode == "" {
		return fmt.Errorf("at: credentials and validation code required")
	}
	return nil
}
