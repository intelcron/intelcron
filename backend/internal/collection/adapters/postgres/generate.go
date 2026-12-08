// Package postgres is the collection context's PostgreSQL adapter. Queries live in queries/*.sql; sqlc
// generates package db from them (never edit db/).
package postgres

//go:generate go tool -modfile=../../../../go.tool.mod sqlc generate -f ../../../../sqlc.yaml
