package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestLibraryName_DecodesScopedNames(t *testing.T) {
	for raw, want := range map[string]string{
		"node-red-contrib-x":      "node-red-contrib-x",
		"%40scope%2Fpkg":          "@scope/pkg",
		"@fgjcarlos%2Fnode-red-x": "@fgjcarlos/node-red-x",
	} {
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("name", raw)
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r = r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rctx))
		if got := libraryName(r); got != want {
			t.Errorf("libraryName(%q) = %q, want %q", raw, got, want)
		}
	}
}
