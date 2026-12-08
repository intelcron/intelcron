# IntelCron

[![CI](https://github.com/intelcron/intelcron/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/intelcron/intelcron/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/intelcron/intelcron?sort=semver)](https://github.com/intelcron/intelcron/releases)
[![Container image](https://img.shields.io/badge/image-ghcr.io%2Fintelcron%2Fintelcron-blue?logo=docker&logoColor=white)](https://github.com/intelcron/intelcron/pkgs/container/intelcron)
[![License: FSL-1.1-ALv2](https://img.shields.io/badge/license-FSL--1.1--ALv2-blue)](LICENSE.md)

Scheduled threat intel queries, Observable tracking and alerts for Shodan, Censys, urlscan, VirusTotal and more. Self-hosted.

> **Status:** early development. Not ready for production use yet; many features below are still being built.

## Introduction

IntelCron is built for CTI investigators and security specialists who keep an eye on internet-facing
exposure: think exposed industrial controllers in your country, phishing infrastructure, or a vulnerable
product after an advisory.

Today that work is manual. You write a good query on Shodan or Censys, then run it again by hand to spot
changes. There is no history, no way to see what is new or gone, no alerting, and no link to the assets
your organization owns. Some platforms offer this functionality, however, one question often needs several 
platforms, each with its own syntax, and merging the results is tedious. Meanwhile platform credits run out without warning.

IntelCron runs your queries on a schedule, stores every result, extracts and de-duplicates the Observables, and
shows how they change over time. It shows the quota cost of a query before you save it, so you know what
it will use.

## Features

| Feature | Description |
|---------|-------------|
| Queries | Save a search for one platform with a name, labels and a schedule (presets or CRON). Test it first with a one-off Test search. |
| Connectors | Shodan, Censys, urlscan and VirusTotal, enabled per organization, with rate limits shared by all workers. |
| Quota insight | See the estimated cost per run and per month before saving, the actual usage per run, and monthly budgets per user. |
| Observable tracking | Every run extracts IPs, domains, URLs, hashes, ASNs and open ports, with first seen, last seen and what is new or gone. |
| Unified views | Combine queries across platforms into one de-duplicated Observable list that shows which platform found each Observable. |
| Charts | Trends per query and per unified view, with real-world events (such as an advisory) marked on the chart. |
| False positives | Mark Observables that are not real hits, for one query or the whole organization, so they never count as new or trigger alerts. |
| Alerts | Rules for new hits, volume changes, anomalies and matches with your own assets, sent to email, Slack or Mattermost. |
| Export | Export Observable lists for use in other tools. |
| Self-hosting | One small container next to PostgreSQL and ClickHouse; bring your own databases if you already run them. Local accounts and SSO (OIDC). |

## Quick start

You need Docker with Docker Compose and about 8 GB of RAM.

```bash
git clone https://github.com/intelcron/intelcron.git
cd intelcron
```

Create a `.env` file next to `compose.yaml` with two passwords (letters and digits only):

```bash
POSTGRES_PASSWORD=change-me-to-something-long
CLICKHOUSE_PASSWORD=change-me-to-something-else
```

Start IntelCron (the first start builds the image) and the second one creates the first Admin:

```bash
docker compose up -d --build
docker compose exec intelcron /intelcron create-admin --email you@example.org --organization "Your organization"
```

Open the link that `create-admin` prints to set your password, then sign in at http://localhost:8080.

Running IntelCron on another address than localhost? Serve it over HTTPS (for example behind a reverse
proxy) and set `INTELCRON_PUBLIC_URL` in `.env` to that address.

## Roadmap

Upcoming changes on the way to the first beta:

- [X] Exporting of observables to CSV.
- [ ] Alert query owners when a query reaches its "max results".
- [ ] Add a "history" tab on the query detail page too see who made what changes to a query.
- [ ] Add alerting to Unified Views.
- [ ] Add the VirusTotal Intelligence search connector.
- [ ] Add the LeakIx search connector.
- [ ] Add integration for exporting observables to OpenCTI and possibly marking them as indicators.
- [ ] Asset Management: manage your organization's assets (such as IP addresses and URLs) and receive alerts when
  observables match them.
- [ ] Manage folders.
- [ ] Manage labels.



## Screenshots

Coming soon.

## License

IntelCron is licensed under the [Functional Source License 1.1, Apache 2.0 future license](LICENSE.md)
(FSL-1.1-ALv2, see [fsl.software](https://fsl.software/)). You may use, modify and self-host it, including inside your company. You may not offer it,
or something substantially similar, as a commercial product or service. Each release becomes available
under the Apache License 2.0 two years after it is published.
