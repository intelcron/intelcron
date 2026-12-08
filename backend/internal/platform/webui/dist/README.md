The Docker build copies the Angular production build (`frontend/dist/intelcron/browser`) here before
`go build`, so the binary serves the UI (ADR-0006, ADR-0011). Locally this folder stays empty apart from
this file; use `task dev` (Angular dev server with a proxy) instead.
