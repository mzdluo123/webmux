package transport

import "net/http"

// Failer answers a service error with its HTTP status and body.
type Failer func(w http.ResponseWriter, err error)

// Serve answers a JSON route that takes no body. The handler returns the
// contract value to send with status; archtest rule R8 checks T at every call.
func Serve[T any](mux Registrar, pattern string, status int, fail Failer, fn func(r *http.Request) (T, error)) {
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		v, err := fn(r)
		if err != nil {
			fail(w, err)
			return
		}
		Reply(w, status, v)
	})
}

// ServeIn is Serve for a route that decodes a JSON body of type Req first.
func ServeIn[Req, T any](mux Registrar, pattern string, status int, fail Failer, fn func(r *http.Request, req Req) (T, error)) {
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		var req Req
		if !Decode(w, r, &req) {
			return
		}
		v, err := fn(r, req)
		if err != nil {
			fail(w, err)
			return
		}
		Reply(w, status, v)
	})
}

// ServeDone answers 204 for a route that takes no body and returns nothing.
func ServeDone(mux Registrar, pattern string, fail Failer, fn func(r *http.Request) error) {
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		if err := fn(r); err != nil {
			fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// ServeInDone answers 204 for a route that decodes a JSON body of type Req.
func ServeInDone[Req any](mux Registrar, pattern string, fail Failer, fn func(r *http.Request, req Req) error) {
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		var req Req
		if !Decode(w, r, &req) {
			return
		}
		if err := fn(r, req); err != nil {
			fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
