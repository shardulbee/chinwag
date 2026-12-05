import Foundation

/// Chinwag: Parakeet and Cohere transcription on 127.0.0.1:3212, run by launchd (scripts/service).
@main
enum Service {
    static func main() {
        let library = URL(fileURLWithPath: CommandLine.arguments[0]).resolvingSymlinksInPath()
            .deletingLastPathComponent().appending(path: "lib")
        let port = UInt16(ProcessInfo.processInfo.environment["CHINWAG_PORT"] ?? "") ?? 3212 // tests use another
        let engine = TranscriptionEngine(), server = TranscriptionHTTPServer(engine: engine, port: port)
        do { try server.start() } catch {
            log("cannot listen on 127.0.0.1:\(port): \(error)"); exit(1)
        }
        engine.start(modelsDirectory: ModelInstaller.directory, libraryURL: library)
        ModelInstaller.start()
        log("serving on 127.0.0.1:\(port)")
        signal(SIGTERM, SIG_IGN)
        let stop = DispatchSource.makeSignalSource(signal: SIGTERM, queue: .main)
        stop.setEventHandler { server.stop(); engine.shutdown(); exit(0) }
        stop.resume()
        dispatchMain()
    }
}
