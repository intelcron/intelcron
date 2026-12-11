-- A Query's Max results goes up to 100,000 Results per Run (docs/PRODUCT.md: Max results), from 10,000.

-- +goose Up
ALTER TABLE queries DROP CONSTRAINT queries_max_results_check;
ALTER TABLE queries ADD CONSTRAINT queries_max_results_check CHECK (max_results BETWEEN 1 AND 100000);

-- +goose Down
UPDATE queries SET max_results = 10000 WHERE max_results > 10000;
ALTER TABLE queries DROP CONSTRAINT queries_max_results_check;
ALTER TABLE queries ADD CONSTRAINT queries_max_results_check CHECK (max_results BETWEEN 1 AND 10000);
