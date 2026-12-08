# Requests behind the fixtures

Recorded with a real key on 2026-12-01, then cleaned (documentation IPs, example domains, placeholder ids, no
submitter names, no last IP); field names and structure unchanged. Every request sends the key in the `API-Key`
header.

| File | Request | Notes |
|------|---------|-------|
| `search_page1.json` | `GET /api/v1/search/?q=page.domain:example.com&size=3` | `total` is capped at 10,000; `has_more` true |
| `search_page2.json` | the same with `search_after=<sort of page 1's last Result>` (`1796123727780,<uuid>`) | sort values are `[epoch ms, uuid]` |
| `search_last_page.json` | derived from `search_page2.json`: `has_more` false, `total` 6 | to test the last page |
| `search_empty.json` | `GET /api/v1/search/?q=page.domain:no-such-domain…invalid&size=3` | no Results |
| `quotas.json` | `GET /user/quotas/` | costs no searches; limits per day, hour and minute |
| `error_400_key_format.json` | a search with a malformed key | urlscan answers 400 (not 401) |

Rate limit headers on every search: `X-Rate-Limit-Limit: 120` per minute, `X-Rate-Limit-Remaining`,
`X-Rate-Limit-Reset-After` (seconds), `X-Rate-Limit-Concurrency-Limit: 10`.

`has_more` is not reliable: on 2026-12-03 a search with `total` 218 answered `has_more: false` on page 1 and on
page 2 (100 Results each, `size=100`), while page 2 did return the next 100. The client therefore also follows a
full page (`TestSearchFullPageHasNext`).
