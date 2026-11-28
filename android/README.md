# Cown VPN Android

Android Studio 工程。隧道使用 Maven 上的官方库 `com.wireguard.android:tunnel:1.0.20260102`（`GoBackend.setState`）。应用负责界面、`VpnService.prepare`、前台通知，以及把 wg-quick 文本交给这个库。

不需要本地 `wgmobile.aar`，也不需要运行 `./android/scripts/build_aar.sh`。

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
- **订阅**：应用只向你填写的 http/https 地址发 GET（`User-Agent: CownVPN/0.1`），不把正文转发到别的服务。支持的格式见仓库根目录 README 的「订阅与导入格式」。sing-box、Clash、Shadowsocks 等会显示中文错误，不会被当成节点。
- **节点**：列表里可以查看、选择、重命名、删除、设为默认、测试延迟。点卡片在已连接时会先断开再连到新节点。「选择」只改当前节点。
- **连接**：使用当前节点；如果没有当前节点，就用默认节点。先请求通知权限（Android 13+），再 `VpnService.prepare`。用户同意后，后台线程调用 `GoBackend.setState(tunnel, UP, config)`。库会启动 `CownVpnService`（`GoBackend.VpnService` 的子类）并建立 TUN。
- **验证**：用 `com.wireguard.config.Config.parse` 检查密钥、Address、DNS、AllowedIPs、Endpoint。`Table`、`PreUp`、`PostUp`、`PreDown`、`PostDown`、`SaveConfig` 会在解析前去掉，因为 Android 的路由来自 AllowedIPs。
- **延迟**：对 Endpoint 主机执行 `/system/bin/ping -c 1 -W 2`。这不是 WireGuard 握手，也不读取私钥。没有 ICMP 回复时显示「无响应」，不代表节点一定连不上。
- **自动重连**：打开开关后，只有隧道曾经连上、之后又意外断开时才会重试当前节点（或默认节点），间隔 3 秒，最多 5 次。点「断开」或系统撤销 VPN（`onRevoke`）不会重连。
- **通知**：VPN 运行期间前台服务保持一条常驻通知。Android 14+ 使用 `systemExempted`（已授权的 VPN 应用）。
- **断开**：`GoBackend.setState(tunnel, DOWN, null)`，并停掉前台服务。系统设置里关掉 VPN 时，服务收到 `onRevoke`，界面显示「系统已关闭 VPN」。

节点保存在应用私有目录 `nodes.json`，当前配置仍会镜像到 `last.conf`。`allowBackup` 为 false，备份规则也排除了 `nodes.json`、`last.conf` 和 `feedback.log`。第一次启动时，如果列表是空的且 `last.conf` 能解析，会迁成一个名为「已保存的配置」的节点。不要把真实配置放进 git。

## 以后接入调试上报

错误会调用 `Feedback.record`。它把脱敏后的一行写到 `feedback.log`，再交给 `Feedback.reporter`。默认 reporter 不上传。要接自动调试，在进程启动时赋值：

```kotlin
Feedback.reporter = FeedbackReporter { report ->
    // report.message 已经去掉 PrivateKey / PresharedKey。
    // 不要再附上原始配置。
}
```

实现类型是 `com.user.mywgclient.FeedbackReporter`。

## `build_aar.sh` 不再被应用使用

`android/scripts/build_aar.sh` 和 `make android-aar` 仍可以把 `pkg/wgmobile` 打成 AAR，那是 gomobile 绑定，给仍想要这份绑定的人用。Android 应用的 Gradle 工程不读取 `android/app/libs/wgmobile.aar`。没有 Go、gomobile 或 NDK 也可以编译安装这个应用。

iOS 仍使用 `pkg/wgmobile`，见 `platforms/ios/`。
