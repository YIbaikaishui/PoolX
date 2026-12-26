<img src="assets/readme/hero.svg" width="100%" alt="PoolX: Clash/Mihomo nodes organized into reusable proxy pools">

<p align="right">
  <a href="./README.zh-CN.md">中文</a>
</p>

<div align="center">

# PoolX

A Mihomo proxy-pool panel built with Gin and React, forked from the admin skeleton of [Grok2API](https://github.com/Chenyme/Grok2API) and the Foam scaffold. Upstream gives you nodes, pools and listeners; PoolX adds the parts that matter when you actually scrape through it: a `rotation` strategy that new port profiles use by default, one-click export of a pool as a subscription YAML, protocol filtering and latency sorting for the node pool, and a test suite that runs clean on Windows. The work went into rotation, day-to-day handling and engineering hygiene. The forwarding path is untouched, so throughput is still bounded by your nodes and the Mihomo core. A better fit for self-hosted scrapers, multi-exit proxy pools and automated collection — work that maintains nodes in bulk and keeps switching egress. `rotation` rotates per connection, so short-lived connections or disabling keep-alive make it easier to get a new IP on each request.

</div>

What PoolX adds on top of upstream:

- **`rotation`, a per-connection rotating strategy and the new default.** It renders as `load-balance` with `strategy: round-robin`, so each new connection moves to the next node in the pool. Upstream defaulted to `select` (a pinned exit), and its `load-balance` defaulted to `consistent-hashing` (same domain, same node every time). Rotating egress IPs meant knowing how to combine those yourself; now it is one option.
- **One-click export of a pool as a subscription YAML.** Renders the nodes bound to a port profile into a standalone Clash/Mihomo file you can import into a phone or desktop client, no hand-written subscription needed.
- **Protocol filter and latency sort on the node pool.** Both run in the database, so totals and pagination stay correct, and untested nodes always land last.
- **Tests and local dev that hold up on Windows.** Test helpers now close the SQLite handle before `t.TempDir()` cleanup; the 14 cases that used to fail on Windows pass again.

> [!NOTE]
> The earlier node-to-pool approach based on glider is deprecated and archived on the `glider` branch. The current code drives the Mihomo core only.

> [!WARNING]
> This project is a proxy-pool control panel only. It does not provide nodes or a way to obtain them. It is intended for learning, research and technical exchange; any illegal use is prohibited.

> [!WARNING]
> After logging in with the bootstrap admin account for the first time, change the default password immediately.

## How It Works

Mihomo can already do rotation and fallback on its own. The tedious part is upkeep: adding nodes, changing strategies, rewriting YAML, restarting the core, and remembering which port maps to which pool. PoolX moves that into the browser:

```
subscription / config file → node pool → port profile (nodes + strategy) → rendered mihomo config → local listeners
```

Import nodes, tick the ones you want into a pool, then create a port profile. Each profile listens on mixed / socks / http ports and binds one set of nodes and one strategy. On save the backend re-renders the runtime config and reloads the core. If a config and the core binary are both in place at startup, the core is started in the background.

## What PoolX Changes vs. Upstream

Upstream provides the admin skeleton, JWT auth, settings and the Foam scaffold. Everything below is PoolX's own work and maps to code in this repository.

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

- Test helpers now close the SQLite connection via `t.Cleanup` before `t.TempDir()` removes the directory. On Windows, 14 cases passed their assertions but failed during temp-dir cleanup because `test.db` was still open. The fix is in the resource lifecycle, not in skipping tests.
- Went through the golangci-lint findings: split the long `StartKernel` into helpers, checked previously ignored errors, and launched the core with `exec.CommandContext(context.WithoutCancel(ctx))` so the process outlives the request while still keeping request context values. Formatting is gofmt and biome.
- The local gate is `make code-check`: golangci-lint, `tsc -b` and `eslint --max-warnings 0`.
- Removed GitHub Actions workflows the release process does not use; lint and typecheck run locally.

## Features

- Import nodes from subscription URLs or config files, with batch latency testing
- Node pool: filter by protocol, sort by latency, batch enable/disable, delete, reuse across workspaces
- Port profiles (workspaces): each listens on mixed / socks / http ports with its own nodes and strategy
- Strategies: `rotation`, `select`, `url-test`, `fallback`, `load-balance`
- One-click export of a pool as a subscription YAML
- Built-in zashboard at `/zashboard/` on the same origin; the backend proxies the clash API and injects the controller secret
- Login and auth, system settings, English and Chinese UI
- Auto-starts the Mihomo core in the background on launch when config and binary are ready

## Typical Use Cases

- Scraping and crawling jobs that need rotating egress IPs or automatic failover
- A fixed local proxy endpoint for an automation platform
- Different ports and node pools for different target sites
- Turning an existing airport subscription into several reusable pools, and sharing them with other devices

## Origin & Credits

PoolX is built on two MIT-licensed projects, credited in [NOTICE](./NOTICE).

| Upstream | What it is | What PoolX keeps |
| --- | --- | --- |
| [Grok2API](https://github.com/Chenyme/Grok2API) by Chenyme | Multi-account API gateway for Grok, MIT | Go 1.26 + Gin layering (`app / application / domain / infra`), the React admin panel, JWT auth, settings and i18n |
| Foam scaffold by Arctel | Go service scaffold, MIT | `cmd/foam`, the layered config chain (`config.yaml` → `.env` → process env), Docker Compose packaging |

The proxy-pool side — node import, pool composition, port binding, Mihomo config rendering — is PoolX's own code. The earlier glider-based version is deprecated and archived on the `glider` branch.

## Quick Start

### Docker

```bash
cp config.example.yaml config.yaml
# set secrets.jwtSecret, secrets.credentialEncryptionKey, bootstrapAdmin.password
docker compose up -d
docker compose logs -f foam
```

Default backend listen address: `http://127.0.0.1:8000`

### Local Development

```bash
cp config.example.yaml config.yaml
# set secrets, then:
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
