# Requests behind the fixtures

**Synthetic (2026-12-03): no real key yet.** Written by hand from the models of Censys's Go SDK
(`github.com/censys/censys-sdk-go` v0.28.0, generated from Censys's OpenAPI spec) with documentation IPs and example
domains. Replace each with a recorded, cleaned answer once a key is available, and note the request here.

| File | Request | Notes |
|------|---------|-------|
| `search_page1.json` | `POST /v3/global/search/query` `{"query": …, "page_size": 100, "fields": […]}` (`fields.go`) | a host, a web property and a certificate hit; `next_page_token` set |
| `search_last_page.json` | the same with `"page_token": "synthetic-page-token-2"` | IPv6 host (QUIC and ICMP services), a web property on an IP; no next token |
| `search_empty.json` | a query without hits | |
| `user_credits.json` | `GET /v3/accounts/users/credits` | Free account balance and reset date; costs no credits |
| `organization_credits.json` | `GET /v3/accounts/organizations/{organization_id}/credits` | Starter and Enterprise accounts |
| `error_401.json` | any call with a bad token | the SDK's `AuthenticationError` shape |
| `error_422.json` | a search with an invalid query | RFC 9457 problem (the SDK's `ErrorModel`) |

To confirm with a real key: that `fields` accepts every name in `fields.go`, host, web and cert names together; the answer envelopes (`result`), `total_hits`, how `next_page_token` ends, the error
bodies (401, 403 for plans without API access, 422, 429 with or without `Retry-After`), and what a search costs in
credits (docs/ROADMAP.md item 1d).
