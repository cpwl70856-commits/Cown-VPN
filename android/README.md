# Cown VPN Android

Android Studio 工程。连接走 sing-box 1.14.6 的 libbox：`VpnService` 实现 `PlatformInterface.openTun`，`CommandServer.startOrReloadService` 启动隧道。WireGuard 节点会写成 sing-box 的 wireguard endpoint。官方库 `com.wireguard.android:tunnel` 仍用来校验 wg-quick 文本，不再调用 `GoBackend.setState`，避免和 libbox 各开一条 VPN。

`libbox.aar` 不在仓库里。没有它时工程可以编译、管理节点、跑单元测试。连接会显示可复制的命令，并说明脚本会优先下载预编译 AAR，失败才需要完整环境编译，生成后要重新编译安装：

```bash
# 仓库根目录
./android/scripts/fetch_libbox.sh

# 或在 android/ 目录
./gradlew fetchLibbox
```

脚本优先从 [singbox-android/libbox Releases](https://github.com/singbox-android/libbox/releases) 下载预编译 `libbox.aar`。默认版本是 sing-box **1.14.6**：

https://github.com/singbox-android/libbox/releases/download/1.14.6/libbox.aar

版本用 `SING_BOX_VERSION` 指定。有同名 Release 且资产名为 `libbox.aar` 就用它；没有时，在同一主版本和次版本里选补丁号最接近的 Release（距离相同用较新的）。同一主版本里如果有更新的补丁或次版本，脚本会提示，但不会自动跨次版本或主版本。1.14.6 的文件大约 114 MB。

下载时会显示百分比或已下载大小。失败会自动重试（默认最多 3 次）。没下完的文件留在 `android/app/libs/libbox.aar.partial`，下次从断点继续。下载后会检查大小、zip 结构、`AndroidManifest.xml`、`classes.jar` 里的 `io.nekohasekai.libbox`，以及 `jni/*/libbox.so`。

SagerNet/sing-box 官方 Release 提供 CLI 和 APK，不附带 `libbox.aar`。这里用的是 singbox-android/libbox 按对应 sing-box 版本发布的预编译包。

下面的情况会用中文写明原因，然后回退到本地编译。回退前才检查编译环境；缺项会列出来，不会假装编译成功：

- HTTP 404，或 Release 里没有 `libbox.aar`
- 网络错误
- 最近的预编译包主版本或次版本与 `SING_BOX_VERSION` 不同
- 文件过小、不是有效 AAR，或缺少上面的内容
- `COWN_FORCE_BUILD_LIBBOX=1`（跳过下载，直接编译）

本地编译需要：

| 环境 | 要求 |
|------|------|
| Go | 1.26 或更新（sing-box 1.14.6 的 `go.mod`。1.25 不够编译这个版本） |
| Java | OpenJDK 17（`java -version` 含 `openjdk 17`） |
| Android SDK | `ANDROID_HOME`，且已接受许可（`licenses/android-sdk-license`） |
| NDK | 优先 `$ANDROID_HOME/ndk/28.0.13004108`，或 `ANDROID_NDK_HOME` |
| gomobile / gobind | 在 `$(go env GOPATH)/bin`，版本 `github.com/sagernet/gomobile@v0.1.12` |

```bash
go install github.com/sagernet/gomobile/cmd/gomobile@v0.1.12
go install github.com/sagernet/gomobile/cmd/gobind@v0.1.12
export PATH="$(go env GOPATH)/bin:$PATH"
gomobile init
```

产物写入 `android/app/libs/libbox.aar`，该路径已被 gitignore。Gradle Sync 和构建如果发现文件不存在，会打印同样的中文说明（优先下载预编译 AAR），**不会让构建失败**。写好 AAR 后要重新 Sync 并重新安装，否则应用仍走没有 libbox 的代码。

## 构建

需要 Android Studio（或命令行 Android SDK）和 JDK 17。`compileSdk` / `targetSdk` 35，`minSdk` 26。

1. 安装 Android SDK 35。不要提交 `local.properties`。
2. 用 Android Studio **Open** 仓库里的 **`android/`** 目录（不是仓库根目录）。
3. Run **debug**，或在 `android/` 下执行：

```bash
./gradlew assembleDebug testDebugUnitTest
```

Gradle 会从 Maven Central 下载 `com.wireguard.android:tunnel:1.0.20260102`。该库使用 Java 8+ API，工程已打开 core library desugaring（`desugar_jdk_libs:2.0.4`）。

## 应用在做什么

流程：添加节点 → 在列表里选择 → 连接。

- **导入**：粘贴文本、选择文件、扫描二维码，或填写订阅 URL。已有的粘贴和文件导入还在，只是结果会进入节点列表，而不是只留在一个文本框里。
- **订阅**：应用只向你填写的 http/https 地址发 GET（`User-Agent: CownVPN/0.1`），不把正文转发到别的服务。支持的格式见仓库根目录 README。刷新时先显示「正在下载订阅」，下载完成后再显示「正在解析订阅」。失败时会写明尝试的格式（Clash YAML、sing-box JSON、分享链接或 wg-quick）、缺少的字段，以及「重试刷新」。解析失败可以「复制错误详情」。导入成功后可以点「刷新订阅」。界面会显示上次更新时间。同名节点会就地更新。
- **模式**：按钮会标出当前是简单模式还是高级模式。简单模式一键连接（有延迟数据时选最快节点，否则默认节点，再否则当前节点）。状态点是 ○ 未连接、◐ 正在连接（准备、启动隧道、等待响应）、● 已连接（可以正常使用，并带已连接时长）、✕ 连接失败。失败按钮（重试、复制获取命令、刷新订阅、刷新延迟、打开最近日志）在说明文字上面，连接按钮也在说明上面。整页可以滚动。模式说明和顶部提示限制了高度，避免小屏把按钮挤出去。高级模式保留节点列表，并可以查看 sing-box 配置、路由规则、日志，以及编辑当前节点。切换模式不会中断当前连接，下次连接才按新模式选择。点连接后，状态会写上节点名、协议和分流/全局。
- **首次打开**：还没有节点时，顶部会提示用粘贴、文件、扫码或订阅导入。没有 `libbox.aar` 时会说明点「复制获取命令」，下载后要重新编译安装。节点管理不依赖 AAR。
- **最近日志**：按钮打开本机 `feedback.log`。过滤、搜索和「复制可见日志」「复制问题报告」放在日志正文上面，短屏幕不用先滚过整段日志。问题报告包含时间、平台、当前状态、最后操作、操作、错误分类、错误、配置摘要和日志片段。配置摘要只有模式、路由、节点数量、连接程序是否就绪、是否保存了订阅、协议和主机，没有订阅链接、私钥或完整配置。内容已去掉私钥和密码，不会上传。如何交回仓库见根 README 的「如何反馈问题」。云端结果用 `cown-smoke-v1` 汇总；真机用同一份报告。
- **节点**：列表里可以查看、选择、重命名、删除、设为默认、测试延迟。延迟按钮直接显示「未测 · 点此刷新」或「优先」，放在横滑操作的外面，点它即可重测。点卡片在已连接时会先断开再连到新节点。「选择」只改当前节点。
- **连接**：简单模式用自动选择的节点，高级模式用当前节点，没有当前节点时用默认节点。先请求通知权限（Android 13+），再 `VpnService.prepare`。用户同意后，前台服务启动 libbox。没有 `libbox.aar` 时这里失败，提示运行 `./android/scripts/fetch_libbox.sh` 或 `./gradlew fetchLibbox`。提示里会说明脚本优先尝试下载预编译 AAR，下载失败才需要本机编译，并且要重新编译安装。节点列表仍然可用。
- **验证**：用 `com.wireguard.config.Config.parse` 检查密钥、Address、DNS、AllowedIPs、Endpoint。`Table`、`PreUp`、`PostUp`、`PreDown`、`PostDown`、`SaveConfig` 会在解析前去掉，因为 Android 的路由来自 AllowedIPs。
- **延迟**：对 Endpoint 主机执行 `/system/bin/ping -c 1 -W 2`。这不是 WireGuard 握手，也不读取私钥。没有 ICMP 回复时显示「无响应」，不代表节点一定连不上。
- **自动重连**：打开开关后，只有隧道曾经连上、之后又意外断开时才会重试当前节点（或默认节点），间隔 3 秒，最多 5 次。点「断开」或系统撤销 VPN（`onRevoke`）不会重连。
- **通知**：VPN 运行期间前台服务保持一条常驻通知。Android 14+ 使用 `systemExempted`（已授权的 VPN 应用）。
- **断开**：停止 libbox 并停掉前台服务。系统设置里关掉 VPN 时，服务收到 `onRevoke`，界面显示「系统已关闭 VPN」。

节点保存在应用私有目录 `nodes.json`，当前配置仍会镜像到 `last.conf`。`allowBackup` 为 false，备份规则也排除了 `nodes.json`、`last.conf` 和 `feedback.log`。第一次启动时，如果列表是空的且 `last.conf` 能解析，会迁成一个名为「已保存的配置」的节点。不要把真实配置放进 git。

## 以后接入调试上报

连接失败、解析失败、以及缺少 libbox，都会调用 `Feedback.record`。解析失败的类别是 `parse`，事件是 `parse_failed`；缺少 AAR 是 `missing-aar` / `missing_aar`；连接失败是 `connect_failed`；复制问题报告是 `feedback` / `issue_report`。它把脱敏后的一行写到 `feedback.log`（时间、类别、事件、说明），再交给 `Feedback.reporter`。应用里的「最近日志」只读这个文件，支持过滤、搜索和复制。把报告贴回仓库的步骤在根 README「如何反馈问题」。云端测试写在 PR 说明里，多次冒烟用下面的汇总；真机测试用同一份问题报告。默认 reporter 不上传。要接自动调试，在进程启动时赋值：

```kotlin
Feedback.reporter = FeedbackReporter { report ->
    // report.message 已经去掉 PrivateKey / PresharedKey。
    // 不要再附上原始配置。
}
```

实现类型是 `com.user.mywgclient.FeedbackReporter`。

## 模拟器冒烟

不下载 AAR，也不批准 VPN。没有 `libbox.aar` 时连接失败、以及失败按钮可见，是这次检查的重点。

```bash
sh android/scripts/emulator_smoke.sh --static
sh android/scripts/emulator_smoke.sh --build --boot
sh android/scripts/emulator_smoke.sh --summarize android/build/smoke/report.tsv
```

`--static` 检查失败按钮和连接在说明上面、说明最高 160dp、页面可滚动、延迟按钮不藏在横滑条里。`--boot` 需要本机 Android SDK 和系统镜像；没有设备时脚本写一条跳过，退出码仍由静态检查决定，不会把跳过记成通过。

记录是 `cown-smoke-v1`：时间、表面、宽 dp、高 dp、dpi、检查项、结果（pass/fail/skip/info）、说明。汇总标题是「Cown VPN 测试汇总」。报告写到 `android/build/smoke/`，这个目录已被 gitignore，不要把 APK 或模拟器镜像提交进来。

阶段 6 在模拟器里看到：小屏上说明文字把「复制获取命令」「打开最近日志」挤出屏幕。修复是把按钮放到说明上面，并限制说明高度为 160dp。复测后按钮可见。阶段 7 又让整页可滚动，并在更多分辨率上重复这件事。

## `build_aar.sh` 不再被应用使用

`android/scripts/build_aar.sh` 和 `make android-aar` 仍可以把 `pkg/wgmobile` 打成 AAR，那是 gomobile 绑定，给仍想要这份绑定的人用。Android 应用的 Gradle 工程不读取 `android/app/libs/wgmobile.aar`。没有 Go、gomobile 或 NDK 也可以编译安装这个应用。

iOS 仍使用 `pkg/wgmobile`，见 `platforms/ios/`。
