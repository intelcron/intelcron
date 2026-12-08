# Censys API responses (fixtures)

Responses from Censys's API (synthetic for now: see `requests.md`), used by this client's tests (served by a fake
server) and later by the dev stand-in server. One file per response, the body exactly as returned:

- `search_page1.json`: a search with Results (the first page), and the query string it came from
- `search_last_page.json`: the last page (no next page token)
- `search_empty.json`: a search without Results
- `key_check.json`: the response of the call used to check a token (and its credits, if it shows them)
- `error_401.json`, `error_429.json`: an invalid token and a rate limit (status code in the name), if you have them

Single Results for the extractor tests are in `results/` (see its README).

Next to each file, note the request that produced it (method, path, query string or body, page or cursor), for
example in a `requests.md` here.

**Clean the files before committing: this repository is public.** Results can hold personal data (GDPR) and
sometimes keys or tokens. Replace real IPs with documentation addresses (`192.0.2.x`, `198.51.100.x`,
`203.0.113.x`, `2001:db8::/32`), real domains with `example.org` / `example.com` names, and remove names, email
addresses, API keys, tokens, cookies and account ids. Keep the structure and field names exactly as they are.
