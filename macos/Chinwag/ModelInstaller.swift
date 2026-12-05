import CryptoKit
import Foundation

/// Puts both models in `directory`, each verified by size and SHA-256 and marked with a `.sha256` file that the
/// engine waits for. Files already there are kept; a failed download is retried a minute later.
enum ModelInstaller {
    static let directory = FileManager.default.homeDirectoryForCurrentUser
        .appending(path: ".local/share/chinwag/models", directoryHint: .isDirectory)

    static func start() {
        Task.detached(priority: .utility) {
            for spec in ModelSpec.available {
                while true {
                    do { try await install(spec); break } catch {
                        log("model \(spec.id): \(error.localizedDescription); retrying in 60 s")
                        try? await Task.sleep(for: .seconds(60))
                    }
                }
            }
        }
    }

    private static func install(_ spec: ModelSpec) async throws {
        let manager = FileManager.default
        let model = directory.appending(path: spec.filename), marker = model.appendingPathExtension("sha256")
        try manager.createDirectory(at: directory, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        func size(_ url: URL) -> Int64? { (try? manager.attributesOfItem(atPath: url.path))?[.size] as? Int64 }
        let saved = try? String(contentsOf: marker, encoding: .utf8).trimmingCharacters(in: .whitespacesAndNewlines)
        if size(model) == spec.bytes, saved == spec.sha256 { return }
        if try size(model) != spec.bytes || digest(model) != spec.sha256 {
            log("model \(spec.id): downloading \(spec.bytes / 1_000_000) MB")
            try? manager.removeItem(at: marker)
            let (download, response) = try await URLSession.shared.download(from: spec.url)
            defer { try? manager.removeItem(at: download) }
            guard (response as? HTTPURLResponse)?.statusCode == 200, size(download) == spec.bytes,
                  try digest(download) == spec.sha256 else { throw URLError(.badServerResponse) }
            try? manager.removeItem(at: model)
            try manager.moveItem(at: download, to: model)
        }
        try spec.sha256.write(to: marker, atomically: true, encoding: .utf8)
        for url in [model, marker] { try manager.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path) }
        log("model \(spec.id): ready on disk")
    }

    private static func digest(_ file: URL) throws -> String {
        let handle = try FileHandle(forReadingFrom: file)
        defer { try? handle.close() }
        var hasher = SHA256()
        while let data = try handle.read(upToCount: 8 << 20), !data.isEmpty { hasher.update(data: data) }
        return hasher.finalize().map { String(format: "%02x", $0) }.joined()
    }
}

func log(_ message: String) {
    FileHandle.standardError.write(Data("\(ISO8601DateFormatter().string(from: Date())) \(message)\n".utf8))
}
