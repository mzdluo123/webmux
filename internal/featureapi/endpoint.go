package featureapi

import (
	"net/http"

	"github.com/rainchan/webmux/internal/transport"
)

type failer = transport.Failer

func serve[T any](mux transport.Registrar, pattern string, status int, fail failer, fn func(r *http.Request) (T, error)) {
	transport.Serve(mux, pattern, status, fail, fn)
}

func serveIn[Req, T any](mux transport.Registrar, pattern string, status int, fail failer, fn func(r *http.Request, req Req) (T, error)) {
	transport.ServeIn(mux, pattern, status, fail, fn)
}

func serveDone(mux transport.Registrar, pattern string, fail failer, fn func(r *http.Request) error) {
	transport.ServeDone(mux, pattern, fail, fn)
}

func serveInDone[Req any](mux transport.Registrar, pattern string, fail failer, fn func(r *http.Request, req Req) error) {
	transport.ServeInDone(mux, pattern, fail, fn)
}

// badRequest marks an error a handler found in the request itself, which the
// failer answers as 400 instead of classifying it as a service error.
type badRequest struct{ err error }

func (e *badRequest) Error() string { return e.err.Error() }
func (e *badRequest) Unwrap() error { return e.err }
