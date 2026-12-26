<img src="assets/readme/hero.svg" width="100%" alt="PoolX: Clash/Mihomo nodes organized into reusable proxy pools">

<p align="right">
  <a href="./README.zh-CN.md">中文</a>
</p>

<div align="center">

# PoolX

A proxy pool control panel built with Gin and React. Its core goal is to organize Clash/Mihomo nodes into reusable proxy pools for web scraping, data collection, proxy requests, and automated outbound network scenarios.

</div>

> [!NOTE]
> The node-to-proxy-pool approach based on glider is deprecated. The legacy version is archived in the `glider` branch. This project now provides a full graphical interface system for building proxy pools, currently supporting only the Mihomo core.

> [!WARNING]
> This project is only a proxy pool control panel and does NOT provide nodes or methods to obtain them. It is intended for learning, research, and technical exchange only. Any illegal use is strictly prohibited.

> [!WARNING]
> After logging in with the bootstrap admin account for the first time, be sure to change the default password immediately!

---

## Introduction

When making multiple requests to target websites using crawlers, anti-scraping mechanisms are often triggered, leading to access bans. These bans are typically based on IP addresses, so switching IPs is an effective way to bypass restrictions and maintain stable scraping.

A common solution is to use a proxy pool. However, existing solutions have drawbacks:

- Free proxy pools often have poor quality, with low stability and availability
- Paid proxy services can be expensive and exceed practical needs

A more cost-effective approach is to utilize nodes provided by proxy service providers ("airports"), combined with open-source proxy cores, to build reusable proxy pools.

This project provides a clean and user-friendly UI for efficiently managing and organizing proxy nodes, eliminating the need to manually write or maintain complex configuration files. It also offers unified core control for centralized management of the proxy engine.

### Core Features

- Import and manage a large number of nodes via configuration files or subscription URLs
- Organize nodes into reusable proxy pools
- Provide stable local proxy endpoints for crawlers, automation tasks, and proxy systems
- Support load balancing, automatic fallback, and latency-based node selection
- Visual dashboard for managing core runtime status
- Auto-start the kernel on application launch when configuration is available

---

## Features

- Web-based management panel with authentication and system settings
- Node pool management with testing, filtering, and cross-workspace reuse
- Workspace-based port configuration for building proxy pool entry points
- Multiple port listeners, each mapped to a different proxy pool configuration
- One-click export of a port profile's node pool as a subscribable Clash YAML (`proxies` + `proxy-groups` + `rules`, importable straight into a client)
- Node pool filtering by protocol and sorting by latency (server-side queries, unknown sort values fall back to default)
- Built-in zashboard for extended monitoring and management of the core

---

## Typical Use Cases

- Proxy pools for web scraping and crawling services
- Unified outbound proxy gateway for automation platforms
- Rotating or fallback proxy entry points for data collection tasks
- Workspace-based proxy orchestration for different target sites
- Proxy access for AI services to reduce risk and improve stability

---

## Origin & Credits

PoolX is a domain rebuild on top of two MIT-licensed projects. Both are credited in [NOTICE](./NOTICE).

| Upstream | What it is | What PoolX keeps |
| --- | --- | --- |
| [Grok2API](https://github.com/Chenyme/Grok2API) by Chenyme | Multi-account API gateway for Grok (~7.9k stars, MIT) | Go 1.26 + Gin backend layering (`app / application / domain / infra`), the React management panel, JWT auth, settings and i18n |
| Foam scaffold by Arctel | Go service scaffold (MIT) | `cmd/foam`, the layered config chain (`config.yaml` → `.env` → process env), Docker Compose packaging |

What we deliberately reuse is the part that is expensive to get right: a panel skeleton that has already been beaten on by a large user base, one configuration chain that behaves the same in Docker and local dev, and a UI layout that stays readable when a workspace holds hundreds of nodes. The proxy-pool domain layer — node import, pool composition, port binding, Mihomo config rendering — is PoolX's own work.

The earlier node-to-pool implementation built on **glider** is deprecated and archived on the `glider` branch; the current code drives the **Mihomo** core only.

## How It Compares

| | Free proxy-pool scrapers | Paid proxy services | PoolX |
| --- | --- | --- | --- |
| Where the IPs come from | Public scraped lists | Vendor allocation | Your own airport nodes / subscriptions |
| Stability | Low, churns constantly | High | As good as the nodes you feed it |
| Cost | Free but unreliable | Priced per GB, grows with traffic | Whatever your subscription already costs |
| Control | Script + hand-edited config | Vendor dashboard | GUI: node test, pool composition, per-port entries |
| Outbound shape | One rotating endpoint | One vendor endpoint | Multiple ports, each a different pool or balancing strategy |

---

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

Dev UI: `http://127.0.0.1:8010` → API proxy → `http://127.0.0.1:8000`

---

## Configuration

PoolX does not require maintaining a fixed configuration file manually.

Its core workflow is:
* Import nodes
* Organize proxy pools
* Define workspace listening configurations
* Automatically render the final runtime configuration for the core

Copy the template and fill in required secrets:

```bash
cp config.example.yaml config.yaml
```

Key fields:
- `secrets.jwtSecret` — at least 32 characters
- `secrets.credentialEncryptionKey` — base64-encoded 32-byte key
- `bootstrapAdmin.password` — initial admin password

For runtime parameters, deployment methods, and system configuration, refer to:
* [docs/architecture.md](./docs/architecture.md)
* [docs/backend-development.md](./docs/backend-development.md)

---

## License

MIT — see [LICENSE](./LICENSE).
