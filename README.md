# QwenWork Enterprise Go SDK

独立的 Go Admin/App SDK，对齐 TypeScript 基线的 341 个公开 HTTP/SSE 操作和 521 个组件 schema。要求 Go 1.22+。

- **Admin** 使用企业 API Key；**App** 使用用户 Access Token 或应用提供的 token provider。
- Managed Agents 入口为 agents / sessions；原生会话入口为 native.sessions（Java 使用 native_()）。
- context.Context 取消；每个操作独立 Request 类型；Response[T]；map 模型提供类型化 With... 方法。

## 构建与使用

```sh
python3 scripts/ci.py
go run ./examples/basic -offline
```

包标识：`gitlab.alibaba-inc.com/QwenWorkAI/qwenwork-enterprise-sdk-go`。当前交付保留既有 GitLab 远程配置与初始提交；本次改动留在本地供 Review，未推送或发布包。离线构建与运行不依赖相邻 TypeScript 仓库；Go/Java 的代码生成和契约检查另需 Python 3.10+。

参见 [语言使用说明](docs/usage.md)、[可运行示例](examples/)、[全部操作](docs/operations.md)、[Review 与验证记录](docs/review.md)。

## 运行时行为

- 默认总请求超时 30 秒，符合重试条件的请求最多重试两次；尊重 Retry-After。非幂等写入不会自动重试。
- 明确区分 Admin/App 凭据；提供结构化 API 错误、请求 ID、响应状态与响应头；不跟随重定向。
- 惰性 page/cursor/offset 分页；检测不前进的分页游标。
- 增量 SSE，支持 Native done 和 Managed 批次 checkpoint。关闭订阅不会停止服务端任务；重新连接由调用方控制。
- 文件上传采用 create → HTTPS 签名 PUT → complete；PUT 不携带业务认证信息，错误保留失败阶段和上传会话 ID。
- 模型保留缺省字段、显式 null 和未知响应字段；复杂 union 为动态类型。SDK 不运行 Agent loop。

## 契约维护

`openapi/baseline.json` 固定 TypeScript 与服务端契约 commit，并记录快照摘要。常规生成完全离线：

```sh
python3 scripts/generate.py
python3 scripts/generate.py --check
python3 scripts/generate_fixtures.py --check
```

同步新基线时使用 `scripts/sync_baseline.py --source /path/to/qwenwork-enterprise-sdk --commit FULL_COMMIT` 先查看差异，指定 `--apply` 写入，随后重新生成代码和 fixtures 并审查差异。此维护步骤需要 Node.js；安装后的 SDK 不需要 Node.js。

每个仓库独立版本、CI 与发布节奏。CI 仅校验和构建，不发布。运行时不自动读取 .env.local；示例通过环境变量取值。`.env.example` 不包含凭据。

Apache-2.0，见 [LICENSE](LICENSE)。
