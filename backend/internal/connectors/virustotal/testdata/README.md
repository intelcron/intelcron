# VirusTotal API responses (fixtures)

Responses from VirusTotal's API, used by this client's tests (served by a fake server) and later by the dev
stand-in server. One file per response; `requests.md` says which request produced each, and which are synthetic.
Single Results for the extractor tests are in `results/` (see its README).

**Clean the files before committing: this repository is public.** Results can hold personal data (GDPR) and
sometimes keys or tokens. Replace real IPs with documentation addresses (`192.0.2.x`, `198.51.100.x`,
`203.0.113.x`, `2001:db8::/32`) and ASNs with `64496`–`64511`, real domains with `example.org` / `example.com`
names, and remove names, email addresses, API keys, tokens, cookies and account ids. Never record `GET /users/{key}`:
it returns the account's email address and API key. Keep the structure and field names exactly as they are.
