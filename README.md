# WorkBuddy Api Lite 控制台

自托管的多账号控制台，支持每日签到、OpenAI 兼容聊天、优先账号和请求日志。

> [!WARNING]
> **本项目仅限个人测试与学习使用，严禁用于任何违法活动。**
> 请在授权范围内使用，并遵守相关法律法规及上游服务条款。

## 下载安装

从 [最新版本](https://github.com/wangshuyu/workbuddy2api-test/releases/latest) 下载下表中的一个 ZIP，解压到可写目录。使用发布包无需安装 Go。GitHub 自动生成的 Source code 是源码。

| 环境 | 安装包 | 解压后启动 |  
| --- | --- | --- |
| Docker Compose，Linux AMD64 或 ARM64 | [wblite-docker.zip](https://github.com/wangshuyu/workbuddy2api-test/releases/latest/download/wblite-docker.zip) | 在解压目录运行 `docker compose up -d` |
| Windows x64 | [wblite-windows-amd64.zip](https://github.com/wangshuyu/workbuddy2api-test/releases/latest/download/wblite-windows-amd64.zip) | 双击 `wblite.exe`，保留窗口 |
| Linux x64 | [wblite-linux-amd64.zip](https://github.com/wangshuyu/workbuddy2api-test/releases/latest/download/wblite-linux-amd64.zip) | `chmod +x wblite && ./wblite` |
| Linux ARM64 | [wblite-linux-arm64.zip](https://github.com/wangshuyu/workbuddy2api-test/releases/latest/download/wblite-linux-arm64.zip) | `chmod +x wblite && ./wblite` |
| Mac Intel | [wblite-darwin-amd64.zip](https://github.com/wangshuyu/workbuddy2api-test/releases/latest/download/wblite-darwin-amd64.zip) | 在终端运行 `./wblite` |
| Mac Apple Silicon | [wblite-darwin-arm64.zip](https://github.com/wangshuyu/workbuddy2api-test/releases/latest/download/wblite-darwin-arm64.zip) | 在终端运行 `./wblite` |

发布包未做 Windows 代码签名或 Apple 公证。可使用发布页的 SHA256SUMS 检查文件完整性。Docker 包从本地二进制文件构建镜像，需要支持 BuildKit 的 Docker Compose v2。

## 第一次打开

1. 在运行程序的电脑访问 [控制台](http://127.0.0.1:7864/)。远程服务器可用 SSH 端口转发。默认仅发布到本机，请勿直接将 HTTP 管理端口暴露到公网。
2. 设置管理员邮箱，输入两次密码，点击「创建账号并登录」。没有默认账号。密码至少 7 个字符，最多 72 字节。邮箱作为登录名，不发送邮件。
3. 如果页面要求初始化验证码，查看启动终端。Docker 用户在解压目录运行 `docker compose logs wblite`。每次未初始化的进程重启都会重新生成验证码。
4. 在「账号管理」中添加 CodeBuddy 国内站账号。授权后尝试签到，每天北京时间 09:00 签到、21:00 补签。
5. 打开「反代 API」查看自动生成的 API Key。客户端 Base URL 为 `http://127.0.0.1:7864/v1`，使用 Bearer 鉴权。支持 `GET /v1/models`、`POST /v1/chat/completions` 和 `POST /v1/responses`，聊天接口均支持流式和非流式输出。

### 额度查询

使用同一 API Key 请求 `GET /v1/user/balance`，返回当前账号池中成功查询的 WorkBuddy 积分合计。查询不改变聊天轮询顺序。

```json
{"balance":3513,"total":3515,"unit":"积分","is_active":true,"accounts":1,"failed_accounts":0}
```

`balance` 为剩余积分，`total` 为总积分。若 `failed_accounts` 大于零，结果仅包含成功查询的 `accounts` 个账号。无账号返回 503，全部查询失败返回 502，无效密钥返回 401。

CC Switch 通用额度查询可使用 `{{baseUrl}}/user/balance`，其中 Base URL 已含 `/v1`。若脚本固定显示美元，请将提取器中的 `unit: "USD"` 改为 `unit: response.unit`。

### Codex 接入

在 CC Switch 中新增 Codex 供应商，填写上面的 Base URL 和本地 API Key，协议选 `responses`。模型 ID 以控制台列表为准。直接使用 Codex CLI 时，可将以下条目合并到配置文件中，并在启动 CLI 的环境中设置 `WBLITE_KEY`。保留已有的默认供应商时，用 `codex -p workbuddy` 切换。

```toml
[model_providers.workbuddy]
name = "WorkBuddy"
base_url = "http://127.0.0.1:7864/v1"
wire_api = "responses"
env_key = "WBLITE_KEY"

[profiles.workbuddy]
model_provider = "workbuddy"
model = "deepseek-v4.1-flash"
```

Responses 适配器采用无状态模式。客户端应设置 `store=false`，按轮次提交完整消息、工具调用和对应的工具结果。支持文本、用户图片 URL、函数工具、分组工具和自定义文本工具。推理档位和输出预算由上游模型决定。暂不提供服务端会话、后台任务、托管搜索或加密推理历史。工具由客户端执行，权限仍由客户端控制。

默认轮换账号，也可指定优先账号。请求日志保留 500 条，运行日志保留 200 条。日志不保存对话正文。管理员会话有效期 12 小时，修改邮箱或密码后需重新登录。密码使用 Argon2id 加盐哈希。

## 数据和更新

- 独立程序默认使用程序旁的 `data` 目录，可设置 `DATA_DIR`。兼容原工作目录中已有的账号文件。独立程序的 `LISTEN` 默认值为 `127.0.0.1:7864`。非回环监听需要启动验证码。
- Docker 使用命名卷 `wblite-data`，数据在容器的 `/data/runtime`。可在 compose.yaml 同目录的 .env 中设置 PORT 和 BIND_ADDRESS。升级请保持 Compose 项目名一致。停止用 `docker compose down`，不要加 -v，否则会删除数据卷。
- 升级前停服备份整个数据目录或卷，妥善保护账号授权、API Key 和日志。已有管理员会跳过初始化。
- 候选程序在监听前退出时，启动器尝试回退。若需恢复到随包版本，停止服务，将数据目录内的 `.updates` 移到备份位置后重启。不要在数据目录放入来源不明的可执行文件。

## 开发与发布

使用 Go 1.26.10 或兼容工具链，在项目目录运行以下命令。

```sh
go test ./...
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o wblite ./cmd/lite
./wblite
```

源码目录也支持 `docker compose up -d --build`，首次构建需下载 Go 构建镜像和依赖。Linux 服务示例见 wblite.service。推送 vX.Y.Z 标签会触发 GitHub Actions，执行测试、交叉编译、Docker 启动检查和发布。

登录辅助程序及 internal 协议代码来自 [workbuddy2api-panel v2026.12.19.1002](https://github.com/misakano7545/workbuddy2api-panel/tree/v2026.12.19.1002)，保留原 [MIT 许可证](LICENSE)。
