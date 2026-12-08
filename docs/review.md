# Go SDK 交付与 Review

## 交付范围

本仓库与 TypeScript 仓库并列，初始版本为 0.1.0。现有初始提交与 GitLab origin 配置已保留。本次修改留在工作区供 Review，没有另行提交、推送或发布包。

| 项目 | 基线 |
|---|---|
| TypeScript commit | `9e0723642ae1d3fd965851b9881c65bd48461987` |
| 服务契约 commit | `5a99a8752751f4bc42f71ceaf45bf2127bf236b8` |
| 公开操作 | 341，Admin 与 App 合计 |
| 组件 schema | 521，来自 7 个服务 schema |
| 运行环境 | Go 1.22+ |
| 包标识 | `gitlab.alibaba-inc.com/QwenWorkAI/qwenwork-enterprise-sdk-go` |

原始 OpenAPI、选择清单、资源映射、normalized schema、运行时操作元数据和 SHA-256 摘要均在本仓库。生成、测试与运行不依赖父目录或相邻 checkout。显式同步新基线的维护脚本例外。

## 已完成的验证

- 13 个 Go 顶层测试；其中一个包含 341 个操作子测试，启用 race detector；另有 2 个契约检查。
- 每个公开方法均经本地模拟 HTTP 服务执行，核对 HTTP method、路径及编码，响应按契约样本返回；流式方法实际消费 SSE。
- 行为回归覆盖凭据与错误、重试边界、流协议或取消/超时。操作覆盖率代表生成方法可调用，不能推导为每种参数组合、业务权限或错误分支均已验证。
- 生成漂移、fixtures 漂移和快照摘要检查；原生构建和独立消费者检查见本次交付记录。
- 对外系统未执行写入；未把任何真实密钥复制到新仓库。

## API 与实现选择

context.Context 取消；每个操作独立 Request 类型；Response[T]；map 模型提供类型化 With... 方法。三个 SDK 保持资源分组、路径和协议字段一致，按语言习惯表达方法、参数、响应与错误；不追求 JavaScript Promise/withResponse 语法等价。

模型通过 map 保留缺省、显式 null 和扩展字段；With... setter 提供输入类型提示。数字动态值使用 json.Number，避免将大整数转换为 float64。复用的 HTTPClient 禁止跟随重定向和 CookieJar。

所有请求支持 JSON / 二进制或契约声明的 multipart。签名上传与业务 API 分离认证，上传辅助方法使用内存中的 bytes。SSE 保留未知事件，Native 流要求终止帧，Managed 流允许正常 EOF。订阅结束不等于服务端会话完成。

## Review 入口

| 文件 | 关注点 |
|---|---|
| `openapi/baseline.json` | 基线与摘要 |
| `scripts/generate.py` | 原生资源、请求和模型生成 |
| `scripts/sync_baseline.py` | 显式固定 commit 的契约更新 |
| `scripts/generate_fixtures.py` | 从 schema 派生的 wire 样本 |
| `scripts/ci.py` | CI 核心逻辑和本地复验入口 |
| `docs/usage.md` / `examples/` | 调用、构建和取消语义 |
| `tests/cases.json` | 全操作覆盖的样本数据 |

## 验证边界

本次完成源码、模拟服务、构建与安装验证；没有执行真实企业服务的认证联调，也没有验证线上数据权限、服务版本差异或包注册表发布。生产集成应使用独立测试凭据和数据验证，不能把模拟测试结果表述为生产验证。

Python/Go 无第三方运行时依赖；Java 依赖 pom.xml 固定的 Jackson。CI 配置已落盘，本次执行的是本地同等检查；GitLab CI 与 GitHub Actions 均已配置，尚未触发远程流水线。

本机验证环境：macOS arm64，Python 3.13.3、Go 1.27.0、JDK 25.0.2；Java 编译目标为 release 17。最低版本由项目配置和 CI 声明，本机没有逐一运行最低版本环境。

## 产物验证（2026-12-08）

- `go test -race ./...`、`go vet ./...`、`go build ./...` 通过。
- 仅复制 SDK 源码、go.mod 和内嵌操作清单到临时目录，独立消费者通过本地 replace 编译运行成功。
- 模块路径与现有 GitLab origin 对齐：`gitlab.alibaba-inc.com/QwenWorkAI/qwenwork-enterprise-sdk-go`。本地依赖用 replace；远程使用前需配置企业 GitLab 访问与 GOPRIVATE。

复验入口为 `python3 scripts/verify_package.py`，CI 会在原生测试和构建后执行。三个仓库的生成、fixture 与摘要检查均通过。原 TypeScript 仓库工作区保持干净。
