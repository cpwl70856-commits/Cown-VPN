# Cown VPN

Cown VPN 是跨平台 WireGuard **桌面**客户端，基于 [wireguard-go](https://git.zx2c4.com/wireguard-go/) + [Fyne](https://fyne.io/)。

**Module:** `github.com/user/mywgclient`

| 平台 | 桌面支持 |
|------|----------|
| Linux | 完整（TUN + `ip route`） |
| macOS | 完整（`utun` + `route`/`ifconfig`） |
| Windows | 完整（需 **Wintun** + 管理员） |

> iOS/iPadOS 仍是节点管理、导出 `.conf` / 二维码，并用官方 WireGuard 打开。见 `platforms/ios/`。本阶段不做 Network Extension 签名。  
> Android 工程在 `android/`。没有 `libbox.aar` 也能编译和管理节点；连接需要先获取 AAR。详见下面的首次运行，以及 [android/README.md](android/README.md)。

---

## 快速开始

给要用客户端的人，不是给编译环境。节点可以先导入，连接前才需要准备程序。

1. **桌面**：打开客户端，用剪贴板、文件或订阅导入节点，点「连接」。窗口会显示「正在连接」「已连接」或「连接失败」。失败时下面有原因和建议。简单模式会自动选节点；高级模式自己选。
2. **还没装 sing-box**：连接失败会提示运行 `./scripts/fetch-sing-box.sh`（Windows 按提示手动放好 `sing-box.exe`）。这一步失败不需要先装完整编译环境。
3. **Android**：用 Android Studio 打开 `android/` 就能管理节点。要连接时，在仓库根目录运行 `./android/scripts/fetch_libbox.sh`（或 `./gradlew fetchLibbox`）。脚本**优先下载**预编译 `libbox.aar`，下载时会显示进度或已下载大小，失败会自动重试，并尽可能断点续传。只有下载失败才需要 Go、JDK、SDK、NDK。下好后重新编译安装。不要把 AAR 提交进 git。
4. **iOS**：在应用里管理节点，导出 `.conf` 或二维码，打开官方 WireGuard。本阶段不做 Network Extension 签名。订阅可以手动刷新，并看到上次更新时间。
5. **出了问题**：桌面和 Android 里点「最近日志」。可以按类别过滤、搜索，再点「复制问题报告」或「复制错误详情」。日志只在本机，已去掉私钥和密码，不会上传。怎么交回来见下面的「如何反馈问题」。

开发者的编译、测试命令在文末「开发」。

---

## 首次运行 / First-time Setup

仓库不提交 sing-box 二进制，也不提交 `libbox.aar`。第一次连接前，按你用的平台准备程序。节点管理不依赖这一步。

版本是 **sing-box 1.14.6**。桌面 CLI 来自 [SagerNet/sing-box Release](https://github.com/SagerNet/sing-box/releases/tag/v1.14.6)。该 Release 不附带 `libbox.aar`。Android 脚本优先从 [singbox-android/libbox](https://github.com/singbox-android/libbox/releases) 下载预编译 AAR，下载失败才在本机编译。

### 桌面（Linux / macOS）

```bash
./scripts/fetch-sing-box.sh
```

脚本会下载官方压缩包，核对 GitHub Release 上的 SHA256（读不到时改为检查大小、能否解压，以及 `sing-box version`），并安装到 `~/.config/mywgclient/bin/sing-box`。

客户端查找顺序：环境变量 `COWN_SINGBOX`、`~/.config/mywgclient/bin/sing-box`（Windows 也认 `sing-box.exe`）、`PATH`。找不到时，连接失败并给出可复制的命令，**不会**退回 wireguard-go。

### Windows

`./scripts/fetch-sing-box.sh` 不会在 Windows 上自动安装。脚本会说明如何下载官方 zip。手动步骤：

1. 下载 [sing-box-1.14.6-windows-amd64.zip](https://github.com/SagerNet/sing-box/releases/download/v1.14.6/sing-box-1.14.6-windows-amd64.zip)（ARM 用 `windows-arm64`）。
2. 解压出 `sing-box.exe`。
3. 任选一种：
   - `setx COWN_SINGBOX "C:\Tools\sing-box\sing-box.exe"`
   - 放到 `%USERPROFILE%\.config\mywgclient\bin\sing-box.exe`
   - 把所在目录加入 `PATH`
4. 重新打开客户端再连接。不要把 exe 提交进 git。

### Android

没有 `android/app/libs/libbox.aar` 时，应用仍可编译、导入节点、跑单元测试。点连接会显示下面的命令，并说明脚本会优先下载预编译 AAR；下载失败才需要完整编译环境；拿到文件后要重新编译安装。

在仓库根目录：

```bash
./android/scripts/fetch_libbox.sh
```

或在 `android/` 目录：

```bash
./gradlew fetchLibbox
```

脚本先下载预编译文件。下载会显示百分比或已下载大小；网络中断会自动重试（默认最多 3 次），未下完的文件留在 `android/app/libs/libbox.aar.partial`，下次从断点继续。同一主版本里如果有更新的补丁，脚本会提示，但不会自动跨次版本或主版本。要换版本，设置 `SING_BOX_VERSION`。

来源如下：

| 项 | 值 |
|----|----|
| 来源 | [singbox-android/libbox Releases](https://github.com/singbox-android/libbox/releases) |
| 默认地址 | https://github.com/singbox-android/libbox/releases/download/1.14.6/libbox.aar |
| 资产名 | `libbox.aar`（1.14.6 大约 114 MB） |
| 版本 | `SING_BOX_VERSION`，默认 **1.14.6**。有同名 Release 且带 `libbox.aar` 就用它；没有时，在同一主版本和次版本里选补丁号最接近的 Release（距离相同用较新的） |

这是 singbox-android/libbox 发布的预编译包，按 sing-box 版本打标签。SagerNet/sing-box 官方 Release 提供 CLI 和 APK，不附带 `libbox.aar`。

下载成功后校验：文件存在、至少 1 MiB、是 zip、含 `AndroidManifest.xml`、`classes.jar` 里有 `io.nekohasekai.libbox`、以及 `jni/*/libbox.so`。通过后写入 `android/app/libs/libbox.aar`。

下面这些情况会用中文说明原因，然后自动回退到原来的本地编译。环境不够时只列出缺项，不会假装编译成功：

- HTTP 404，或 Release 列表里没有 `libbox.aar`
- 网络错误
- 最近的预编译包主版本或次版本与 `SING_BOX_VERSION` 不同（版本不匹配，不使用那份文件）
- 文件过小、不是 zip，或缺少上面列出的内容
- 设置了 `COWN_FORCE_BUILD_LIBBOX=1`（跳过下载，直接编译）

本地编译才需要这些环境：

| 环境 | 要求 |
|------|------|
| Go | 1.26 或更新。sing-box 1.14.6 的 `go.mod` 是 `go 1.26.0`。低于 1.25 一定不行，1.25 也会在 `go run` 时失败 |
| Java | OpenJDK 17。`java -version` 里要有 `openjdk 17` |
| Android SDK | `ANDROID_HOME`（或 `ANDROID_SDK_ROOT`），并且已经接受许可（存在 `licenses/android-sdk-license`） |
| NDK | 优先 `$ANDROID_HOME/ndk/28.0.13004108`，或设置 `ANDROID_NDK_HOME` |
| gomobile / gobind | 必须在 `$(go env GOPATH)/bin`，不能只放在别的 PATH 里 |

```bash
go install github.com/sagernet/gomobile/cmd/gomobile@v0.1.12
go install github.com/sagernet/gomobile/cmd/gobind@v0.1.12
export PATH="$(go env GOPATH)/bin:$PATH"
gomobile init
```

成功后（下载或编译）脚本都会把 AAR 写到 `android/app/libs/libbox.aar`。接着在 Android Studio 里 Sync，或执行 `./gradlew assembleDebug`，**重新安装**后再连接。Gradle Sync / 构建如果发现没有 AAR，会打印同样的中文说明，**不会让构建失败**。不要提交 AAR。

`com.wireguard.android:tunnel` 只用来校验 wg-quick，不再单独开一条 VPN。

### iOS

本阶段仍是管理节点、导出 `.conf` / 二维码、打开官方 WireGuard。不要求 Network Extension 签名。

### 没有程序时会发生什么

- 桌面：可以导入和管理节点。连接、测试配置会提示 `./scripts/fetch-sing-box.sh`，以及 `COWN_SINGBOX` / `PATH`。
- Android：可以导入和管理节点。连接提示 `./android/scripts/fetch_libbox.sh` 和 `./gradlew fetchLibbox`，并说明脚本会优先尝试下载预编译 AAR，失败才本机编译，生成后要重新编译安装。
- 这些失败会写入本机 `feedback.log`（桌面在配置目录，Android 在应用私有目录），类别是 `missing-binary` 或 `missing-aar`。私钥和整份配置会被去掉。默认 reporter 不上传。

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

**Q: 简单模式的状态点是什么意思？**  
○ 未连接，◐ 正在连接（会先后提示准备、启动隧道、等待节点响应），● 已连接（可以正常使用，并带已连接时长），✕ 连接失败。失败时下面有原因分类，以及可点的下一步，例如重试、复制获取命令、刷新订阅或打开最近日志。

**Q: 节点上的「未测」和「优先」？**  
还没 ping 过的节点显示「未测 · 点此刷新」，点这个文字就会再测一次，不必先在一排按钮里横滑。测得最快的显示「优先」。无响应只说明服务器没回 ICMP，不代表节点不能连。

**Q: 订阅一直停在下载？**  
刷新时会先显示「正在下载订阅」，下载完再显示「正在解析订阅」。失败时可以点「重试刷新」。解析失败可以「复制错误详情」，里面没有私钥。

**Q: 怎么反馈问题？**  
见下一节。不要把原始配置或私钥贴进 Issue。

---

## 如何反馈问题

日志只保存在本机，本阶段不会上传。反馈靠你复制出来。云端测试和真机测试用同一套字段，不要另写一套，也不要附上私钥或完整配置。

1. 在桌面或 Android 打开「最近日志」。
2. 用类别（全部、连接、解析、订阅、缺少程序、下载）和搜索缩小范围。
3. 点「复制问题报告」。报告里有时间、平台、**当前状态**、**最后操作**、操作、错误分类、错误说明、**配置摘要**（模式、分流或全局、节点数量、连接程序是否就绪、有没有订阅、协议和主机，没有订阅链接和私钥）以及日志片段。
4. 解析失败时也可以只点「复制错误详情」。
5. 把剪贴板内容贴到本仓库的 [GitHub Issue](https://github.com/cpwl70856-commits/Cown-VPN/issues)。提交前再看一眼，确认没有订阅链接里的 token。
6. **云端测试**（自动化单测、`android/scripts/emulator_smoke.sh` 的模拟器冒烟）把结论写在对应 PR 的说明里，并附上同一份字段。脚本会写出 `cown-smoke-v1` 记录；多次结果用 `sh android/scripts/emulator_smoke.sh --summarize report.tsv` 合成一份「Cown VPN 测试汇总」。环境里没有模拟器时，脚本会写明跳过原因，不能把跳过写成通过。
7. **真机测试**用应用里的「复制问题报告」，贴到 Issue。不要为了制造日志去做 iOS Network Extension 签名，也不要做强制的完整隧道测试。
8. iOS 本阶段没有 `feedback.log`。连接或订阅失败时点「复制错误详情」，连同机型和操作步骤一起贴到 Issue。

代码里的入口是桌面 `diag.Record`（`~/.config/mywgclient/feedback.log`）和 Android `Feedback.record`（应用私有目录 `feedback.log`）。默认 reporter 不上传。

### 阶段 6 模拟器里发现并修好的例子

小屏上，失败说明太长，把「复制获取命令」和「打开最近日志」挤出屏幕，按钮点不到。

修复是把这两个按钮放到说明上面，并把说明高度限制为 160dp。复测时按钮在屏幕里，可以点击。

阶段 7 在这之上把整页改成可滚动，并把模式说明和顶部提示也限制了高度，避免长文字再次把按钮顶出去。最近日志的搜索、过滤和复制放在日志正文上面，短屏幕也能先点到。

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

安装步骤在上面的「首次运行 / First-time Setup」。版本是 **1.14.6**。仓库不提交 sing-box 二进制或 libbox.aar。

桌面客户端执行本机的 `sing-box run`。没有找到程序时，连接失败并给出 `./scripts/fetch-sing-box.sh` 和 `COWN_SINGBOX`，**不会**退回 wireguard-go。测试服务器 `cmd/server` 仍然是 wireguard-go。桌面「测试配置」运行 `sing-box check`，不打开隧道。「测试 TUN」仍只检查本进程能不能创建网卡。

Android 在 `libbox.aar` 存在时用 `Libbox.setup` 和 `CommandServer.startOrReloadService`，由 `VpnService` 的 `openTun` 建立 TUN。没有 AAR 时应用仍能编译和管理节点，连接会提示运行 `./android/scripts/fetch_libbox.sh`（或 `./gradlew fetchLibbox`）。该脚本优先下载 singbox-android/libbox 的预编译 AAR，失败再本地编译，然后需要重新编译安装。官方 `com.wireguard.android:tunnel` 只用来校验 wg-quick，不再调用 `GoBackend.setState`。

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

连接失败、解析失败、找不到 sing-box，以及脚本侧的下载失败，都会记到本机 `feedback.log`。每一行是「时间、类别、事件、说明」。事件名包括 `connect_failed`、`parse_failed`、`missing_binary`、`download_failed`。解析失败的类别是 `parse`，找不到程序是 `missing-binary`。桌面和 Android 的「最近日志」读的就是这份文件，只在本机打开，不会上传。

把这些日志交回仓库的做法写在上面的「如何反馈问题」：过滤、搜索、复制问题报告，贴到 GitHub Issue。云端测试写在 PR 说明里，真机测试用同一模板。不要在报告里附上原始配置。

`internal/diag.Record` 先去掉私钥、分享链接里的账号和整份配置，再调用 `diag.DefaultReporter`。默认 reporter 什么都不上传。要接自动调试，在进程启动时替换它：

```go
diag.DefaultReporter = myReporter{}
```

`Record` 会先去掉 `PrivateKey` / `PresharedKey`，整份配置不会写入报告。不要在自定义 reporter 里再附上原始 `.conf`。

## Android

用 Android Studio 打开 **`android/`** 目录（或在该目录执行 `./gradlew assembleDebug testDebugUnitTest`）。没有 `libbox.aar` 时 Gradle 只打印中文说明（脚本会优先下载预编译 AAR），构建和 `testDebugUnitTest` 仍然进行。连接前运行 `./android/scripts/fetch_libbox.sh` 或 `./gradlew fetchLibbox`，然后重新编译安装。不要把 AAR 放进 git。详见 [android/README.md](android/README.md)。

界面可以在简单模式和高级模式之间切换。简单模式一键连接；高级模式保留节点列表。节点存在应用私有目录 `nodes.json`，不参与备份。

iOS 本阶段仍是节点管理加导出：生成 `.conf`、二维码，并用系统分享或 `wireguard://` 打开官方 WireGuard。完整 Network Extension 仍是未签名骨架，本阶段不做签名。见 [platforms/ios/README.md](platforms/ios/README.md)。

## 开发

```bash
go mod tidy
go build ./cmd/client ./cmd/server
go test ./internal/...
# 在 android/ 目录。没有 libbox.aar 也可以：
./gradlew testDebugUnitTest
make package-linux   # 需 fyne CLI + assets/Icon.png
```

上面两条测试不打开隧道，也不需要真机或 iOS 签名。`fetch-sing-box.sh` 只在你本机安装 CLI。`fetch_libbox.sh` 会先尝试下载预编译 AAR，失败才编译；缺编译环境时脚本会先说明缺什么，不会假装已经装好。脚本选择逻辑可以用 `sh android/scripts/fetch_libbox_test.sh` 检查。

Android 界面冒烟（不下载 AAR，也不批准 VPN）：

```bash
sh android/scripts/emulator_smoke.sh --static
# 本机已经有模拟器或 adb 设备时：
sh android/scripts/emulator_smoke.sh --build --boot
sh android/scripts/emulator_smoke.sh --summarize android/build/smoke/report.tsv
```

没有模拟器时，`--static` 仍然检查布局约束；设备步骤会记成跳过。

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
