import Foundation
import Darwin

@main
enum HeadlessHost {
    static func main() throws {
        guard CommandLine.arguments.count == 3 else {
            fputs("usage: dictation-host MODEL_DIRECTORY LIBRARY_PATH\n", stderr)
            exit(64)
        }
        let engine = TranscriptionEngine()
        let port = UInt16(ProcessInfo.processInfo.environment["DICTATION_PORT"] ?? "3220")!
        let server = TranscriptionHTTPServer(engine: engine, port: port)
        try server.start()
        engine.start(modelsDirectory: URL(fileURLWithPath: CommandLine.arguments[1]),
                     libraryURL: URL(fileURLWithPath: CommandLine.arguments[2]), idleSeconds: 60)
        let stopped = DispatchSemaphore(value: 0)
        var sources: [DispatchSourceSignal] = []
        for sig in [SIGTERM, SIGINT] {
            signal(sig, SIG_IGN)
            let source = DispatchSource.makeSignalSource(signal: sig, queue: .global())
            source.setEventHandler { stopped.signal() }
            source.resume(); sources.append(source)
        }
        stopped.wait()
        server.stop(); engine.shutdown()
        sources.forEach { $0.cancel() }
    }
}
