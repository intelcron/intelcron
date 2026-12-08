// Package httpapi mounts the generated OpenAPI handlers (package gen) under /api/v1 and turns every
// error into RFC 9457 problem details (ADR-0009). It holds no business logic: cmd/intelcron composes
// the bounded contexts' ports into one gen.StrictServerInterface and passes it to Mount. It is where a failed API
// operation is logged (ADR-0016: log once, at the boundary that handles the error).
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"

	"github.com/intelcron/intelcron/internal/platform/auth"
	"github.com/intelcron/intelcron/internal/platform/httpapi/gen"
	"github.com/intelcron/intelcron/internal/platform/logging"
)

// BasePath is where the API is served (ADR-0009: /api/v1).
const BasePath = "/api/v1"

// Problem is an RFC 9457 problem details body.
type Problem = gen.Problem

// ErrResponseStarted wraps an error that ended a response after its status and part of its body were sent (a streamed
// export): no problem can be sent any more, so the connection is dropped and the client never takes the cut-off body
// for a complete one.
var ErrResponseStarted = errors.New("response already started")

// Options adds middleware: HTTP middleware runs first (e.g. reading the session cookie), strict middleware
// runs per operation with its name (e.g. requiring a session).
type Options struct {
	Middlewares       []func(http.Handler) http.Handler
	StrictMiddlewares []gen.StrictMiddlewareFunc
}

// Mount registers the API on mux: the generated routes under BasePath, and a problem+json 404 for any
// other path under /api/. auth.ErrUnauthenticated becomes 401 and auth.ErrForbidden 403.
func Mount(mux *http.ServeMux, api gen.StrictServerInterface, opts Options, log *slog.Logger) {
	// The operation goes on every line logged for the request, the access line included (ADR-0016). The generated
	// code wraps the last strict middleware outermost, so it is annotated before a session check can reject.
	strictMiddlewares := append(slices.Clone(opts.StrictMiddlewares), annotateOperation)
	// rejectRequest answers a request the generated code could not decode or bind (a client error, logged at debug).
	rejectRequest := func(w http.ResponseWriter, r *http.Request, err error) {
		log.LogAttrs(r.Context(), slog.LevelDebug, "api request rejected", slog.Any(logging.KeyError, err))
		WriteProblem(w, http.StatusBadRequest, err.Error())
	}
	strict := gen.NewStrictHandlerWithOptions(api, strictMiddlewares, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: rejectRequest,
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			switch {
			case errors.Is(err, ErrResponseStarted):
				level := slog.LevelError
				if r.Context().Err() != nil {
					level = slog.LevelDebug // the client went away
				}
				log.LogAttrs(r.Context(), level, "api response aborted", slog.Any(logging.KeyError, err))
				panic(http.ErrAbortHandler)
			case errors.Is(err, auth.ErrUnauthenticated):
				WriteProblem(w, http.StatusUnauthorized, "Sign in to continue.")
			case errors.Is(err, auth.ErrForbidden):
				WriteProblem(w, http.StatusForbidden, "Your role does not allow this.")
			default:
				log.LogAttrs(r.Context(), slog.LevelError, "api handler failed", slog.Any(logging.KeyError, err))
				WriteProblem(w, http.StatusInternalServerError, "")
			}
		},
	})
	middlewares := make([]gen.MiddlewareFunc, 0, len(opts.Middlewares))
	for _, m := range opts.Middlewares {
		middlewares = append(middlewares, gen.MiddlewareFunc(m))
	}
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseURL:          BasePath,
		BaseRouter:       mux,
		Middlewares:      middlewares,
		ErrorHandlerFunc: rejectRequest,
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		WriteProblem(w, http.StatusNotFound, "")
	})
}

// annotateOperation adds the API operation's name, as the generated code calls it (its operationId in Go case,
// e.g. ListConnectors), to the request's logging scope.
func annotateOperation(f gen.StrictHandlerFunc, operationID string) gen.StrictHandlerFunc {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
		logging.Annotate(ctx, slog.String(logging.KeyOperation, operationID))
		return f(ctx, w, r, request)
	}
}

// WriteProblem writes an RFC 9457 problem with type "about:blank" and the status text as title.
// detail must never contain internal error details or secrets; pass "" to omit it.
func WriteProblem(w http.ResponseWriter, status int, detail string) {
	p := Problem{Type: "about:blank", Title: http.StatusText(status), Status: status}
	if detail != "" {
		p.Detail = &detail
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	// The header is sent: a failed write means the client went away, and there is nothing left to do.
	_ = json.NewEncoder(w).Encode(p)
}
