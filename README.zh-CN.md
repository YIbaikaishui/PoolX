<img src="assets/readme/hero.svg" width="100%" alt="PoolX：把 Clash/Mihomo 节点组织成可复用的代理池">

<p align="right">
  <a href="./README.md">English</a>
</p>

<div align="center">

# PoolX

基于 Gin 和 React 的代理池控制面，核心目标是把 Clash/Mihomo 节点组织成可复用的代理池，服务爬虫、抓取、代理请求和自动化出网场景。

</div>

> [!NOTE]
> 使用 glider 进行的节点转代理池已过时，旧版存档在 `glider` 分支。当前项目提供一整个图形界面系统用于构建代理池，暂仅支持 Mihomo 内核。

> [!WARNING]
> 本项目仅为代理池控制面，不提供节点以及其获取方式。本项目仅供学习、研究与技术交流使用，禁止用于任何非法用途。

> [!WARNING]
> 使用初始管理员账号首次登录后，务必立即修改默认密码！

## 项目介绍

在使用爬虫对目标网站进行多次请求时，往往会触发反爬机制，导致访问被封禁。此类封禁通常基于 IP 地址，因此通过切换 IP 可以有效规避限制，从而实现持续稳定的爬取。

常见的解决方案是使用代理池。但现有方案中：
* 免费代理池质量普遍较低，稳定性和可用性难以保障
* 付费代理服务成本较高，往往超出实际需求

一种更具性价比的方案，是利用"机场"提供的节点资源，结合开源代理内核，将其构建为可复用的代理池。

本项目提供了一个简洁易用的 UI 界面，用于高效管理和组织代理节点，无需手动编写或维护复杂的配置文件。同时，项目还提供统一的内核控制能力，便于对代理核心进行集中管理。

### 核心功能

* 支持通过配置文件或订阅地址导入和管理大量节点
* 将节点组织为可复用的代理池
* 为爬虫、自动化任务及代理请求系统提供稳定的本地代理入口
* 支持负载均衡、自动回退以及基于延迟的节点选择策略
* 提供可视化控制面板，用于管理内核运行状态
* 配置可用时应用启动自动拉起内核

## 功能特性

* Web 管理端，内置登录鉴权、系统设置能力
* 节点池管理，支持节点测试、筛选和跨工作台复用
* 基于工作台的端口配置管理，用于构建代理池入口
* 监听多个端口，每一个端口对应不同的代理池配置
* 一键把端口配置的节点池导出为可订阅的 Clash YAML（`proxies` + `proxy-groups` + `rules`，可直接导入客户端）
* 节点池按协议筛选、按延迟排序（服务端查询，未知排序值回落默认）
* 内置 zashboard，进一步拓展内核监控和管理能力

## 典型使用场景

* 爬虫和抓取服务的代理池
* 自动化平台的统一出网代理网关
* 数据采集任务的轮换代理或回退代理入口
* 面向不同目标站点的工作台式代理编排
* 代理访问 AI，降低网站风险，提升访问稳定性

## 来源与致谢

PoolX 是在两个 MIT 开源项目之上重做的领域项目，两者都记录在 [NOTICE](./NOTICE) 里。

| 上游 | 是什么 | PoolX 沿用了什么 |
| --- | --- | --- |
| [Grok2API](https://github.com/Chenyme/Grok2API)（Chenyme） | Grok 多账号 API 网关（约 7.9k stars，MIT） | Go 1.26 + Gin 的分层结构（`app / application / domain / infra`）、React 管理端、JWT 鉴权、设置与国际化骨架 |
| Foam 脚手架（Arctel） | Go 服务脚手架（MIT） | `cmd/foam`、分层配置链（`config.yaml` → `.env` → 进程环境变量）、Docker Compose 打包 |

有意复用的是那些"自己做很贵、且已经被大量用户踩过"的部分：一个经得起折腾的管理端骨架、一条在 Docker 和本地开发下行为一致的配置链、以及节点数量上百时仍然看得清的界面结构。代理池的领域层——节点导入、池组合、端口绑定、Mihomo 配置渲染——是 PoolX 自己写的。

早期基于 **glider** 的节点转代理池方案已弃用，存档在 `glider` 分支；当前代码只驱动 **Mihomo** 内核。在上述基线之上，PoolX 自己迭代出的改动与工程改进见下一节。

## 二开改动与相比原项目的改进

PoolX 在上游管理端骨架与脚手架之上，把后续二开集中在代理池领域能力和日常可用性上。以下改动相对原项目基线新增或改进，依据仓库提交历史与当前代码整理。

### 新增能力

| 改动 | 具体做了什么 | 解决的痛点与优势 |
| --- | --- | --- |
| **`rotation` 策略：按请求轮换 IP** | 新增一等公民的端口配置策略 `rotation`。渲染器把它映射为 Mihomo 的 `load-balance` + `strategy: round-robin`；新建端口配置在后端默认值与前端创建对话框里都默认使用 `rotation`。选中 `rotation` 时，前端隐藏「负载均衡策略」下拉，因为后端固定渲染 `round-robin`。 | 原默认策略是 `select`，而 `load-balance` 默认用 `consistent-hashing`，会把同一域名固定到同一节点，恰好与爬虫需要的出口 IP 轮换相反；想用对轮换，还得自己懂 Mihomo 里 load-balance 与 round-robin 的组合方式。现在轮换是明确的一个选项，也是开箱默认值，界面不再展示点了也不会生效的选项。 |
| **把代理池导出为订阅 YAML** | 新增只读接口 `GET /api/v1/admin/clash/port-profiles/:id/export`，工作台卡片增加「导出订阅」按钮。把端口配置绑定的节点渲染为独立的 Clash/Mihomo YAML，只含 `proxies`、`proxy-groups`、`rules`（`MATCH,<组名>`），复用端口配置的策略（`rotation` 同样渲染为 load-balance + round-robin）。输出不含 `listeners`、`external-controller`、`secret` 等内核运行时字段；重名节点自动去重，文件名做安全清洗，响应返回文件名、组名、策略、节点数与 SHA-256 校验和。全程只读，不写运行配置，也不触碰正在运行的内核。 | 此前一个池只能通过 PoolX 管理的本地监听端口来使用；要把同一套池分享给手机/桌面 Clash 客户端或另一台机器，只能手写订阅文件。现在一键下载 `<配置名>.yaml` 即可直接导入，同时不会把控制面的运行时与控制器设置暴露出去。 |
| **节点池按协议筛选、按延迟排序** | `GET /clash/nodes` 新增 `type` 与 `sort`（`latency_asc` / `latency_desc`）查询参数；新增 `GET /clash/nodes/protocols` 返回各协议节点数。节点池页面增加带数量的协议下拉与延迟排序下拉。筛选和排序在数据库侧完成，总数与分页始终准确；未测速节点恒排最后，同延迟按最新 ID 排序，未知 `sort` 回落原默认排序（`id desc`）。测速、删除、批量启停或手动刷新后，页面并行重拉列表与协议统计；当前筛选协议已无节点时自动回落「全部协议」。 | 节点池有几百上千个节点时，想找最快的节点或某个协议只能逐页翻、用眼睛扫。服务端筛选排序让每一页都准确；改动为纯追加，既有 API 字段名、默认排序与响应信封均未改变；自动刷新避免了协议下拉数量停留在旧快照。 |

### 工程改进

| 改动 | 具体做了什么 | 为什么更好 |
| --- | --- | --- |
| **前后端类型对齐** | 后端已支持 `rotation`，但前端 `PortProfileProxySettings.strategy_type` 联合类型漏了它，导致 `tsc` 报错、前端构建失败。共享 API 类型已补上 `rotation`，并且策略下拉不再展示后端会忽略的负载均衡子选项。 | TypeScript 契约与后端领域保持一致，构建恢复绿色，界面不再提供看似可选、实际无效的控件。 |
| **Windows 下后端测试稳定可跑** | 测试辅助函数改为通过 `t.Cleanup` 在 `t.TempDir()` 清理临时目录前关闭 SQLite 连接。 | 此前 Windows 上有 14 个用例在清理临时目录时失败，因为 `test.db` 句柄仍被占用——断言本身全绿，套件却是红的。修资源生命周期而不是跳过测试，才能让测试在每个系统上都可信。 |
| **静态检查与格式化门禁** | 修复后端 golangci-lint 全部问题并格式化前端：拆分过长的 `StartKernel` 为职责单一的小函数（cyclop）、检查此前被忽略的错误（errcheck）、提取重复的 YAML 键常量（goconst）、去掉多余的单参数 `filepath.Join`（gocritic）、内核改用 `exec.CommandContext(context.WithoutCancel(ctx))` 启动（noctx）同时保持进程生命周期独立于请求上下文、未使用参数改为 `_`（revive）、错误文案改为小写开头（staticcheck ST1005），并执行 gofmt 与 biome 格式化。本地门禁为 `make code-check`（golangci-lint、`tsc -b`、`eslint --max-warnings 0`）。 | 短小单一的函数与显式错误处理更易评审和维护，门禁干净后新问题更容易暴露。内核「必须活过请求、同时保留请求上下文值」的约束，现在由永不取消的派生 context 表达，并在代码中写明。 |
| **仓库卫生** | 移除当前发布流程并不使用的 GitHub Actions 工作流（GHCR 镜像与 GitHub Releases 均未使用，lint 与类型检查通过本地 `make code-check` 完成）；内部部署笔记通过 `.gitignore` 排除，临时测试证据快照不纳入版本库。 | 不再有无法运行的定时工作流制造失败噪音；公开仓库只保留产品代码与用户文档，面更小、更聚焦。 |

## 方案对比

| | 免费代理池抓取脚本 | 付费代理服务 | PoolX |
| --- | --- | --- | --- |
| IP 从哪来 | 公开列表抓取 | 服务商分配 | 自己的机场节点 / 订阅 |
| 稳定性 | 低，池子天天换 | 高 | 取决于你自己喂的节点质量 |
| 成本 | 免费但不可靠 | 按流量计费，越用越贵 | 沿用你已有的订阅 |
| 控制方式 | 脚本 + 手改配置 | 服务商后台 | 图形界面：节点测试、池组合、按端口划分入口 |
| 出网形态 | 单个轮换入口 | 单个服务商入口 | 多端口，每个端口一套池或一套均衡策略 |

---

## 快速开始

### Docker 部署

```bash
cp config.example.yaml config.yaml
# 填写 secrets.jwtSecret、secrets.credentialEncryptionKey、bootstrapAdmin.password
docker compose up -d
docker compose logs -f foam
```

后端默认监听：`http://127.0.0.1:8000`

### 本地开发

```bash
cp config.example.yaml config.yaml
# 修改密钥后：
make dev              # 前端 :8010 + 后端 :8000
```

或分终端启动：

```bash
cd backend && go run ./cmd/foam --config ../config.yaml
cd frontend && pnpm install && pnpm dev
```

开发 UI：`http://127.0.0.1:8010` → 反代 API → `http://127.0.0.1:8000`

## 配置说明

PoolX 不要求你手工维护一个固定的配置文件。

它的核心流程是：

* 导入节点
* 组织节点池
* 定义工作台监听配置
* 自动渲染最终内核运行配置

复制模板并填写必要密钥：

```bash
cp config.example.yaml config.yaml
```

必填字段：
- `secrets.jwtSecret` — 至少 32 个字符
- `secrets.credentialEncryptionKey` — base64 编码的 32 字节密钥
- `bootstrapAdmin.password` — 初始管理员密码

运行参数、部署方式和系统配置请参考：

* [docs/architecture.md](./docs/architecture.md)
* [docs/backend-development.md](./docs/backend-development.md)

## License

MIT — 见 [LICENSE](./LICENSE)。
