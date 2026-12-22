# ClickHouse with IntelCron's low-memory settings baked in, so no host file mount is needed
# (works even when Docker Desktop does not share the project folder).
FROM clickhouse/clickhouse-server:26.11.20.21
COPY low-memory.xml /etc/clickhouse-server/config.d/low-memory.xml
