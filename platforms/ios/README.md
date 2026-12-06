# iOS / iPadOS 模板

面向 **Network Extension（Packet Tunnel）** 的示例代码与说明。桌面版 Fyne 客户端不能直接在 iOS 上创建 TUN。

## 目录

```
platforms/ios/
  Package.swift                  ← swift test（解析 / 节点 / 导出）
  INTEGRATION.md                 ← Network Extension 集成步骤
  README.md                      ← 本文件
  MyWGClientApp/                 ← SwiftUI 主 App 示例
    ContentView.swift            ← 节点列表、分享、二维码
    SubscriptionParser.swift
    NodeBook.swift
    NodeExport.swift
    VPNManager.swift
    MyWGClientApp.swift
  PacketTunnel/                  ← NE 扩展示例
    PacketTunnelProvider.swift
    Info.plist
    PacketTunnel.entitlements
```

Go 侧 gomobile API：`pkg/wgmobile`（`ParseConf` / `BuildUAPI` / `Start` / `Stop` / `Status` / `StatsJSON`）。本阶段不要求把它链进可运行的 App。

## 本阶段：节点管理与导出

主界面 `ContentView.swift` 可以：

1. 粘贴或下载订阅，解析成节点列表。本阶段 iOS 仍只导入 WireGuard（格式与 Phase 1 相同）。Clash、sing-box 和 vmess 等在 Android 与桌面端导入。
2. 选择、设为默认、删除，并记住自动重连开关。
3. 把当前节点写成 `.conf`，用系统分享面板交给官方 WireGuard。
4. 生成二维码，供官方 App「从二维码创建」扫描。二维码内容是完整配置，含私钥。
5. 打开 `wireguard://`。官方 App 没有公开的「用 URL 导入配置」接口，所以打不开时请改用分享或二维码。
6. 订阅刷新会显示「正在下载」和「正在解析」。失败时可以「复制错误详情」。本阶段不写 `feedback.log`，也不做 Network Extension 签名。反馈方式见仓库根 README 的「如何反馈问题」。

节点写在 App 的 Application Support `CownNodes/nodes.json`，不要提交真实配置。

解析和导出可以不签名、不连真机测试：

```bash
# 需要本机 Swift 工具链。Cloud VM 上若没有 swift，先安装 Swift 6。
swift test --package-path platforms/ios
```

`platforms/ios/Package.swift` 只编译解析、节点存储和导出。`ContentView.swift` 留在 App target 里，和这些文件放在同一个 target 即可，不必再 `import CownNodes`。

Network Extension 仍是未签名骨架，见 [INTEGRATION.md](./INTEGRATION.md)。本阶段不阻塞在完整隧道上。以后做 NE 时继续用 `PacketTunnel/`，签名必须在持有 Apple Developer 账号的 Mac 上完成。

## 快速开始

请阅读 **[INTEGRATION.md](./INTEGRATION.md)**，按顺序完成：

1. `gomobile bind` 生成 `WGMobile.xcframework`
2. Xcode 创建 App + Packet Tunnel 扩展
3. 嵌入 Framework 并调用
4. 配置签名、App Group、NE entitlements
5. 真机调试

## 限制摘要

- 必须使用 Network Extension，不能用纯 Go/Fyne
- 需要 Apple Developer 帐号与正确签名
- 本仓库不附带可直接运行的已签名 Xcode 工程
- 骨架默认未完成完整 packet 桥接；生产环境推荐 [WireGuardKit](https://git.zx2c4.com/wireguard-apple/)
