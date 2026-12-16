import AppKit
import UserNotifications

struct Notice: Decodable {
    let home, key, title, body: String
}

struct ResultMessage: Decodable {
    let message: String
    let canApprove: Bool
}

struct Request {
    let home, key: String

    // Launch Services starts us without the poller's environment. Use only
    // our sibling CLI, with the originating registry and literal arguments.
    func run(_ action: String) throws -> ResultMessage {
        let cli = Process()
        cli.executableURL = Bundle.main.bundleURL.deletingLastPathComponent().appendingPathComponent("paddock")
        cli.arguments = ["access", "__desktop", action, key]
        var env = ProcessInfo.processInfo.environment
        env["PADDOCK_HOME"] = home
        cli.environment = env
        let output = Pipe()
        cli.standardOutput = output
        cli.standardError = output
        try cli.run()
        let data = output.fileHandleForReading.readDataToEndOfFile()
        cli.waitUntilExit()
        guard cli.terminationStatus == 0 else {
            throw NSError(domain: "Paddock", code: Int(cli.terminationStatus),
                          userInfo: [NSLocalizedDescriptionKey: String(decoding: data, as: UTF8.self)])
        }
        return try JSONDecoder().decode(ResultMessage.self, from: data)
    }
}

@main
@MainActor
final class App: NSObject, NSApplicationDelegate, UNUserNotificationCenterDelegate {
    let center = UNUserNotificationCenter.current()
    var active = 0

    func applicationWillFinishLaunching(_ notification: Notification) {
        center.delegate = self
        let review = UNNotificationAction(identifier: "review", title: "Review & Approve…", options: [.foreground, .authenticationRequired])
        let ignore = UNNotificationAction(identifier: "ignore", title: "Ignore", options: [.authenticationRequired])
        center.setNotificationCategories([
            UNNotificationCategory(identifier: "access", actions: [review, ignore], intentIdentifiers: [])
        ])
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        switch CommandLine.arguments.dropFirst().first {
        case "--authorize":
            Task {
                do {
                    if try await center.requestAuthorization(options: [.alert]) {
                        print("Paddock notifications enabled.")
                        exit(0)
                    }
                    print("Enable Paddock in System Settings → Notifications.")
                } catch {
                    print("Unable to request notification permission: \(error.localizedDescription)")
                }
                exit(1)
            }
        case "--post":
            Task {
                do {
                    let settings = await center.notificationSettings()
                    let input = FileHandle.standardInput.readDataToEndOfFile()
                    let notices = try JSONDecoder().decode([Notice].self, from: input)
                    guard settings.authorizationStatus == .authorized, settings.alertSetting != .disabled else {
                        print("Paddock notifications are not enabled.")
                        exit(1)
                    }
                    for notice in notices {
                        let content = UNMutableNotificationContent()
                        content.title = notice.title
                        content.body = notice.body
                        content.categoryIdentifier = "access"
                        content.userInfo = ["home": notice.home, "key": notice.key]
                        try await center.add(UNNotificationRequest(identifier: UUID().uuidString, content: content, trigger: nil))
                    }
                    exit(0)
                } catch {
                    exit(1)
                }
            }
        default:
            // A click relaunches the bundle without arguments. Allow time for
            // the notification delegate callback, then quit if opened by hand.
            DispatchQueue.main.asyncAfter(deadline: .now() + 5) { self.quitIfIdle() }
        }
    }

    func quitIfIdle() {
        if active == 0 { NSApp.terminate(nil) }
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter,
        willPresent notification: UNNotification) async -> UNNotificationPresentationOptions {
        [.banner, .list]
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter,
        didReceive response: UNNotificationResponse) async {
        let content = response.notification.request.content
        guard content.categoryIdentifier == "access", let home = content.userInfo["home"] as? String,
              let key = content.userInfo["key"] as? String else { return }
        let request = Request(home: home, key: key)
        switch response.actionIdentifier {
        case UNNotificationDefaultActionIdentifier, "review":
            Task { @MainActor in await handle(request, action: "review") }
        case "ignore":
            Task { @MainActor in await handle(request, action: "ignore") }
        default:
            break
        }
    }

    func handle(_ request: Request, action: String) async {
        active += 1
        defer {
            active -= 1
            DispatchQueue.main.async { self.quitIfIdle() }
        }
        do {
            let result = try await Task.detached { try request.run(action) }.value
            guard action == "review", let choice = review(result) else { return }
            let outcome = try await Task.detached { try request.run(choice) }.value
            if choice == "approve" { inform(outcome.message) }
        } catch {
            inform(error.localizedDescription + "\n\nCheck paddock access inbox.")
        }
    }

    func review(_ result: ResultMessage) -> String? {
        let alert = NSAlert()
        alert.messageText = result.canApprove ? "Allow network access?" : "Approval unavailable"
        let scroll = NSTextView.scrollableTextView()
        scroll.frame.size = NSSize(width: 540, height: 340)
        let text = scroll.documentView as! NSTextView
        text.isEditable = false
        text.font = .monospacedSystemFont(ofSize: 12, weight: .regular)
        text.string = result.message
        alert.accessoryView = scroll
        alert.addButton(withTitle: "Cancel")
        alert.addButton(withTitle: "Ignore")
        if result.canApprove { alert.addButton(withTitle: "Approve") }
        NSApp.activate(ignoringOtherApps: true)
        switch alert.runModal() {
        case .alertSecondButtonReturn: return "ignore"
        case .alertThirdButtonReturn where result.canApprove: return "approve"
        default: return nil
        }
    }

    func inform(_ message: String) {
        let alert = NSAlert()
        alert.messageText = "Paddock network access"
        alert.informativeText = message
        NSApp.activate(ignoringOtherApps: true)
        alert.runModal()
    }

    static func main() {
        let app = NSApplication.shared
        let delegate = App()
        app.delegate = delegate
        withExtendedLifetime(delegate) { app.run() }
    }
}
