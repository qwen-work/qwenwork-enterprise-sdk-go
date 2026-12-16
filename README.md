# QwenWork Enterprise Go SDK

QwenWork Enterprise 的 Go SDK。在应用中创建 AI 会话、调用企业智能体、读取流式事件、上传文件，以及管理企业资源。支持类型化请求、自动分页和 `context.Context` 取消。

[使用示例](examples/) · [API 操作列表](docs/operations.md)

## 安装

支持 Go 1.22+，没有第三方运行时依赖。当前 `go.mod` 声明的模块路径是 `gitlab.alibaba-inc.com/QwenWorkAI/qwenwork-enterprise-sdk-go`。从 GitHub 下载源码后，在已初始化 `go.mod` 的应用项目中添加本地依赖：

```sh
git clone https://github.com/qwen-work/qwenwork-enterprise-sdk-go.git ../qwenwork-enterprise-sdk-go
go mod edit -require=gitlab.alibaba-inc.com/QwenWorkAI/qwenwork-enterprise-sdk-go@v0.1.0
go mod edit -replace=gitlab.alibaba-inc.com/QwenWorkAI/qwenwork-enterprise-sdk-go=../qwenwork-enterprise-sdk-go
```

添加下文的导入后执行 `go mod tidy`。`replace` 路径按实际克隆位置调整；导入路径与 SDK 的 `go.mod` 保持一致。

## 选择客户端并准备凭据

| 客户端 | 适用场景 | 认证凭据 |
| --- | --- | --- |
| `qwe.NewApp` | 用户会话、企业智能体、文件、定时任务 | 用户 Access Token |
| `qwe.NewAdmin` | 用户、部门、应用等企业管理 | 企业 API Key |

从企业管理员或应用认证流程获取企业 API 地址和凭据。可访问的资源由凭据权限决定；Admin API Key 应保留在服务端。

`Config.BaseURL` 填写 HTTPS origin，例如 `https://your-api.example`，不包含 API 路径或查询参数。本地开发允许 loopback 地址使用 HTTP。以下示例读取环境变量：

```sh
export QWENWORK_BASE_URL="https://your-api.example"
export QWENWORK_ACCESS_TOKEN="your-user-access-token"
# 使用 Admin 客户端时设置：
export QWENWORK_OPENAPI_API_KEY="your-server-api-key"
```

## 创建智能体会话

```go
package main

import (
    "context"
    "fmt"
    "os"

    qwe "gitlab.alibaba-inc.com/QwenWorkAI/qwenwork-enterprise-sdk-go"
)

func main() {
    ctx := context.Background()
    app, err := qwe.NewApp(
        qwe.Config{BaseURL: os.Getenv("QWENWORK_BASE_URL")},
        os.Getenv("QWENWORK_ACCESS_TOKEN"),
    )
    if err != nil { panic(err) }

    page, err := app.Agents.List(ctx, qwe.AppAgentsListRequest{}.WithLimit(20))
    if err != nil { panic(err) }
    agents, err := qwe.Decode[[]qwe.Assets_ManagedresourceClaudeAgent](page.Data["data"])
    if err != nil { panic(err) }
    if len(agents) == 0 { panic("没有可用的智能体") }
    agent := agents[0]

    result, err := app.Sessions.Create(ctx, qwe.AppSessionsCreateRequest{}.WithBody(
        qwe.ManagedSessions_CreateRequest{
            "agent": map[string]any{
                "type": "agent", "id": agent["id"], "version": agent["version"],
            },
            "initial_events": []any{map[string]any{
                "type": "user.message",
                "content": []any{map[string]any{"type": "text", "text": "帮我制定一份项目计划"}},
            }},
        },
    ))
    if err != nil { panic(err) }
    sessionID := fmt.Sprint(result.Data["id"])
    fmt.Println(sessionID, result.Data["status"])
}
```

`app.Agents` 和 `app.Sessions` 使用 SDK 支持的 Claude Managed Agents 兼容 API，请求发送到你的 QwenWork 企业地址。SDK 自动提供协议版本 Header，Agent loop 在平台执行。

首条消息已随创建请求提交，响应表示任务已受理，不代表执行完成。省略 `initial_events` 可创建空闲会话。后续代码片段放在上面的 `main` 函数中，复用 `ctx`、`app`、`agent` 和 `sessionID`，并按说明补充导入。发送后续消息：

```go
_, err = app.Sessions.Events.Send(ctx,
    qwe.AppSessionsEventsSendRequest{}.WithSessionId(sessionID).WithBody(
        qwe.ManagedSessions_SendRequest{"events": []any{map[string]any{
            "type": "user.message",
            "content": []any{map[string]any{"type": "text", "text": "补充交付时间安排"}},
        }}},
    ),
)
if err != nil { panic(err) }
```

动态凭据可通过 `Config.TokenProvider func(context.Context) (string, error)` 提供，此时 `NewApp` 的 Token 参数传空字符串。SDK 不负责申请或刷新 Token，401/403 不会触发身份切换。

## 读取流式事件

补充导入 `"io"`：

```go
stream, err := app.Sessions.Events.Stream(ctx,
    qwe.AppSessionsEventsStreamRequest{}.WithSessionId(sessionID),
)
if err != nil { panic(err) }
defer stream.Close()

for {
    frame, err := stream.Next()
    if err == io.EOF { break }
    if err != nil { panic(err) }
    fmt.Println(frame.Event, frame.Data)
}
checkpoint := stream.LastEventID
fmt.Println("恢复检查点：", checkpoint)
```

未知事件类型会被保留。保存 `stream.LastEventID`，通过 `qwe.WithLastEventID(checkpoint)` 重新订阅；该检查点与事件数据中的 `id` 不同。处理完事件再继续读取，按事件 ID 去重，并保存检查点。

SDK 不会自动重连或重发消息。关闭流或取消 context 只结束订阅，不会取消服务端任务。正常 EOF 只表示订阅关闭，需要结合会话状态和事件判断任务结果。历史事件使用 `app.Sessions.Events.List`。

## 使用 QwenWork 原生协议

`app.Native.Sessions` 提供原生会话、Prompt、回合、文件和产物 API：

```go
native, err := app.Native.Sessions.Create(ctx,
    qwe.AppNativeSessionsCreateRequest{}.WithBody(qwe.Sessions_CreateSessionRequest{
        "agent_id": agent["id"],
        "initial_prompt": map[string]any{"text": "总结本周进展"},
    }),
)
if err != nil { panic(err) }
fmt.Println(native.Data["session_id"])
```

`agent_id` 可选，`initial_prompt` 必填并在环境准备好后自动执行。后续消息使用 `app.Native.Sessions.Prompts.Create`。原生流入口为 `app.Native.Sessions.Events.Stream`；它的事件 ID 检查点与 Managed Agents 检查点不能混用。

## 上传文件

补充导入 `"time"`：

```go
uploaded, err := app.Drive.UploadFile(ctx,
    []byte("项目笔记"), "/docs/notes.txt", "text/plain",
    qwe.WithIdempotencyKey("unique-key-for-this-upload"),
    qwe.WithTimeout(120*time.Second),
)
if err != nil { panic(err) }
fmt.Println(uploaded)
```

传入文件内容 `[]byte`；本地文件可通过 `os.ReadFile` 读取。路径是用户虚拟云盘中的绝对路径。每次逻辑上传使用独立幂等键，重试同一次上传时保留原键。

辅助方法依次创建上传会话、上传内容并完成登记，不包含自动分片和断点续传。可通过 `errors.As` 提取 `*qwe.UploadError`，读取 `Stage` 和 `SessionID`。

## 管理调用与分页

```go
admin, err := qwe.NewAdmin(
    qwe.Config{BaseURL: os.Getenv("QWENWORK_BASE_URL")},
    os.Getenv("QWENWORK_OPENAPI_API_KEY"),
)
if err != nil { panic(err) }
users, err := admin.Users.List(ctx,
    qwe.AdminUsersListRequest{}.WithPage(1).WithPageSize(20),
)
if err != nil { panic(err) }
fmt.Println(users.Data, users.RequestID)

err = admin.Users.Iterate(ctx, qwe.AdminUsersListRequest{}.WithPageSize(50),
    func(user any) bool {
        fmt.Println(user)
        return true
    },
)
if err != nil { panic(err) }
```

`List` 读取单页，`Iterate` 按需请求后续页；回调返回 `false` 停止分页。App 的 Agent、会话和历史事件列表也提供分页迭代。

## 请求选项与错误处理

每个操作接收 `context.Context`、专用 Request 和可选的请求选项。Request 提供 `With...` 方法，也可通过嵌入的 `Input.Path`、`Query`、`Headers`、`Body` 传入协议字段。模型以 map 保存数据，保留未知字段和显式 `nil`；`qwe.Decode[T]` 可转换到应用自己的结构体。

普通调用返回 `Response[T]`，包含 `Data`、`Raw`、`Status`、`Headers` 和 `RequestID`；二进制内容通过 `Raw` 读取。补充导入 `"errors"` 和 `"time"` 后处理 API 错误：

```go
response, err := app.Sessions.List(ctx, qwe.AppSessionsListRequest{}.WithLimit(20),
    qwe.WithTimeout(15*time.Second), qwe.WithMaxRetries(1),
)
if err != nil {
    var apiError *qwe.APIError
    if errors.As(err, &apiError) {
        fmt.Println(apiError.Status, apiError.Code, apiError.RequestID)
    }
    panic(err)
}
fmt.Println(response.Data, response.RequestID)
```

默认总请求超时 30 秒，符合重试条件的请求最多重试两次。非幂等写入、认证错误和业务冲突不会自动重试；需要幂等键的操作通过 `WithIdempotencyKey` 传入。可用 `context.WithCancel` 或 `context.WithTimeout` 控制调用生命周期。

`APIError` 提供 `Status`、`Code`、`Details`、`RequestID`、`Headers`、`Body` 和 `Cause`。网络和 context 错误可能直接返回，处理错误时保留请求 ID。

## 帮助

更多方法见 [API 操作列表](docs/operations.md)。反馈问题请提交 [Issue](https://github.com/qwen-work/qwenwork-enterprise-sdk-go/issues)，附上 SDK 版本、请求 ID 和去除凭据后的复现代码。

本项目采用 [Apache License, Version 2.0](LICENSE)。
