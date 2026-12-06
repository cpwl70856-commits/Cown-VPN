import SwiftUI
import UIKit
import CoreImage.CIFilterBuiltins

/// Phase 1 iOS screen: manage WireGuard nodes and hand them to the official
/// WireGuard app. The Network Extension below is still a skeleton.
struct ContentView: View {
    @StateObject private var vpn = VPNManager()
    @State private var book = NodeBook()
    @State private var statusText = "未连接"
    @State private var message = ""
    @State private var pasteText = ""
    @State private var subscriptionURL = ""
    @State private var lastSubUpdate = ""
    @State private var showPaste = false
    @State private var showSubscribe = false
    @State private var shareItem: ShareFile?
    @State private var qrNode: WgNode?

    private var storeDirectory: URL {
        FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("CownNodes", isDirectory: true)
    }

    var body: some View {
        NavigationStack {
            List {
                Section("状态") {
                    Text(statusText)
                        .foregroundStyle(vpn.isConnected ? .green : .secondary)
                    if !message.isEmpty {
                        Text(message).font(.footnote).foregroundStyle(.orange)
                        if message.contains("失败") || message.contains("无法解析") || message.contains("缺少") {
                            Button("复制错误详情") {
                                UIPasteboard.general.string = message
                            }
                            .font(.footnote)
                        }
                    }
                    Button(vpn.isConnected ? "断开" : "连接当前节点") {
                        Task { await toggleConnect() }
                    }
                    .disabled(book.selectedOrDefault() == nil && !vpn.isConnected)
                    Toggle("断线自动重连", isOn: autoReconnect)
                    Text("本阶段连接仍走仓库里的 Network Extension 骨架。要把节点用在真机上，请用下面的分享或二维码交给官方 WireGuard。")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }

                Section("添加节点") {
                    Button("粘贴配置") { showPaste = true }
                    Button("订阅链接") { showSubscribe = true }
                    Button("刷新订阅") { Task { await refreshSavedSubscription() } }
                    if !lastSubUpdate.isEmpty {
                        Text("上次订阅更新：\(lastSubUpdate)")
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                    }
                    Text("本阶段 iOS 仍导入 WireGuard：wg-quick、多段配置、Base64、vpn:// 和 wireguard://。多协议订阅请用 Android 或桌面端。订阅只从你填写的地址下载。刷新不会上传日志。")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }

                Section("节点") {
                    if book.nodes.isEmpty {
                        Text("还没有节点。")
                            .foregroundStyle(.secondary)
                    }
                    ForEach(book.nodes) { node in
                        VStack(alignment: .leading, spacing: 4) {
                            HStack {
                                Text(node.name).font(.headline)
                                if node.id == book.selectedId { Text("当前").font(.caption).foregroundStyle(.teal) }
                                if node.id == book.defaultId { Text("默认").font(.caption).foregroundStyle(.secondary) }
                            }
                            Text(node.endpoint.isEmpty ? "—" : node.endpoint)
                                .font(.subheadline)
                                .foregroundStyle(.secondary)
                            HStack {
                                Button("选择") { select(node) }
                                Button("默认") { update(book.withDefault(node.id)); message = "已把「\(node.name)」设为默认" }
                                Button("分享") { export(node) }
                                Button("二维码") { qrNode = node }
                            }
                            .buttonStyle(.borderless)
                            .font(.subheadline)
                        }
                        .padding(.vertical, 4)
                        .swipeActions {
                            Button("删除", role: .destructive) { update(book.deleted(node.id)) }
                        }
                    }
                }
            }
            .navigationTitle("Cown VPN")
            .toolbar {
                if let node = book.selectedOrDefault() {
                    Button("分享") { export(node) }
                }
            }
            .sheet(isPresented: $showPaste) { pasteSheet }
            .sheet(isPresented: $showSubscribe) { subscribeSheet }
            .sheet(item: $shareItem) { item in
                ShareSheet(items: [item.url])
            }
            .sheet(item: $qrNode) { node in
                qrSheet(node)
            }
            .onAppear {
                book = NodeStore.load(in: storeDirectory)
                lastSubUpdate = UserDefaults.standard.string(forKey: Self.subAtKey) ?? ""
                Task {
                    await vpn.refreshStatus()
                    statusText = connectionMark(vpn.isConnected ? "connected" : "disconnected")
                }
            }
        }
    }

    private var autoReconnect: Binding<Bool> {
        Binding(
            get: { book.autoReconnect },
            set: { on in update(NodeBook(selectedId: book.selectedId, defaultId: book.defaultId, autoReconnect: on, nodes: book.nodes)) }
        )
    }

    private var pasteSheet: some View {
        NavigationStack {
            TextEditor(text: $pasteText)
                .font(.system(.footnote, design: .monospaced))
                .padding()
                .navigationTitle("粘贴配置")
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) { Button("取消") { showPaste = false } }
                    ToolbarItem(placement: .confirmationAction) {
                        Button("导入") {
                            importText(pasteText, source: "粘贴")
                            showPaste = false
                        }
                    }
                }
        }
    }

    private var subscribeSheet: some View {
        NavigationStack {
            Form {
                TextField("https://example.com/wg-sub", text: $subscriptionURL)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
            }
            .navigationTitle("订阅链接")
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("取消") { showSubscribe = false } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("下载") {
                        let url = subscriptionURL
                        showSubscribe = false
                        Task { await fetchSubscription(url) }
                    }
                }
            }
        }
    }

    private func qrSheet(_ node: WgNode) -> some View {
        NavigationStack {
            VStack(spacing: 16) {
                if let image = qrImage(NodeExport.qrPayload(node)) {
                    Image(uiImage: image).interpolation(.none).resizable().scaledToFit().frame(maxWidth: 280)
                }
                Text("用官方 WireGuard 的「从二维码创建」扫描。二维码里含有私钥，不要截图外传。")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                Button("打开官方 WireGuard") { openWireGuard() }
            }
            .padding()
            .navigationTitle(node.name)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("完成") { qrNode = nil } } }
        }
    }

    private func importText(_ text: String, source: String, refresh: Bool = false) {
        switch parseSubscription(text) {
        case let .err(error):
            message = error
        case let .ok(nodes, skipped, _):
            if refresh {
                update(book.refreshed(nodes))
            } else {
                update(book.added(nodes))
            }
            var note = "已从\(source)导入 \(nodes.count) 个节点"
            if skipped > 0 { note += "，跳过 \(skipped) 个" }
            message = note
        }
    }

    private func fetchSubscription(_ raw: String, refresh: Bool = false) async {
        if let error = subscriptionURLError(raw) {
            message = error
            return
        }
        guard let url = URL(string: raw.trimmingCharacters(in: .whitespacesAndNewlines)) else {
            message = "订阅地址无效"
            return
        }
        message = subscriptionPhaseText("download")
        do {
            var request = URLRequest(url: url, timeoutInterval: 20)
            request.setValue("CownVPN/0.1", forHTTPHeaderField: "User-Agent")
            let (data, response) = try await URLSession.shared.data(for: request)
            if let http = response as? HTTPURLResponse, !(200...299).contains(http.statusCode) {
                message = subscriptionFailureText("订阅下载失败：服务器返回 \(http.statusCode)")
                return
            }
            guard let body = String(data: data, encoding: .utf8), !body.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
                message = subscriptionFailureText("订阅内容为空")
                return
            }
            message = subscriptionPhaseText("parse")
            importText(body, source: refresh ? "订阅刷新" : "订阅", refresh: refresh)
            if message.hasPrefix("已从") {
                rememberSubscription(raw, updated: true)
            } else if message.contains("无法解析") || message.contains("缺少") || message.contains("失败") {
                message = subscriptionFailureText(message)
            }
        } catch {
            message = subscriptionFailureText("订阅下载失败：请检查网络和链接")
        }
    }

    private func refreshSavedSubscription() async {
        let saved = UserDefaults.standard.string(forKey: Self.subURLKey) ?? subscriptionURL
        if saved.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            message = "还没有保存订阅链接。请先用「订阅链接」导入一次，之后就可以刷新，并看到上次更新时间。"
            return
        }
        await fetchSubscription(saved, refresh: true)
    }

    private func rememberSubscription(_ url: String, updated: Bool) {
        UserDefaults.standard.set(url, forKey: Self.subURLKey)
        if updated {
            let stamp = DateFormatter.localizedString(from: Date(), dateStyle: .short, timeStyle: .short)
            UserDefaults.standard.set(stamp, forKey: Self.subAtKey)
            lastSubUpdate = stamp
        }
    }

    private func select(_ node: WgNode) {
        update(book.withSelected(node.id))
        message = "已选择「\(node.name)」"
    }

    private func export(_ node: WgNode) {
        do {
            let url = try NodeExport.writeConf(node, to: storeDirectory.appendingPathComponent("export", isDirectory: true))
            shareItem = ShareFile(url: url)
            message = "已生成 \(url.lastPathComponent)。在分享面板里选择官方 WireGuard。"
        } catch {
            message = "导出失败：\(error.localizedDescription)"
        }
    }

    private func openWireGuard() {
        let url = NodeExport.wireGuardLaunchURL()
        UIApplication.shared.open(url) { ok in
            if !ok {
                message = "未能打开官方 WireGuard。请用分享把 .conf 交给它，或让它扫描二维码。"
            }
        }
    }

    private func toggleConnect() async {
        if vpn.isConnected {
            await vpn.disconnect()
            statusText = connectionMark("disconnected")
            return
        }
        guard let node = book.selectedOrDefault() else {
            message = "没有可连接的节点。请先导入，或把配置分享到官方 WireGuard。"
            statusText = connectionMark("disconnected")
            return
        }
        statusText = connectionMark("connecting")
        do {
            try vpn.saveConfig(node.configText)
            try await vpn.connect()
            statusText = connectionMark("connected")
            message = ""
        } catch {
            statusText = connectionMark("failed")
            message = "连接失败：\(error.localizedDescription)。若尚未签名 Network Extension，请改用分享或二维码，把节点交给官方 WireGuard。可以复制这段说明后反馈，本阶段不会上传。"
        }
    }

    private func update(_ next: NodeBook) {
        book = next
        do {
            try NodeStore.save(book, in: storeDirectory)
        } catch {
            message = "保存节点失败：\(error.localizedDescription)"
        }
    }

    private func qrImage(_ text: String) -> UIImage? {
        let filter = CIFilter.qrCodeGenerator()
        filter.message = Data(text.utf8)
        filter.correctionLevel = "M"
        guard let output = filter.outputImage else { return nil }
        let scaled = output.transformed(by: CGAffineTransform(scaleX: 8, y: 8))
        let context = CIContext()
        guard let cg = context.createCGImage(scaled, from: scaled.extent) else { return nil }
        return UIImage(cgImage: cg)
    }
}

private extension ContentView {
    static let subURLKey = "cown.subscriptionURL"
    static let subAtKey = "cown.subscriptionUpdatedAt"
}

private struct ShareFile: Identifiable {
    let id = UUID()
    let url: URL
}

private struct ShareSheet: UIViewControllerRepresentable {
    let items: [Any]
    func makeUIViewController(context: Context) -> UIActivityViewController {
        UIActivityViewController(activityItems: items, applicationActivities: nil)
    }
    func updateUIViewController(_ controller: UIActivityViewController, context: Context) {}
}

#Preview {
    ContentView()
}
