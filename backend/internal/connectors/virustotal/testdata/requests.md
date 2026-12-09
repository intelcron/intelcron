# Where the fixtures come from

Recorded 2026-12-09 with a Google Threat Intelligence (enterprise) key: `GET https://www.virustotal.com/api/v3/…` with
the key in the `x-apikey` header. Cleaned for this public repository: IPs, ASNs, domains, URLs, file names and hashes
are replaced with documentation values (URL ids are the SHA-256 of the replaced URL, as VirusTotal's are); fields
that may hold personal data (WHOIS, RDAP, certificates, cookies, headers, page scripts and HTML) are dropped, and
`last_analysis_results` keeps 3 engines. Envelopes, the fields the client and extractor read and their types are as
recorded. The real objects are 11–32 KB each.

| File | Request | Notes |
|---|---|---|
| `search_files.json` | `/intelligence/search?query=p:20%2B%20fs:2d&limit=3` | 1 file; no `meta.cursor`, no `links.next`: the last page |
| `search_files_descriptors.json` | the same with `descriptors_only=true` | descriptors are `{type, id}` only (not used) |
| `search_urls.json` | `query=entity:url p:5+ fs:2d&limit=3` | 3 URLs: a redirect to another host, a plain one, a redirect from an IP host; `id` is the SHA-256 of `attributes.url` |
| `search_ips_page1.json` | `query=entity:ip p:5+&limit=3` | type `ip_address`, `attributes.asn` a number; `meta.cursor` and `links.next` (same cursor; made up here, the real one is opaque) |
| `search_domains.json` | `query=entity:domain p:5+&limit=3` | type `domain`, lowercase ids; a cursor (made up) |
| `search_empty.json` | — | **synthetic**: both attempts at a search without hits were rejected as invalid queries |
| `error_400.json` | `query=domain:…` | `InvalidArgumentError`, "Invalid prefix: domain:"; costs no quota |
| `error_401.json` | any request with a wrong key | `WrongCredentialsError` |
| `error_429.json` | — | **synthetic**: the shape of VirusTotal's error documentation (`QuotaExceededError`) |
| `quotas.json` | `/users/{key}/overall_quotas` | per counter a `user` and a `group` limit; `allowed: 0` for the user means the group's limit applies |

Measured with `overall_quotas` before and after: each search page costs 1 of `api_requests_daily` (user and group),
`intelligence_searches_monthly` does not move for this key; a rejected query (400) and `overall_quotas` itself
cost nothing. `meta.total_hits` is an estimate (`estimated_total_hits: true`): the same query returned 1, then 2.

Not recorded yet: a page fetched with a cursor (page 2), and a search without hits.
