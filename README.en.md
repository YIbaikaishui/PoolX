<img src="assets/readme/hero.svg" width="100%" alt="PoolX: Clash/Mihomo nodes organized into reusable proxy pools">

<p align="right">
  <a href="./README.md">中文</a> · English
</p>

<div align="center">

# PoolX

Self-hosted control panel that turns Clash/Mihomo nodes into reusable proxy pools.

<a href="./LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-3DA639.svg"></a>
<img alt="Go 1.26" src="https://img.shields.io/badge/Go-1.26-00ADD8.svg?logo=go&logoColor=white">
<img alt="React 19" src="https://img.shields.io/badge/React-19-61DAFB.svg?logo=react&logoColor=white">
<img alt="Core: Mihomo" src="https://img.shields.io/badge/core-Mihomo-D97757.svg">

Import nodes from subscriptions or config files, group them into pools, bind a pool to listening ports with a strategy, and let the backend render the Mihomo runtime config and manage the core process.

The work in this fork went into the parts that matter when you actually scrape through a pool: a `rotation` strategy that new port profiles use by default, one-click export of a pool as a subscription YAML, protocol filtering and latency sorting for the node pool, and a test suite that runs clean on Windows. The forwarding path is untouched, so throughput is still bounded by your nodes and the Mihomo core. Meant for self-hosted scrapers, multi-exit proxy pools and automated collection — work that maintains nodes in bulk and keeps switching egress.

</div>

What this fork adds on top of the upstream panel:

- **`rotation`, a per-connection rotating strategy and the new default.** It renders as `load-balance` with `strategy: round-robin`, so each new connection moves to the next node in the pool. Upstream defaulted to `select` (a pinned exit), and its `load-balance` defaulted to `consistent-hashing` (same domain, same node every time). Rotating egress IPs meant knowing how to combine those yourself; now it is one option.
- **One-click export of a pool as a subscription YAML.** Renders the nodes bound to a port profile into a standalone Clash/Mihomo file you can import into a phone or desktop client, no hand-written subscription needed.
- **Protocol filter and latency sort on the node pool.** Both run in the database, so totals and pagination stay correct, and untested nodes always land last.
- **Tests and local dev that hold up on Windows.** Test helpers now close the SQLite handle in `t.Cleanup` before `t.TempDir()` cleanup; the 14 cases that used to fail during cleanup now pass, and `go test ./...` is green on Windows.

> [!NOTE]
> The earlier node-to-pool approach based on glider is deprecated upstream and archived in that project's `glider` branch. This repository contains the Mihomo-only code; there is no `glider` branch here.

> [!WARNING]
> This project is a proxy-pool control panel only. It does not provide nodes or a way to obtain them. It is intended for learning, research and technical exchange; any illegal use is prohibited.

> [!WARNING]
> After the first login with the bootstrap admin account, change that password immediately. It comes from `bootstrapAdmin.password` (YAML) or `FOAM_BOOTSTRAP_ADMIN_PASSWORD` (env); never keep the value you used for a first start.

## How It Works

Mihomo can already do rotation and fallback on its own. The tedious part is upkeep: adding nodes, changing strategies, rewriting YAML, restarting the core, and remembering which port maps to which pool. PoolX moves that into the browser:

```
subscription / config file → node pool → port profile (nodes + strategy) → rendered mihomo config → local listeners
```

Import nodes, tick the ones you want into a pool, then create a port profile. Each profile listens on mixed / socks / http ports and binds one set of nodes and one strategy. Saving a profile does not restart the core by itself; click 重载 (Reload) on the dashboard to re-render the runtime config and have the core load it (Reload also starts the core when it is not running). If a config and the core binary are both in place at startup, the core is started in the background.
## What This Fork Changes vs. Upstream

The direct upstream is [Rain-kl/PoolX](https://github.com/Rain-kl/PoolX) (MIT); this repository started as a copy of its tree and diverged here. Upstream itself supplies the admin skeleton, JWT auth, settings and the Foam scaffold. Everything below is this fork's own work and maps to code in this repository.

### rotation: the default rotating strategy

The strategy enum gains `rotation` (`PortProfileStrategyRotation`). In the renderer it takes its own branch: whatever `load_balance_strategy` is stored on the profile, it emits `load-balance` with `strategy: round-robin`. The health-check `url` and `interval` come from the profile's test URL and interval (default `https://cp.cloudflare.com/generate_204`, 300s).

| Strategy | Rendered proxy group |
| --- | --- |
| `rotation` | `type: load-balance`, `strategy: round-robin`, with `url` / `interval` |
| `load-balance` | `type: load-balance`, `strategy` is `consistent-hashing` (default) or `round-robin`, optional `lazy` / `disable-udp` |
| `url-test` / `fallback` | Same type name, with `url` / `interval` |
| `select` | `type: select`; unknown values fall back here too |

The `rotation` branch does not emit `lazy` or `disable-udp`. If you need those switches, use `load-balance` and pick `round-robin` yourself.

In Mihomo, `load-balance` with `round-robin` rotates per connection: each new connection goes to the next node in the list. Most scrapers open one short connection per request, so in practice that is one exit IP per request. Long-lived connections — keep-alive reuse, HTTP/2 multiplexing, tunnels — stay on the same node. That is up to the protocol and the core, not something the panel controls.

New port profiles default to `rotation` in both the backend (`DefaultPortProfileProxySettings`) and the create form, and the default `load_balance_strategy` changed from `consistent-hashing` to `round-robin`. When `rotation` is selected the form hides the load-balance strategy dropdown and shows a one-line note instead, so there is no control that looks active but gets ignored. The frontend `strategy_type` union now includes `rotation` as well.

### Export a pool as a subscription YAML

Endpoint: `GET /api/v1/admin/clash/port-profiles/:id/export`, with an "Export" button on each workspace card. The output is a standalone Clash/Mihomo config with three sections:

- `proxies` — the nodes bound to the profile, metadata expanded as-is, duplicate names de-duplicated with a suffix
- `proxy-groups` — one group built by the same renderer the runtime config uses, so `rotation` exports as `load-balance` + `round-robin`
- `rules` — a single `MATCH,<group>`

There are no `listeners`, `external-controller` or `secret` fields; those belong to the panel's runtime. The endpoint is read-only: it does not write runtime config or touch the running core. Besides the YAML text, the response carries `filename` (profile name with unsafe characters stripped, plus `.yaml`), `group_name`, `strategy_type` (the rendered type, so `rotation` shows up as `load-balance`), `proxy_count`, and a SHA-256 `checksum` of the YAML.

### Node pool filter and sort

`GET /api/v1/admin/clash/nodes` takes two new query parameters: `type` filters by protocol, `sort` accepts `latency_asc` or `latency_desc`. A new `GET /api/v1/admin/clash/nodes/protocols` returns node counts per protocol, highest count first.

Sorting happens in SQL:

```sql
CASE WHEN last_latency_ms IS NULL THEN 1 ELSE 0 END, last_latency_ms ASC, id DESC
```

Untested nodes sort last in both directions, ties break by newest ID, and an unknown `sort` falls back to the original `id desc`. The node pool page gets two matching dropdowns: protocol with counts, and latency order. After testing, deleting, batch toggling or refreshing, the list and protocol counts reload in parallel; if the selected protocol has no nodes left, the filter drops back to all protocols. Existing fields, default order and the response envelope are unchanged.

### Windows tests and engineering hygiene

- Test helpers now close the SQLite connection via `t.Cleanup` before `t.TempDir()` removes the directory. On Windows, 14 cases passed their assertions but failed during temp-dir cleanup because `test.db` was still open. The fix is in the resource lifecycle, not in skipping tests, and `go test ./...` now passes on Windows.
- Went through the golangci-lint findings: split the long `StartKernel` into helpers, checked previously ignored errors, and launched the core with `exec.CommandContext(context.WithoutCancel(ctx))` so the process outlives the request while still keeping request context values. Formatting is gofmt and biome.
- The local gate is `make code-check`: golangci-lint, `tsc -b` and `eslint --max-warnings 0`.
- Removed GitHub Actions workflows the release process does not use; lint and typecheck run locally.

## Features

- Import nodes from subscription URLs or config files, with batch latency testing
- Node pool: filter by protocol, sort by latency, batch enable/disable, delete, reuse across workspaces
- Port profiles (workspaces): each listens on mixed / socks / http ports with its own nodes and strategy
- Strategies: `rotation`, `select`, `url-test`, `fallback`, `load-balance`
- One-click export of a pool as a subscription YAML
- Kernel control: check the installed version, download the latest Mihomo release from GitHub (checked against the release's SHA-256 when one is published), or upload your own binary; start / stop / reload and read logs
- Built-in zashboard at `/zashboard/` on the same origin; the backend proxies the clash API and injects the controller secret
- Admin login (JWT + refresh cookie) and hot-updatable system settings
- Language switch between English and Chinese: the login page and shared interactions are on i18n; sidebar navigation, settings and the proxy-pool pages are still Chinese-only
- Auto-starts the Mihomo core in the background on launch when config and binary are ready

## Typical Use Cases

- Scraping and crawling jobs that need rotating egress IPs or automatic failover
- A fixed local proxy endpoint for an automation platform
- Different ports and node pools for different target sites
- Turning an existing airport subscription into several reusable pools, and sharing them with other devices

## Origin & Credits

This repository started as a copy of [Rain-kl/PoolX](https://github.com/Rain-kl/PoolX) (MIT, Copyright © 2026 Arctel). That project in turn derives from the admin skeleton of [Grok2API](https://github.com/Chenyme/Grok2API) by Chenyme and the [Foam](https://github.com/Rain-kl/Foam) scaffold. Credits are in [NOTICE](./NOTICE).

| Upstream | What it is | What this fork keeps |
| --- | --- | --- |
| [Rain-kl/PoolX](https://github.com/Rain-kl/PoolX) | Proxy-pool panel this repository was copied from, MIT | The whole tree at the point of divergence: layered backend, React admin, node/pool/port-profile model, zashboard hosting |
| [Grok2API](https://github.com/Chenyme/Grok2API) by Chenyme | Multi-account API gateway for Grok, MIT | Go 1.26 + Gin layering (`app / application / domain / infra`), the React admin panel, JWT auth, settings and the i18n shell |
| [Foam](https://github.com/Rain-kl/Foam) by Arctel | Go service scaffold, MIT | `cmd/foam`, the layered config chain (`config.yaml` → `.env` → process env), Docker Compose packaging |

Third-party components that run alongside the panel are also MIT: [Mihomo](https://github.com/MetaCubeX/mihomo) (the core, downloaded or bundled in the image) and [zashboard](https://github.com/Zephyruso/zashboard) (the embedded dashboard build). See [NOTICE](./NOTICE).

The proxy-pool domain — node import, pool composition, port binding, Mihomo config rendering — comes from upstream Rain-kl/PoolX and its Grok2API / Foam lineage. This fork's own changes are the ones listed under "What This Fork Changes vs. Upstream" above; everything else is still upstream code.

## Quick Start

### Docker

The image bundles the Mihomo binary at `/opt/mihomo` and reads configuration from `FOAM_*` environment variables, not from the repository's `config.yaml`. `docker-compose.yml` builds the image locally from the repository's `Dockerfile` (`build: .`, tagged `poolx:local`), so it includes this fork's `rotation` strategy and export/filter work; no prebuilt image is published.

```bash
cp .env.example .env
# edit .env and fill in the three required values:
#   FOAM_SECRETS_JWT_SECRET                at least 32 chars; generate with: openssl rand -hex 32
#   FOAM_SECRETS_CREDENTIAL_ENCRYPTION_KEY base64-encoded 32 bytes; generate with: openssl rand -base64 32
#   FOAM_BOOTSTRAP_ADMIN_PASSWORD          the initial admin password; pick a strong one

docker compose up -d --build
docker compose logs -f poolx
```

Open `http://127.0.0.1:8000`. A few things to know:

- The three variables above are declared required in `docker-compose.yml` via `${VAR:?...}`: if one is unset or empty, `docker compose` exits with an error instead of starting with empty keys or a weak password (requires Docker Compose v2).
- The bootstrap admin is only created when the database has no admin yet; change its password in settings right after the first login.
- `./data` is mounted at `/app/data` for the SQLite database. To use a YAML file instead of env vars, mount it to `/run/foam/config.yaml`; the entrypoint copies it into place.

### Local Development

```bash
cp config.example.yaml config.yaml
# set secrets.jwtSecret, secrets.credentialEncryptionKey, bootstrapAdmin.password
make dev              # frontend :8010 + backend :8000
```

Or run separately:

```bash
cd backend && go run ./cmd/foam --config ../config.yaml
cd frontend && pnpm install && pnpm dev
```

Dev UI: `http://127.0.0.1:8010`, with the API proxied to `http://127.0.0.1:8000`.

## Configuration

PoolX does not ask you to hand-maintain a runtime config. The flow is:

- Import nodes
- Organize node pools
- Define workspace listener profiles
- Let PoolX render the final runtime config for the core

Copy the template and fill in the required secrets:

```bash
cp config.example.yaml config.yaml
```

Required fields:

- `secrets.jwtSecret` — at least 32 characters
- `secrets.credentialEncryptionKey` — base64-encoded 32-byte key
- `bootstrapAdmin.password` — initial admin password

Runtime parameters, deployment options and system settings are covered in:

- [docs/architecture.md](./docs/architecture.md)
- [docs/backend-development.md](./docs/backend-development.md)

## License

MIT — see [LICENSE](./LICENSE).
