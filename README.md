# Cown VPN

Cown VPN 是跨平台 WireGuard **桌面**客户端，基于 [wireguard-go](https://git.zx2c4.com/wireguard-go/) + [Fyne](https://fyne.io/)。

**Module:** `github.com/user/mywgclient`

| 平台 | 桌面支持 |
|------|----------|
| Linux | 完整（TUN + `ip route`） |
| macOS | 完整（`utun` + `route`/`ifconfig`） |
| Windows | 完整（需 **Wintun** + 管理员） |

> iOS/iPadOS 为独立 Network Extension 模板，见 `platforms/ios/`。  
> Android 客户端在 `android/`，依赖 Maven 上的 `com.wireguard.android:tunnel`，不需要本地 AAR。详见 [android/README.md](android/README.md)。

---

## 普通用户：最快上手（约 1 分钟）

### 1. 安装 / 编译

```bash
go mod tidy
go run ./cmd/keygen          # 生成 PrivateKey / PublicKey
go build -o bin/mywgclient ./cmd/client
go build -o bin/mywgserver ./cmd/server
```

### 2. 提权运行（必须）

| 系统 | 做法 |
|------|------|
| Linux | `sudo ./bin/mywgclient`，或界面「复制提权命令」 |
| macOS | `sudo ./bin/mywgclient`，或「复制提权命令」 |
| Windows | 安装 [Wintun](https://www.wintun.net) 的 `wintun.dll` 到 exe 同目录，**以管理员身份运行** |

### 3. 配置（任选一种）

1. **快速向导**（Endpoint + 服务器公钥 + 本机私钥）
2. **剪贴板一键导入** / **粘贴配置…** / **拖放 `.conf` / `.json` / `.yaml`**
3. **导入二维码图片…**（桌面端不打开摄像头，导入 PNG/JPEG/GIF）
4. **导入文件…**
5. **订阅链接…**（只向该 URL 发 GET，不把内容转给其他服务）

界面顶部可以在**简单模式**和**高级模式**之间切换。连接使用 sing-box（见下文「sing-box 从哪里来」）。

每次导入都会**新增节点**，不会覆盖已有节点。可选：点 **测试配置**（只验证握手，**不**安装 `0.0.0.0/0` 路由）。

### 4. 节点与连接

导入后在「节点」里选择。**连接**使用当前选中的节点；如果还没选过，则使用默认节点。在「管理节点…」里可以重命名、删除、设为默认、导出 `.conf`、测试延迟。可开「断线自动重连」：隧道意外断开后会重连**当前节点**。托盘可连接/断开；**退出会清理本会话路由**。

延迟测试对 Endpoint 主机做一次系统 ICMP ping（Linux/macOS `ping -c 1`，Windows `ping -n 1`）。它不建立 WireGuard 握手，也不使用私钥。很多服务器不回复 ping，界面会显示「无响应」，这不代表节点不可用。

### 5. 联调测试服务器

```bash
# 终端 A
sudo ./bin/mywgserver -config config/server.example.conf

# 终端 B
sudo ./bin/mywgclient
# 或：sudo ./bin/mywgclient -config config/client.example.conf -route-mode split
```

请用 `keygen` 生成的真实密钥替换示例占位符。

---

## 桌面功能一览

- 首次引导 + 快速向导；剪贴板一键导入 / 粘贴 / 拖放 `.conf` / 二维码图片 / 订阅链接
- **节点（多档案）**：切换、重命名、删除、设默认、记住上次选择、导出 `.conf`、Endpoint ICMP 延迟
- **连接诊断**：密钥、权限、Wintun、UDP、本机网卡、**路由状态** + 修复建议
- **测试配置**：无全局路由的握手验证；**测试 TUN** 查权限
- 分流 / 全局路由；断开、退出、信号、异常断开时**清理已跟踪路由**
- 流量统计 + **速率（B/s）**、最近握手、已连接时长
- 日志：级别过滤、清空、导出
- 系统托盘实时状态；开机自启（Linux XDG / macOS LaunchAgent / Windows Run，尽力而为）
- 跟随系统浅色/深色主题；无头：`-config` + `-route-mode`

---

## FAQ（桌面）

**Q: 连上后没网 / 断开后没网？**  
全局模式会装 `0.0.0.0/1` + `128.0.0.0/1`。正常断开/退出会清理；若进程被强杀，可用「全局路由命令」里的删除行手动清理，或重启网络。

**Q: 一直「尚无握手」？**  
多为密钥不配对、Endpoint 错误或服务器未放行 UDP。用「连接诊断」+「测试配置」。服务器对错误密钥通常**静默**。

**Q: Windows 提示 TUN / Wintun？**  
管理员运行；把对应架构 `wintun.dll` 放到 exe 旁（见 https://www.wintun.net），或安装官方 WireGuard。

**Q: 为什么 DNS 没变？**  
桌面端**不会**自动改系统 DNS / split DNS；如需请在系统网络设置或配置文件侧自行处理。

**Q: 开机自启连不上？**  
自启通常无管理员权限，创建 TUN 会失败。Linux/macOS 需额外包装 sudo/pkexec；Windows 建议登录后手动以管理员启动，或配置计划任务提权。

**Q: 端口占用？**  
Listen Port 留空由系统分配，或关掉占用该 UDP 端口的进程。

---

## 权限与路由

桌面客户端的连接由 sing-box 的 TUN `auto_route` 完成。下表里的 UAPI 路由仍用于测试服务器，以及界面上的「测试 TUN」。

| 系统 | 要求 |
|------|------|
| Linux | root 或 `CAP_NET_ADMIN` |
| macOS | root（或相应 entitlement） |
| Windows | 管理员 + `wintun.dll` |

| 模式 | 行为 |
|------|------|
| **分流** | 仅为 AllowedIPs 中非默认网段加路由 |
| **全局** | UAPI `0.0.0.0/0`，OS 侧 `0.0.0.0/1` + `128.0.0.0/1`（便于安全拆除） |
| **测试配置** | 桌面端运行 `sing-box check`，不打开隧道 |

配置目录：`~/.config/mywgclient/`（`settings.json`、`profiles/`、`profiles.json`、`profile.conf`、`feedback.log`）。节点配置只写在这个目录，不要提交真实 `.conf`。

### 订阅与导入格式

导入在本机完成，订阅正文不会发给第三方。无法识别或缺少字段时界面给出中文错误。

| 格式 | 说明 |
|------|------|
| 标准 wg-quick | 一个 `[Interface]` + `[Peer]`。WireGuard 节点会生成 sing-box 的 `wireguard` **endpoint** |
| 配置列表 | 多段配置连在一起，每段以 `[Interface]` 开头。紧挨着上面的注释行当作节点名 |
| Base64 | 整段正文可以是 wg-quick，也可以是一行一个分享链接 |
| 分享链接 | `vmess://`、`vless://`、`trojan://`、`ss://`、`hysteria2://` / `hy2://`、`socks://` / `socks5://`，以及原来的 `vpn://`、`wireguard://`、`wg://` |
| Clash YAML | `proxies` 里的 ss、vmess、vless、trojan、hysteria2、wireguard、socks5。`ssr`、`snell`、`tuic`、带 `plugin` 的 ss、以及 `grpc` 等传输会拒绝 |
| sing-box JSON | `outbounds` 和 `endpoints`。WireGuard 读 endpoint，也接受旧的 wireguard outbound 字段并转成 endpoint |

支持的常见字段：服务器、端口、uuid、密码、加密方式（ss 的 aes-gcm / chacha20-ietf-poly1305 / 2022-blake3）、tcp 与 ws、TLS、Reality 的 public key 与 short id、VLESS 的 `xtls-rprx-vision`。缺字段或不支持的协议不会被当成节点。

### 简单模式和高级模式

桌面和 Android 都可以切换。

- **简单模式**：一键连接。节点里如果有 ICMP 延迟，选最快的；否则用默认节点，再否则用当前选中的节点。代理节点会放进一个 sing-box selector，默认就是选中的那个。WireGuard 单独生成 endpoint，避免同时打开多张网卡。
- **高级模式**：完整节点列表，手动选择、重命名、删除、设默认、测延迟、编辑配置、看日志和路由规则。

分流：WireGuard 只路由 AllowedIPs 里不是 `0.0.0.0/0` 的网段；其他协议绕过局域网。全局：流量进入所选节点。

### sing-box 从哪里来

版本是 **1.14.6**（2026-11-28 的最新稳定版。1.15.0-alpha 是预发布，没有采用）。仓库不提交 sing-box 二进制或 libbox.aar。

桌面客户端执行本机的 `sing-box run`。查找顺序：环境变量 `COWN_SINGBOX`、`~/.config/mywgclient/bin/sing-box`、`PATH`。安装官方发布包：

```bash
./scripts/fetch-sing-box.sh
```

没有找到程序时，连接失败并提示上述路径，**不会**悄悄退回 wireguard-go。测试服务器 `cmd/server` 仍然是 wireguard-go。桌面「测试配置」运行 `sing-box check`，不打开隧道。「测试 TUN」仍只检查本进程能不能创建网卡。

Android 在 `libbox.aar` 存在时用 `Libbox.setup` 和 `CommandServer.startOrReloadService`，由 `VpnService` 的 `openTun` 建立 TUN。获取 AAR（需要 Go、Android SDK 和 NDK，产物被 gitignore）：

```bash
./android/scripts/fetch_libbox.sh
```

没有 AAR 时应用仍能编译和管理节点，连接会提示先运行脚本。官方 `com.wireguard.android:tunnel` 只用来校验 wg-quick，不再调用 `GoBackend.setState`。

iOS 本阶段仍是节点管理、导出 `.conf` / 二维码，并用官方 WireGuard 打开。多协议导入在 Android 和桌面。

### 订阅与导入格式（WireGuard 细节）

下面这些 WireGuard 细节仍然有效。

| 格式 | 说明 |
|------|------|
| 标准 wg-quick | 一个 `[Interface]` + `[Peer]` |
| 配置列表 | 多段配置连在一起，每段以 `[Interface]` 开头。紧挨着上面的注释行当作节点名，例如 `# 香港 01` |
| Base64 | 整段正文（可含换行）是上面两种文本的标准或 URL-safe Base64 |
| 每行一个节点 | `vpn://`、`wireguard://`、`wg://`，或单行 Base64 |
| `wireguard://` URI | `wireguard://私钥@主机:端口?publickey=&address=&allowedips=`，`#` 后面是名称。必须带 `publickey`、`address`、`allowedips` |
| `wg://` + Base64 JSON | JSON 字段：`private_key`、`peer_public_key`、`local_address`、`peer_endpoint`、`allowed_ips`、`remarks` |

`Table` / `PreUp` / `PostUp` / `PreDown` / `PostDown` / `SaveConfig` 在导入时忽略。

### 以后接入调试上报

`internal/diag.Record` 会把事件追加到 `feedback.log`，并调用 `diag.DefaultReporter`。默认 reporter 什么都不上传。要接自动调试，在进程启动时替换它：

```go
diag.DefaultReporter = myReporter{}
```

`Record` 会先去掉 `PrivateKey` / `PresharedKey`，整份配置不会写入报告。不要在自定义 reporter 里再附上原始 `.conf`。

## Android

用 Android Studio 打开 **`android/`** 目录（或在该目录执行 `./gradlew assembleDebug testDebugUnitTest`）。Gradle 会拉取 `com.wireguard.android:tunnel` 做 wg-quick 校验。连接需要 `libbox.aar` 时运行 `./android/scripts/fetch_libbox.sh`，不要把 AAR 放进 git。没有 AAR 也可以编译、导入节点和跑单元测试。详见 [android/README.md](android/README.md)。

界面可以在简单模式和高级模式之间切换。简单模式一键连接；高级模式保留节点列表。节点存在应用私有目录 `nodes.json`，不参与备份。

iOS 本阶段仍是节点管理加导出：生成 `.conf`、二维码，并用系统分享或 `wireguard://` 打开官方 WireGuard。完整 Network Extension 仍是未签名骨架，本阶段不做签名。见 [platforms/ios/README.md](platforms/ios/README.md)。

## 开发

```bash
go mod tidy
go build ./cmd/client ./cmd/server
go test ./internal/...
make package-linux   # 需 fyne CLI + assets/Icon.png
```

```
cmd/client/          桌面入口（GUI + -config 无头）
cmd/server/          测试服务端
cmd/keygen/          密钥生成
internal/config/     conf / 档案 / settings
internal/tunnel/     wireguard-go + 平台路由 + 清理
internal/ui/         Fyne 界面
internal/platform/   权限 / Wintun / 自启动
internal/diag/       连接诊断
internal/errs/       中文友好错误
pkg/wgmobile/        gomobile API（iOS）。Android 应用不再链接它
android/             Android Studio 工程（官方 tunnel 依赖）
platforms/ios/       iOS Network Extension 模板
```

## 许可与依赖

- `golang.zx2c4.com/wireguard` · `fyne.io/fyne/v2` · `github.com/makiuchi-d/gozxing`
- 示例客户端，请仅在有权访问的系统与密钥上使用。
