package postgres

// Queries live in queries/*.sql; sqlc generates package db from them (never edit db/).

//go:generate go tool -modfile=../../../../go.tool.mod sqlc generate -f ../../../../sqlc.yaml
