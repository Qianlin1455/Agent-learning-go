# minicall

一个用于学习 Go 大模型调用与 HTTP 客户端设计的命令行项目。通过兼容 Chat Completions 的接口发送一个问题，输出模型回答和 Token 用量。

## 功能

- 从环境变量读取接口地址、API Key 和模型名称。
- 通过 `POST /chat/completions` 发起非流式请求。
- 输出回答内容，以及输入、输出和合计 Token 数。
- 对 HTTP `429` 和 `500–599` 响应进行重试，使用指数退避和随机抖动（Equal Jitter）。
- 支持 `Retry-After` 的秒数与 HTTP 日期两种格式。
- 每次请求及重试都经过限流器；默认每秒 2 次，突发容量为 1。
- 支持请求体重建、连接复用，以及通过 Context 取消请求和退避等待。
- 命令行调用设置 2 分钟总超时，支持 `Ctrl+C` 和 `SIGTERM` 取消。

## 环境要求

- Go 1.26.0 或更新版本（以 `go.mod` 为准）。
- 一个兼容 Chat Completions 请求和响应格式的模型服务及 API Key。
- 可选：GNU Make，用于执行项目提供的快捷命令。

## 快速开始

克隆仓库并进入模块目录：

```bash
git clone https://github.com/Qianlin1455/Agent-learning-go.git
cd Agent-learning-go/minicall
go mod download
```

在 Bash 或 Zsh 中配置以下环境变量。请将占位值替换为服务商提供的实际配置：

```bash
export LLM_BASE_URL="https://your-llm-provider.example/v1"
export LLM_API_KEY="your-api-key"
export LLM_MODEL="your-model-name"
```

| 变量 | 必填 | 说明 |
| --- | --- | --- |
| `LLM_BASE_URL` | 是 | API 基础地址；程序会移除末尾 `/`，再拼接 `/chat/completions` |
| `LLM_API_KEY` | 是 | 通过 `Authorization: Bearer <API Key>` 发送 |
| `LLM_MODEL` | 是 | 模型服务支持的模型名称 |

例如，基础地址为 `https://your-llm-provider.example/v1` 时，实际请求地址是 `https://your-llm-provider.example/v1/chat/completions`。不要在基础地址中重复填写 `/chat/completions`。

程序仅通过 `os.Getenv` 读取环境变量，**不会自动加载 `.env` 文件**。任一必填变量为空时，会提示 `环境变量不完整`。

发送问题：

```bash
go run ./cmd "用一句话解释 Go 的 context"
```

也可以使用 Make：

```bash
make run Q="用一句话解释 Go 的 context"
```

输出格式如下，回答内容与 Token 数以接口实际返回为准：

```text
这里是模型返回的回答。

Input tokens: 12
Output tokens: 24
Total tokens: 36
```

不传问题或仅传入空白字符时，程序会提示 `请输入问题` 并以非零状态退出。

## 构建与测试

以下命令均在 `minicall` 目录下执行：

```bash
make build
./bin/minicall "解释一下 HTTP 重试的作用"

make test
make race
make cover
```

| 命令 | 作用 |
| --- | --- |
| `make fmt` | 格式化 Go 代码 |
| `make build` | 构建可执行文件到 `bin/minicall` |
| `make run Q="问题"` | 直接运行命令行程序 |
| `make test` | 运行全部测试并显示详细结果 |
| `make race` | 运行带竞态检测的测试 |
| `make cover` | 生成 `coverage.out` 和 `coverage.html` |
| `make clean` | 删除构建产物和覆盖率报告 |

没有 Make 时，可以直接执行：

```bash
go build -o bin/minicall ./cmd
go test -v ./...
go test -race -count=1 ./...
```

现有测试使用本地 HTTP 测试服务，覆盖状态码重试、最大重试次数、请求体重建、不可重放请求体、Context 取消、退避范围、`Retry-After`、限流调用和客户端配置，无需真实 API Key。

## 项目结构

```text
minicall/
├── cmd/
│   └── main.go                  # 命令行入口、请求构造、响应解析与输出
├── config.go                    # 环境变量配置
├── internal/
│   ├── llm/
│   │   └── types.go             # 消息、请求及响应类型
│   └── transport/
│       ├── client.go            # HTTP 客户端、限流与重试执行
│       ├── retry.go             # 退避、可取消等待与 Retry-After 解析
│       ├── options_test.go      # 配置、限流与 Retry-After 测试
│       └── retry_test.go        # 重试、请求体与取消行为测试
├── .gitignore
├── go.mod
├── go.sum
├── Makefile
└── README.md
```

## 重试与超时机制

默认最多重试 3 次，即包含首次请求在内最多发送 4 次。基础退避时间为 500 毫秒，指数退避上限为 10 秒；实际退避在当前退避值的一半到完整值之间随机取值。如果响应包含有效的 `Retry-After`，会取它与本地退避时间中的较大值，因此服务端要求的等待时间可能超过 10 秒，但仍受总超时约束。

只有 `429` 和 `500–599` 状态码触发应用层重试；网络请求直接返回错误时，当前实现会立即结束。带请求体的重试依赖 `http.Request.GetBody` 重建请求体，无法重建时会保留并返回原始响应。命令行使用 `bytes.Buffer` 构造请求，标准库会自动设置 `GetBody`。

HTTP 客户端配置了 5 秒连接超时、5 秒 TLS 握手超时和 90 秒空闲连接超时。请求的整体截止时间由 Context 控制；命令行入口设置为 2 分钟。

传输层提供 `WithRetryConfig`、`WithLimiter` 和 `WithHTTPClient` 三个配置选项，便于在模块内部复用或测试。命令行当前使用默认配置，未提供修改这些参数的命令行标志。

## 当前范围与限制

- 每次运行只发送一条用户消息，不保存对话历史，不支持流式输出或工具调用。
- 只读取第一个 `choices` 中的回答；输入与输出 Token 数来自响应的 `usage`，合计值由两者相加得到。
- 当前未单独处理最终非成功 HTTP 状态码及服务商错误响应；这类响应可能表现为 JSON 解析错误或 `模型未返回 choices`。
- `.gitignore` 已排除 `.env`、`.env.*`（保留 `.env.example`）、`bin/`、覆盖率报告及日志。请通过本地环境变量配置实际密钥。
