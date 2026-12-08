# Go 使用说明

要求 Go 1.22+，运行时无第三方依赖。

```go
package main

import (
    "context"
    "fmt"
    qwe "gitlab.alibaba-inc.com/QwenWorkAI/qwenwork-enterprise-sdk-go"
)

func main() {
    admin, err := qwe.NewAdmin(qwe.Config{BaseURL: "https://enterprise.example"}, "YOUR_API_KEY")
    if err != nil { panic(err) }
    result, err := admin.Users.List(context.Background(), qwe.AdminUsersListRequest{})
    if err != nil { panic(err) }
    fmt.Println(result.Data, result.RequestID)
}
```

每个操作有独立的 Request 类型，嵌入 Input，提供类型化 With... 构造方法；Input 的 Path/Query/Headers/Body 用于直接控制协议字段。生成模型为带类型化字段 setter 的 map，保留未知响应字段与显式 JSON null。Response[T] 包含 Data、Raw、Status、Headers、RequestID。

App 使用 NewApp(config, accessToken)，或设置 Config.TokenProvider 并将 accessToken 留空。Admin 仅接受 API Key。请求传入 context.Context，可取消 HTTP、重试等待和 SSE。errors.As 可提取 *APIError 的 Status/Code/Details/RequestID。

分页：资源的 Iterate(ctx, request, yield, options...) 按需请求，回调返回 false 停止。SSE：调用 Stream，defer stream.Close()，循环 Next() 直到 io.EOF；保存 LastEventID，用 WithLastEventID 恢复。Managed EOF 仅表示订阅关闭。

上传：app.Drive.UploadFile(ctx, bytes, cloudPath, mimeType, WithIdempotencyKey(key))。失败可读取 *UploadError 的 Stage 和 SessionID。签名 PUT 不附带业务凭据。

```sh
python3 scripts/generate.py --check
python3 -m unittest discover -s tests -p 'test_contract.py'
go test -race ./...
go vet ./...
go build ./...
```

在远程仓库发布前，可在独立消费者的 go.mod 使用 replace gitlab.alibaba-inc.com/QwenWorkAI/qwenwork-enterprise-sdk-go => 本地仓库绝对路径。正式标签使用根模块 v0.1.0。
