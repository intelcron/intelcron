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

Create a `.env` file next to `compose.yaml` with two passwords:

```bash
INTELCRON_POSTGRES_PASSWORD=change-me-to-something-long
INTELCRON_CLICKHOUSE_PASSWORD=change-me-to-something-else
```

Start IntelCron (the first start builds the image) and the second one creates the first Admin:

```bash
docker compose up -d --build
docker compose exec intelcron /intelcron create-admin --email you@example.org --organization "Your organization"
```

Open the link that `create-admin` prints to set your password, then sign in at http://localhost:8080.

Running IntelCron on another address than localhost? Serve it over HTTPS (for example behind a reverse
proxy) and set `INTELCRON_PUBLIC_URL` in `.env` to that address.

## Architecture

IntelCron is one Go binary that serves the Angular UI and the API, schedules Runs and works through background jobs.
The roles (`api`, `scheduler`, `worker`, or `all`) can run in one container or be scaled apart; the processes are
stateless. PostgreSQL holds everything transactional (Queries, Runs, users, Alerts, rate limits) and the job queue;
ClickHouse holds the bulk data (raw Results and all Observable data).

### Jobs with River

Background work runs as [River](https://riverqueue.com) jobs, a job queue in PostgreSQL. A job is always inserted
in the same transaction as the data it follows from, so a Run never exists without its next step queued, and a
crash never loses or duplicates a step. Any worker can pick up any job, and a failed job is retried.

```
scheduler          fetch_run            extract_run            evaluate_run          send_alert
(every minute) ──► (page by page) ────► (Go extractors) ─────► (Alert rules) ──────► (email, Slack,
                   raw_results           Observable state       Alerts                Mattermost)
                   in ClickHouse         in ClickHouse          in PostgreSQL
```

1. **Schedule** (`schedule_runs`): every minute the elected leader finds the Queries that are due, inserts a Run and
   queues its `fetch_run` job. At most one Run per Query is active.
2. **Fetch** (`fetch_run`): fetches the platform's Results page by page up to the Query's Max results. Every page
   waits for a slot in the platform's rate limit, which all workers share through PostgreSQL, gets its own retries,
   is stored as one insert into `raw_results`, and is checkpointed, so a retried job continues where it stopped. A
   page that keeps failing ends the Run as failed: only complete Runs count.
3. **Extract** (`extract_run`): streams the Run's raw Results and runs the Connector's extractor for that response
   format (plain Go, tested against recorded API answers) to get the IPs, domains, URLs, hashes, ASNs and open ports.
   It appends one sighting per Observable to `observable_sightings` and updates the state tables (below), which
   tells which Observables are new. The Run is then marked succeeded, and `evaluate_run` is queued.
4. **Evaluate** (`evaluate_run`): checks the Run against the Query's Alert rules (New hit, Volume change, Anomaly),
   stores each Alert once, and queues one `send_alert` job per rule and Run.
5. **Send** (`send_alert`): sends the message, retried for about an hour while the platform is unreachable.

### ClickHouse: one finished row per Observable

ClickHouse is built for appending and scanning, not for updating rows in place. IntelCron therefore never updates a
row: it inserts a new version of it, in a `ReplacingMergeTree(version)` table, and reads with `FINAL`, which returns only
the newest version of each key.

- **`query_observable_state`**: one row per Query and Observable, with first seen, last seen and how many Runs saw
  it. The extract step reads the current rows of the Run's Observables, applies the Run in Go and inserts the changed
  rows, with the Run's fetch time as `version`. A Query's Runs never overlap, so no lock is needed.
- **`org_observable_state`**: the same per Organization, with the Queries that found each Observable, for the
  Observables overview. Several Runs can write it at once, so the extract step takes a PostgreSQL advisory lock per
  Organization and uses PostgreSQL's clock as `version`, which keeps the versions in commit order.
- **`false_positives`**: the current False positive marks, as `ReplacingMergeTree(version, removed)`: removing a mark
  inserts a newer row flagged as removed. Who marked it and why stays in PostgreSQL.

Because every list reads finished rows instead of aggregating all sightings, the Observables overview stays under a
second at 10 million Observables. A retried insert is harmless: it writes the same rows again, and `FINAL` still
returns one per key. In the background ClickHouse merges the old versions away.

## Roadmap

Upcoming changes on the way to the first beta:

- [X] Exporting of observables to CSV.
- [X] Add the VirusTotal Intelligence search connector.
- [ ] Asset Management: manage your organization's assets (such as IP addresses and URLs) and receive alerts when observables match them.
- [ ] Add integration for exporting observables to OpenCTI and possibly marking them as indicators.
- [ ] Add a "history" tab on the query detail page too see who made what changes to a query.
- [ ] Add alerting to Unified Views.
- [ ] Alert query owners when a query reaches its "max results".
- [ ] Manage folders.
- [ ] Manage labels.


## Screenshots

Coming soon.

## License

IntelCron is licensed under the [Functional Source License 1.1, Apache 2.0 future license](LICENSE.md)
(FSL-1.1-ALv2, see [fsl.software](https://fsl.software/)). You may use, modify and self-host it, including inside your company. You may not offer it,
or something substantially similar, as a commercial product or service. Each release becomes available
under the Apache License 2.0 two years after it is published.
