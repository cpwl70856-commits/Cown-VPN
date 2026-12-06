import Foundation

/// Short status and subscription phrases shared by the iOS screen.
/// Logs stay on the device. This phase does not upload them.
/// To report a problem, copy the on-screen error and paste it into a GitHub Issue.
/// Use the same template as Android and desktop: time, platform, action, error, and what you did.
public func subscriptionPhaseText(_ phase: String) -> String {
    switch phase {
    case "parse":
        return "正在解析订阅…"
    default:
        return "正在下载订阅…完成后会继续解析。"
    }
}

public func subscriptionFailureText(_ message: String) -> String {
    let trimmed = message.trimmingCharacters(in: .whitespacesAndNewlines)
    let base = trimmed.isEmpty ? "订阅刷新失败" : trimmed
    if base.contains("重试刷新") || (base.contains("刷新订阅") && base.contains("重试")) {
        return base
    }
    return base + "\n可以点「刷新订阅」重试。说明只留在本机，本阶段不会上传。可以复制后贴到 GitHub Issue。"
}

public func connectionMark(_ status: String) -> String {
    switch status {
    case "connected":
        return "● 已连接"
    case "connecting":
        return "◐ 正在连接"
    case "failed":
        return "✕ 连接失败"
    default:
        return "○ 未连接"
    }
}
