-- VirusTotal's shared rate limit starts at 1 s per call, like Shodan's and Censys's: searching needs a premium key,
-- whose limits are quotas per hour, day and month (e.g. 20,000 API requests a day), not the free plan's 4 per minute
-- the first schema assumed. A 429 still pauses all callers (docs/design/run-pipeline.md §3).

-- +goose Up
UPDATE connector_limits SET interval_ms = 1000 WHERE connector = 'virustotal';

-- +goose Down
UPDATE connector_limits SET interval_ms = 15000 WHERE connector = 'virustotal';
