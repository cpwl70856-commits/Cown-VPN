import Foundation

public enum NodeExport {
    /// Writes a `.conf` the official WireGuard app can import from the share sheet.
    /// The file contains the private key because that is what WireGuard imports.
    /// Do not put this file in git or in a feedback report.
    public static func writeConf(_ node: WgNode, to directory: URL) throws -> URL {
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        let safe = node.name.map { ch -> Character in
            if ch.isLetter || ch.isNumber || ch == "-" || ch == "_" { return ch }
            return "_"
        }
        let stem = String(safe).trimmingCharacters(in: CharacterSet(charactersIn: "_"))
        let name = (stem.isEmpty ? "cown" : String(stem.prefix(48))) + ".conf"
        let url = directory.appendingPathComponent(name)
        try node.configText.write(to: url, atomically: true, encoding: .utf8)
        return url
    }

    /// Text to encode as a QR code. The official WireGuard app scans this wg-quick text.
    public static func qrPayload(_ node: WgNode) -> String { node.configText }

    /// Launches the official WireGuard iOS app when it is installed.
    /// That app has no documented URL that imports a config, so the user still
    /// imports via the share sheet or by scanning [qrPayload].
    public static func wireGuardLaunchURL() -> URL { URL(string: "wireguard://")! }
}

public enum FeedbackRedaction {
    /// Strips private-key lines before anything is logged. There is no uploader in this phase.
    public static func redact(_ message: String) -> String {
        let trimmed = message.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty { return "" }
        let pattern = #"(?i)(PrivateKey|PresharedKey)\s*=\s*\S+"#
        let hidden = message.replacingOccurrences(of: pattern, with: "$1 = [已隐藏]", options: .regularExpression)
        if hidden.contains("[Interface]") || hidden.contains("[interface]") {
            return "配置内容已隐藏（报告里不包含完整配置或私钥）"
        }
        return hidden
    }
}
