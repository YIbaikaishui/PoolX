# Round 1 证据目录

分支：`feat/polish-round1`（从 `master` @ `167c253` 切出，未 push，未改 master）

| 文件 | 内容 | 退出码 |
| --- | --- | --- |
| `baseline-backend-test.txt` | 改动前 `cd backend && GOSUMDB=sum.golang.org go test ./...`（14 个用例 `TempDir RemoveAll cleanup` 失败：application/clash 12 + transport/http/clash 2） | 1 |
| `baseline-frontend-build.txt` | 改动前 `cd frontend && pnpm build`（TS2322：`"rotation"` 不在 `strategy_type` 联合类型里） | 1 |
| `backend-test.txt` | 改后 `go clean -testcache` 后 `cd backend && GOSUMDB=sum.golang.org go test ./...`，全部新执行无 `(cached)`，20 个包 `ok` | 0 |
| `backend-test-run2.txt` | 紧接着再跑一次 `GOSUMDB=sum.golang.org go test ./... -count=1`（强制重跑，不复用缓存），20 个包 `ok` | 0 |
| `frontend-build.txt` | 改后 `cd frontend && pnpm build`（`tsc -b && vite build`，输出含 `built in`） | 0 |
| `frontend-lint.txt` | `pnpm exec eslint . --max-warnings 0` 的基线（master）与改后结果：两次均 0 输出、0 error 0 warning | 0 / 0 |
| `api-smoke.txt` | 用临时目录 + 临时配置起的真实 `poolx` 进程，`curl` 走完导入→确认→建端口配置→导出订阅→筛选/延迟排序全链路 | 0 |
| `api-smoke-exported.yaml` | 上面第 7 步真实导出的订阅 YAML 原文 | - |

说明：

- 后端所有命令都带 `GOSUMDB=sum.golang.org`（本机 Go 1.25 会自动下载 go1.26 工具链）。
- `golangci-lint` 本机不可用：安装的二进制用 go1.25 构建，拒绝分析 `go 1.26` 的模块
  （`the Go language version (go1.25) used to build golangci-lint is lower than the targeted Go version (1.26)`），
  与本次改动无关；用 `go vet ./...`（退出码 0）替代。
- biome format 在 master 上本来就有 2 个文件不通过（`src/app/app-shell.tsx`、
  `src/features/clash/port-profiles/port-profiles-page.tsx`），不是本次引入；新增/改动的
  `node-pool-page.tsx`、`clash.ts` 通过 biome format。
- API smoke 在系统临时目录里运行（自带 sqlite 与随机端口 18090），不写仓库 `data/`，
  也不拉内核进程（日志里是 `auto_start_kernel: 没有可用的活动端口配置，跳过自动启动`）。

## 手动验证（Task C 两个功能）

前置：`cd backend && GOSUMDB=sum.golang.org go run ./cmd/foam`（或 `make dev`），用管理员登录。

1. **导出订阅 YAML**
   - 配置源页上传/订阅一份含多个节点的 Clash YAML → 确认导入。
   - 工作台 → 新建端口配置（绑定这些节点，策略选 `rotation` 或其它）→ 卡片上点「导出订阅」。
   - 浏览器下载 `<配置名>.yaml`；内容为 `proxies` + `proxy-groups`（策略组名=配置名，
     `rotation` 渲染为 `load-balance` + `round-robin`）+ `rules: [MATCH,<组名>]`，
     不含 `listeners / external-controller / secret`；可直接导入 Clash/Mihomo 客户端。
   - 等价 API：`curl -H "Authorization: Bearer <token>" http://127.0.0.1:8000/api/v1/admin/clash/port-profiles/<id>/export`
     （无 token → 401，不存在的 id → 404）。
2. **节点池按协议筛选 + 按延迟排序**
   - 节点池页筛选栏右侧：协议下拉（全部协议 / 各协议及数量）与排序下拉
     （默认排序 / 延迟从低到高 / 延迟从高到低）。切换后由服务端重新查询，不是前端伪造排序。
   - 先点「并发测速/延迟」拿到延迟值（或已有测速结果），再切到「延迟从低到高」观察顺序；
     未测速节点始终排在最后，同延迟按 ID 倒序稳定排序。
   - 等价 API：`GET /api/v1/admin/clash/nodes?type=ss&sort=latency_asc`、
     `GET /api/v1/admin/clash/nodes/protocols`；未知 `sort` 值回落默认 `id desc`。

## Follow-up：节点池协议数量自动刷新

- 修复：节点池页在测速完成、删除（单个/批量）后调用 `refreshAll()`（并行重拉节点列表与
  `/nodes/protocols`）；批量启停与右上刷新按钮同样重拉协议统计；若当前筛选的协议已无节点则回落到「全部协议」。
  从配置源页导入节点后返回节点池页会重新挂载并重新拉取协议统计。
- `frontend-build.txt` 已用该修复后的 `pnpm build` 输出覆盖（exit_code=0）。
- `followup-backend-related-tests.txt`：`go test ./internal/infra/clash/runtimeconfig/ ./internal/application/clash/ ./internal/transport/http/clash/ -count=1 -v`（exit_code=0）
- `followup-backend-test-all.txt`：`go test ./... -count=1`（20 个包 ok，无 cached，exit_code=0）
- `frontend-lint.txt` 追加第 3 节：修复后 eslint 仍为 0 输出、exit_code=0。
