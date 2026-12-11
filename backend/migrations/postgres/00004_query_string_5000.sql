-- A Query's query string may have up to 5,000 characters (docs/PRODUCT.md: Query), from 2,000: long platform
-- queries (many hosts, ports or product names joined with OR) did not fit.

-- +goose Up
ALTER TABLE queries DROP CONSTRAINT queries_query_string_check;
ALTER TABLE queries ADD CONSTRAINT queries_query_string_check
    CHECK (length(btrim(query_string)) BETWEEN 1 AND 5000);

-- +goose Down
ALTER TABLE queries DROP CONSTRAINT queries_query_string_check;
ALTER TABLE queries ADD CONSTRAINT queries_query_string_check
    CHECK (length(btrim(query_string)) BETWEEN 1 AND 2000);
