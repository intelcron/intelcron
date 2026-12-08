# VirusTotal Results (extractor fixtures)

Single Results as VirusTotal's search returns them (one JSON object per file), used by the tests of `Extract` in
`../../extract.go`. Pick Results that cover each Observable type the extractor reads and the odd cases (missing
fields, IPv6, internationalized domains, very long URLs). Whole API answers go one folder up, in `../`.

**Clean the files before committing: this repository is public.** Replace real IPs with documentation addresses
(`192.0.2.x`, `198.51.100.x`, `203.0.113.x`, `2001:db8::/32`), real domains with `example.org` / `example.com`
names, and remove names, email addresses, keys, tokens and account ids. Keep the structure and field names.
