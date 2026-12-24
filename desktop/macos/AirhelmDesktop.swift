import AppKit
import CoreImage
import Foundation
import UserNotifications
import WebKit

// MARK: - Localization (Auto-detects macOS system & per-app language)

private let isChineseUI: Bool = {
    if let lang = Locale.preferredLanguages.first?.lowercased() {
        return lang.hasPrefix("zh")
    }
    return false
}()

private func L(_ zh: String, _ en: String) -> String {
    return isChineseUI ? zh : en
}

// MARK: - Models

struct UpRuntimeState: Decodable {
    let pid: Int
    let webUrl: String
    let mobileUrl: String?
    let tunnelMode: String?
    let tunnelNote: String?
    let updatedAt: String?
}

struct PairPayload: Decodable {
    let pairUrl: String
    let shortCode: String
    let code: String
    let expiresSec: Int
    let expiresAt: Int64
    let hostname: String
    let deviceId: String
    let serverUrl: String
}

struct UpdateCheckPayload: Decodable {
    let currentVersion: String?
    let latestVersion: String?
    let hasUpdate: Bool?
    let error: String?
}

// MARK: - Helpers

private func defaultLocalURL() -> String {
    return ["http", "://127.0.0.1:6790"].joined()
}

private func httpSchemePrefix() -> String {
    return ["http", "://"].joined()
}

private func httpsSchemePrefix() -> String {
    return ["https", "://"].joined()
}

private func appBundleVersion() -> String {
    if let short = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String, !short.isEmpty {
        let clean = short
            .replacingOccurrences(of: "-dirty", with: "")
            .trimmingCharacters(in: .whitespacesAndNewlines)
        if !clean.isEmpty {
            return clean.hasPrefix("v") ? clean : "v\(clean)"
        }
    }
    return "v1.5.0"
}

private final class UpdateProgressPanel {
    private let window: NSWindow
    private let label: NSTextField
    private let spinner: NSProgressIndicator

    init(message: String) {
        let width: CGFloat = 280
        let height: CGFloat = 76
        let screenFrame = NSScreen.main?.visibleFrame ?? NSRect(x: 0, y: 0, width: 1440, height: 900)
        let originX = screenFrame.origin.x + floor((screenFrame.width - width) / 2.0)
        let originY = screenFrame.origin.y + floor((screenFrame.height - height) / 2.0)

        window = NSWindow(
            contentRect: NSRect(x: originX, y: originY, width: width, height: height),
            styleMask: [.titled],
            backing: .buffered,
            defer: false
        )
        window.title = "Airhelm"
        window.isReleasedWhenClosed = false
        window.level = .floating

        let content = NSView(frame: NSRect(x: 0, y: 0, width: width, height: height))
        spinner = NSProgressIndicator(frame: NSRect(x: 22, y: 26, width: 22, height: 22))
        spinner.style = .spinning
        spinner.controlSize = .small
        spinner.startAnimation(nil)
        content.addSubview(spinner)

        label = NSTextField(labelWithString: message)
        label.font = NSFont.systemFont(ofSize: 13, weight: .medium)
        label.frame = NSRect(x: 54, y: 27, width: width - 72, height: 20)
        label.lineBreakMode = .byTruncatingTail
        content.addSubview(label)

        window.contentView = content
    }

    func show() {
        NSApp.activate(ignoringOtherApps: true)
        window.center()
        window.makeKeyAndOrderFront(nil)
    }

    func close() {
        spinner.stopAnimation(nil)
        window.orderOut(nil)
    }
}

private func isLoopbackAddress(_ raw: String) -> Bool {
    guard let u = URL(string: raw.trimmingCharacters(in: .whitespacesAndNewlines)),
          let host = u.host?.lowercased() else {
        return false
    }
    return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

private func sameHostAndPort(_ a: URL, _ b: URL) -> Bool {
    guard let ha = a.host?.lowercased(), let hb = b.host?.lowercased() else { return false }
    let pa = a.port ?? (a.scheme?.lowercased() == "https" ? 443 : 80)
    let pb = b.port ?? (b.scheme?.lowercased() == "https" ? 443 : 80)
    return ha == hb && pa == pb
}

private func cleanOutputMessage(_ raw: String) -> String {
    var msg = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    msg = msg.replacingOccurrences(of: "`", with: "")
    if let range = msg.range(of: " (Get ") {
        msg = String(msg[..<range.lowerBound])
    }
    if msg.count > 180 {
        msg = String(msg.prefix(178)) + "…"
    }
    return msg
}

private func escapeHTML(_ text: String) -> String {
    return text
        .replacingOccurrences(of: "&", with: "&amp;")
        .replacingOccurrences(of: "<", with: "&lt;")
        .replacingOccurrences(of: ">", with: "&gt;")
        .replacingOccurrences(of: "\"", with: "&quot;")
}

private func makeQRCodeDataURL(from string: String, size: CGFloat) -> String? {
    guard let data = string.data(using: .utf8),
          let filter = CIFilter(name: "CIQRCodeGenerator") else {
        return nil
    }
    filter.setValue(data, forKey: "inputMessage")
    filter.setValue("M", forKey: "inputCorrectionLevel")
    guard let ciImage = filter.outputImage else { return nil }

    let extent = ciImage.extent.integral
    guard extent.width > 0, extent.height > 0 else { return nil }
    let scale = max(1.0, floor(size / max(extent.width, extent.height)))
    let transformed = ciImage.transformed(by: CGAffineTransform(scaleX: scale, y: scale))
    let context = CIContext(options: nil)
    guard let cgImage = context.createCGImage(transformed, from: transformed.extent) else {
        return nil
    }
    let rep = NSBitmapImageRep(cgImage: cgImage)
    guard let pngData = rep.representation(using: .png, properties: [:]) else {
        return nil
    }
    return "data:image/png;base64," + pngData.base64EncodedString()
}

// MARK: - Weak WKScriptMessageHandler Proxy

private final class WeakScriptMessageHandler: NSObject, WKScriptMessageHandler {
    weak var target: WKScriptMessageHandler?
    init(_ target: WKScriptMessageHandler) {
        self.target = target
    }
    func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage) {
        target?.userContentController(userContentController, didReceive: message)
    }
}

// MARK: - Main Console Window (WKWebView + Desktop Bridge + Offline Fallback)

final class ConsoleWindowController: NSWindowController, NSWindowDelegate, WKUIDelegate, WKNavigationDelegate, WKScriptMessageHandler {
    private var webView: WKWebView!
    private var loadedBaseURL: URL?
    private var lastRequestedURL: URL?
    private var isShowingFallback = false
    private var checkedAssetFingerprint = false

    private let onBridgeAction: (_ action: String, _ payload: [String: Any], _ reply: @escaping ([String: Any]) -> Void) -> Void

    init(onBridgeAction: @escaping (_ action: String, _ payload: [String: Any], _ reply: @escaping ([String: Any]) -> Void) -> Void) {
        self.onBridgeAction = onBridgeAction
        let screenFrame = NSScreen.main?.visibleFrame ?? NSRect(x: 0, y: 0, width: 1440, height: 900)
        let targetWidth = min(1180, max(900, floor(screenFrame.width * 0.80)))
        let targetHeight = min(780, max(600, floor(screenFrame.height * 0.84)))
        let originX = screenFrame.origin.x + floor((screenFrame.width - targetWidth) / 2.0)
        let originY = screenFrame.origin.y + floor((screenFrame.height - targetHeight) / 2.0)

        let window = NSWindow(
            contentRect: NSRect(x: originX, y: originY, width: targetWidth, height: targetHeight),
            styleMask: [.titled, .closable, .miniaturizable, .resizable],
            backing: .buffered,
            defer: false
        )
        window.title = "Airhelm"
        window.minSize = NSSize(width: 820, height: 540)
        window.isReleasedWhenClosed = false
        window.setFrameAutosaveName("AirhelmConsoleMainWindow")
        super.init(window: window)
        window.delegate = self
        setupWebView()
    }

    required init?(coder: NSCoder) { nil }

    private func setupWebView() {
        guard let root = window?.contentView else { return }

        let contentController = WKUserContentController()
        let bridgeJS = """
        (function() {
          if (window.airhelmDesktop) return;
          var seq = 0;
          var pending = Object.create(null);
          window.__airhelmDesktopResolve = function(id, res) {
            var entry = pending[id];
            if (!entry) return;
            delete pending[id];
            entry.resolve(res);
          };
          function invoke(action, payload) {
            return new Promise(function(resolve) {
              var id = 'cb_' + (++seq);
              pending[id] = { resolve: resolve };
              window.webkit.messageHandlers.airhelmDesktop.postMessage({
                id: id,
                action: action,
                payload: payload || {}
              });
            });
          }
          window.airhelmDesktop = {
            getState: function() { return invoke('getState'); },
            probeAndSaveServer: function(serverUrl, enrollToken, redirectPath, allowInsecureHttp) {
              return invoke('probeAndSaveServer', { serverUrl: serverUrl || '', enrollToken: enrollToken || '', redirectPath: redirectPath || '', allowInsecureHttp: Boolean(allowInsecureHttp) });
            },
            saveTunnelConfig: function(tunnelMode, cloudflaredToken, publicUrl, cloudflaredTunnel) {
              return invoke('saveTunnelConfig', { tunnelMode: tunnelMode || '', cloudflaredToken: cloudflaredToken || '', publicUrl: publicUrl || '', cloudflaredTunnel: cloudflaredTunnel || '' });
            },
            requestPairCode: function() { return invoke('requestPairCode'); },
            syncLocale: function(lang) { invoke('syncLocale', { lang: lang || '' }); },
            retryLoad: function() { return invoke('retryLoad'); },
            getNotificationPermission: function() { return invoke('getNotificationPermission'); },
            requestNotificationPermission: function() { return invoke('requestNotificationPermission'); },
            showNotification: function(title, body, tag) {
              return invoke('showNotification', { title: title || 'Airhelm', body: body || '', tag: tag || '' });
            },
            openNotificationSettings: function() { return invoke('openNotificationSettings'); }
          };
        })();
        """
        let script = WKUserScript(source: bridgeJS, injectionTime: .atDocumentStart, forMainFrameOnly: true)
        contentController.addUserScript(script)
        contentController.add(WeakScriptMessageHandler(self), name: "airhelmDesktop")

        let config = WKWebViewConfiguration()
        config.websiteDataStore = .default()
        config.userContentController = contentController
        config.preferences.javaScriptCanOpenWindowsAutomatically = true

        webView = WKWebView(frame: root.bounds, configuration: config)
        webView.autoresizingMask = [.width, .height]
        webView.uiDelegate = self
        webView.navigationDelegate = self
        webView.allowsBackForwardNavigationGestures = true
        root.addSubview(webView)
    }

    private func currentWebAssetFingerprint() -> String {
        var parts = [appBundleVersion()]
        if let bundleExec = Bundle.main.executablePath {
            let corePath = URL(fileURLWithPath: bundleExec).deletingLastPathComponent().appendingPathComponent("airhelm").path
            if let attrs = try? FileManager.default.attributesOfItem(atPath: corePath) {
                let size = (attrs[.size] as? NSNumber)?.int64Value ?? 0
                let mtime = Int64((attrs[.modificationDate] as? Date)?.timeIntervalSince1970 ?? 0)
                parts.append("\(size)-\(mtime)")
            }
        }
        return parts.joined(separator: ":")
    }

    func open(urlString: String, path: String? = nil, forceReload: Bool = false) {
        let baseTrimmed = urlString.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        let fullString: String
        if let p = path, !p.isEmpty {
            let normPath = p.hasPrefix("/") ? p : "/\(p)"
            fullString = baseTrimmed + normPath
        } else {
            fullString = baseTrimmed
        }
        guard let targetURL = URL(string: fullString),
              let baseURL = URL(string: baseTrimmed) else {
            return
        }

        let hostChanged = loadedBaseURL == nil || !sameHostAndPort(loadedBaseURL!, baseURL)
        let shouldLoad = forceReload || hostChanged || isShowingFallback || path != nil
        if shouldLoad {
            loadedBaseURL = baseURL
            lastRequestedURL = targetURL
            isShowingFallback = false

            var needsCachePurge = false
            if !checkedAssetFingerprint {
                checkedAssetFingerprint = true
                let key = "AirhelmLastWebAssetFingerprint"
                let currentFP = currentWebAssetFingerprint()
                let lastFP = UserDefaults.standard.string(forKey: key)
                if lastFP != currentFP {
                    needsCachePurge = true
                    UserDefaults.standard.set(currentFP, forKey: key)
                }
            }

            let policy: URLRequest.CachePolicy = (needsCachePurge || forceReload)
                ? .reloadIgnoringLocalCacheData
                : .useProtocolCachePolicy
            let req = URLRequest(url: targetURL, cachePolicy: policy, timeoutInterval: 30)

            if needsCachePurge {
                let cacheTypes: Set<String> = [
                    WKWebsiteDataTypeDiskCache,
                    WKWebsiteDataTypeMemoryCache,
                    WKWebsiteDataTypeServiceWorkerRegistrations,
                    WKWebsiteDataTypeFetchCache
                ]
                WKWebsiteDataStore.default().removeData(ofTypes: cacheTypes, modifiedSince: .distantPast) { [weak self] in
                    self?.webView.load(req)
                }
            } else {
                webView.load(req)
            }
        }
        NSApp.activate(ignoringOtherApps: true)
        showWindow(nil)
        window?.makeKeyAndOrderFront(nil)
    }

    func reloadPage() {
        if isShowingFallback, let target = lastRequestedURL ?? loadedBaseURL {
            isShowingFallback = false
            webView.load(URLRequest(url: target))
        } else if webView.url != nil {
            webView.reload()
        } else if let target = lastRequestedURL ?? loadedBaseURL {
            webView.load(URLRequest(url: target))
        }
    }

    func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage) {
        guard message.name == "airhelmDesktop",
              let body = message.body as? [String: Any],
              let callbackId = body["id"] as? String,
              let action = body["action"] as? String else {
            return
        }
        let payload = body["payload"] as? [String: Any] ?? [:]
        onBridgeAction(action, payload) { [weak self] result in
            DispatchQueue.main.async {
                self?.resolveBridgeCallback(id: callbackId, result: result)
            }
        }
    }

    private func resolveBridgeCallback(id: String, result: [String: Any]) {
        guard let data = try? JSONSerialization.data(withJSONObject: result, options: []),
              let json = String(data: data, encoding: .utf8) else {
            return
        }
        let safeId = id.replacingOccurrences(of: "'", with: "")
        webView.evaluateJavaScript("window.__airhelmDesktopResolve && window.__airhelmDesktopResolve('\(safeId)', \(json));", completionHandler: nil)
    }

    private func renderOfflineFallback(url: URL?, errorMessage: String) {
        isShowingFallback = true
        let title = L("无法连接到 Airhelm 服务端", "Unable to Reach Airhelm Server")
        let targetText = escapeHTML(url?.absoluteString ?? defaultLocalURL())
        let reasonText = escapeHTML(errorMessage)
        let retryLabel = L("重试连接", "Retry Connection")
        let localLabel = L("切回本机模式", "Switch Back to Local Mode")
        let switchingText = L("正在切回本机模式并重启服务…", "Switching back to local mode…")
        let hintText = L(
            "如果远程服务端地址已变更或暂时不可用，你可以重试或直接切回本机模式继续使用。",
            "If the remote server is unreachable or misconfigured, you can retry or switch back to Local Mode."
        )

        let html = """
        <!doctype html>
        <html>
        <head>
          <meta charset="utf-8" />
          <meta name="viewport" content="width=device-width, initial-scale=1" />
          <style>
            :root { color-scheme: light dark; }
            body {
              margin: 0;
              min-height: 100vh;
              display: flex;
              align-items: center;
              justify-content: center;
              font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", "Helvetica Neue", sans-serif;
              background: #f8fafc;
              color: #0f172a;
              padding: 24px;
              box-sizing: border-box;
            }
            @media (prefers-color-scheme: dark) {
              body { background: #0f172a; color: #f8fafc; }
              .card { background: #1e293b !important; border-color: #334155 !important; }
              .meta { background: #0f172a !important; border-color: #334155 !important; color: #cbd5e1 !important; }
              .hint { color: #94a3b8 !important; }
              .btn { background: #1e293b !important; color: #e2e8f0 !important; border-color: #475569 !important; }
              .btn.primary { background: #f8fafc !important; color: #0f172a !important; border-color: transparent !important; }
            }
            .card {
              width: 100%;
              max-width: 460px;
              background: #ffffff;
              border: 1px solid #e2e8f0;
              border-radius: 16px;
              padding: 28px 26px;
              box-shadow: 0 10px 30px rgba(15, 23, 42, 0.08);
            }
            h1 { margin: 0 0 10px; font-size: 19px; font-weight: 700; letter-spacing: -0.02em; }
            .hint { margin: 0 0 16px; font-size: 13.5px; line-height: 1.55; color: #475569; }
            .meta {
              font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
              font-size: 12px;
              line-height: 1.5;
              padding: 10px 12px;
              border-radius: 10px;
              background: #f8fafc;
              border: 1px solid #e2e8f0;
              color: #334155;
              word-break: break-all;
              margin-bottom: 18px;
            }
            .actions { display: flex; gap: 10px; flex-wrap: wrap; }
            .btn {
              height: 36px;
              padding: 0 16px;
              border-radius: 10px;
              border: 1px solid #cbd5e1;
              background: #ffffff;
              color: #1e293b;
              font-size: 13px;
              font-weight: 600;
              cursor: pointer;
            }
            .btn.primary {
              background: #0f172a;
              color: #ffffff;
              border-color: transparent;
            }
            .btn:disabled { opacity: 0.5; cursor: not-allowed; }
            #status { margin-top: 12px; font-size: 12.5px; color: #64748b; min-height: 18px; }
          </style>
        </head>
        <body>
          <div class="card">
            <h1>\(title)</h1>
            <p class="hint">\(hintText)</p>
            <div class="meta">\(targetText)<br/>\(reasonText)</div>
            <div class="actions">
              <button id="retryBtn" class="btn primary" onclick="doRetry()">\(retryLabel)</button>
              <button id="localBtn" class="btn" onclick="doSwitchLocal()">\(localLabel)</button>
            </div>
            <div id="status"></div>
          </div>
          <script>
            function setBusy(busy, msg) {
              document.getElementById('retryBtn').disabled = busy;
              document.getElementById('localBtn').disabled = busy;
              document.getElementById('status').textContent = msg || '';
            }
            function doRetry() {
              setBusy(true, '');
              if (window.airhelmDesktop && window.airhelmDesktop.retryLoad) {
                window.airhelmDesktop.retryLoad();
              } else {
                location.reload();
              }
            }
            function doSwitchLocal() {
              setBusy(true, '\(switchingText)');
              if (window.airhelmDesktop && window.airhelmDesktop.probeAndSaveServer) {
                window.airhelmDesktop.probeAndSaveServer('', '').then(function(res) {
                  if (!res || !res.ok) {
                    setBusy(false, (res && res.error) ? res.error : 'Failed');
                  }
                });
              }
            }
          </script>
        </body>
        </html>
        """
        webView.loadHTMLString(html, baseURL: nil)
    }

    func windowShouldClose(_ sender: NSWindow) -> Bool {
        sender.orderOut(nil)
        return false
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        if let u = webView.url, u.scheme != "about" {
            isShowingFallback = false
        }
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        let nsErr = error as NSError
        if nsErr.domain == NSURLErrorDomain && nsErr.code == NSURLErrorCancelled {
            return
        }
        renderOfflineFallback(url: lastRequestedURL ?? loadedBaseURL, errorMessage: error.localizedDescription)
    }

    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
        let nsErr = error as NSError
        if nsErr.domain == NSURLErrorDomain && nsErr.code == NSURLErrorCancelled {
            return
        }
        if webView.url == nil || webView.url?.scheme == "about" {
            renderOfflineFallback(url: lastRequestedURL ?? loadedBaseURL, errorMessage: error.localizedDescription)
        }
    }

    func webView(
        _ webView: WKWebView,
        createWebViewWith configuration: WKWebViewConfiguration,
        for navigationAction: WKNavigationAction,
        windowFeatures: WKWindowFeatures
    ) -> WKWebView? {
        if let targetURL = navigationAction.request.url {
            if let base = loadedBaseURL, sameHostAndPort(base, targetURL) {
                webView.load(navigationAction.request)
            } else {
                NSWorkspace.shared.open(targetURL)
            }
        }
        return nil
    }

    func webView(
        _ webView: WKWebView,
        decidePolicyFor navigationAction: WKNavigationAction,
        decisionHandler: @escaping (WKNavigationActionPolicy) -> Void
    ) {
        if navigationAction.navigationType == .linkActivated,
           let targetURL = navigationAction.request.url,
           let base = loadedBaseURL,
           !sameHostAndPort(base, targetURL) {
            NSWorkspace.shared.open(targetURL)
            decisionHandler(.cancel)
            return
        }
        decisionHandler(.allow)
    }

    func webView(
        _ webView: WKWebView,
        runOpenPanelWith parameters: WKOpenPanelParameters,
        initiatedByFrame frame: WKFrameInfo,
        completionHandler: @escaping ([URL]?) -> Void
    ) {
        let panel = NSOpenPanel()
        panel.canChooseFiles = true
        panel.canChooseDirectories = parameters.allowsDirectories
        panel.allowsMultipleSelection = parameters.allowsMultipleSelection
        panel.beginSheetModal(for: window!) { response in
            completionHandler(response == .OK ? panel.urls : nil)
        }
    }

    func webView(
        _ webView: WKWebView,
        runJavaScriptAlertPanelWithMessage message: String,
        initiatedByFrame frame: WKFrameInfo,
        completionHandler: @escaping () -> Void
    ) {
        let alert = NSAlert()
        alert.messageText = "Airhelm"
        alert.informativeText = message
        alert.addButton(withTitle: L("好的", "OK"))
        alert.runModal()
        completionHandler()
    }

    func webView(
        _ webView: WKWebView,
        runJavaScriptConfirmPanelWithMessage message: String,
        initiatedByFrame frame: WKFrameInfo,
        completionHandler: @escaping (Bool) -> Void
    ) {
        let alert = NSAlert()
        alert.messageText = "Airhelm"
        alert.informativeText = message
        alert.addButton(withTitle: L("确定", "OK"))
        alert.addButton(withTitle: L("取消", "Cancel"))
        completionHandler(alert.runModal() == .alertFirstButtonReturn)
    }

    func webView(
        _ webView: WKWebView,
        runJavaScriptTextInputPanelWithPrompt prompt: String,
        defaultText: String?,
        initiatedByFrame frame: WKFrameInfo,
        completionHandler: @escaping (String?) -> Void
    ) {
        let alert = NSAlert()
        alert.messageText = prompt
        let input = NSTextField(frame: NSRect(x: 0, y: 0, width: 280, height: 24))
        input.stringValue = defaultText ?? ""
        alert.accessoryView = input
        alert.addButton(withTitle: L("确定", "OK"))
        alert.addButton(withTitle: L("取消", "Cancel"))
        let res = alert.runModal()
        completionHandler(res == .alertFirstButtonReturn ? input.stringValue : nil)
    }
}

// MARK: - Main Delegate

final class AirhelmDesktopDelegate: NSObject, NSApplicationDelegate, NSMenuDelegate, UNUserNotificationCenterDelegate {
    private var statusItem: NSStatusItem!
    private var menu: NSMenu!
    private var statusMenuItem: NSMenuItem!
    private var openConsoleItem: NSMenuItem!
    private var settingsItem: NSMenuItem!
    private var openBrowserItem: NSMenuItem!
    private var serviceActionItem: NSMenuItem!
    private var quitCompletelyItem: NSMenuItem!
    private var refreshTimer: Timer?

    private var consoleWindow: ConsoleWindowController?

    private var isRunning = false
    private var currentWebURL: String = defaultLocalURL()
    private var isBusy = false
    private var syncedLocale: String = isChineseUI ? "zh" : "en"
    private var cachedCoreVersionFingerprint: String = ""
    private var cachedCoreVersion: String = ""

    func applicationDidFinishLaunching(_ notification: Notification) {
        NSApp.setActivationPolicy(.regular)
        if Bundle.main.bundleIdentifier != nil {
            UNUserNotificationCenter.current().delegate = self
        }
        setupMainMenu()
        setupMenuBar()

        refreshStatusAsync { [weak self] running in
            guard let self = self else { return }
            if !running {
                self.startDaemon(openWindowAfter: true)
            } else {
                self.openConsoleWindow()
            }
        }

        refreshTimer = Timer.scheduledTimer(withTimeInterval: 6.0, repeats: true) { [weak self] _ in
            self?.refreshStatusAsync()
        }
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        openConsoleWindow()
        return true
    }

    func applicationWillTerminate(_ notification: Notification) {
        refreshTimer?.invalidate()
    }

    // MARK: - Orca-Aligned macOS Top Menu Bar

    private func setupMainMenu() {
        let mainMenu = NSMenu()

        // 1. Airhelm App Menu (aligned with Orca)
        let appMenuItem = NSMenuItem()
        mainMenu.addItem(appMenuItem)
        let appMenu = NSMenu()

        appMenu.addItem(withTitle: L("关于 Airhelm", "About Airhelm"), action: #selector(handleAbout), keyEquivalent: "")
        appMenu.addItem(withTitle: L("检查更新…", "Check for Updates…"), action: #selector(handleCheckUpdates), keyEquivalent: "")
        appMenu.addItem(withTitle: L("设置…", "Settings…"), action: #selector(handleOpenSettings), keyEquivalent: ",")
        appMenu.addItem(NSMenuItem.separator())

        let servicesItem = NSMenuItem(title: L("服务", "Services"), action: nil, keyEquivalent: "")
        let servicesMenu = NSMenu(title: L("服务", "Services"))
        servicesItem.submenu = servicesMenu
        appMenu.addItem(servicesItem)
        NSApp.servicesMenu = servicesMenu

        appMenu.addItem(NSMenuItem.separator())
        appMenu.addItem(withTitle: L("隐藏 Airhelm", "Hide Airhelm"), action: #selector(NSApplication.hide(_:)), keyEquivalent: "h")

        let hideOthersItem = NSMenuItem(title: L("隐藏其他", "Hide Others"), action: #selector(NSApplication.hideOtherApplications(_:)), keyEquivalent: "h")
        hideOthersItem.keyEquivalentModifierMask = [.command, .option]
        appMenu.addItem(hideOthersItem)

        appMenu.addItem(withTitle: L("全部显示", "Show All"), action: #selector(NSApplication.unhideAllApplications(_:)), keyEquivalent: "")
        appMenu.addItem(NSMenuItem.separator())

        appMenu.addItem(withTitle: L("完全退出（停止后台服务）…", "Quit Completely…"), action: #selector(handleStopAndQuit), keyEquivalent: "")
        appMenu.addItem(withTitle: L("退出 Airhelm", "Quit Airhelm"), action: #selector(handleQuitUIOnly), keyEquivalent: "q")
        appMenuItem.submenu = appMenu

        // 2. Edit Menu
        let editMenuItem = NSMenuItem()
        mainMenu.addItem(editMenuItem)
        let editMenu = NSMenu(title: L("编辑", "Edit"))
        editMenu.addItem(withTitle: L("撤销", "Undo"), action: Selector(("undo:")), keyEquivalent: "z")
        editMenu.addItem(withTitle: L("重做", "Redo"), action: Selector(("redo:")), keyEquivalent: "Z")
        editMenu.addItem(NSMenuItem.separator())
        editMenu.addItem(withTitle: L("剪切", "Cut"), action: #selector(NSText.cut(_:)), keyEquivalent: "x")
        editMenu.addItem(withTitle: L("拷贝", "Copy"), action: #selector(NSText.copy(_:)), keyEquivalent: "c")
        editMenu.addItem(withTitle: L("粘贴", "Paste"), action: #selector(NSText.paste(_:)), keyEquivalent: "v")
        editMenu.addItem(withTitle: L("全选", "Select All"), action: #selector(NSText.selectAll(_:)), keyEquivalent: "a")
        editMenuItem.submenu = editMenu

        // 3. View Menu
        let viewMenuItem = NSMenuItem()
        mainMenu.addItem(viewMenuItem)
        let viewMenu = NSMenu(title: L("视图", "View"))
        viewMenu.addItem(withTitle: L("刷新页面", "Reload Page"), action: #selector(handleReloadConsole), keyEquivalent: "r")
        viewMenuItem.submenu = viewMenu

        // 4. Window Menu
        let windowMenuItem = NSMenuItem()
        mainMenu.addItem(windowMenuItem)
        let windowMenu = NSMenu(title: L("窗口", "Window"))
        windowMenu.addItem(withTitle: L("打开控制台", "Open Console"), action: #selector(handleOpenConsole), keyEquivalent: "o")
        windowMenu.addItem(NSMenuItem.separator())
        windowMenu.addItem(withTitle: L("关闭窗口", "Close Window"), action: #selector(NSWindow.performClose(_:)), keyEquivalent: "w")
        windowMenu.addItem(withTitle: L("最小化", "Minimize"), action: #selector(NSWindow.performMiniaturize(_:)), keyEquivalent: "m")
        windowMenuItem.submenu = windowMenu
        NSApp.windowsMenu = windowMenu

        NSApp.mainMenu = mainMenu
    }

    // MARK: - Streamlined Menu Bar Tray

    private func setupMenuBar() {
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
        if let button = statusItem.button {
            button.image = makeHelmTemplateIcon()
            button.toolTip = "Airhelm"
        }

        menu = NSMenu()
        menu.delegate = self

        statusMenuItem = NSMenuItem(title: L("Airhelm · 检查状态中…", "Airhelm · Checking…"), action: nil, keyEquivalent: "")
        statusMenuItem.isEnabled = false
        menu.addItem(statusMenuItem)

        menu.addItem(NSMenuItem.separator())

        openConsoleItem = NSMenuItem(title: L("打开控制台", "Open Console"), action: #selector(handleOpenConsole), keyEquivalent: "o")
        openConsoleItem.target = self
        menu.addItem(openConsoleItem)

        settingsItem = NSMenuItem(title: L("设置…", "Settings…"), action: #selector(handleOpenSettings), keyEquivalent: ",")
        settingsItem.target = self
        menu.addItem(settingsItem)

        openBrowserItem = NSMenuItem(title: L("在浏览器中打开", "Open in Browser"), action: #selector(handleOpenInBrowser), keyEquivalent: "")
        openBrowserItem.target = self
        menu.addItem(openBrowserItem)

        menu.addItem(NSMenuItem.separator())

        serviceActionItem = NSMenuItem(title: L("启动服务", "Start Service"), action: #selector(handleServiceToggle), keyEquivalent: "")
        serviceActionItem.target = self
        menu.addItem(serviceActionItem)

        quitCompletelyItem = NSMenuItem(title: L("完全退出", "Quit Completely"), action: #selector(handleStopAndQuit), keyEquivalent: "")
        quitCompletelyItem.target = self
        menu.addItem(quitCompletelyItem)

        statusItem.menu = menu
    }

    func menuWillOpen(_ menu: NSMenu) {
        refreshStatusAsync()
    }

    private func makeHelmTemplateIcon() -> NSImage {
        let size = NSSize(width: 18, height: 18)
        let image = NSImage(size: size, flipped: false) { _ in
            NSColor.black.setStroke()
            let center = NSPoint(x: 9, y: 9)
            let ring = NSBezierPath(ovalIn: NSRect(x: 5.5, y: 5.5, width: 7, height: 7))
            ring.lineWidth = 1.6
            ring.stroke()

            let spokes = NSBezierPath()
            spokes.lineWidth = 1.5
            spokes.lineCapStyle = .round
            for i in 0..<8 {
                let angle = Double(i) * (.pi / 4.0)
                let innerR = 3.6
                let outerR = 7.4
                let p1 = NSPoint(x: center.x + CGFloat(cos(angle) * innerR), y: center.y + CGFloat(sin(angle) * innerR))
                let p2 = NSPoint(x: center.x + CGFloat(cos(angle) * outerR), y: center.y + CGFloat(sin(angle) * outerR))
                spokes.move(to: p1)
                spokes.line(to: p2)
            }
            spokes.stroke()
            return true
        }
        image.isTemplate = true
        return image
    }

    // MARK: - Paths, Config & Health Probe

    private func airhelmBinaryPath() -> String {
        if let bundleExec = Bundle.main.executablePath {
            let sibling = URL(fileURLWithPath: bundleExec).deletingLastPathComponent().appendingPathComponent("airhelm").path
            if FileManager.default.isExecutableFile(atPath: sibling) {
                return sibling
            }
        }
        if let resPath = Bundle.main.resourcePath {
            let bundled = URL(fileURLWithPath: resPath).appendingPathComponent("airhelm").path
            if FileManager.default.isExecutableFile(atPath: bundled) {
                return bundled
            }
        }
        let candidates = ["/usr/local/bin/airhelm", "/opt/homebrew/bin/airhelm"]
        for c in candidates where FileManager.default.isExecutableFile(atPath: c) {
            return c
        }
        return "/usr/local/bin/airhelm"
    }

    private func resolvedCoreVersion() -> String {
        let binPath = airhelmBinaryPath()
        var fingerprint = binPath
        if let attrs = try? FileManager.default.attributesOfItem(atPath: binPath) {
            let size = (attrs[.size] as? NSNumber)?.int64Value ?? 0
            let mtime = Int64((attrs[.modificationDate] as? Date)?.timeIntervalSince1970 ?? 0)
            fingerprint = "\(binPath):\(size)-\(mtime)"
        }
        if !cachedCoreVersion.isEmpty && cachedCoreVersionFingerprint == fingerprint {
            return cachedCoreVersion
        }
        if FileManager.default.isExecutableFile(atPath: binPath) {
            let proc = Process()
            proc.executableURL = URL(fileURLWithPath: binPath)
            proc.arguments = ["version"]
            proc.environment = buildProcessEnvironment()
            let pipe = Pipe()
            proc.standardOutput = pipe
            proc.standardError = FileHandle.nullDevice
            if (try? proc.run()) != nil {
                let data = pipe.fileHandleForReading.readDataToEndOfFile()
                proc.waitUntilExit()
                if proc.terminationStatus == 0, let out = String(data: data, encoding: .utf8) {
                    let tokens = out.split(whereSeparator: { $0.isWhitespace }).map(String.init)
                    if tokens.count >= 3 {
                        let raw = tokens[2]
                            .replacingOccurrences(of: "-dirty", with: "")
                            .trimmingCharacters(in: .whitespacesAndNewlines)
                        if !raw.isEmpty && raw.lowercased() != "dev" {
                            let normalized = raw.hasPrefix("v") ? raw : "v\(raw)"
                            cachedCoreVersionFingerprint = fingerprint
                            cachedCoreVersion = normalized
                            return normalized
                        }
                    }
                }
            }
        }
        return appBundleVersion()
    }

    private func airhelmRootDir() -> String {
        if let env = ProcessInfo.processInfo.environment["AIRHELM_DIR"], !env.isEmpty {
            return env
        }
        return URL(fileURLWithPath: NSHomeDirectory()).appendingPathComponent(".airhelm").path
    }

    private func configYAMLPath() -> String {
        return URL(fileURLWithPath: airhelmRootDir()).appendingPathComponent("config.yaml").path
    }

    private func readRemoteControlField(_ key: String) -> String {
        guard let content = try? String(contentsOfFile: configYAMLPath(), encoding: .utf8) else {
            return ""
        }
        var inRemoteControl = false
        let prefix = "\(key):"
        for rawLine in content.components(separatedBy: .newlines) {
            let trimmed = rawLine.trimmingCharacters(in: .whitespaces)
            if trimmed.isEmpty || trimmed.hasPrefix("#") { continue }
            let isIndented = rawLine.hasPrefix(" ") || rawLine.hasPrefix("\t")
            if !isIndented {
                inRemoteControl = (trimmed == "remote_control:" || trimmed.hasPrefix("remote_control:"))
                continue
            }
            if inRemoteControl && trimmed.hasPrefix(prefix) {
                var value = String(trimmed.dropFirst(prefix.count)).trimmingCharacters(in: .whitespaces)
                value = value.trimmingCharacters(in: CharacterSet(charactersIn: "\"'"))
                return value
            }
        }
        return ""
    }

    private func setRemoteControlFields(_ fields: [String: String]) {
        let path = configYAMLPath()
        let existing = (try? String(contentsOfFile: path, encoding: .utf8)) ?? "remote_control:\n"
        var lines = existing.components(separatedBy: .newlines)
        var remaining = fields
        var inRemoteControl = false
        var rcInsertIdx: Int? = nil
        var indent = "  "

        for i in 0..<lines.count {
            let rawLine = lines[i]
            let trimmed = rawLine.trimmingCharacters(in: .whitespaces)
            if trimmed.isEmpty || trimmed.hasPrefix("#") { continue }
            let isIndented = rawLine.hasPrefix(" ") || rawLine.hasPrefix("\t")
            if !isIndented {
                if inRemoteControl && rcInsertIdx == nil {
                    rcInsertIdx = i
                }
                inRemoteControl = (trimmed == "remote_control:" || trimmed.hasPrefix("remote_control:"))
                continue
            }
            if inRemoteControl {
                indent = String(rawLine.prefix(while: { $0 == " " || $0 == "\t" }))
                for (key, value) in fields {
                    let prefix = "\(key):"
                    if trimmed.hasPrefix(prefix) {
                        if value == "true" || value == "false" {
                            lines[i] = "\(indent)\(key): \(value)"
                        } else {
                            let escaped = value.replacingOccurrences(of: "\\", with: "\\\\").replacingOccurrences(of: "\"", with: "\\\"")
                            lines[i] = "\(indent)\(key): \"\(escaped)\""
                        }
                        remaining.removeValue(forKey: key)
                        break
                    }
                }
            }
        }

        if !remaining.isEmpty {
            var additions: [String] = []
            for key in remaining.keys.sorted() {
                let value = remaining[key] ?? ""
                if value == "true" || value == "false" {
                    additions.append("\(indent)\(key): \(value)")
                } else if !value.isEmpty {
                    let escaped = value.replacingOccurrences(of: "\\", with: "\\\\").replacingOccurrences(of: "\"", with: "\\\"")
                    additions.append("\(indent)\(key): \"\(escaped)\"")
                }
            }
            if !additions.isEmpty {
                if let idx = rcInsertIdx {
                    lines.insert(contentsOf: additions, at: idx)
                } else if inRemoteControl {
                    lines.append(contentsOf: additions)
                } else {
                    lines.append("remote_control:")
                    lines.append(contentsOf: additions)
                }
            }
        }
        try? lines.joined(separator: "\n").write(toFile: path, atomically: true, encoding: .utf8)
    }

    private func readConfiguredServerURL() -> String {
        return readRemoteControlField("server_url")
    }

    private func clearConfiguredServerURL() {
        setRemoteControlFields(["server_url": "", "allow_insecure_http": "false"])
    }

    private func loadRuntimeState() -> UpRuntimeState? {
        let statePath = URL(fileURLWithPath: airhelmRootDir())
            .appendingPathComponent("run")
            .appendingPathComponent("up-state.json")
        guard let data = try? Data(contentsOf: statePath) else { return nil }
        return try? JSONDecoder().decode(UpRuntimeState.self, from: data)
    }

    private func isProcessAlive(_ pid: Int) -> Bool {
        guard pid > 0 else { return false }
        return kill(pid_t(pid), 0) == 0
    }

    private func probeHealthz(_ baseURL: String, timeout: TimeInterval = 1.2, completion: @escaping (Bool, String?) -> Void) {
        let trimmed = baseURL.trimmingCharacters(in: .whitespacesAndNewlines).trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        guard let url = URL(string: trimmed + "/healthz") else {
            completion(false, L("服务端地址格式无效", "Invalid server URL"))
            return
        }
        var req = URLRequest(url: url)
        req.timeoutInterval = timeout
        req.cachePolicy = .reloadIgnoringLocalAndRemoteCacheData
        URLSession.shared.dataTask(with: req) { _, resp, err in
            if let err = err {
                completion(false, err.localizedDescription)
                return
            }
            if let http = resp as? HTTPURLResponse {
                if http.statusCode == 200 {
                    completion(true, nil)
                } else {
                    completion(false, "HTTP \(http.statusCode)")
                }
            } else {
                completion(false, L("未收到有效的服务端响应", "Invalid server response"))
            }
        }.resume()
    }

    private func updateMenuUI() {
        let configured = readConfiguredServerURL()
        let isRemote = !configured.isEmpty && !isLoopbackAddress(configured)

        if isBusy {
            statusMenuItem.title = L("◌ Airhelm · 处理中…", "◌ Airhelm · Working…")
        } else if isRunning {
            statusMenuItem.title = isRemote
                ? L("● 运行中 · 已连接远程服务端", "● Running · Remote Connected")
                : L("● 运行中 · 本机已就绪", "● Running · Local Ready")
        } else {
            statusMenuItem.title = L("○ 服务未启动", "○ Stopped")
        }

        openConsoleItem.isEnabled = !isBusy
        settingsItem.isEnabled = !isBusy
        openBrowserItem.isEnabled = !isBusy
        serviceActionItem.title = isRunning ? L("重启服务", "Restart Service") : L("启动服务", "Start Service")
        serviceActionItem.isEnabled = !isBusy
        quitCompletelyItem.isEnabled = !isBusy
    }

    private func refreshStatusAsync(completion: ((Bool) -> Void)? = nil) {
        let state = loadRuntimeState()
        let configured = readConfiguredServerURL()
        let candidateURL: String
        if let stateURL = state?.webUrl, !stateURL.isEmpty {
            candidateURL = stateURL
        } else if !configured.isEmpty {
            candidateURL = configured
        } else {
            candidateURL = defaultLocalURL()
        }

        if let st = state, isProcessAlive(st.pid) {
            DispatchQueue.main.async {
                self.isRunning = true
                self.currentWebURL = candidateURL
                self.updateMenuUI()
                completion?(true)
            }
            return
        }

        probeHealthz(candidateURL, timeout: 1.2) { [weak self] alive, _ in
            DispatchQueue.main.async {
                guard let self = self else { return }
                self.isRunning = alive
                self.currentWebURL = candidateURL
                self.updateMenuUI()
                completion?(alive)
            }
        }
    }

    // MARK: - CLI Execution

    private func buildProcessEnvironment() -> [String: String] {
        var env = ProcessInfo.processInfo.environment
        let extraPaths = [
            "/opt/homebrew/bin",
            "/usr/local/bin",
            "\(NSHomeDirectory())/.local/bin",
            "\(NSHomeDirectory())/.npm-global/bin",
            "/usr/bin",
            "/bin",
            "/usr/sbin",
            "/sbin"
        ]
        let existing = env["PATH"] ?? ""
        let merged = (extraPaths + existing.split(separator: ":").map(String.init))
            .reduce(into: [String]()) { acc, item in
                if !item.isEmpty && !acc.contains(item) { acc.append(item) }
            }
        env["PATH"] = merged.joined(separator: ":")
        env["AIRHELM_LANG"] = syncedLocale
        return env
    }

    private func runAirhelm(_ args: [String], completion: @escaping (Int32, String) -> Void) {
        let binPath = airhelmBinaryPath()
        guard FileManager.default.isExecutableFile(atPath: binPath) else {
            DispatchQueue.main.async {
                completion(-1, L("未找到 airhelm 核心程序：\(binPath)", "Airhelm core binary not found: \(binPath)"))
            }
            return
        }

        DispatchQueue.global(qos: .userInitiated).async {
            let proc = Process()
            proc.executableURL = URL(fileURLWithPath: binPath)
            proc.arguments = args
            proc.environment = self.buildProcessEnvironment()
            proc.currentDirectoryURL = URL(fileURLWithPath: NSHomeDirectory())

            let pipe = Pipe()
            proc.standardOutput = pipe
            proc.standardError = pipe

            do {
                try proc.run()
                let data = pipe.fileHandleForReading.readDataToEndOfFile()
                proc.waitUntilExit()
                let output = String(data: data, encoding: .utf8) ?? ""
                DispatchQueue.main.async {
                    completion(proc.terminationStatus, output)
                }
            } catch {
                DispatchQueue.main.async {
                    completion(-1, error.localizedDescription)
                }
            }
        }
    }

    private func startDaemon(openWindowAfter: Bool, pathAfter: String? = nil) {
        guard !isBusy else { return }
        isBusy = true
        updateMenuUI()

        runAirhelm(["up", "-d", "--no-pair"]) { [weak self] code, output in
            guard let self = self else { return }
            self.isBusy = false
            self.refreshStatusAsync { running in
                if code != 0 && !running {
                    let fallback = L("请检查本地端口或服务端配置。", "Check local port availability or server settings.")
                    self.showAlert(title: L("Airhelm 启动失败", "Failed to Start Airhelm"), message: output.isEmpty ? fallback : output)
                } else if openWindowAfter {
                    self.openConsoleWindow(path: pathAfter, forceReload: true)
                }
            }
        }
    }

    private func ensureConsoleWindow() -> ConsoleWindowController {
        if let win = consoleWindow {
            return win
        }
        let win = ConsoleWindowController { [weak self] action, payload, reply in
            self?.handleBridgeAction(action: action, payload: payload, reply: reply)
        }
        consoleWindow = win
        return win
    }

    private func openConsoleWindow(path: String? = nil, forceReload: Bool = false) {
        if !isRunning {
            startDaemon(openWindowAfter: true, pathAfter: path)
            return
        }
        ensureConsoleWindow().open(urlString: currentWebURL, path: path, forceReload: forceReload)
    }

    // MARK: - WebView Desktop Bridge

    private func handleBridgeAction(action: String, payload: [String: Any], reply: @escaping ([String: Any]) -> Void) {
        switch action {
        case "getState":
            let configured = readConfiguredServerURL()
            let isRemote = !configured.isEmpty && !isLoopbackAddress(configured)
            let tunnelMode = readRemoteControlField("tunnel_mode")
            let cfToken = readRemoteControlField("cloudflared_token")
            let cfTunnel = readRemoteControlField("cloudflared_tunnel")
            let publicUrl = readRemoteControlField("public_url")
            let allowInsecureHttp = readRemoteControlField("allow_insecure_http").lowercased() == "true"
            let runtimeState = loadRuntimeState()
            reply([
                "mode": isRemote ? "remote" : "local",
                "serverUrl": isRemote ? configured : "",
                "tunnelMode": tunnelMode,
                "hasCloudflaredToken": !cfToken.isEmpty,
                "cloudflaredToken": cfToken,
                "cloudflaredTunnel": cfTunnel,
                "publicUrl": publicUrl,
                "mobileUrl": runtimeState?.mobileUrl ?? "",
                "tunnelNote": runtimeState?.tunnelNote ?? "",
                "allowInsecureHttp": allowInsecureHttp,
                "version": resolvedCoreVersion(),
                "platform": "macos"
            ])

        case "syncLocale":
            if let lang = payload["lang"] as? String {
                let norm = lang.lowercased().hasPrefix("zh") ? "zh" : "en"
                syncedLocale = norm
            }
            reply(["ok": true])

        case "retryLoad":
            refreshStatusAsync { [weak self] _ in
                self?.consoleWindow?.reloadPage()
                reply(["ok": true])
            }

        case "requestPairCode":
            runAirhelm(["pair", "--json"]) { code, output in
                let trimmed = output.trimmingCharacters(in: .whitespacesAndNewlines)
                if code == 0,
                   let start = trimmed.firstIndex(of: "{"),
                   let end = trimmed.lastIndex(of: "}"),
                   let data = String(trimmed[start...end]).data(using: .utf8),
                   let pair = try? JSONDecoder().decode(PairPayload.self, from: data) {
                    let qrDataUrl = makeQRCodeDataURL(from: pair.pairUrl, size: 320) ?? ""
                    let remain = max(0, Int(pair.expiresAt) - Int(Date().timeIntervalSince1970))
                    reply([
                        "ok": true,
                        "shortCode": pair.shortCode,
                        "pairUrl": pair.pairUrl,
                        "qrDataUrl": qrDataUrl,
                        "hostname": pair.hostname,
                        "expiresIn": remain > 0 ? remain : pair.expiresSec
                    ])
                } else {
                    let fallback = L("请先确保 Airhelm 服务已启动并可连通服务端。", "Make sure Airhelm service is running and can reach the server.")
                    reply([
                        "ok": false,
                        "error": trimmed.isEmpty ? fallback : cleanOutputMessage(trimmed)
                    ])
                }
            }

        case "probeAndSaveServer":
            let rawURL = (payload["serverUrl"] as? String ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            let rawToken = (payload["enrollToken"] as? String ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            let redirectPath = (payload["redirectPath"] as? String ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            let allowInsecureHttp = (payload["allowInsecureHttp"] as? Bool) ?? false
            handleProbeAndSaveServer(rawURL: rawURL, enrollToken: rawToken, redirectPath: redirectPath, allowInsecureHttp: allowInsecureHttp, reply: reply)

        case "saveTunnelConfig":
            let tunnelMode = (payload["tunnelMode"] as? String ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            let cfToken = (payload["cloudflaredToken"] as? String ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            let cfTunnel = (payload["cloudflaredTunnel"] as? String ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            let publicUrl = (payload["publicUrl"] as? String ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            handleSaveTunnelConfig(tunnelMode: tunnelMode, cloudflaredToken: cfToken, cloudflaredTunnel: cfTunnel, publicUrl: publicUrl, reply: reply)

        case "getNotificationPermission":
            guard Bundle.main.bundleIdentifier != nil else {
                reply(["permission": "unsupported"])
                return
            }
            UNUserNotificationCenter.current().getNotificationSettings { settings in
                let perm: String
                switch settings.authorizationStatus {
                case .authorized, .provisional:
                    perm = "granted"
                case .denied:
                    perm = "denied"
                default:
                    perm = "default"
                }
                reply(["permission": perm])
            }

        case "requestNotificationPermission":
            guard Bundle.main.bundleIdentifier != nil else {
                reply(["permission": "unsupported"])
                return
            }
            let center = UNUserNotificationCenter.current()
            center.getNotificationSettings { settings in
                if settings.authorizationStatus == .denied {
                    reply(["permission": "denied"])
                    return
                }
                center.requestAuthorization(options: [.alert, .sound, .badge]) { granted, _ in
                    reply(["permission": granted ? "granted" : "denied"])
                }
            }

        case "showNotification":
            guard Bundle.main.bundleIdentifier != nil else {
                reply(["ok": false, "error": "Notifications unavailable"])
                return
            }
            let title = (payload["title"] as? String ?? "Airhelm").trimmingCharacters(in: .whitespacesAndNewlines)
            let body = (payload["body"] as? String ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            let tag = (payload["tag"] as? String ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            let content = UNMutableNotificationContent()
            content.title = title.isEmpty ? "Airhelm" : title
            content.body = body
            content.sound = .default
            let identifier = tag.isEmpty ? UUID().uuidString : tag
            let req = UNNotificationRequest(identifier: identifier, content: content, trigger: nil)
            UNUserNotificationCenter.current().add(req) { err in
                if let err = err {
                    reply(["ok": false, "error": err.localizedDescription])
                } else {
                    reply(["ok": true])
                }
            }

        case "openNotificationSettings":
            if let url = URL(string: "x-apple.systempreferences:com.apple.Notifications-Settings.extension") {
                NSWorkspace.shared.open(url)
            }
            reply(["ok": true])

        default:
            reply(["ok": false, "error": "Unknown desktop action: \(action)"])
        }
    }

    // MARK: - UNUserNotificationCenterDelegate

    func userNotificationCenter(
        _ center: UNUserNotificationCenter,
        willPresent notification: UNNotification,
        withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void
    ) {
        completionHandler([.banner, .sound])
    }

    func userNotificationCenter(
        _ center: UNUserNotificationCenter,
        didReceive response: UNNotificationResponse,
        withCompletionHandler completionHandler: @escaping () -> Void
    ) {
        DispatchQueue.main.async {
            self.openConsoleWindow()
        }
        completionHandler()
    }

    private func handleSaveTunnelConfig(tunnelMode: String, cloudflaredToken: String, cloudflaredTunnel: String, publicUrl: String, reply: @escaping ([String: Any]) -> Void) {
        let normalizedMode = (tunnelMode == "tailscale" || tunnelMode == "cloudflared") ? tunnelMode : ""
        setRemoteControlFields([
            "tunnel_mode": normalizedMode,
            "cloudflared_token": cloudflaredToken,
            "cloudflared_tunnel": cloudflaredTunnel,
            "public_url": publicUrl
        ])
        let configured = readConfiguredServerURL()
        let isRemote = !configured.isEmpty && !isLoopbackAddress(configured)
        if isRemote {
            reply(["ok": true, "tunnelMode": normalizedMode])
            return
        }
        isBusy = true
        updateMenuUI()
        runAirhelm(["down"]) { [weak self] _, _ in
            guard let self = self else { return }
            var upArgs = ["up", "-d", "--no-pair"]
            if !normalizedMode.isEmpty {
                upArgs.append("--tunnel=\(normalizedMode)")
            }
            self.runAirhelm(upArgs) { code, output in
                self.isBusy = false
                self.refreshStatusAsync { running in
                    let st = self.loadRuntimeState()
                    if code == 0 || running {
                        reply([
                            "ok": true,
                            "tunnelMode": normalizedMode,
                            "mobileUrl": st?.mobileUrl ?? "",
                            "tunnelNote": st?.tunnelNote ?? ""
                        ])
                    } else {
                        reply([
                            "ok": false,
                            "error": output.isEmpty ? L("重启服务失败，请检查隧道配置。", "Failed to restart service. Check tunnel settings.") : cleanOutputMessage(output)
                        ])
                    }
                }
            }
        }
    }

    private func handleProbeAndSaveServer(rawURL: String, enrollToken: String, redirectPath: String, allowInsecureHttp: Bool, reply: @escaping ([String: Any]) -> Void) {
        let normalizedURL = rawURL.trimmingCharacters(in: CharacterSet(charactersIn: "/"))

        // Case 1: Empty URL -> Switch back to Local Mode directly
        if normalizedURL.isEmpty {
            applyServerSwitch(serverURL: "", enrollToken: "", redirectPath: redirectPath, allowInsecureHttp: false, reply: reply)
            return
        }

        // Validate URL format before probing
        let lower = normalizedURL.lowercased()
        let validScheme = lower.hasPrefix(httpsSchemePrefix()) || lower.hasPrefix(httpSchemePrefix())
        guard validScheme, let parsed = URL(string: normalizedURL), parsed.host?.isEmpty == false else {
            reply([
                "ok": false,
                "error": L(
                    "请输入完整的服务端地址（以 \(httpsSchemePrefix()) 开头）",
                    "Enter a full server URL starting with \(httpsSchemePrefix())"
                )
            ])
            return
        }
        let isInsecureRemote = lower.hasPrefix(httpSchemePrefix()) && !isLoopbackAddress(normalizedURL)
        if isInsecureRemote && !allowInsecureHttp {
            reply([
                "ok": false,
                "error": L(
                    "远程服务端地址默认必须使用 \(httpsSchemePrefix())（纯 IP 或内网 HTTP 请勾选允许非加密连接）",
                    "Remote servers require \(httpsSchemePrefix()) by default (enable Allow plaintext HTTP for pure-IP / LAN servers)"
                )
            ])
            return
        }

        // Case 2: Probe /healthz BEFORE modifying config.yaml or restarting daemon
        probeHealthz(normalizedURL, timeout: 5.0) { [weak self] reachable, errMsg in
            DispatchQueue.main.async {
                guard let self = self else { return }
                if !reachable {
                    let detail = errMsg ?? L("连接超时或服务端未响应", "Connection timed out or server did not respond")
                    reply([
                        "ok": false,
                        "error": detail
                    ])
                    return
                }
                self.applyServerSwitch(serverURL: normalizedURL, enrollToken: enrollToken, redirectPath: redirectPath, allowInsecureHttp: isInsecureRemote, reply: reply)
            }
        }
    }

    private func applyServerSwitch(serverURL: String, enrollToken: String, redirectPath: String, allowInsecureHttp: Bool, reply: @escaping ([String: Any]) -> Void) {
        isBusy = true
        updateMenuUI()

        runAirhelm(["down"]) { [weak self] _, _ in
            guard let self = self else { return }
            if serverURL.isEmpty {
                self.clearConfiguredServerURL()
            } else {
                self.setRemoteControlFields(["allow_insecure_http": allowInsecureHttp ? "true" : "false"])
            }
            var upArgs = ["up", "-d", "--no-pair"]
            if !serverURL.isEmpty {
                upArgs.append("--server=\(serverURL)")
            }
            if !enrollToken.isEmpty {
                upArgs.append("--enroll-token=\(enrollToken)")
            }
            self.runAirhelm(upArgs) { code, output in
                self.isBusy = false
                self.refreshStatusAsync { running in
                    if code == 0 || running {
                        let isRemote = !serverURL.isEmpty && !isLoopbackAddress(serverURL)
                        reply([
                            "ok": true,
                            "mode": isRemote ? "remote" : "local",
                            "serverUrl": isRemote ? serverURL : ""
                        ])
                        let targetPath = redirectPath.isEmpty ? "/settings?tab=server" : redirectPath
                        DispatchQueue.main.asyncAfter(deadline: .now() + 0.35) {
                            self.openConsoleWindow(path: targetPath, forceReload: true)
                        }
                    } else {
                        reply([
                            "ok": false,
                            "error": output.isEmpty
                                ? L("重启服务失败，请检查配置。", "Failed to restart service. Check your settings.")
                                : cleanOutputMessage(output)
                        ])
                    }
                }
            }
        }
    }

    // MARK: - Alerts & Menu Actions

    private func showAlert(title: String, message: String) {
        NSApp.activate(ignoringOtherApps: true)
        let alert = NSAlert()
        alert.messageText = title
        alert.informativeText = message.count > 1200 ? String(message.prefix(1200)) + "\n…" : message
        alert.alertStyle = .informational
        alert.addButton(withTitle: L("好的", "OK"))
        alert.runModal()
    }

    @objc private func handleAbout() {
        let displayVer = resolvedCoreVersion().trimmingCharacters(in: CharacterSet(charactersIn: "vV"))
        NSApp.activate(ignoringOtherApps: true)
        let alert = NSAlert()
        alert.messageText = "Airhelm"
        alert.informativeText = L(
            "版本 \(displayVer)\n\n随时随地从桌面或手机远程操控本机 AI 编程助手。",
            "Version \(displayVer)\n\nRemote console for your local AI coding agents — across desktop and mobile."
        )
        alert.alertStyle = .informational
        alert.addButton(withTitle: L("好的", "OK"))
        alert.addButton(withTitle: L("产品主页", "Product Page"))
        if alert.runModal() == .alertSecondButtonReturn {
            refreshStatusAsync { [weak self] running in
                guard let self = self else { return }
                if !running {
                    self.startDaemon(openWindowAfter: true, pathAfter: "/site")
                } else {
                    self.openConsoleWindow(path: "/site")
                }
            }
        }
    }

    private func performAirhelmUpdate(targetVersion: String) {
        isBusy = true
        updateMenuUI()
        let panel = UpdateProgressPanel(message: L("正在更新到 \(targetVersion)…", "Updating to \(targetVersion)…"))
        panel.show()

        runAirhelm(["update"]) { [weak self] code, output in
            guard let self = self else { return }
            panel.close()
            self.isBusy = false
            self.refreshStatusAsync { running in
                if running {
                    self.consoleWindow?.reloadPage()
                }
            }
            if code == 0 {
                self.showAlert(
                    title: L("更新完成", "Update Complete"),
                    message: L(
                        "Airhelm 已更新至 \(targetVersion)，后台服务已平滑重启。",
                        "Airhelm has been updated to \(targetVersion) and the background service has restarted."
                    )
                )
            } else {
                let detail = cleanOutputMessage(output)
                self.showAlert(
                    title: L("更新失败", "Update Failed"),
                    message: detail.isEmpty
                        ? L("更新过程中发生错误，请稍后重试。", "Something went wrong while updating. Please try again later.")
                        : detail
                )
            }
        }
    }

    @objc private func handleCheckUpdates() {
        guard !isBusy else { return }
        isBusy = true
        updateMenuUI()
        let panel = UpdateProgressPanel(message: L("正在检查更新…", "Checking for updates…"))
        panel.show()

        runAirhelm(["update", "--check", "--json"]) { [weak self] code, output in
            guard let self = self else { return }
            panel.close()
            self.isBusy = false
            self.updateMenuUI()

            let trimmed = output.trimmingCharacters(in: .whitespacesAndNewlines)
            var parsed: UpdateCheckPayload? = nil
            if let start = trimmed.firstIndex(of: "{"),
               let end = trimmed.lastIndex(of: "}"),
               let data = String(trimmed[start...end]).data(using: .utf8) {
                parsed = try? JSONDecoder().decode(UpdateCheckPayload.self, from: data)
            }

            guard code == 0, let payload = parsed, let latest = payload.latestVersion, !latest.isEmpty else {
                let fallback = L("连接更新服务失败，请检查网络后重试。", "Could not reach the update server. Check your internet connection and try again.")
                let errText = (parsed?.error?.isEmpty == false) ? parsed!.error! : cleanOutputMessage(trimmed)
                let msg = errText.isEmpty ? fallback : "\(fallback)\n(\(errText))"
                self.showAlert(title: L("无法检查更新", "Unable to Check for Updates"), message: msg)
                return
            }

            let current = payload.currentVersion ?? resolvedCoreVersion()
            if payload.hasUpdate == true {
                NSApp.activate(ignoringOtherApps: true)
                let alert = NSAlert()
                alert.messageText = L("发现新版本 \(latest)", "Update Available (\(latest))")
                alert.informativeText = L(
                    "当前版本为 \(current)。是否立即更新 Airhelm 并重启后台服务？",
                    "You are currently on \(current). Update Airhelm and restart the background service now?"
                )
                alert.alertStyle = .informational
                alert.addButton(withTitle: L("立即更新", "Update Now"))
                alert.addButton(withTitle: L("稍后再说", "Later"))
                if alert.runModal() == .alertFirstButtonReturn {
                    self.performAirhelmUpdate(targetVersion: latest)
                }
            } else {
                self.showAlert(
                    title: L("当前已是最新版本", "You're Up to Date"),
                    message: L(
                        "Airhelm \(current) 已是最新可用版本。",
                        "Airhelm \(current) is the latest version available."
                    )
                )
            }
        }
    }

    @objc private func handleOpenConsole() {
        refreshStatusAsync { [weak self] running in
            guard let self = self else { return }
            if !running {
                self.startDaemon(openWindowAfter: true)
            } else {
                self.openConsoleWindow()
            }
        }
    }

    @objc private func handleOpenSettings() {
        refreshStatusAsync { [weak self] running in
            guard let self = self else { return }
            if !running {
                self.startDaemon(openWindowAfter: true, pathAfter: "/settings")
            } else {
                self.openConsoleWindow(path: "/settings")
            }
        }
    }

    @objc private func handleOpenInBrowser() {
        refreshStatusAsync { [weak self] running in
            guard let self = self else { return }
            if !running {
                self.startDaemon(openWindowAfter: false)
            }
            if let url = URL(string: self.currentWebURL) {
                NSWorkspace.shared.open(url)
            }
        }
    }

    @objc private func handleReloadConsole() {
        consoleWindow?.reloadPage()
    }

    @objc private func handleServiceToggle() {
        guard !isBusy else { return }
        if !isRunning {
            startDaemon(openWindowAfter: false)
            return
        }
        isBusy = true
        updateMenuUI()
        runAirhelm(["restart"]) { [weak self] code, output in
            guard let self = self else { return }
            self.isBusy = false
            self.refreshStatusAsync { running in
                if running {
                    self.consoleWindow?.reloadPage()
                }
            }
            if code != 0 {
                self.showAlert(title: L("重启失败", "Restart Failed"), message: output)
            }
        }
    }

    @objc private func handleQuitUIOnly() {
        NSApp.terminate(nil)
    }

    @objc private func handleStopAndQuit() {
        isBusy = true
        updateMenuUI()
        runAirhelm(["down"]) { _, _ in
            NSApp.terminate(nil)
        }
    }
}

let app = NSApplication.shared
let delegate = AirhelmDesktopDelegate()
app.delegate = delegate
withExtendedLifetime(delegate) {
    app.run()
}
