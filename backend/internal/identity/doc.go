// Package identity is the identity bounded context (ADR-0007, ADR-0010). It owns the Organization, Users and
// their roles, local accounts (Argon2id passwords, one-time setup links), single sign-on with the
// Organization's OIDC identity provider, sessions and the sign-in rate limits.
//
// Layout: domain/ (rules, standard library only), app/command and app/query (use cases; they declare the
// interfaces they need), adapters/ (postgres, oidc, password) and ports/ (HTTP handlers and the session
// middleware). Other contexts never import its adapters or read its tables; they read display names through
// app/query.UserNames.
package identity
