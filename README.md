<img src="assets/readme/hero.svg" width="100%" alt="PoolX：把 Clash/Mihomo 节点组织成可复用的代理池">

<p align="right">
  <a href="./README.en.md">English</a>
</p>

<div align="center">

<img src="assets/logo.svg" width="56" height="56" alt="PoolX logo">

# PoolX

适合个人代理池与自建爬虫的 Clash/Mihomo 代理池控制面板，把节点整理成可复用的池。

<a href="./LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-3DA639.svg"></a>
<img alt="Go 1.26" src="https://img.shields.io/badge/Go-1.26-00ADD8.svg?logo=go&logoColor=white">
<img alt="React 19" src="https://img.shields.io/badge/React-19-61DAFB.svg?logo=react&logoColor=white">
<img alt="Core: Mihomo" src="https://img.shields.io/badge/core-Mihomo-D97757.svg">

从订阅或配置文件导入节点，组成节点池，把池绑定到监听端口并选定策略，后端负责渲染 Mihomo 运行配置、管理内核进程。

这个二开版的改动集中在真正影响抓取出网的部分：新建端口配置默认使用轮换策略 `rotation`、代理池一键导出订阅 YAML、节点池按协议筛选与按延迟排序，以及 Windows 下能稳定跑通的测试。转发路径没有动，吞吐上限仍由节点和 Mihomo 内核决定。适合个人代理池、自建爬虫、多出口代理池与自动化采集这类要批量维护节点、又得持续换出口的场景。

</div>

相比原版，具体多了这些：

- **`rotation` 轮换策略，新建端口配置默认就用它**。渲染为 `load-balance` + `strategy: round-robin`，每个新连接按顺序轮到池里的下一个节点。原版默认 `select`（固定出口），而 `load-balance` 默认是 `consistent-hashing`（同一域名一直走同一节点），想轮换 IP 得自己拼；现在选 `rotation` 即可。
- **代理池一键导出订阅 YAML**。把端口配置绑定的节点导出成独立的 Clash/Mihomo 配置，直接导入手机或桌面客户端，不用手写订阅文件。
- **节点池按协议筛选、按延迟排序**。筛选和排序在数据库里做，分页和总数都准确，未测速的节点排在最后。
- **Windows 下测试与本地开发更稳**。测试清理临时目录前先用 `t.Cleanup` 关闭 SQLite 连接；此前 Windows 上有 14 个用例在 TempDir 清理阶段失败，现在整套 `go test ./...` 在 Windows 上通过。

> [!NOTE]
> 早期基于 glider 的节点转代理池方案已在上游弃用，存档在**上游项目**的 `glider` 分支。本仓库只有 Mihomo 内核这一条路径，没有 `glider` 分支。

> [!WARNING]
> 本项目只是代理池控制面，不提供节点，也不提供获取节点的方法。仅供学习、研究与技术交流，禁止用于非法用途。

> [!WARNING]
> 用初始管理员账号首次登录后，请立刻改掉这个密码。它来自 `bootstrapAdmin.password`（YAML）或 `FOAM_BOOTSTRAP_ADMIN_PASSWORD`（环境变量），不要沿用首次启动时的值。

## 工作方式

Mihomo 本身就能配出轮换、回退这些策略，麻烦的是日常维护：加节点、改策略、重写 YAML、重启内核、记住哪个端口对应哪个池。PoolX 把这些搬到了网页里：

```
订阅 / 配置文件 → 节点池 → 端口配置（节点 + 策略）→ 渲染 mihomo 运行配置 → 本地监听端口
```

导入节点后按需勾选组成池。每个端口配置可以监听 mixed / socks / http 端口，绑定一组节点和一种策略。保存配置本身不会重启内核；到「仪表盘」点一次「重载」，后端就会重新渲染运行配置并让内核加载（内核没在运行时，「重载」会直接把它拉起来）。应用启动时，如果配置和内核二进制都就绪，内核会在后台自动拉起。

## 相比原版改了什么

直接上游是 [Rain-kl/PoolX](https://github.com/Rain-kl/PoolX)（MIT），本仓库从它的代码树复制后在此分叉。原版给的是管理端骨架、登录鉴权、设置和 Foam 脚手架。下面这些是本仓库自己做的，每条都能在代码里对上。

### rotation：默认的轮换策略

端口配置的策略枚举新增了 `rotation`（`PortProfileStrategyRotation`）。渲染器里它走单独的分支，不管配置里存的 `load_balance_strategy` 是什么，一律输出 `load-balance` + `strategy: round-robin`；健康检查的 `url` 和 `interval` 沿用测速地址和间隔（默认 `https://cp.cloudflare.com/generate_204`、300 秒）。

| 策略 | 渲染出的代理组 |
| --- | --- |
| `rotation` | `type: load-balance`，`strategy: round-robin`，带 `url` / `interval` |
| `load-balance` | `type: load-balance`，`strategy` 取 `consistent-hashing`（默认）或 `round-robin`，可选 `lazy`、`disable-udp` |
| `url-test` / `fallback` | 同名类型，带 `url` / `interval` |
| `select` | `type: select`，未知值也回落到这里 |

`rotation` 分支不输出 `lazy` 和 `disable-udp`，需要这两个开关就用 `load-balance` 并自己选 `round-robin`。

Mihomo 的 `load-balance` 在 `round-robin` 下是**按连接**轮询：每条新连接轮到节点列表里的下一个节点。抓取脚本大多是一次请求一条短连接，体感上就是一个请求换一个出口 IP。keep-alive 复用、HTTP/2 多路复用和隧道类的长连接会一直留在同一个节点上，这由协议和内核决定，面板控制不了。

新建端口配置时，后端默认值（`DefaultPortProfileProxySettings`）和前端创建表单的默认策略都是 `rotation`，`load_balance_strategy` 的默认值也从 `consistent-hashing` 改成了 `round-robin`。表单里选中 `rotation` 时不显示「负载均衡策略」下拉，只留一行说明，避免出现选了却不生效的选项。前端的 `strategy_type` 联合类型也补上了 `rotation`，与后端对齐。

### 导出订阅 YAML

接口 `GET /api/v1/admin/clash/port-profiles/:id/export`，工作台卡片上有「导出订阅」按钮。导出的是独立的 Clash/Mihomo 配置，只有三块：

- `proxies`：端口配置绑定的节点，元数据原样展开，重名节点自动加后缀去重
- `proxy-groups`：一个代理组，和运行配置共用同一套渲染逻辑，所以 `rotation` 导出后同样是 `load-balance` + `round-robin`
- `rules`：一条 `MATCH,<组名>`

输出不含 `listeners`、`external-controller`、`secret` 这些面板侧的运行时字段。接口只读，不写运行配置，也不碰正在运行的内核。返回体里除了 YAML 文本，还有 `filename`（配置名清洗掉非法字符后加 `.yaml`）、`group_name`、`strategy_type`（渲染后的实际类型，`rotation` 会显示为 `load-balance`）、`proxy_count`，以及 YAML 内容的 SHA-256 `checksum`。

### 节点池筛选与排序

`GET /api/v1/admin/clash/nodes` 新增两个查询参数：`type` 按协议过滤，`sort` 取 `latency_asc` 或 `latency_desc`。另外新增 `GET /api/v1/admin/clash/nodes/protocols`，返回各协议的节点数（按数量倒序）。

排序在数据库里完成：

```sql
CASE WHEN last_latency_ms IS NULL THEN 1 ELSE 0 END, last_latency_ms ASC, id DESC
```

未测速的节点不分升降序都排在最后，延迟相同按 ID 倒序，未知的 `sort` 回落到原来的 `id desc`。节点池页面对应两个下拉：带数量的协议筛选和延迟排序。测速、删除、批量启停和刷新之后，列表与协议统计并行重拉；当前筛选的协议已经没有节点时自动切回「全部协议」。原有字段、默认排序和响应格式都没变。

### Windows 测试与工程稳定性

- 测试辅助函数改用 `t.Cleanup` 在 `t.TempDir()` 删除目录之前关闭 SQLite 连接。此前 Windows 上有 14 个用例断言全过，却在清理临时目录时因 `test.db` 句柄被占用而失败；修的是资源生命周期，没有跳过用例。
- 过了一遍 golangci-lint：拆分过长的 `StartKernel`，补上被忽略的错误检查，内核改用 `exec.CommandContext(context.WithoutCancel(ctx))` 启动，让进程生命周期不跟请求走、同时保留请求上下文里的值。格式统一交给 gofmt 和 biome。
- 本地门禁 `make code-check` 跑 golangci-lint、`tsc -b` 和 `eslint --max-warnings 0`。
- 移除了当前发布流程用不到的 GitHub Actions 工作流，lint 和类型检查都在本地跑。

## 功能

- 订阅 URL / 配置文件导入节点，批量测速
- 节点池：按协议筛选、按延迟排序、批量启停、删除、跨工作台复用
- 端口配置（工作台）：每个配置监听 mixed / socks / http 端口，绑定自己的节点和策略
- 策略：`rotation`、`select`、`url-test`、`fallback`、`load-balance`
- 一键导出订阅 YAML
- 内核控制：校验已装版本、从 GitHub 下载最新 Mihomo（发布方提供了 SHA-256 时会校验）或上传自有二进制；启动 / 停止 / 重载 / 查看日志
- 内置 zashboard，经同源 `/zashboard/` 访问，后端反代 clash API 并注入 controller secret
- 管理员登录（JWT + refresh cookie）、可热更新的系统设置
- 界面支持中英文切换：登录页和通用交互已接入 i18n；侧栏导航、设置页与代理池业务页目前仍是中文文案
- 配置与内核二进制就绪时，启动后台自动拉起 Mihomo

## 适用场景

- 爬虫、采集服务需要轮换出口 IP，或节点故障时自动回退
- 给自动化平台提供一个固定的本地代理入口
- 不同目标站点用不同端口和节点池
- 把已有的机场订阅整理成多个可复用的池，同时分享给其他设备

## 来源与致谢

本仓库从 [Rain-kl/PoolX](https://github.com/Rain-kl/PoolX)（MIT，Copyright © 2026 Arctel）复制而来；该项目又源自 Chenyme 的 [Grok2API](https://github.com/Chenyme/Grok2API) 管理端骨架和 [Foam](https://github.com/Rain-kl/Foam) 脚手架。署名见 [NOTICE](./NOTICE)。

| 上游 | 是什么 | 本仓库沿用了什么 |
| --- | --- | --- |
| [Rain-kl/PoolX](https://github.com/Rain-kl/PoolX) | 本仓库复制自该代理池面板，MIT | 分叉点的整棵代码树：分层后端、React 管理端、节点 / 池 / 端口配置模型、zashboard 托管 |
| [Grok2API](https://github.com/Chenyme/Grok2API)（Chenyme） | Grok 多账号 API 网关，MIT | Go 1.26 + Gin 的分层结构（`app / application / domain / infra`）、React 管理端、JWT 鉴权、设置与 i18n 壳层 |
| [Foam](https://github.com/Rain-kl/Foam)（Arctel） | Go 服务脚手架，MIT | `cmd/foam`、分层配置链（`config.yaml` → `.env` → 环境变量）、Docker Compose 打包 |

与面板一起运行的两个组件同样是 MIT：[Mihomo](https://github.com/MetaCubeX/mihomo)（内核，镜像内置或运行时下载）和 [zashboard](https://github.com/Zephyruso/zashboard)（内嵌的仪表盘构建产物）。详见 [NOTICE](./NOTICE)。

代理池领域层——节点导入、池组合、端口绑定、Mihomo 配置渲染——来自上游 Rain-kl/PoolX 及其 Grok2API / Foam 血脉；本仓库自己的改动就是上面「相比原版改了什么」列出的那几项，其余仍是上游代码。

## 快速开始

### Docker 部署

镜像内置 Mihomo 二进制（`/opt/mihomo`），配置走 `FOAM_*` 环境变量，不读仓库里的 `config.yaml`。`docker-compose.yml` 直接用仓库里的 `Dockerfile` 本地构建（`build: .`，镜像名 `poolx:local`），包含本仓库的 `rotation`、导出订阅等功能；目前不提供预构建镜像。

```bash
cp .env.example .env
# 编辑 .env，填写三个必填项：
#   FOAM_SECRETS_JWT_SECRET                至少 32 字符，生成：openssl rand -hex 32
#   FOAM_SECRETS_CREDENTIAL_ENCRYPTION_KEY Base64 编码的 32 字节，生成：openssl rand -base64 32
#   FOAM_BOOTSTRAP_ADMIN_PASSWORD          初始管理员密码，自己设一个强密码

docker compose up -d --build
docker compose logs -f poolx
```

打开 `http://127.0.0.1:8000`。几点注意：

- 上面三个变量在 `docker-compose.yml` 里用 `${VAR:?...}` 声明为必填：未设置或为空时 `docker compose` 会直接报错退出，不会带着空密钥或弱密码启动（需要 Docker Compose v2）。
- 初始管理员只在数据库中还没有管理员时创建；首次登录后请立即在设置里改掉密码。
- `./data` 挂载到 `/app/data` 存放 SQLite 数据库。想用 YAML 而不是环境变量，把文件挂到 `/run/foam/config.yaml`，entrypoint 会复制到工作目录。

### 本地开发

```bash
cp config.example.yaml config.yaml
# 修改 secrets.jwtSecret、secrets.credentialEncryptionKey、bootstrapAdmin.password
make dev              # 前端 :8010 + 后端 :8000
```

或分终端启动：

```bash
cd backend && go run ./cmd/foam --config ../config.yaml
cd frontend && pnpm install && pnpm dev
```

开发 UI：`http://127.0.0.1:8010`，API 反代到 `http://127.0.0.1:8000`。

## 配置说明

PoolX 不要求你手工维护一份固定的运行配置。流程是：

- 导入节点
- 组织节点池
- 定义工作台监听配置
- 自动渲染最终的内核运行配置

复制模板并填写必要密钥：

```bash
cp config.example.yaml config.yaml
```

必填字段：

- `secrets.jwtSecret` — 至少 32 个字符
- `secrets.credentialEncryptionKey` — base64 编码的 32 字节密钥
- `bootstrapAdmin.password` — 初始管理员密码

运行参数、部署方式和系统配置见：

- [docs/architecture.md](./docs/architecture.md)
- [docs/backend-development.md](./docs/backend-development.md)

## License

MIT — 见 [LICENSE](./LICENSE)。
