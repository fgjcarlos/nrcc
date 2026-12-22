package service

import (
	"context"
	"net/http"
)

type applyHTTPRequestKey struct{}

// WithApplyHTTPRequest records the HTTP request that started an operation, so
// an apply triggered several calls below the handler (library activation)
// still audits the caller's identity and address.
func WithApplyHTTPRequest(ctx context.Context, r *http.Request) context.Context {
	return context.WithValue(ctx, applyHTTPRequestKey{}, r)
}

// fillHTTPRequest sets req.Request from ctx when the caller did not set it.
func fillHTTPRequest(ctx context.Context, req ApplyRequest) ApplyRequest {
	if req.Request == nil {
		req.Request, _ = ctx.Value(applyHTTPRequestKey{}).(*http.Request)
	}
	return req
}
