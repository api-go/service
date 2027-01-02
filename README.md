# go/service (核心微服务框架)

## v1.5.71

最低要求 Go 1.25.0。golang.org/x/net v0.58.0, golang.org/x/crypto v0.55.0, golang.org/x/sys v0.47.0, golang.org/x/text v0.41.0.


v1.5.70 · HTTPS 默认尝试 HTTP/3，UDP 不可用时保留 HTTP/2 和 HTTP/1.1。通过 DisableHTTP3 关闭。按需配置 DNS 监听和 DNSResolver。使用 DNS v1.5.0、Discover v1.5.33。

`:443,https` 默认尝试同端口 HTTP/3。UDP 绑定失败时保留 HTTPS，停止通告并在下次重载时重试。设置 service 下的 `DisableHTTP3: true` 可关闭 HTTP/3。独立 h3 仍须成功绑定。HTTPS 继续通过 TCP 协商 HTTP/2 或 HTTP/1.1。h3 使用独立的 UDP 套接字，复用 TLS 证书提供器和路由。相同监听地址、端口与请求公开端口匹配时，HTTPS 自动发送 300 秒的 Alt-Svc。端口映射时由外部入口发布通告。禁止将同一 UDP 地址同时分给 h3 与原始 udp。未启用 0-RTT、CONNECT-UDP 或 QUIC 上的 PROXY 帧。H3 使用请求头大小限制、握手和连接空闲超时，读写期限从处理请求开始计算。当前 QUIC 库没有独立的 ReadHeaderTimeout。

显式代理在启动前调用 `WebServer.SetProxyRequestGate`，保留 TLS 上 HTTP/2 请求的明文 HTTP 目标地址。CONNECT 保留原始目标，普通 HTTPS 继续按反向规则处理。`service.RelayWriter` 记录最终响应状态，不采样代理正文。

托管反向代理支持 `应用名:端口名`。`HostPolicy.CompileProxyMatch` 仅为设置了 `ProxyRule.Match` 的规则预编译条件。命中路径后才计算条件，返回 false 时继续匹配，错误返回 403。保留 `Path`、`To` 和旧的 `ToApp`、`ToPath` 写法。附加条件使用 `ProxyMatch.Conditions`、`Script` 和 `TimeoutMS`，需要通过 `PrepareHostPolicy` 和应用自己的条件编译器生成 `ProxyPredicate`。`ReplaceProxies` 只接收不带 `Match` 的全量规则。

按应用名代理 HTTP 请求时只转发当前请求的 Cookie，不沿用之前的响应 Cookie。多条 Set-Cookie 仍分别返回。

## ClientIP

ClientIP.Mode 可设为 secure。空白名单只用 TCP 对端，配置白名单后仅信任匹配的对端。默认模式继续按 Request-ID 续传。
```yaml
service:
  ClientIP:
    Mode: secure
    TrustedProxies: ["10.20.0.0/24"]
```
可信对端优先使用 X-Real-IP，缺失或为空时回退到 X-Forwarded-For。此配置独立于 PROXY Protocol 和外部 Host、协议的信任策略。

## PROXY Protocol

在 Start 前调用 WebServer.EnableProxyProtocol(client, external) 可为 HTTP 和 TLS 监听启用可选的 PROXY Protocol v1/v2。默认不开启解析。开启后，只有 trusted 或 secure 模式且 TCP 对端命中 ClientIPPolicy.TrustedProxies 才采纳 PROXY 地址。空策略消费协议头并保留原有 Request-ID 和 X-Real-IP 续传，无需白名单。两项入口策略由调用方维护，Service 重载配置时保留。

Discover v1.5.27 在启动时应用调用凭据并尝试预读节点。

[English](README.en.md) | 简体中文

极简、自动化的 Web 与 WebSocket 服务框架，实现极致的依赖注入与路由映射。

## 核心特性
- **极致精简**: 剥离非核心组件（如 Starter, Task, 业务 Result 定义），保持底座纯净。
- **运行时重载**: `WebServer.Reload` 可原子调整 HTTP、HTTPS、HTTP/2、H2C 监听，并让新 TLS 握手立即使用更新后的证书；配置验证或端口绑定失败时保留当前服务。
- **零配置启动**: 默认监听随机端口并启用 `h2c` 协议，自动完成 `discover` 注册，实现真正的 "Zero-Config" 微服务。
- **智能探测**: 自动识别应用名称 (`ReadBuildInfo`) 与局域网 IP，消除环境摩擦。
- **路由反射**: 自动解析函数参数，支持 `*Request`, `*Response`, `*log.Logger` 及自定义结构体自动注入。
- **自动校验**: 集成 `verify` 引擎，通过 Struct Tag 实现入参合法性自动检查。
- **功能闭环**: 内置静态文件服务、基础 WebSocket 注册、URL 重写、反向代理（对接 Discover）。
- **代理协议**: 普通请求保留 HTTP/2 / H2C 协议选择；WebSocket 在鉴权后独立协商 HTTP/1.1 或 RFC 8441 HTTP/2，支持 Cookie、Origin、子协议、双向数据和控制帧，并纳入停机管理。Discover `Open` 返回握手响应，代理可保留上游 Set-Cookie 和拒绝状态/正文。
- **可控压缩**: `AutoMinify` 优先提供同目录 `.min.*` 预构建资源；运行时压缩保留声明式 HTML 结构、属性引号和 JavaScript 声明名称。JavaScript 使用 esbuild 的空白压缩，不启用语法折叠或标识符改名，避免改变嵌套条件分支；压缩器版本边界参与缓存键。 HTML 内联普通脚本及 `type="module"` 共用该压缩器。`/*html*/` 优化仅作用于解析器识别的无 tag、无 JS 插值模板；字符串、注释、正则和其他模板保持 JS 语义。HTML 压缩保留注释、文档标签及默认属性值；压缩结果若引入 JS 插值、打断模板或改变 JS 转义，则保留该模板原文。模板预解析不支持的语法跳过 HTML 优化，仍由 esbuild 压缩 JS；压缩失败或缓存不可写时原样提供源码。
  自动压缩缓存按资源作用域、路径及源内容隔离，站点同路径和挂载替换不会复用其他源码的缓存。
- **统一 ID 体系**: 整合 Redis 集群版 ID 生成器，全局统一生成 `RequestId` 与 `LogTraceID`。
- **可信客户端 IP**: 默认保留内部 Request-ID relay 兼容模式；公网入口使用 `ClientIP.Mode: direct` 或 `trusted`，后者按可信代理 CIDR 从右向左解析转发链。Request ID 不代表来源认证。
- **可靠停机**: 服务停止时会先取消所有请求的 `Context()`，SSE 和其他长连接应监听 `request.Context().Done()`；WebSocket 会收到 `1001 Going Away` 并在统一停止期限内完成关闭握手，超时后框架强制关闭全部残余连接。

## API 指南

### 1. 服务注册 (Modern HostContext API)
```go
import "github.com/api-go/service"

// 推荐：流式注册模式
service.Host("*").POST("/hello", func(in struct{ Name string `verify:"length:2+"` }) string {
    return "Hello " + in.Name
}).Auth(0).Memo("打招呼接口")

// 快捷方法支持 GET, POST, PUT, DELETE, ANY 等
service.Host("api.example.com").GET("/user/{id}", getUserInfo).Auth(1)
```

### 2. 分组注册 (Group)
```go
v1 := service.Host("*").Group("/api/v1")
v1.GET("/profile", getProfile)
v1.POST("/update", updateProfile)
```

### 3. WebSocket 支持 (极简模式)
```go
// 整合进 HostContext 链式调用
service.Host("*").WebSocket("/ws", func(conn *websocket.Conn, logger *log.Logger) {
    defer conn.Close()
    // ...
}).Auth(0).Memo("聊天室")
```

### 4. 会话管理 (Session)
自动会话和设备标识默认关闭。使用下方登录和鉴权示例前，请在 service 配置中设置 `SessionMode: all`。设备标识按需独立开启。会话支持内存和 Redis 存储。

- **获取会话**: 在服务方法中注入 `*service.Session` 参数。
- **自动鉴权**: 如果未设置自定义 `AuthChecker`，框架将自动检查 Session 中的 `_authLevel` 是否满足接口要求。
- **权限校验**: `session.AuthFuncs("func1", "&func2")` 支持 OR 和 AND 逻辑的权限细粒度校验。
- **客户端标识一致性**: 启用 Cookie 时，请求头携带的 Session ID 或 Device ID 为当前客户端标识；当对应 Cookie 缺失或不一致时，框架会同步写入 HttpOnly Cookie，使 Fetch 请求与页面导航使用同一身份。

```go
service.Host("*").POST("/login", func(s *service.Session, in LoginArgs) string {
    // 业务登录逻辑...
    s.SetAuthLevel(1) // 设置鉴权级别
    s.Set("uid", "123")
    s.Save() // 持久化
    return "ok"
})

service.Host("*").GET("/profile", func(s *service.Session) any {
    return s.Get("uid")
}).Auth(1) // 自动要求 Session AuthLevel >= 1
```

### 5. 生命周期管理
```go
func main() {
    // 异步启动
    as := service.AsyncStart()
    // 执行其他初始化...
    as.Wait() // 阻塞并监听信号优雅退出
}
```

### 4. 增强插件
- **静态文件**: `service.Static("/ui", "./static_dir")` 或 `service.Host("example.com").Static("/ui", "./static_dir")`
- **自定义静态源**: `service.Host("example.com").StaticFS("/", source)` 或 `service.ReplaceStaticFS(host, mounts)`，适用于知识库、对象存储和虚拟文件系统。需要虚拟主机隔离时使用 `service.ReplaceStaticFSExclusive(host, mounts)`；选中该 Host 后，文件未命中不会继续进入后续 Host 的自定义静态源。
- **未命中处理**: `service.SetFallback(handler)` 在静态文件和已注册路由都未命中后执行。
- **URL 重写**: `service.Rewrite("/old", "/new")`
- **反向代理**: `service.Proxy(0, "/api", "other_app", "/api")`
- **文档生成**: `service.MakeDocument()` 返回全量接口描述
- **依赖注入**: `service.GetInjectT[T]()` 快速获取已注入的对象或组件

低代码需要转发二进制或 SSE 流时，使用 `response.WriteBytes(chunk)` 原样写入动态运行时提供的字节数组，并在每个需要立即发送的分块后调用 `response.Flush()`；文本输出使用 `response.WriteString(text)`。`Write`、`WriteBytes` 和 `WriteString` 会根据 `Content-Type` 自动缓冲 AutoReversion 或开发注入需要处理的 HTML/CSS，其他内容仍直接输出。首次调用 `Flush()` 会原样发送尚未处理的缓冲，并让当前响应后续写入保持实时流式行为。

自定义静态源必须返回可 `Seek` 的 `http.File`。生产模式下静态内容直接流式输出并绕过 output filter；`EnableWebDev` 仅会为 HTML 显式缓冲内容，用于注入开发热刷新脚本。

启用 `AutoMinify` 时，静态 HTML、CSS、JavaScript 和模块资源会生成压缩缓存；动态响应不会压缩，避免每次请求重复消耗 CPU。JavaScript 中需要压缩的嵌入式 HTML 模板使用 `/*html*/` 标记，例如 `Util.makeDom(/*html*/\`<div>...</div>\`)`；未标记的 JavaScript 模板字符串保持原样。

启用 `AutoReversion` 时，框架会维护静态资源的双向依赖关系，并每 5 秒扫描一次已发现资源。依赖资源更新后，其修改时间会逐层传播为引用方的逻辑修改时间；静态应答的 `Last-Modified`、304 判断和资源版本号均使用该逻辑时间。正常请求只查询内存中的逻辑时间，不会临时遍历依赖树。

HTML 可以使用 `<script srcs="/ui/frameworks/*.js,/ui/components/**/*.js"></script>` 和 `<link rel="stylesheet" hrefs="/ui/*.css">` 声明本地资源模式。AutoReversion 按模式书写顺序展开，单个模式内按路径稳定排序，自动去重，再为每个实际资源独立追加版本号。静态目录与 `http.FileSystem` 挂载会自动提供模式枚举；动态 HTML 可通过 `SetAssetPatternResolver` 提供枚举器。

## 配置指南 (ServiceConfig)

详细配置项可查阅 `config.go` 中的 `ServiceConfig` 结构。通过 `config.Load` 支持从 `env.yml` 或环境变量加载。

### 1. 基础服务配置
```yaml
service:
  App: "user-service"         # 应用名称 (缺省自动探测)
  Listen: ":8080,http|:8443,https" # 多监听用 | 隔开，协议支持 http/https/h2/h2c
  Register: "127.0.0.1:6379"  # 发现中心地址 (Redis URL 或配置名)
  Weight: 100                 # 服务发现权重
  ReadTimeout: 30000          # 读取请求超时 (ms)
  WriteTimeout: 30000         # 写入响应超时 (ms)
  MaxHeaderBytes: 1048576     # 最大头部字节数 (1MB)
  StopTimeout: 5000           # 优雅停机等待时间 (ms)
```

`Listen` 为空时，显式配置 `App` 和 `Register` 的服务使用随机端口 H2C；其他应用优先监听 `80,http|443,https`，端口不可用时整组降级到 `8080,http|8443,https`。HTTPS 未配置证书时会在 `data/ssl/_auto` 生成并复用 99 年有效的自签名证书。

证书支持加密或明文的内联内容与文件。加载时会先尝试 URLBase64 + AES-GCM 解密，失败后按原始 PEM 解析：

```yaml
service:
  SSL:
    "example.com":
      CertFile: "data/ssl/example.com/cert.pem"
      KeyFile: "data/ssl/example.com/key.pem"
    "*.internal.example.com":
      Cert: "<encrypted-or-plain-pem>"
      Key: "<encrypted-or-plain-pem>"
```

应用可按 Host 动态控制 HTTP 到 HTTPS 的 308 重定向，目标端口自动取当前实际 HTTPS listener（包括默认降级后的 8443）：

```go
service.ReplaceForceHTTPS("example.com", true)
```

### 2. 下游调用配置 (Calls)
```yaml
service:
  Calls:
    order-service:            # 目标应用名
      Timeout: 5000           # 调用超时时间 (ms)
      Http2: true             # 强制启用 H2C
      Token: "secure-token"   # 访问凭证，支持明文或 URL Base64 密文
```

Token 可填写明文，或填写由配置 AES 加密后做 URL Base64 编码的密文。启动时尝试解密，失败则沿用原值。请在启动前注入与加密端一致的密钥和 IV，并与配置文件分开保存。修改下游 Token 后需重启服务。

`service.AccessTokens` 的键也支持同样的明文或密文格式。启动和热加载时解密键，并保留对应的鉴权级别。多个键解密为同一个 Token 时，配置加载会报错。

### 3. 声明式路由与代理 (Nginx 模式)
除了代码注册，也支持在配置文件中直接声明：
```yaml
service:
  # 代理规则 (Proxy)
  Proxies:
    "aa.com":                 # 指定 Host (支持 aa.com, :8080, *, "")
      - Path: "/api/*"        # 必须以 /* 结尾启用前缀匹配
        ToApp: "backend-app"  # 转发至服务发现的应用名
        ToPath: "/v1/*"       # 后缀映射
      - Path: "/direct"       # 精确匹配
        ToApp: "http://1.1.1.1:80" # 直接转发至 URL
        ToPath: "/hello"
  
  # 重写规则 (Rewrite)
  Rewrites:
    "*":                      # 全局规则
      - Path: "^/old/(.*)$"   # 带捕获组的正则匹配
        ToPath: "/new/$1"     # 变量替换

  # 静态目录 (Static)
  Statics:
    "www.example.com":
      "/ui": "./dist"         # 将 /ui 路径映射至本地 ./dist 目录
```

## 基础设施对齐
- **类型转换**: `github.com/api-go/cast`
- **日志系统**: `github.com/api-go/log`
- **服务发现**: `github.com/api-go/discover`（`service v1.5.22` 对齐 `discover v1.5.8`）
- **分布式 ID**: `github.com/api-go/id`
- **文件操作**: `github.com/api-go/file`

## Gateway ingress APIs (v1.5.46)

- `WebServer.Handler() http.Handler`: 使用同一流水线，不启动 listener，适用于测试或嵌入。
- `WebServer.SetClientIPPolicy(ClientIPPolicy) error`: 原子替换 IP 信任策略；Mode 为 legacy/direct/trusted/secure，Header 默认留空；已有配置可指定 X-Forwarded-For、X-Real-IP 或 X-Client-IP。trusted 必须提供 TrustedProxies；非法 hop 终止信任。
- `WebServer.SetRequestGate(RequestGate)`: 请求 Body 未读取时执行，早于 HTTPS 重定向、Rewrite、Proxy、Static。返回 true 表示响应已处理。
- `RelayClientIP(request)`: 外部入口在解析真实 IP 后清理并覆盖代理 IP 头，供内部 relay 使用；不提供上游身份认证。
- `PrepareHostPolicy(HostPolicy)`: 校验并编译代理、重写、静态目录、HTTPS 跳转及 native Gate；返回不可变 PreparedHostPolicy。
- `WebServer.ReplaceHostPolicies(map[string]*PreparedHostPolicy)`: 整体原子替换 managed registry。每次请求固定一个快照；managed Host 不回落到本地规则。移除 managed Host 后恢复本地配置。支持精确、端口、通配域名和全局匹配。
- `WebServer.SetCertificateProvider(CertificateProvider)`: 接入外部证书生命周期；返回 nil,nil 时继续 managed/local 证书，错误终止 TLS 握手。
- Proxy 的非零 AuthLevel 在未配置自定义 AuthChecker 时使用 Session 权限检查，与普通接口保持一致。

```yaml
service:
  ClientIP:
    Mode: trusted
    TrustedProxies: ["10.0.0.0/24", "2001:db8:1::/64"]
```

只信任明确配置的上级代理；上级必须正确覆盖/追加所选 Header。默认 legacy 仅适用于由网络边界保护的内部服务。TLS 证书更新作用于新握手，请求策略更新作用于新请求。

### 静态根目录边界（v1.5.42）

Static(path, rootPath)的URL后缀在连接rootPath前按根路径归一化，原始及编码的..不能越出注册目录。公开文件与服务端模板应分别放在www／tpl；应用可直接Static("/", "www")。

## v1.5.46 依赖基线

本版本对齐 Log v1.5.17 与发布时模块索引中的上游已发布依赖；公开 API 保持兼容。

Handler 在可信 IP 解析后补齐标准请求头，调用来源为 `X-From-App`/`X-From-Node`。应用通过普通路由显式提供健康检查，可使用 `discover.IsRegistered()` 检查注册就绪。

代理保留上游状态码、Location、多条 Set-Cookie 和公开 Host；不会自动跟随上游跳转。

## WebSocket 代理配置

`WebServer.SetProxyHTTPClient(*http.Client)`（http 指 go/http）设置直连普通 HTTP 客户端；WebSocket 的默认 Dialer 继承其私有 CA、mTLS、自定义 TCP 拨号和代理配置。`WebServer.SetProxyWebSocketDialer(*websocket.Dialer)` 独立覆盖 WebSocket，nil 恢复默认；两者均应在开始服务前配置。代理不使用共享 CookieJar，只转发当前入口请求的 Cookie。

`ServiceConfig.WebSocketProxy` 对应配置示例：

```yaml
WebSocketProxy:
  HandshakeTimeout: 30000
  WriteTimeout: 30000
  IdleTimeout: 0
  MaxMessageSize: 0
  Compression: false
```

时间单位为毫秒。握手默认使用 RedirectTimeout（未设置时 30 秒）；写入 0 表示 30 秒，负值取消限制；空闲 0 表示允许长期静默，正值对两侧分别检查，数据及 Ping/Pong 续期；消息大小 0 不限制，正值同时约束两侧。代理转发心跳，不主动生成周期 Ping；启用空闲限制时应用应定期发送心跳。压缩默认关闭，两段连接独立协商。转发保留消息语义，不保证原始帧分片结构。

Discover 使用新 Open 接口保留握手结果。拒绝正文最多保留 1024 字节并归一化长度；连接日志记录握手状态、节点、时长、双向消息/字节、关闭码及结束原因。依赖已发布 HTTP v1.5.14 与 Discover v1.5.17。

## HTTP/2 WebSocket（v1.5.48）

原生 WebSocket 路由和代理入口支持 RFC 8441；Go/x/net 的服务端声明仍需启动环境 `GODEBUG=http2xconnect=1`。上游默认自动选择：WSS 优先 H2，ALPN/SETTINGS 不支持时兼容 H1；普通 WS 直接 H1，显式注入 NewClientH2C 可使用 H2C。认证拒绝、证书错误、超时等不触发协议降级。不再增加 WebSocketProxy.HTTP2 配置。默认代理客户端共享连接池与有界能力缓存，Cookie Jar 关闭；Stop 清理其空闲池。显式 SetProxyWebSocketDialer 保持 H1 网络策略。

本版本依赖已发布 HTTP v1.5.14，使用 GOWORK=off 独立验证。TLS 对照方法与原始数据见 http/testdata/websocket/20261022-tls-compare.md。

## External addressing / 外部地址（v1.5.50）

`ServiceConfig.ExternalAddress` and `WebServer.SetExternalAddressPolicy(http.ExternalAddressPolicy)` configure explicit direct-peer trust independently of ClientIPPolicy. Default behavior (v1.5.50) preserves the existing Request-ID internal relay convention: first ingress without an ID uses actual TLS/Host, subsequent controlled hops with an incoming ID retain external metadata. No per-hop configuration is needed.

Ingress pins HTTP external addressing before health, gates, redirects, proxy and business handling. Invalid trusted metadata returns 400. `Request.ExternalAddress()` exposes the result; `MakeUrl` uses its Origin and actual TLS for direct requests (returns empty on invalid addressing). HTTPS redirects use the same external scheme, avoiding loops after TLS termination.

Fixed URL, discovery and WebSocket transparent proxies overwrite both supported address-header pairs from the snapshot and retain Origin unchanged. RPC callers carry browser context separately from the internal destination and credentials. Never use X-Host/X-Scheme raw values for security decisions. Optional Mode direct always uses the connection; Mode trusted enforces explicitly configured direct-peer addresses. Forwarded lists are unsupported; each proxy writes a single complete pair.

## 默认可用 / Default internal relay (v1.5.50)

Service prepares external addressing before generating a missing Request-ID. This preserves outer HTTPS and MakeUrl across fixed/discovery/H2C/WebSocket proxy hops without extra configuration. It does not change RPC destinations or credentials. Optional `ExternalAddress.Mode` supports legacy (default), direct or trusted; proxy addresses without Mode select trusted. Public Gateway boundaries explicitly use direct by default. Released dependencies: HTTP v1.5.16 and Discover v1.5.19; no local replace.

## AES-GCM 配置密文兼容

正式依赖选用 crypto v1.5.9，共享 `Symmetric.Decrypt/DecryptBytes` 先认证 `[12 字节 IV][密文][16 字节 tag]`，再使用配置 IV 兼容旧格式；现有 API 不变。新数据推荐 `EncryptBytesAutoIV`，先升级接收端再启用新写入。此能力针对 AES-GCM，不改变 CBC/SM4 格式。

## Discover 异步恢复（本地未发布）

配置 Register 后，Service 启动 Discover 后台恢复任务并继续启动 HTTP，不等待 Redis。日志 `discover recovery started` 只表示任务已启动；实际注册成功由 Discover 记录。Stop 始终清理本次启动的恢复任务。存活探针需要独立于注册就绪状态。

开发验证显式替换 Discover => ../discover、Redis => ../redis，GOWORK=off；尚未发布或部署。

### 代理精简日志

ServiceConfig.CompactProxyLog 默认 false；Gateway 应用启用后，命中的代理只生成 ProxyLog，静态文件、业务路由、未命中/入口拒绝仍使用 RequestLog。正常 ProxyLog 无头部/正文，字段为 App、Target、Node、Method、Host、Path（无 query）、Proto、ClientIp、Status、UsedTime（秒）、RequestBytes、ResponseBytes、Phase、Error。失败追加遵循现有配置的脱敏头和至多 4096 字节的上游响应摘要，不捕获请求正文。200 后传输异常通过 Phase=stream 和 Error 表达。WebSocket 保留 open 记录及 closed 摘要，均使用同一 TraceID。ProxyLog 支持 Reset；模型名 proxy。

### 实时压缩日志（v1.5.54）

正式依赖已按顺序发布，go.mod 不保留本地开发 replace。文件日志默认采用 `.gz` + 同文件级 `.dict`，两份文件须一起管理；通过 logv 或内置 log/logv 读取，NoCompress=true 可保留明文。


## 可执行文件内置日志命令（v1.5.54）

GitHub：<https://github.com/api-go/service>；模块路径：`github.com/api-go/service`。升级使用 `go get github.com/api-go/service@v1.5.54`，并执行 `go mod tidy`。同一依赖图中的框架 import 必须统一到 `github.com/api-go/*`，不能混用旧 `apigo.cc/go/*` 路径，否则会产生两套配置、日志和生命周期单例。正式构建使用 `GOWORK=off`，移除临时本地 replace。

通过 `service.Start()` 或 `starter.Start()` 进入生命周期，即自动获得 `log` 和 `logv` 子命令；应用不需要再次注册命令，也不需要依赖独立 logv 二进制。只调用 `service.AsyncStart()` 不经过命令分流；需要命令能力的程序应使用上述启动入口。应用自定义 `starter.AddCommand` 可以覆盖同名命令。

```go
package main

import (
    "github.com/api-go/log"
    "github.com/api-go/service"
)

func main() {
    log.SetDefaultConfig(log.Config{
        File: "logs/server.log",
        SplitTag: "2006-01-02",
    })
    service.Host("*").GET("/health", func() string { return "ok" })
    service.Start()
}
```

设置配置并注册路由后，先进入上述启动入口；不要在它之前连接业务数据库、启动后台任务或执行不可逆初始化，否则读取日志也会触发这些业务动作。复杂初始化应放到已注册服务的 Start 生命周期中。

也可以通过 `env.yaml` 配置；文件和环境配置会覆盖 `SetDefaultConfig` 的应用默认值：

```yaml
log:
  file: logs/server.log
  splitTag: '2006-01-02'
  level: info
```

- 默认实时压缩；例如 `server.log.2026-11-12.gz` 与 `server.log.2026-11-12.dict` 是一对，必须一起备份、传输和删除。每个分割文件独立字典，普通 gzip/zcat 不能恢复记录，必须用本工具。原有明文日志仍可读取；确需明文输出时设置 `log.noCompress: true`。
- `./server log` 默认读取当前配置/当天日志，等价于 `-tail 100 -f`，自动跟随日期分割。指定文件而不指定范围时读取全文；显式 `-tail N` 不自动跟随，按需加 `-f`。`-head`、`-tail`、`-cat` 三种范围互斥。
- `-json` 输出对象形式 JSONL，适合 jq/采集；`-raw` 输出还原的数组形式 JSONL。默认输出可读格式。文件参数自动寻找配套字典；压缩 stdin 需显式指定 `-dict`。普通文本 stdin 可以直接交给 `logv`。

```sh
./server log
./server log -tail 200 -f
./server log -tail 100 logs/server.log.2026-11-12.gz | grep 'trace-id'
./server log -cat logs/server.log.2026-11-12.gz | grep 'error'
./server log -head 20 logs/server.log.2026-11-12.gz
./server log -cat -json logs/server.log.2026-11-12.gz | jq .
./server logv -json logs/server.log.2026-11-12.gz
cat logs/server.log.2026-11-12.gz | ./server logv -dict logs/server.log.2026-11-12.dict
```

范围选择由 `server log -tail/-head/-cat` 在解码前完成；grep、awk 等处理解码后的文本，不要直接对 `.gz` 执行 tail/head。块压缩支持跳过旧块，tail 不必解压全部历史；全文 grep 仍需解码全文。文件写入使用缓冲，优雅关闭会刷新，不承诺每条立即落盘或掉电零丢失。

链路日志规范：入口 RequestID 是后续调用链的 TraceID；业务日志使用注入的 `*log.Logger`（或当前请求的 Logger），不要另造 TraceID。业务服务保留完整 RequestLog，出站 Discover 保留 CallLog。Gateway 的纯代理路由启用 CompactProxyLog，正常只记录必要目标、状态、耗时和字节数，失败增加有界脱敏诊断；静态文件独立 RequestLog。普通业务服务保持 `CompactProxyLog=false` 默认值，不应全局关闭 discover/request 日志。不要把密码、Token 或业务敏感正文写入日志；代理概要路径不含 query，诊断仍应按应用配置脱敏。


### Release v1.5.54 — 2026-11-12

Released GitHub dependencies; no local development replacements. Full tests and benchmarks validated with GOWORK=off.


Default human-readable log/logv output preserves ANSI colors; JSON/raw output remains structured. Existing archives retain field indices while matching fields use current presentation metadata.


## v1.5.55 — 2026-11-13

Human-readable output is always colored; -json emits ANSI-free JSONL for collection (-raw remains unformatted JSONL). `./server log -tail -f -json` means the latest 100 records followed by new records; use -tail 0 is unsupported. Compression applies only to configured file output, not console or other writers.

v1.5.56: dependency alignment with safe v1.5.6 / crypto v1.5.11. Development uses explicit local replacements; remove before release. Public API unchanged.

Release v1.5.56: verified with published dependencies and GOWORK=off; all temporary replacements have been removed. Earlier development-validation notes describe historical local checks.


### Service credentials

AccessTokenRoot stores an encrypted random service root. AccessTokenCallers maps permitted caller application names to authorization levels. Credentials are derived from the root, caller name, and target service name. RequireAccessToken on route options enables automatic checking when no custom AuthChecker is registered. Custom checkers can call WebServer.ValidateAccessToken explicitly. Configuration values are plain URL-base64 ciphertext without a semantic prefix.

### 后台日志采集

设置 `LOG_COLLECTOR_URL` 和 `LOG_COLLECTOR_TOKEN` 后，WebServer 启动后台发送器，将本地 gzip 日志归档和字典增量发给收集器。默认使用应用名，允许用 `LOG_COLLECTOR_APP` 覆盖。收集器暂时不可用时继续写本地归档，恢复后从已确认的归档位置续传。该功能要求启用压缩文件日志。

### 代理监听服务

```yaml
service:
  Proxies:
    "*":
      "/public/*": "https://upstream.example.com/*"
      "/internal/*": "orders/*"
      "/trusted/*":
        To: "https://trusted.example.com/*"
        DiscoverHeaders: true
```

SessionMode 和 DeviceMode 分别控制本机的会话和设备标识，支持 SetClientKeys 自定义名称。省略时均为 off。需要恢复原默认行为的应用须将两项显式设为 all。SetClientKeys 仅修改字段名称。

| 模式 | 读取 | 自动响应 |
| --- | --- | --- |
| off | 不处理 | 不签发 |
| headerOnly | 请求头 | 无请求头标识时返回响应头 |
| cookieOnly | Cookie | 缺少标识时签发 Cookie |
| all | 请求头优先，其次 Cookie | 补齐响应头，按需同步 Cookie |

旧配置 SessionWithoutCookie 或 DeviceWithoutCookie 为 true 时，升级前将对应模式改为 headerOnly。默认鉴权仅在权限级别大于零时读取会话，业务使用注入的 Session 时按需加载。显式调用 NewSession 立即加载。默认使用进程内存，SessionRedis 可指定 Redis。关闭会话时默认会话鉴权拒绝访问，注入对象无法保存。

App-Name 和 App-Version 按需映射。服务名通过 Discover 传递治理信息。HTTP 和 WebSocket 的 URL 代理默认过滤内部治理头，包括内网地址。仅对可信目标设置 ProxyRule.DiscoverHeaders 为 true。保留请求 ID、标准代理头和业务头。身份模式不删除业务 Cookie、下游 Set-Cookie 或下游身份响应头。直接 URL 代理保留已知请求长度，未知长度正文按流转发。

### 调用关系热更新

在已启动 Discover 的实例上，ws.UpdateCalls(next) 校验并替换该实例管理的出站配置；省略的原目标将被撤销。ws.UpdateAccessTokenCallers(next) 依据当前应用名和已配置的服务根凭证重建入站授权表，保留独立的静态 AccessTokens。参数均为完整快照。配置无效时保留旧权限。新授权先更新接收方，撤销也先在接收方生效。两端更新相互独立，运行期更新需要控制面另行持久化；已经建立的长连接不自动断开。进程内使用一个 Discover 注册身份。

Gateway 本机进程模式可通过 GATEWAY_CALLS_SOCKET=1 开启私有工作目录中的 Unix 套接字。仅在 Discover 启动时监听，限同一受信任系统账号。PushLocalCalls 下发完整托管调用集，空映射显式撤销，拒绝明文和根密钥。托管目标由 Gateway 独占，其他目标保留。不要在互不信任的进程间共用系统账号。

ListenTCP(addr) 默认直接监听。macOS 启用 cgo 时可用 SERVICE_LAUNCHD 指定逗号分隔的 地址=名称 映射，指定套接字获取失败时启动报错。EncodeManagedCalls(app, tokens) 序列化调用凭证快照，传入已加密的调用凭证，调用方负责保护传输通道。PushLocalCalls(ctx, socket, app, tokens) 通过私有 Unix 套接字发送快照。

## v1.5.67

更新日志组件至 v1.5.26，按文件保序并共享写入队列。

## v1.5.68

升级 log 至 v1.5.27，显式依赖独立的 log/collector v1.5.27，移除 shell 间接依赖。现有日志采集配置保持有效。

## 原始 TCP / UDP 监听（v1.5.69）

`service.Listen` 支持 `:80|:1080,tcp|:1080,udp`。每项仅指定本机地址和协议。省略协议时使用 HTTP。IPv6 地址用方括号。启动前通过 `WebServer.SetTransportHandler` 注册实现 `ServeTCP(context.Context, net.Listener)` 和 `ServeUDP(context.Context, net.PacketConn)` 的处理器。未注册时原始监听启动失败，未知协议报错。处理器负责接收循环，监听移除时 Service 取消上下文并关闭套接字。

`TransportBindings()` 返回原始监听的实际绑定地址快照。混合配置以首个 Web 监听作为主地址。纯四层实例可订阅 Discover，不会将 TCP 或 UDP 端口注册为 HTTP 主地址。Web 中间件、TLS 终止和 HTTP ACL 不作用于原始监听。

### 可选的 TCP 混合端口

同一端口上的协议都由客户端首先发数据、首字节可区分且有相同的网络访问边界时，可共用一个监听和 Discover 默认地址。用已有的 HTTP 或 h2c 监听地址在启动前注册二进制处理器。

```go
ws.Config.Listen = ":8080,http"
ws.SetTCPMux(":8080", service.TCPMux{
    Handlers: map[byte]func(context.Context, net.Conn){0x05: serveBinary},
})
```

处理器收到完整字节流，返回时连接关闭。未匹配的连接照常进入 HTTP。二进制处理器需要自行完成协议验证与授权，不经过 HTTP 中间件。服务可用 `TCPMux.Wrap(ctx, listener)` 适配已有的监听器。如只接收已登记的协议，直接使用 `TCPMux.Serve(ctx, listener)`。它在未匹配或关闭识别时断开连接，退出前等待处理器结束。默认首字节超时 8 秒，最多 128 个等候连接和 512 个二进制会话。取消上下文或关闭监听会关闭待识别和已分流的二进制连接，已交给 HTTP 的连接由 HTTP 服务负责。

没有注册时不探测。允许动态配置的服务可以通过并发安全的 `Enabled` 回调跳过探测。此功能不会在 HTTPS 或 HTTP/2 TLS 监听上开启明文协议。UDP 使用独立的 `udp` 监听。不同访问权限、服务端先发数据或无法按首字节区分的协议，建议用独立监听和 Discover 命名端口。

### DNS

`SetDNSHandler` 配合 `:53,dns` 在同一端口监听 TCP 与 UDP。默认不监听 DNS，独立于四层代理。程序可用 DNSResolver 创建独立解析器，或在进程启动前设置 SERVICE_DNS 为数字 IP:端口，仅影响当前进程的 Go 默认解析器。系统 hosts 和自行实现解析的客户端不受保证。
