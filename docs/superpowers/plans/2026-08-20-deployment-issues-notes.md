# 部署踩坑记录：内核启动失败 + 订阅格式支持

> **For agentic workers:** 本文档记录 2026-08-20 本机部署 PoolX 时遇到的两个与 Clash/Mihomo 相关的问题及定位过程，供后续二开时参考修复。其中：问题 1 为操作流程问题（非代码缺陷），问题 2 为代码能力缺口。

- **日期：** 2026-08-20
- **环境：** 本机编译运行（非 Docker），Go 1.26、Node 22、mihomo v1.19.30
- **相关文档：** `docs/architecture.md`、`docs/backend-development.md`、`AGENTS.md`、skill `new-api` / `database-migration`

---

## 问题 1：启动内核报 500 `渲染内核配置失败: 没有已绑定节点的活动端口配置`

### 现象

前端「Zashboard / 运行时控制」点击启动内核：

```text
POST /api/v1/admin/clash/runtime/start → HTTP 500
{"error_msg":"渲染内核配置失败: 没有已绑定节点的活动端口配置","data":null}
```

日志中只记录 `status=500`，不打印业务错误详情，需要 curl 直接打接口才能拿到 `error_msg` 定位根因。

### 根因（操作顺序问题，非 bug）

`application/clash/service.go` 的 `RenderAggregatedConfig` 在没有任何**已绑定节点的活动端口配置**时直接返回错误（约 `backend/internal/application/clash/service.go:810`）：

```go
if len(activeProfiles) == 0 {
    return nil, fmt.Errorf("没有已绑定节点的活动端口配置")
}
```

内核启动依赖完整数据链：**订阅/上传 → 解析节点 → 节点池 → 端口配置（port-profile）绑定节点 → 渲染运行配置 → 拉起 Mihomo 进程**。只导入节点、尚未在「工作台」创建端口配置并绑定节点时，没有可渲染的活动配置，内核自然无法启动。

### 正确操作顺序

1. 配置源：添加订阅 URL 或上传配置文件 → 解析出节点
2. 确认导入：节点进入节点池
3. 工作台：新建端口配置 → 选择策略（`select` / `url-test` / `fallback` / `load-balance`）→ 绑定节点 → 设置监听端口（mixed/http/socks）→ 保存（`include_in_runtime` 置为 true）
4. 运行时控制：启动内核 → 内核自动拉起并监听配置的端口

### 改进建议（二开时评估）

- **前置校验与提示**：`/clash/runtime/start` 入口在渲染前先检查是否存在已绑定节点的活动端口配置，返回 400 并给出明确的引导文案（如「请先在「工作台」创建端口配置并绑定节点」），而不是渲染阶段才报 500。
- **日志可观测性**：`writeServiceError` 将业务错误写入 `logger.Error`（带 `request_id`），便于只读日志即可定位，避免每次都要 curl 复现。

### 涉及文件

- `backend/internal/application/clash/service.go`（`RenderAggregatedConfig` / `StartKernel`）
- `backend/internal/transport/http/clash/handler.go`（`/clash/runtime/start` 路由与 `writeServiceError`）

---

## 问题 2：订阅源解析失败 —— 不支持 base64 编码的节点列表格式

### 现象

机场默认的订阅链接（如 `https://wm1855.999631.xyz/w/wm?token=...`）返回 **base64 编码的节点列表**（每行一条 `ss://` / `vmess://` URI），但 PoolX 解析器只支持 YAML 格式（带 `proxies:` 列表）：

```text
POST /api/v1/admin/clash/source-configs/subscription → HTTP 500
{"error_msg":"解析订阅内容失败: 解析 YAML 失败: yaml: unmarshal errors: line 1: cannot unmarshal !!str 'c3M6Ly8...' into proxy.sourceDocument","data":null}
```

### 根因（代码能力缺口）

`infra/clash/proxy/parser.go` 的 `ParseYAML` 仅用 `yaml.Unmarshal` 解析 `proxies` 字段，未做 base64 自动识别/解码，也未实现 URI 行解析。base64 内容是纯文本 URI 行，既不是 YAML 也没有 `proxies`，必然解析失败。

### 现网绕过方案

在订阅 URL 追加 `&flag=clash` 参数让订阅服务直接返回标准 YAML 配置：

```
https://wm1855.999631.xyz/w/wm?token=...&flag=clash
```

验证结果：10 个节点解析成功、0 错误，确认导入后进入节点池（全为 trojan 协议、已启用）。

### 二开修复方向

- **自动识别 base64**：在 `ParseYAML` 前先做内容嗅探——去除首尾空白后尝试 base64 解码，若解码结果形如多行 URI（`ss://`、`vmess://`、`vless://`、`trojan://` 等）或合法 YAML，则按解码后内容继续解析。
- **URI 行解析**：新增按行解析 `scheme://` 链接的能力，解析出 name/type/server/port/额外参数，补全 `MetadataJSON` 与 fingerprint（复用现有 `normalizeNode` 的 fingerprint 逻辑）。
- **格式协商**：拉取订阅时按内容类型/探测结果选择解析路径（YAML / base64 / 明文 URI 列表）。
- **测试**：为 `parser.go` 补 `parser_test.go`（目前无测试），覆盖 base64 列表、base64 包裹的 YAML、明文 YAML、无效内容四类输入。

### 涉及文件

- `backend/internal/infra/clash/proxy/parser.go`（`ParseYAML` 入口，新增 `parseBase64` / `parseURIList`）
- `backend/internal/infra/clash/sourcefetch/subscription.go`（可在此处根据 `Content-Type` / 内容嗅探分流）
- 测试：`backend/internal/infra/clash/proxy/parser_test.go`（新建）

---

## 部署环境备忘（2026-08-20）

- Go 1.26 工具链：`proxy.golang.org` 与 `go.dev/dl` 被墙，改从 `goproxy.cn` 下载官方 toolchain zip 放入 `$GOMODCACHE/golang.org/` 后 `GOTOOLCHAIN=auto` 生效；Go 模块拉取同样改走 `GOPROXY=https://goproxy.cn,direct`。
- 阿里云 go tarball 校验和与官方不一致（混入更新版本源码文件），勿用。
- mihomo 二进制：`https://github.com/...` 直接下载被墙，经 `https://gh-proxy.com/` 代理镜像下载（约 2.5MB/s，8 秒完成），默认路径 `./data/core/mihomo`。
- pnpm 11 需 Node ≥ 22.13：系统 Node 20 不满足，从 `nodejs.org` 下载 Node 22 至 `~/.local`，`corepack pnpm` 直接可用。