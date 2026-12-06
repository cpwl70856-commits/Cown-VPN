import Foundation

public struct WgNode: Codable, Equatable, Identifiable {
    public var id: String
    public var name: String
    public var configText: String
    public var endpoint: String
    public var updatedAt: Double
    public var latencyMs: Int?

    enum CodingKeys: String, CodingKey {
        case id, name, endpoint, updatedAt, latencyMs
        case configText = "config"
    }

    public init(id: String, name: String, configText: String, endpoint: String, updatedAt: Double, latencyMs: Int?) {
        self.id = id
        self.name = name
        self.configText = configText
        self.endpoint = endpoint
        self.updatedAt = updatedAt
        self.latencyMs = latencyMs
    }
}

public struct NodeBook: Codable, Equatable {
    public var selectedId: String
    public var defaultId: String
    public var autoReconnect: Bool
    public var nodes: [WgNode]

    public init(selectedId: String = "", defaultId: String = "", autoReconnect: Bool = false, nodes: [WgNode] = []) {
        self.selectedId = selectedId
        self.defaultId = defaultId
        self.autoReconnect = autoReconnect
        self.nodes = nodes
    }

    public func selectedOrDefault() -> WgNode? {
        nodes.first { $0.id == selectedId } ?? nodes.first { $0.id == defaultId } ?? nodes.first
    }

    public func added(_ incoming: [ParsedNode], now: Double = Date().timeIntervalSince1970, newId: (Int) -> String = { _ in UUID().uuidString }) -> NodeBook {
        if incoming.isEmpty { return self }
        var names = Set(nodes.map(\.name))
        let created: [WgNode] = incoming.enumerated().map { index, node in
            var name = node.name.isEmpty ? "节点 \(nodes.count + index + 1)" : node.name
            let base = name
            var n = 2
            while !names.insert(name).inserted {
                name = "\(base) \(n)"
                n += 1
            }
            return WgNode(id: newId(index), name: name, configText: node.configText, endpoint: node.endpoint, updatedAt: now, latencyMs: nil)
        }
        let first = created[0].id
        return NodeBook(
            selectedId: first,
            defaultId: nodes.isEmpty || defaultId.isEmpty ? first : defaultId,
            autoReconnect: autoReconnect,
            nodes: nodes + created
        )
    }

    /// Updates nodes that share a name and appends the rest. Local-only nodes stay.
    public func refreshed(_ incoming: [ParsedNode], now: Double = Date().timeIntervalSince1970, newId: (Int) -> String = { _ in UUID().uuidString }) -> NodeBook {
        if incoming.isEmpty { return self }
        var used = Set<String>()
        let replaced: [WgNode] = nodes.map { old in
            guard let inc = incoming.first(where: { !$0.name.isEmpty && $0.name == old.name && !used.contains($0.name) }) else {
                return old
            }
            used.insert(inc.name)
            return WgNode(id: old.id, name: inc.name, configText: inc.configText, endpoint: inc.endpoint, updatedAt: now, latencyMs: old.latencyMs)
        }
        let extras = incoming.filter { $0.name.isEmpty || !used.contains($0.name) }
        let base = NodeBook(selectedId: selectedId, defaultId: defaultId, autoReconnect: autoReconnect, nodes: replaced)
        if extras.isEmpty { return base }
        let grown = base.added(extras, now: now, newId: newId)
        if !selectedId.isEmpty, grown.nodes.contains(where: { $0.id == selectedId }) {
            return NodeBook(selectedId: selectedId, defaultId: grown.defaultId, autoReconnect: grown.autoReconnect, nodes: grown.nodes)
        }
        return grown
    }

    public func renamed(_ id: String, name: String) -> NodeBook {
        let clean = name.trimmingCharacters(in: .whitespacesAndNewlines)
        if clean.isEmpty { return self }
        return NodeBook(selectedId: selectedId, defaultId: defaultId, autoReconnect: autoReconnect, nodes: nodes.map { node in
            guard node.id == id else { return node }
            var copy = node
            copy.name = String(clean.prefix(64))
            return copy
        })
    }

    public func deleted(_ id: String) -> NodeBook {
        let rest = nodes.filter { $0.id != id }
        var selected = selectedId
        var def = defaultId
        if def == id { def = rest.first?.id ?? "" }
        if selected == id || !rest.contains(where: { $0.id == selected }) {
            selected = rest.first { $0.id == def }?.id ?? rest.first?.id ?? ""
        }
        return NodeBook(selectedId: selected, defaultId: def, autoReconnect: autoReconnect, nodes: rest)
    }

    public func withSelected(_ id: String) -> NodeBook {
        guard nodes.contains(where: { $0.id == id }) else { return self }
        return NodeBook(selectedId: id, defaultId: defaultId, autoReconnect: autoReconnect, nodes: nodes)
    }

    public func withDefault(_ id: String) -> NodeBook {
        guard nodes.contains(where: { $0.id == id }) else { return self }
        return NodeBook(selectedId: selectedId, defaultId: id, autoReconnect: autoReconnect, nodes: nodes)
    }

    public func load(from url: URL) -> NodeBook {
        guard let data = try? Data(contentsOf: url) else { return self }
        return (try? JSONDecoder().decode(NodeBook.self, from: data)) ?? self
    }

    public func save(to url: URL) throws {
        let data = try JSONEncoder().encode(self)
        try data.write(to: url, options: .atomic)
    }
}

public enum NodeStore {
    public static func fileURL(in directory: URL) -> URL {
        directory.appendingPathComponent("nodes.json")
    }

    public static func load(in directory: URL) -> NodeBook {
        let url = fileURL(in: directory)
        guard let data = try? Data(contentsOf: url),
              let book = try? JSONDecoder().decode(NodeBook.self, from: data) else {
            return NodeBook()
        }
        return book
    }

    public static func save(_ book: NodeBook, in directory: URL) throws {
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        try book.save(to: fileURL(in: directory))
    }
}
