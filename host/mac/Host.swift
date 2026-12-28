import AppKit
import SwiftUI

private let defaultPort = 47831
struct ServerSettings: Codable, Equatable {
  var Path: String
  var Encrypted: Bool
  var Port: Int?
  var port: Int { Port ?? defaultPort }
}
struct Report: Decodable {
  let Port, Files: Int?
  let Warning: String?
  let Path: String?
  let Encrypted: Bool?
  let Used, Total, Free: Int64?
  let Error: String?
}
@MainActor final class Host: ObservableObject {
  var url: URL { URL(string: "http://127.0.0.1:\(report?.Port ?? defaultPort)/")! }
  @Published var port = String(defaultPort)
  @Published var editing = false
  @Published var pending = false
  @Published var tab = 0
  @Published var warning = ""
  @Published var validation = ""
  var active: ServerSettings?
  var pendingURL: URL { dir.appendingPathComponent("pending.json") }
  var configURL: URL { dir.appendingPathComponent("config.json") }
  func read(_ url: URL) -> ServerSettings? {
    guard let data = try? Data(contentsOf: url) else { return nil }
    return try? JSONDecoder().decode(ServerSettings.self, from: data)
  }
  func loadFields() {
    active = read(configURL)
    pending = FileManager.default.fileExists(atPath: pendingURL.path)
    if let value = read(pendingURL) ?? active {
      port = String(value.port)
      path = value.Path
      encrypted = value.Encrypted
    }
    editing = false
    validation = ""
  }
  func validate() -> ServerSettings? {
    validation = ""
    guard let n = Int(port), (1...65535).contains(n), port.allSatisfy({ $0.isNumber }) else {
      validation = "웹 포트는 1~65535 사이의 숫자로 입력하세요."
      return nil
    }
    guard !path.isEmpty else {
      validation = "저장 폴더를 선택하세요."
      return nil
    }
    if let active, active.Path == path && encrypted != active.Encrypted {
      validation = "기존 저장소의 암호화 방식은 바꿀 수 없습니다. 다른 빈 폴더를 선택하세요."
      return nil
    }
    return ServerSettings(Path: path, Encrypted: encrypted, Port: n)
  }
  func discard() {
    do {
      if pending { try FileManager.default.removeItem(at: pendingURL) }
      loadFields()
      warning = ""
    } catch { validation = "대기 중인 설정을 삭제할 수 없습니다." }
  }
  func stage() {
    guard let next = validate() else { return }
    if let active, active.Path == path && active.Encrypted == encrypted && active.port == next.port
    {
      discard()
      return
    }
    do {
      try JSONEncoder().encode(next).write(to: pendingURL, options: .atomic)
      loadFields()
      warning = ""
    } catch { validation = "설정을 저장할 수 없습니다. 설정 폴더 권한을 확인하세요." }
  }
  let dir: URL
  @Published var path = ""
  @Published var encrypted = true
  @Published var error = ""
  @Published var report: Report?
  @Published var api = false
  @Published var web = false
  @Published var starting = false
  @Published var configured = false
  var process: Process?
  var input: Pipe?
  var lock: Int32 = -1
  init() {
    let fm = FileManager.default
    dir =
      ProcessInfo.processInfo.environment["MINICLOUD_HOME"].map { URL(fileURLWithPath: $0) }
      ?? fm.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0].appendingPathComponent(
        "minicloud")
    prepare()
  }
  func prepare() {
    do {
      try FileManager.default.createDirectory(
        at: dir, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
      lock = open(dir.appendingPathComponent("host.lock").path, O_CREAT | O_RDWR | O_CLOEXEC, 0o600)
      guard lock >= 0 else {
        error = "앱 설정 폴더를 잠글 수 없습니다."
        return
      }
      guard flock(lock, LOCK_EX | LOCK_NB) == 0 else { exit(0) }
      configured = FileManager.default.fileExists(
        atPath: dir.appendingPathComponent("config.json").path)
      if configured {
        loadFields()
        start()
      }
    } catch { self.error = "앱 설정 폴더에 쓸 수 없습니다." }
  }
  func choose() {
    let panel = NSOpenPanel()
    panel.canChooseFiles = false
    panel.canChooseDirectories = true
    panel.canCreateDirectories = true
    if panel.runModal() == .OK, let selected = panel.url {
      path = selected.resolvingSymlinksInPath().path
    }
  }
  func stop() {
    let p = process
    process = nil
    input?.fileHandleForWriting.closeFile()
    input = nil
    if let p, p.isRunning {
      p.terminate()
      p.waitUntilExit()
    }
    report = nil
    api = false
    web = false
    starting = false
  }
  func start() {
    if !configured && validate() == nil { return }
    stop()
    warning = ""
    validation = ""
    error = ""
    if lock < 0 {
      prepare()
      return
    }
    starting = true
    let p = Process()
    let stdin = Pipe()
    let stdout = Pipe()
    p.executableURL = Bundle.main.executableURL!.deletingLastPathComponent().appendingPathComponent(
      "minicloud-server")
    p.arguments = [dir.path]
    p.standardInput = stdin
    p.standardOutput = stdout
    p.standardError = FileHandle.nullDevice
    do {
      let payload = try JSONSerialization.data(withJSONObject: [
        "Path": path, "Encrypted": encrypted, "Port": Int(port) ?? defaultPort,
      ])
      try p.run()
      process = p
      input = stdin
      try stdin.fileHandleForWriting.write(contentsOf: payload + Data([10]))
      Task {
        do {
          for try await line in stdout.fileHandleForReading.bytes.lines {
            guard process === p else { return }
            let state = try JSONDecoder().decode(Report.self, from: Data(line.utf8))
            starting = false
            if let message = state.Error {
              error = message
              break
            }
            if report == nil {
              warning = state.Warning ?? ""
              configured = true
              loadFields()
              if !warning.isEmpty { tab = 1 }
            }
            report = state
            await health(p)
          }
        } catch {}
        guard process === p else { return }
        stop()
        configured = FileManager.default.fileExists(
          atPath: dir.appendingPathComponent("config.json").path)
        if configured {
          loadFields()
          tab = 1
        }
        if error.isEmpty { error = "서버가 종료되었습니다. 앱 번들과 저장 위치를 확인하세요." }
      }
    } catch {
      stop()
      if configured { tab = 1 }
      self.error = "서버를 실행할 수 없습니다. 앱을 다시 빌드하거나 설치하세요."
    }
  }
  func check(_ endpoint: String, _ marker: String) async -> Bool {
    let req = URLRequest(
      url: url.appendingPathComponent(endpoint), cachePolicy: .reloadIgnoringLocalCacheData,
      timeoutInterval: 2)
    guard let (data, response) = try? await URLSession.shared.data(for: req) else { return false }
    return (response as? HTTPURLResponse)?.statusCode == 200
      && String(decoding: data, as: UTF8.self).contains(marker)
  }
  func health(_ p: Process) async {
    async let a = check("api/health", "minicloud-ok")
    async let b = check("", "<title>minicloud</title>")
    let result = await (a, b)
    if process === p { (api, web) = result }
  }
}
private let accent = Color(red: 0.15, green: 0.36, blue: 0.9)
struct Mark: Shape {
  func path(in rect: CGRect) -> Path {
    var p = Path()
    for (i, point) in [
      (1, 19), (1, 9), (9, 4), (14, 7), (19, 4), (27, 9), (27, 19), (21, 23), (21, 12), (17, 14),
      (17, 21), (11, 24), (11, 14), (7, 12), (7, 23),
    ].enumerated() {
      let pos = CGPoint(
        x: CGFloat(point.0) * rect.width / 28, y: CGFloat(point.1) * rect.height / 28)
      if i == 0 { p.move(to: pos) } else { p.addLine(to: pos) }
    }
    p.closeSubpath()
    return p
  }
}

@MainActor func confirm(_ restart: Bool) -> Bool {
  let alert = NSAlert()
  alert.messageText = restart ? "서버를 재시작할까요?" : "minicloud를 종료할까요?"
  alert.informativeText =
    restart ? "진행 중인 파일 전송이 끊기고 잠시 웹에 접속할 수 없습니다." : "진행 중인 파일 전송이 끊기고 앱을 다시 열 때까지 웹에 접속할 수 없습니다."
  alert.addButton(withTitle: "취소").keyEquivalent = "\r"
  let action = alert.addButton(withTitle: restart ? "재시작" : "종료")
  action.hasDestructiveAction = true
  return alert.runModal() == .alertSecondButtonReturn
}

struct Home: View {
  @ObservedObject var host: Host
  private let panel = Color(nsColor: .textBackgroundColor)
  func cell<Content: View>(_ symbol: String, _ title: String, @ViewBuilder value: () -> Content)
    -> some View
  {
    VStack(alignment: .leading, spacing: 12) {
      HStack(spacing: 7) {
        Image(systemName: symbol).frame(width: 16)
        Text(title)
      }.foregroundStyle(.secondary).font(.system(size: 13, weight: .medium))
      value().font(.system(size: 24, weight: .semibold)).monospacedDigit().lineLimit(1)
        .minimumScaleFactor(0.7)
    }.padding(.horizontal, 19).frame(maxWidth: .infinity, minHeight: 101, alignment: .leading)
      .background(panel)
  }
  func status(_ symbol: String, _ label: String, _ ok: Bool) -> some View {
    cell(symbol, label) {
      HStack(spacing: 9) {
        Circle().fill(ok ? Color.green : Color.orange).frame(width: 10, height: 10)
        Text(ok ? "온라인" : "응답 대기").font(.system(size: 21, weight: .semibold))
      }
    }
  }
  func metric(_ symbol: String, _ label: String, _ bytes: Int64?) -> some View {
    cell(symbol, label) {
      Text(
        bytes == 0
          ? "0 B" : ByteCountFormatter.string(fromByteCount: bytes ?? 0, countStyle: .decimal))
    }
  }
  func dashboard(_ state: Report) -> some View {
    let total = Double(state.Total ?? 0)
    let ratio = total > 0 ? max(0, min(1, 1 - Double(state.Free ?? 0) / total)) : 0
    return VStack(spacing: 1) {
      HStack(spacing: 1) {
        status("network", "파일 API", host.api)
        status("globe", "웹 UI", host.web)
        cell("doc.on.doc", "저장 파일 수") { Text("\(state.Files ?? 0)개") }
      }
      HStack(spacing: 1) {
        metric("folder", "저장 파일 사용량", state.Used)
        metric("internaldrive", "볼륨 가용 공간", state.Free)
        metric("externaldrive", "볼륨 전체 용량", state.Total)
      }
      VStack(spacing: 12) {
        HStack {
          Text("볼륨 사용률").fontWeight(.medium)
          Spacer()
          Text(ratio, format: .percent.precision(.fractionLength(1))).monospacedDigit().bold()
        }
        GeometryReader { geo in
          ZStack(alignment: .leading) {
            Rectangle().fill(Color.secondary.opacity(0.16))
            Rectangle().fill(accent).frame(width: geo.size.width * ratio)
          }
        }.frame(height: 9).clipShape(RoundedRectangle(cornerRadius: 3))
      }.padding(.horizontal, 20).frame(height: 87).background(panel)
      HStack(spacing: 12) {
        Image(systemName: "link").foregroundStyle(.secondary)
        Text(host.url.absoluteString).textSelection(.enabled).font(
          .system(.body, design: .monospaced))
        Spacer()
        Button("브라우저에서 열기") { NSWorkspace.shared.open(host.url) }.buttonStyle(.borderedProminent)
          .disabled(!host.api || !host.web)
      }.padding(.horizontal, 20).frame(height: 76).background(panel)
    }.background(Color(nsColor: .separatorColor)).clipShape(RoundedRectangle(cornerRadius: 10))
      .overlay(RoundedRectangle(cornerRadius: 10).stroke(.quaternary))
  }
  func field<Content: View>(_ symbol: String, _ title: String, @ViewBuilder control: () -> Content)
    -> some View
  {
    HStack(spacing: 10) {
      Image(systemName: symbol).foregroundStyle(.secondary).frame(width: 18)
      Text(title).fontWeight(.medium).frame(width: 100, alignment: .leading)
      control()
    }.padding(.horizontal, 18).frame(height: 58).background(panel)
  }
  var fields: some View {
    VStack(spacing: 1) {
      field("network", "웹 포트") {
        TextField(String(defaultPort), text: $host.port).textFieldStyle(.roundedBorder).frame(
          width: 105
        )
        .monospacedDigit().accessibilityLabel("웹 포트").disabled(host.configured && !host.editing)
        Spacer()
        Text("127.0.0.1").foregroundStyle(.secondary).monospacedDigit()
      }
      field("folder", "저장 위치") {
        Text(host.path.isEmpty ? "빈 폴더를 선택하세요" : host.path).lineLimit(1).truncationMode(.middle)
          .textSelection(.enabled).help(host.path)
        Spacer(minLength: 0)
        if !host.configured || host.editing {
          Button("폴더 선택…") { host.choose() }
        } else {
          Button("Finder에서 보기") { NSWorkspace.shared.open(URL(fileURLWithPath: host.path)) }
        }
      }
      field("lock", "호스트 암호화") {
        Text(host.encrypted ? "켜짐" : "꺼짐").foregroundStyle(.secondary)
        Spacer()
        Toggle("호스트 암호화", isOn: $host.encrypted).toggleStyle(.switch).labelsHidden().disabled(
          host.configured && !host.editing)
      }
    }.background(Color(nsColor: .separatorColor)).clipShape(RoundedRectangle(cornerRadius: 10))
      .overlay(RoundedRectangle(cornerRadius: 10).stroke(.quaternary))
  }
  var settings: some View {
    VStack(alignment: .leading, spacing: 14) {
      HStack {
        Text(host.configured ? "서버 설정" : "저장소 설정").font(.title3.bold())
        Spacer()
        if host.configured {
          if host.editing {
            Button("취소") { host.loadFields() }
            Button("변경 저장") { host.stage() }.buttonStyle(.borderedProminent)
          } else {
            if host.pending { Button("변경 취소") { host.discard() } }
            Button("설정 변경") { host.editing = true }
          }
        }
      }.frame(height: 28)
      fields
      if !host.validation.isEmpty {
        Label(host.validation, systemImage: "exclamationmark.triangle").foregroundStyle(.red)
      } else if !host.error.isEmpty {
        Label(host.error, systemImage: "exclamationmark.triangle").foregroundStyle(.red)
      } else if !host.warning.isEmpty && !host.editing {
        Label(host.warning, systemImage: "exclamationmark.triangle").foregroundStyle(.orange)
      } else if host.editing {
        Text(
          "저장 후 서버를 재시작하면 적용됩니다. 위치를 바꿔도 기존 파일은 이동하지 않습니다.\n암호화 방식을 바꾸려면 별도의 빈 폴더를 선택하세요. Keychain 키 분실 시 복구할 수 없습니다."
        ).foregroundStyle(.secondary)
      } else if host.pending {
        Label("변경 사항이 저장되었습니다. 서버를 재시작하면 적용됩니다.", systemImage: "clock").foregroundStyle(.orange)
      } else {
        Text(
          host.configured
            ? "이 Mac에서 로그인 없이 파일을 읽고 쓸 수 있습니다."
            : "빈 폴더 또는 기존 minicloud 저장소를 선택하세요. 로그인 없이 파일에 접근할 수 있습니다.\n암호화하면 파일 본문만 보호됩니다. Keychain 키를 잃으면 복구할 수 없습니다."
        ).foregroundStyle(.secondary)
      }
      Spacer(minLength: 0)
      Divider()
      HStack {
        if host.configured {
          Button("종료") { NSApp.terminate(nil) }
          Spacer()
          Button(host.report == nil ? "다시 시도" : "서버 재시작") {
            if host.report == nil || confirm(true) { host.start() }
          }.disabled(host.editing).buttonStyle(.borderedProminent)
        } else {
          Spacer()
          Button("저장하고 시작") { host.start() }.buttonStyle(.borderedProminent).disabled(
            host.path.isEmpty)
        }
      }
    }
  }
  var body: some View {
    VStack(alignment: .leading, spacing: 22) {
      HStack(spacing: 8) {
        Mark().fill(accent).frame(width: 30, height: 30)
        Text("minicloud").font(.system(size: 23, weight: .bold)).tracking(-0.8)
        Spacer()
        if host.configured {
          Picker("화면", selection: $host.tab) {
            Text("대시보드").tag(0)
            Text(host.pending ? "설정 •" : "설정").tag(1)
          }.pickerStyle(.segmented).labelsHidden().fixedSize().disabled(host.starting)
        }
      }
      if host.starting {
        ProgressView("저장소와 서버 확인 중…").frame(maxWidth: .infinity, maxHeight: .infinity)
      } else if !host.configured || host.tab == 1 {
        settings
      } else if let report = host.report {
        dashboard(report)
      } else {
        Label("서버가 중지되었습니다. 설정에서 다시 시도하세요.", systemImage: "exclamationmark.triangle").frame(
          maxWidth: .infinity, maxHeight: .infinity)
      }
    }.padding(26).frame(width: 712, height: 476, alignment: .topLeading).tint(accent)
  }
}
@main @MainActor final class Delegate: NSObject, NSApplicationDelegate, NSWindowDelegate {
  let host = Host()
  var window: NSWindow!
  static func main() {
    let app = NSApplication.shared
    let delegate = Delegate()
    app.setActivationPolicy(.regular)
    app.delegate = delegate
    withExtendedLifetime(delegate) { app.run() }
  }
  func applicationDidFinishLaunching(_ note: Notification) {
    let menu = NSMenu()
    let appMenu = NSMenu()
    menu.addItem(withTitle: "", action: nil, keyEquivalent: "").submenu = appMenu
    appMenu.addItem(
      withTitle: "minicloud 종료", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")
    let file = NSMenu(title: "파일")
    menu.addItem(withTitle: "", action: nil, keyEquivalent: "").submenu = file
    file.addItem(withTitle: "닫기", action: #selector(NSWindow.performClose(_:)), keyEquivalent: "w")
    let edit = NSMenu(title: "편집")
    menu.addItem(withTitle: "", action: nil, keyEquivalent: "").submenu = edit
    edit.addItem(withTitle: "복사", action: #selector(NSText.copy(_:)), keyEquivalent: "c")
    edit.addItem(withTitle: "붙여넣기", action: #selector(NSText.paste(_:)), keyEquivalent: "v")
    edit.addItem(withTitle: "전체 선택", action: #selector(NSText.selectAll(_:)), keyEquivalent: "a")
    NSApp.mainMenu = menu
    window = NSWindow(contentViewController: NSHostingController(rootView: Home(host: host)))
    window.styleMask = [.titled, .closable, .miniaturizable]
    window.title = "minicloud"
    window.titleVisibility = .hidden
    window.isReleasedWhenClosed = false
    window.delegate = self
    window.center()
    window.makeKeyAndOrderFront(nil)
    NSApp.activate(ignoringOtherApps: true)
  }
  func windowShouldClose(_ sender: NSWindow) -> Bool {
    NSApp.terminate(nil)
    return false
  }
  func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
    if host.process != nil && !confirm(false) { return .terminateCancel }
    return .terminateNow
  }
  func applicationWillTerminate(_ notification: Notification) { host.stop() }
}
