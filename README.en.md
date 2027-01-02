[English](README.en.md) | [简体中文](README.md)

## v1.5.71

Requires Go 1.25.0 or newer. golang.org/x/net v0.58.0, golang.org/x/crypto v0.55.0, golang.org/x/sys v0.47.0, golang.org/x/text v0.41.0.


v1.5.70 · HTTPS attempts HTTP/3 by default and keeps TCP available. DisableHTTP3 opts out. DNS listeners and DNSResolver are optional. Uses DNS v1.5.0 and Discover v1.5.33.

`:443,https` attempts HTTP/3 automatically. If UDP binding fails, HTTPS continues without Alt-Svc and retries on reload. Set `DisableHTTP3: true` under service to disable HTTP/3. Standalone h3 requires a successful bind. Both use the same certificate provider and routes. HTTPS advertises h3 for 300 seconds only when both listeners share a bind address and the request uses the same public port. Advertise translated ports at the edge. Raw UDP cannot share the h3 binding. Early data, CONNECT-UDP and PROXY framing over QUIC are disabled. H3 enforces header size, handshake and idle limits. Read and write deadlines begin at handler entry. The QUIC library lacks a separate ReadHeaderTimeout.

Explicit proxies can call `WebServer.SetProxyRequestGate` before startup to retain HTTP destinations over TLS HTTP/2. CONNECT preserves its authority and ordinary HTTPS requests keep their origin paths. `service.RelayWriter` records the final status without sampling proxy bodies.

Managed reverse proxies accept `app:port`. `HostPolicy.CompileProxyMatch` compiles optional `ProxyRule.Match` predicates once. A predicate runs after path matching. False tries the next rule and an error returns 403. Keep using `Path` and `To` or the legacy `ToApp` and `ToPath` fields. For `ProxyMatch.Conditions`, `Script` or `TimeoutMS`, use `PrepareHostPolicy` with a compiler that returns a `ProxyPredicate`. `ReplaceProxies` accepts only a complete rule set with no `Match`.

HTTP proxies targeting a service name forward only the current request’s cookies and preserve separate Set-Cookie response headers.

## ClientIP

ClientIP.Mode accepts secure. An empty allowlist uses the socket peer. Only listed peers may supply client IP headers. The default retains Request-ID relay.
```yaml
service:
  ClientIP:
    Mode: secure
    TrustedProxies: ["10.20.0.0/24"]
```
Trusted peers use X-Real-IP first, falling back to X-Forwarded-For when absent or empty. Explicit Header overrides are preserved. This setting is independent of PROXY Protocol and external host and scheme policies.

## PROXY Protocol

Call WebServer.EnableProxyProtocol(client, external) before Start to accept optional PROXY Protocol v1/v2 on HTTP and TLS listeners. Parsing is off by default. Only matching peers in trusted or secure mode can supply a PROXY address. Empty policies consume the preamble and retain internal X-Real-IP relay with Request-ID, without an allowlist. The caller controls both ingress policies across service reloads.

Discover v1.5.27 applies caller credentials and attempts an initial node snapshot at startup.

# go/service

HTTP and WebSocket service framework with routing, dependency injection,
validation, static resources, reverse proxies and Discover integration.

## Conservative static minification

`ServiceConfig.AutoMinify` is independent of `AutoReversion` and defaults to
false. It applies to static resources, not arbitrary dynamic responses. A sibling
`.min.*` asset takes precedence over runtime minification.

JavaScript uses esbuild whitespace minification with syntax and identifier
minification disabled. Public declarations, property names and module boundaries
are retained. License comments stay inline. This is a resource compressor, not a
bundler or a browser compatibility compiler.

Embedded HTML in JS is opt-in: `Util.makeDom(/*html*/\`<div>...</div>\`)`.
Only parser-identified, untagged templates without JavaScript interpolation are
eligible. Escaped framework expressions such as `\${this.state.value}` remain
supported. Strings, comments, regular expressions and other templates are not
processed as HTML. Unsupported template pre-parsing syntax skips only the HTML
optimization; JavaScript compression still runs.

HTML retains explicit end tags, attribute quotes, default attribute values,
document tags and comments. Its whitespace normalization must not be used when
an application requires the exact original HTML string. Embedded HTML output is
checked before reinsertion into JavaScript: if HTML entity normalization creates
interpolation, breaks the template boundary or changes escape sequences, that
template is preserved verbatim while the surrounding JavaScript is compressed.
Ordinary HTML inline scripts and `type="module"` use the same JS compressor.

Cache keys include policy version, resource scope, path and source bytes. Host
changes, replaced mounts and compressor upgrades cannot reuse stale transformed
bytes. Transform or cache write errors preserve the original source. An invalid
source remains invalid; minification does not repair application code.

Other registered text formats use the HTML, CSS, JSON, SVG and XML minifiers.
HTTP content encoding such as gzip is separate from source minification.

## Main APIs

- `NewWebServer`, `WebServer.Handler`, `Start`, `AsyncStart`, `Stop`, `Wait`:
  create, serve and manage a service.
- `Host`, `Register`, `Restful`, `Group`, `RegisterWebsocket`: define routes;
  handler parameters support request, response, logger and input injection.
- `Static`, `StaticByHost`, `HostContext.StaticFS`, `ReplaceStatics`,
  `ReplaceStaticFS`, `ReplaceStaticFSExclusive`: configure physical and virtual
  static sources. Custom files must support seeking. Exclusive host mounts do
  not fall through to other custom sources.
- `SetFallback`, `Rewrite`, `Proxy`: fallback, URL rewriting and upstream
  routing. Proxies preserve upstream status, Location, cookies and public Host.
- `Session`, `VerifyStruct`, `GetInjectT`: session authorization, input
  validation and dependency injection.
- `EnableAssetReversion`, `SetAssetPatternResolver`: dependency-aware resource
  versions and wildcard HTML asset references.
- `SetRequestGate`, `SetClientIPPolicy`, `RelayClientIP`, `PrepareHostPolicy`,
  `ReplaceHostPolicies`, `SetCertificateProvider`: trusted ingress and managed
  immutable host configuration.
- `WebServer.Reload`: atomically reload listeners and certificates; invalid
  configuration or a bind failure preserves the previous service.
- `WebServer.SetProxyHTTPClient`, `SetProxyWebSocketDialer`,
  `ServiceConfig.WebSocketProxy`: HTTP and WebSocket proxy transports, limits
  and lifecycle configuration.

Use `go doc -all github.com/api-go/service` for exact signatures and the
[Chinese reference](README.md) for configuration and lifecycle examples.

## Validation

Run against released dependencies:

```sh
GOWORK=off go test -v ./...
GOWORK=off go test -race ./...
GOWORK=off go test -bench=. ./...
GOWORK=off go vet ./...
```

[TEST.md](TEST.md) records HTTP execution semantics, embedded template boundaries,
cache lifecycle, existing HTML bindings and prebuilt asset coverage.

## HTTP/2 WebSocket (v1.5.48)

Ingress supports RFC 8441 when the process starts with GODEBUG=http2xconnect=1 (required by Go/x/net). Upstream automatically prefers H2 for WSS, falling back only when ALPN/SETTINGS lack support. Plain WS stays on H1 unless H2C is explicitly configured. No WebSocketProxy.HTTP2 switch is required. HTTP rejections, certificate failures and timeouts do not trigger fallback. Independent Gorilla proxy dialers preserve their H1 network policy. Default proxy clients share H2 pools and bounded capability caches, without a shared cookie jar; Stop cleans idle default pools.

Depends on published HTTP v1.5.14; standalone checks run with GOWORK=off. TLS measurements and raw results: http/testdata/websocket/20261022-tls-compare.md.

## External addressing / 外部地址（v1.5.50）

`ServiceConfig.ExternalAddress` and `WebServer.SetExternalAddressPolicy(http.ExternalAddressPolicy)` configure explicit direct-peer trust independently of ClientIPPolicy. Default behavior (v1.5.50) preserves the existing Request-ID internal relay convention: first ingress without an ID uses actual TLS/Host, subsequent controlled hops with an incoming ID retain external metadata. No per-hop configuration is needed.

Ingress pins HTTP external addressing before health, gates, redirects, proxy and business handling. Invalid trusted metadata returns 400. `Request.ExternalAddress()` exposes the result; `MakeUrl` uses its Origin and actual TLS for direct requests (returns empty on invalid addressing). HTTPS redirects use the same external scheme, avoiding loops after TLS termination.

Fixed URL, discovery and WebSocket transparent proxies overwrite both supported address-header pairs from the snapshot and retain Origin unchanged. RPC callers carry browser context separately from the internal destination and credentials. Never use X-Host/X-Scheme raw values for security decisions. Optional Mode direct always uses the connection; Mode trusted enforces explicitly configured direct-peer addresses. Forwarded lists are unsupported; each proxy writes a single complete pair.

## 默认可用 / Default internal relay (v1.5.50)

Service prepares external addressing before generating a missing Request-ID. This preserves outer HTTPS and MakeUrl across fixed/discovery/H2C/WebSocket proxy hops without extra configuration. It does not change RPC destinations or credentials. Optional `ExternalAddress.Mode` supports legacy (default), direct or trusted; proxy addresses without Mode select trusted. Public Gateway boundaries explicitly use direct by default. Released dependencies: HTTP v1.5.16 and Discover v1.5.19; no local replace.

## AES-GCM configuration compatibility

Released dependencies select crypto v1.5.9. Shared Symmetric.Decrypt/DecryptBytes authenticate `12-byte IV || ciphertext || 16-byte tag` first, then try the configured legacy IV. Existing APIs remain unchanged. Prefer EncryptBytesAutoIV for new data and upgrade readers before enabling writers. CBC/SM4 formats are unchanged.

## Discover asynchronous recovery (unreleased)

Applications register their own health routes and can use `discover.IsRegistered()` to report registration readiness.

Register enables background Discover recovery without waiting for Redis before HTTP startup. `discover recovery started` means worker ownership, not successful registration. Service Stop joins its recovery workers. Use a separate liveness probe to keep the process running during registry outages.

Development validation uses GOWORK=off and explicit ../discover and ../redis replacements. No release or deployment.

### Compact proxy logs

ServiceConfig.CompactProxyLog defaults to false. When enabled, matched proxies emit ProxyLog instead of duplicate RequestLog; static files, business routes and unmatched/rejected ingress keep RequestLog. Successful summaries omit headers/bodies and retain trace, target/node, method/host/path/protocol/client IP, status, elapsed seconds, request/response byte counts and phase/error. Failures add configured redacted headers and at most 4096 upstream response bytes; request bodies are never captured. Stream failures after status 200 remain failures. WebSockets emit open and closed summaries under the same trace.

### Realtime log integration (unreleased, 2026-11-12)

Released in v1.5.54 with published dependencies and no development replacements. File logs use paired .gz/.dict files; read through logv or embedded commands. Keep both files together; NoCompress retains plaintext.


## Built-in executable log commands (v1.5.54)

Repository: https://github.com/api-go/service. Upgrade with `go get github.com/api-go/service@v1.5.54` and `go mod tidy`. Migrate every framework import to `github.com/api-go/*`; mixing legacy module paths creates separate configuration/log/lifecycle singletons. Release builds use GOWORK=off without development replacements.

Enter through `service.Start()` or `starter.Start()` to obtain built-in `log` and `logv`; AsyncStart alone does not dispatch commands. Configure logging before that entry point and put business dependency initialization in registered lifecycle Start hooks, so reading logs does not initialize business services.

```go
log.SetDefaultConfig(log.Config{File: "logs/server.log", SplitTag: "2006-01-02"})
service.Start()
```

`./server log` defaults to `-tail 100 -f` and follows date splits. Explicit filenames default to all records; explicit -tail needs -f for following. Use `./server log -tail 100 path.gz`, `./server log -cat path.gz | grep pattern`, or `./server log -cat -json path.gz | jq .`. Head/tail/cat are exclusive. -json restores object JSONL; -raw restores array JSONL. `./server logv` formats stdin; compressed stdin requires -dict. File arguments locate the paired dictionary automatically.

Default output is real-time block compression with a per-file .dict; retain, transfer and delete both files together. Generic gzip/zcat cannot restore records. Legacy plaintext remains readable; Config.NoCompress (log.noCompress) opts out of compression. Range selection belongs in our command before decoding; pipe decoded output into grep/awk. Tail skips old blocks; full-file grep decodes the full file. Buffered output is flushed on graceful shutdown and does not promise per-record persistence or zero loss on power failure.

Keep full RequestLog in business services and CallLog for outbound Discover calls; use the injected request logger to preserve TraceID. Gateway compact proxy logging removes duplicate request summaries while static requests retain their own RequestLog. Failures include bounded, sanitized details. Leave CompactProxyLog false for ordinary business services and never log credentials or sensitive request bodies. Full examples and configuration: [中文](README.md#可执行文件内置日志命令v1554).


### Release v1.5.54 — 2026-11-12

Released GitHub dependencies; no local development replacements. Full tests and benchmarks validated with GOWORK=off.


Default human-readable log/logv output preserves ANSI colors; JSON/raw output remains structured. Existing archives retain field indices while matching fields use current presentation metadata.


## v1.5.55 — 2026-11-13

Human-readable output is always colored; -json emits ANSI-free JSONL for collection (-raw remains unformatted JSONL). `./server log -tail -f -json` means the latest 100 records followed by new records; use -tail 0 is unsupported. Compression applies only to configured file output, not console or other writers.

v1.5.56: dependency alignment with safe v1.5.6 / crypto v1.5.11. Development uses explicit local replacements; remove before release. Public API unchanged.

Release v1.5.56: verified with published dependencies and GOWORK=off; all temporary replacements have been removed. Earlier development-validation notes describe historical local checks.

Downstream credentials in `service.Calls.<app>.Token` accept plaintext or
URL-base64 ciphertext encrypted with the default configuration AES. Startup
uses the original value if decryption fails. Install the matching key and IV
before startup and store them separately from the configuration file. Restart
the service to apply downstream credential changes.

Keys in `service.AccessTokens` support the same format. Startup and reload
decode the keys and preserve their authorization levels. Duplicate tokens after
decoding cause configuration loading to fail.

Set `LOG_COLLECTOR_URL` and `LOG_COLLECTOR_TOKEN` to send compressed log archives during the service lifecycle. `LOG_COLLECTOR_APP` optionally overrides the application name.

### Proxy listeners

Both `service.SessionMode` and `service.DeviceMode` default to `off`. Set each to `all` to restore the previous defaults. Named services use Discover metadata. HTTP and WebSocket URL targets, including private IPs, omit internal metadata by default while retaining request tracking and standard forwarding headers. Set `ProxyRule.DiscoverHeaders` only for trusted URL targets. App-Name and App-Version are mapped only when provided.

Each identity mode accepts `off` (no automatic identity), `headerOnly` (headers), `cookieOnly` (cookies), or `all` (header takes priority and synchronizes the cookie). Migrate each former SessionWithoutCookie or DeviceWithoutCookie flag set to true to headerOnly before upgrading. Injected sessions load on demand from memory or the configured SessionRedis. Default session authorization requires a session for positive auth levels. Disabled sessions cannot be saved.

Business cookies, downstream identity headers and Set-Cookie values are preserved. Direct URL proxies preserve known body lengths and stream unknown-length bodies.

### Live grants

On a server running Discover, ws.UpdateCalls(next) replaces managed outbound targets. ws.UpdateAccessTokenCallers(next) rebuilds inbound grants using the configured service root and preserves static AccessTokens. Both expect complete snapshots. Invalid updates retain the previous settings. Apply receiver changes first and persist desired configuration separately. Established connections are not forcibly disconnected.

ListenTCP(addr) binds a TCP listener by default. With cgo on macOS, SERVICE_LAUNCHD accepts comma-separated address=name mappings. Failure to activate an assigned socket stops startup. EncodeManagedCalls(app, tokens) serializes already encrypted caller envelopes for a private management channel. PushLocalCalls(ctx, socket, app, tokens) sends the complete managed set over a private Unix socket. Enable the local receiver with GATEWAY_CALLS_SOCKET=1 in a private working directory. An empty map clears managed grants.

## v1.5.67

Uses log v1.5.26 with a shared queue and ordered writes per file.

## v1.5.68

Uses log v1.5.27 and the separate log/collector v1.5.27 module. Existing log collection settings remain valid. The indirect shell dependency has been removed.

## Raw TCP and UDP listeners (v1.5.69)

Set `service.Listen` to a local binding list such as `:80|:1080,tcp|:1080,udp`. An omitted protocol selects HTTP. Register a handler with `WebServer.SetTransportHandler` before startup. Its `ServeTCP(context.Context, net.Listener)` and `ServeUDP(context.Context, net.PacketConn)` methods own their respective read loops. Service cancels the context and closes removed sockets. Unknown protocols and missing raw handlers fail startup. Inspect active bindings via `TransportBindings()`. The first web listener remains primary. Raw-only services can subscribe to Discover without advertising an HTTP endpoint. HTTP policies and TLS termination do not apply to raw sockets.

### Optional TCP multiplexing

Client-first protocols with distinct first bytes and the same network access boundary can share one HTTP or h2c binding and one default Discover address. Register handlers before startup.

```go
ws.Config.Listen = ":8080,http"
ws.SetTCPMux(":8080", service.TCPMux{
    Handlers: map[byte]func(context.Context, net.Conn){0x05: serveBinary},
})
```

The binary handler receives the full stream and returns to close it. It must enforce its own protocol validation and authorization outside HTTP middleware. Unmatched streams go to HTTP. Use `TCPMux.Serve(ctx, listener)` for registered protocols only. It closes unmatched or disabled streams and waits for handlers on shutdown. For an existing HTTP listener use `TCPMux.Wrap(ctx, listener)`. Defaults allow 8 seconds for the first byte, 128 connections awaiting dispatch and 512 active binary sessions. Cancellation closes pending and binary connections. HTTP retains ownership of streams already passed to it.

Unconfigured listeners do no inspection. A concurrency-safe `Enabled` callback may disable inspection dynamically. HTTPS and HTTP/2 over TLS never opt into other plaintext protocols. Use a separate UDP binding for datagrams and named ports for different trust boundaries, server-first protocols or ambiguous prefixes.

### DNS

SetDNSHandler and `:53,dns` bind both TCP and UDP separately from raw forwarding. DNS is off by default. DNSResolver returns a scoped resolver. SERVICE_DNS accepts a numeric IP:port for the Go process at startup. Hosts files and clients with their own resolvers may take precedence.
