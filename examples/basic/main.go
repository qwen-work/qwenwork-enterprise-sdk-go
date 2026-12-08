package main

import (
	"context"
	"flag"
	"fmt"
	qwe "gitlab.alibaba-inc.com/QwenWorkAI/qwenwork-enterprise-sdk-go"
	"os"
)

func main() {
	offline := flag.Bool("offline", false, "check the SDK without making HTTP requests")
	flag.Parse()
	base, key := os.Getenv("QWENWORK_BASE_URL"), os.Getenv("QWENWORK_OPENAPI_API_KEY")
	if *offline {
		base, key = "https://enterprise.example", "offline-only"
	}
	admin, err := qwe.NewAdmin(qwe.Config{BaseURL: base}, key)
	if err != nil {
		panic(err)
	}
	if *offline {
		fmt.Println("Installed Go SDK is ready")
		return
	}
	result, err := admin.Users.List(context.Background(), qwe.AdminUsersListRequest{}.WithPage(1).WithPageSize(20))
	if err != nil {
		panic(err)
	}
	fmt.Println(result.Data, result.RequestID)
}
