// swift-tools-version: 5.9
import PackageDescription

// Testable core for the iOS template. Xcode app targets should compile the
// same Swift files in MyWGClientApp; this package exists so `swift test` can
// run without a device or a signing team.
let package = Package(
    name: "CownNodes",
    products: [
        .library(name: "CownNodes", targets: ["CownNodes"]),
    ],
    targets: [
        .target(
            name: "CownNodes",
            path: "MyWGClientApp",
            exclude: [
                "ContentView.swift",
                "VPNManager.swift",
                "MyWGClientApp.swift",
                "Info.plist",
                "MyWGClient.entitlements",
            ],
            sources: [
                "SubscriptionParser.swift",
                "NodeBook.swift",
                "NodeExport.swift",
                "UxText.swift",
            ]
        ),
        .testTarget(
            name: "CownNodesTests",
            dependencies: ["CownNodes"],
            path: "Tests/CownNodesTests"
        ),
    ]
)
