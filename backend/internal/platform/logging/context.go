package logging

import (
	"context"
	"log/slog"
	"slices"
	"sync"
)

// fieldsKey and scopeKey are the context keys of With's fields and of a Scope.
type (
	fieldsKey struct{}
	scopeKey  struct{}
)

// fields is one With call's attributes, linked to the ones of earlier calls.
type fields struct {
	parent *fields
	attrs  []slog.Attr
}

// With returns a copy of ctx whose log lines also get attrs, after those of earlier With calls (e.g. a job's
// job_kind and job_id, then the run_id of the Run it works on).
func With(ctx context.Context, attrs ...slog.Attr) context.Context {
	if len(attrs) == 0 {
		return ctx
	}
	parent, _ := ctx.Value(fieldsKey{}).(*fields)
	return context.WithValue(ctx, fieldsKey{}, &fields{parent: parent, attrs: attrs})
}

// scope holds fields added while a request is handled, so that code which only sees the outer context (the
// access log) logs them too.
type scope struct {
	mu    sync.Mutex
	attrs []slog.Attr
}

// Scope returns a copy of ctx with an empty scope: fields that Annotate adds to it later, also through a derived
// context, are on every line logged with ctx or a context derived from it. One per HTTP request.
func Scope(ctx context.Context) context.Context {
	return context.WithValue(ctx, scopeKey{}, &scope{})
}

// Annotate adds attrs to the scope of ctx (see Scope), replacing earlier values of the same keys. Without a scope
// it does nothing.
func Annotate(ctx context.Context, attrs ...slog.Attr) {
	s, ok := ctx.Value(scopeKey{}).(*scope)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range attrs {
		i := slices.IndexFunc(s.attrs, func(x slog.Attr) bool { return x.Key == a.Key })
		if i >= 0 {
			s.attrs[i] = a
			continue
		}
		s.attrs = append(s.attrs, a)
	}
}

// contextAttrs returns the scope's fields, then With's fields from the oldest call to the newest.
func contextAttrs(ctx context.Context) []slog.Attr {
	if ctx == nil {
		return nil
	}
	var out []slog.Attr
	if s, ok := ctx.Value(scopeKey{}).(*scope); ok {
		s.mu.Lock()
		out = append(out, s.attrs...)
		s.mu.Unlock()
	}
	var chain [][]slog.Attr
	for f, _ := ctx.Value(fieldsKey{}).(*fields); f != nil; f = f.parent {
		chain = append(chain, f.attrs)
	}
	for i := len(chain) - 1; i >= 0; i-- {
		out = append(out, chain[i]...)
	}
	return out
}

// contextHandler adds the fields of a record's context (With, Annotate) to the record.
type contextHandler struct {
	slog.Handler
}

func (h contextHandler) Handle(ctx context.Context, r slog.Record) error {
	if attrs := contextAttrs(ctx); len(attrs) > 0 {
		r = r.Clone()
		r.AddAttrs(attrs...)
	}
	return h.Handler.Handle(ctx, r)
}

func (h contextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return contextHandler{h.Handler.WithAttrs(attrs)}
}

func (h contextHandler) WithGroup(name string) slog.Handler {
	return contextHandler{h.Handler.WithGroup(name)}
}
