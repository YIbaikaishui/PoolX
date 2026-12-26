# 本地代理服务爬虫使用指南（PoolX / Mihomo）

> 面向 AI 助手与自动化脚本：如何使用本机 PoolX 提供的代理端口做 DDGS（DuckDuckGo）搜索与通用爬虫。本文以一组示例端口说明用法（文档记录于 2026-08-20），实际端口以「工作台」里的端口配置为准。

## 代理端点

| 端口 | 协议 | 策略 | 适用场景 |
| --- | --- | --- | --- |
| `127.0.0.1:7890`（示例） | HTTP + SOCKS5（mixed） | `url-test` 自动选优 | 稳定出口（同会话固定走延迟最低节点） |
| `127.0.0.1:7892`（示例） | HTTP + SOCKS5（mixed） | `rotation`（`load-balance` + round-robin） | **爬虫轮换 IP（每个新连接换一个节点）** |

- 监听地址 `0.0.0.0`：本机用 `127.0.0.1`，局域网其他机器用主机 IP。
- 是否启用鉴权取决于端口配置（`auth_enabled`）。若面板开放到公网，务必在「工作台」开启用户名/密码认证。
- 端口对应：mixed 端口同时支持 `http://` 与 `socks5h://` 两种 scheme。

> ⚠️ 选端口前先确认没被其他进程占用（`netstat -ano | findstr :7892` 之类）；同一端口不要同时被两个内核或旧程序监听。

## 快速验证

```bash
# HTTP 代理
curl -sS -x http://127.0.0.1:7892 https://api.ipify.org
# SOCKS5 代理
curl -sS -x socks5h://127.0.0.1:7892 https://api.ipify.org
# 连续多次 → 每次出口 IP 不同（轮换）
for i in {1..5}; do curl -sS -x http://127.0.0.1:7892 https://api.ipify.org; echo; done
```

## Python requests（普通爬虫）

```python
import requests

proxies = {"http": "http://127.0.0.1:7892", "https": "http://127.0.0.1:7892"}
r = requests.get("https://api.ipify.org", proxies=proxies, timeout=15)
print(r.text)  # 每次运行可能不同 IP

# 同一会话内的多次请求：保持同一连接则 IP 不变；
# 想要每次都换 IP，就新建 Session / 不复用连接（round-robin 按连接轮换）。
```

## DDGS（DuckDuckGo 搜索）

环境：Python ≥ 3.13，已装 `ddgs`、`requests`、`aiohttp`。

```python
from ddgs import DDGS

with DDGS(proxy="http://127.0.0.1:7892", timeout=10) as ddgs:
    results = ddgs.text("你的搜索词", max_results=10)
    for r in results:
        print(r["title"], "|", r["href"])
```

要点：

- 传 `proxy` 参数即走代理；不传则直连（DuckDuckGo 可能限流/验证）。
- `max_results` 默认 20，太多容易触发风控。
- 高频搜索（批量关键词）建议：每次搜索用**新的 DDGS 实例 + 新连接**（走 7892 自动轮换 IP），并加 `time.sleep` 间隔（如 2–5s）。
- 若偶发空结果/超时，重试 2–3 次即可；多请求并行请用 `asyncio` 版本 `DDGS().atext(...)`。

## 并发爬虫（aiohttp）

```python
import asyncio
import aiohttp

PROXY = "http://127.0.0.1:7892"

async def fetch(session, url):
    try:
        async with session.get(url, proxy=PROXY, timeout=aiohttp.ClientTimeout(15)) as resp:
            return await resp.text()
    except Exception as e:
        return f"ERR: {e}"

async def main():
    urls = [f"https://api.ipify.org" for _ in range(5)]
    # 每个请求新建连接 → round-robin 自动换 IP
    async with aiohttp.ClientSession() as s:
        results = await asyncio.gather(*(fetch(s, u) for u in urls))
    print(results)  # 5 个可能不同的 IP

asyncio.run(main())
```

## 自动化爬虫最佳实践

1. **选端口**：轮换 IP 用 `7892`；需要固定出口（登录态、长会话、回调）用 `7890`。
2. **控制并发**：单节点并发过高会被目标站封 IP。建议全池并发 ≤ 20，失败指数退避重试。
3. **测速/剔差**：`url-test` 策略的端口配置会按 `interval`（默认 300s）自动测速；换成 `rotation` 后健康检查间隔同样生效。可在「节点池」手动测速、禁用不稳定节点，让轮换组更干净。
4. **超时与重试**：节点超时设为 10–20s；错误（超时/连接失败）重试并换连接。
5. **安全**：代理默认无鉴权且 `0.0.0.0` 监听——仅限可信环境；对外暴露前先在「工作台」开启认证，或改 `listen_host=127.0.0.1`。
6. **合规**：本项目仅用于学习/技术交流，勿用于违法用途；遵守目标站 robots 与频率限制。

## 运维速查（代理来源 PoolX）

- 配置源：订阅地址需带 `&flag=clash` 返回 YAML（base64 格式暂不支持，见 `docs/superpowers/plans/2026-08-20-deployment-issues-notes.md`）。
- 内核状态：`http://127.0.0.1:8000` 登录后「运行时控制」可启停/重载/看日志。
- 重载配置：`POST /api/v1/admin/clash/runtime/reload`（新增/修改端口配置后需重载）。
- 新增轮换端口：登录 Web UI「工作台」新建端口配置，策略选 `rotation`（每个新连接换节点）；需要 `lazy` / `disable-udp` 时改用 `load-balance` 并手选 `round-robin`。