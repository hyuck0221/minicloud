import AppKit
import SwiftUI
typealias ViewState<Value> = SwiftUI.State<Value>

private let defaultPort = 47831
private let signalingOrigin = "https://minicloud.hshim.dev"
struct ServerSettings: Codable, Equatable {
  var Path: String
  var Encrypted: Bool
  var Port: Int?
  var Signal: String?
  var port: Int { Port ?? defaultPort }
}
struct Device: Decodable {
  let ID, Name, Code: String
  let Remember, Online: Bool
  let Registered, CanUpdate: Bool?
}
struct HostUpdate: Decodable {
  let Current, Latest, Status, Message: String
  let CanUpdate, Available: Bool
  var busy: Bool { ["checking", "waiting", "downloading", "installing"].contains(Status) }
}
struct Report: Decodable {
  let Pending, Devices: [Device]?
  let Update: HostUpdate?
  let Notice: String?
  let Port, Files: Int?
  let WebRTCURL: String?
  let Signaling, TURN: Bool?
  let Warning: String?
  let Path: String?
  let Encrypted: Bool?
  let Used, Total, Free: Int64?
  let Error: String?
}
@MainActor final class Host: ObservableObject {
  var url: URL { URL(string: "http://127.0.0.1:\(report?.Port ?? defaultPort)/")! }
  var updating: Bool { report?.Update?.busy == true }
  @Published var port = String(defaultPort)
  @Published var rtcEnabled = false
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
      rtcEnabled = !(value.Signal ?? "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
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
    return settings(port: n)
  }
  func settings(port: Int) -> ServerSettings {
    return ServerSettings(
      Path: path, Encrypted: encrypted, Port: port,
      Signal: rtcEnabled ? signalingOrigin : nil)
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
    if let active, active.Path == path && active.Encrypted == encrypted
      && active.port == next.port && active.Signal == next.Signal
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
  private var serverEnvironment = ProcessInfo.processInfo.environment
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
  func decide(_ command: String, _ device: Device) {
    if command == "revoke" || command == "allow-update" {
      let allow = command == "allow-update"
      let alert = NSAlert()
      alert.messageText = allow ? "이 기기에서 Mac 업데이트를 시작하도록 허용할까요?" : "이 기기의 연결을 해제할까요?"
      alert.informativeText = allow
        ? "\(device.Name) · \(device.ID.prefix(8))\n이 기기에서 새 버전을 설치하고 Mac 앱과 서버를 재시작할 수 있습니다. 본인의 기기인지 확인하세요."
        : "현재 전송과 세션을 종료합니다. 다시 연결하려면 승인이 필요합니다."
      alert.addButton(withTitle: "취소")
      alert.addButton(withTitle: allow ? "업데이트 허용" : "연결 해제")
      guard alert.runModal() == .alertSecondButtonReturn else { return }
    }
    send(command, id: device.ID)
  }
  func send(_ command: String, id: String = "") {
    guard let input else { return }
    do {
      let data = try JSONEncoder().encode(["Action": command, "ID": id])
      try input.fileHandleForWriting.write(contentsOf: data + Data([10]))
    } catch { self.error = "서버에 요청을 전달할 수 없습니다." }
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
    p.environment = serverEnvironment
    p.standardInput = stdin
    p.standardOutput = stdout
    p.standardError = FileHandle.nullDevice
    do {
      let payload = try JSONEncoder().encode(settings(port: Int(port) ?? defaultPort))
      try p.run()
      serverEnvironment.removeValue(forKey: "MINICLOUD_UPDATE_RESULT")
      serverEnvironment.removeValue(forKey: "MINICLOUD_UPDATE_PROBE")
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
              if !warning.isEmpty || state.Update?.Status == "failed" { tab = 1 }
            }
            report = state
            if state.Update?.Status == "installing" {
              // The installer is now waiting for both the server and this app to exit.
              NSApp.terminate(nil)
              return
            }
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
  func access(_ state: Report) -> some View {
    let requests = state.Pending ?? []
    let devices = state.Devices ?? []
    return ScrollView {
      VStack(alignment: .leading, spacing: 14) {
        Text("연결 요청").font(.headline)
        Text("번호를 비교하세요. QR 승인 권한은 다른 브라우저에 파일 접근을 허용하므로 본인의 Android 앱에만 부여하세요.")
          .foregroundStyle(.secondary)
        if let notice = state.Notice, !notice.isEmpty { Text(notice).foregroundStyle(.red) }
        if requests.isEmpty { Text("대기 중인 요청이 없습니다.").padding(.vertical, 10) }
        ForEach(requests.sorted { $0.Code < $1.Code }, id: \.ID) { item in
          HStack(spacing: 14) {
            Text(item.Code).font(.title2.bold().monospacedDigit()).foregroundStyle(accent)
            Text(item.Name)
            Text(item.Remember ? "기억하기" : "이번 세션만").foregroundStyle(.secondary)
            Spacer()
            Button("거절") { host.decide("deny", item) }
            Button("승인") { host.decide("approve", item) }.buttonStyle(.borderedProminent)
          }.padding(14).background(panel).cornerRadius(8)
        }
        Divider()
        Text("승인한 기기").font(.headline)
        if devices.contains(where: { $0.Registered == true }) {
          Text("업데이트를 허용한 기기는 이 Mac에 새 버전을 설치하고 서버를 재시작할 수 있습니다.")
            .foregroundStyle(.secondary)
        }
        if devices.isEmpty { Text("등록된 기기가 없습니다.").foregroundStyle(.secondary) }
        ForEach(devices.sorted { $0.ID < $1.ID }, id: \.ID) { item in
          HStack(spacing: 12) {
            Image(systemName: "globe")
            VStack(alignment: .leading, spacing: 4) {
              Text(item.Name)
              HStack(spacing: 8) {
                Text(String(item.ID.prefix(8))).monospaced()
                Text(item.Registered == true ? "등록됨" : "일회용")
                Text(item.Online ? "세션 유효" : "연결 대기")
              }.font(.caption).foregroundStyle(.secondary)
            }
            Spacer()
            if item.Registered == true {
              Toggle("업데이트 허용", isOn: Binding(
                get: { item.CanUpdate == true },
                set: { host.decide($0 ? "allow-update" : "deny-update", item) }
              )).toggleStyle(.checkbox)
            }
            Button("연결 해제") { host.decide("revoke", item) }
          }.padding(14).background(panel).cornerRadius(8)
        }
      }.frame(maxWidth: .infinity, alignment: .leading)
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
        Text(host.url.absoluteString).textSelection(.enabled).font(.system(.body, design: .monospaced))
        Spacer()
        Button("브라우저에서 열기") { NSWorkspace.shared.open(host.url) }.buttonStyle(.borderedProminent)
          .disabled(!host.api || !host.web)
      }.padding(.horizontal, 20).frame(height: 76).background(panel)
      if let url = state.WebRTCURL, !url.isEmpty {
        HStack {
          VStack(alignment: .leading, spacing: 5) {
            Label(state.Signaling == true
              ? (state.TURN == true ? "WebRTC · 대기 중 · TURN 설정됨" : "WebRTC · 직접 연결 대기 중")
              : "WebRTC · 시그널링 서버 연결 중",
                  systemImage: "antenna.radiowaves.left.and.right")
            Text(state.Signaling == true ? url : "연결되면 외부 주소를 복사할 수 있습니다. 지연되면 인터넷 연결을 확인하세요.")
              .font(.caption).lineLimit(1).truncationMode(.middle).textSelection(.enabled).help(url)
          }
          Spacer()
          Button("외부 주소 복사") { copyRTC(url) }.disabled(state.Signaling != true)
        }.padding(.horizontal, 20).frame(height: 68).background(panel)
      }
    }.background(Color(nsColor: .separatorColor)).clipShape(RoundedRectangle(cornerRadius: 10))
      .overlay(RoundedRectangle(cornerRadius: 10).stroke(.quaternary))
  }
  func copyRTC(_ value: String) {
    NSPasteboard.general.clearContents()
    NSPasteboard.general.setString(value, forType: .string)
  }
  func field<Content: View>(_ symbol: String, _ title: String, @ViewBuilder control: () -> Content)
    -> some View
  {
    HStack(spacing: 10) {
      Image(systemName: symbol).foregroundStyle(.secondary).frame(width: 18)
      Text(title).fontWeight(.medium).frame(width: 100, alignment: .leading)
      control()
    }.padding(.horizontal, 18).frame(height: 58).background(panel).disabled(host.updating)
  }
  var canEditSettings: Bool { !host.configured || host.editing }
  var updateSettings: some View {
    let update = host.report?.Update
    let version = update?.Current
      ?? Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "—"
    return VStack(alignment: .leading, spacing: 6) {
      HStack(spacing: 10) {
        Image(systemName: "arrow.triangle.2.circlepath").foregroundStyle(.secondary).frame(width: 18)
        Text("호스트 버전").fontWeight(.medium).frame(width: 100, alignment: .leading)
        Text(version).monospacedDigit().textSelection(.enabled)
        if let update, update.Available && !update.CanUpdate {
          Text("새 버전 \(update.Latest)").monospacedDigit().foregroundStyle(.secondary)
        }
        Spacer()
        if host.updating { ProgressView().controlSize(.small) }
        Button("업데이트 확인") { host.send("update-check") }
          .disabled(update == nil || host.updating)
        if let update, update.Available && update.CanUpdate {
          Button("\(update.Latest) 업데이트") { host.send("update-install", id: update.Latest) }
            .buttonStyle(.borderedProminent)
            .disabled(host.updating || host.pending || host.editing)
        }
      }
      if let update {
        if !update.Message.isEmpty {
          Text(update.Message).foregroundColor(update.Status == "failed" ? .red : .secondary)
        }
        if update.Available && update.CanUpdate && !host.updating {
          Text(host.pending || host.editing
            ? "설정 변경을 적용하거나 취소한 후 업데이트하세요."
            : "업로드가 끝나면 새 버전을 설치하고 앱과 서버를 자동으로 재시작합니다.")
            .foregroundStyle(.secondary)
        }
      } else {
        Text("서버가 실행 중일 때 업데이트를 확인할 수 있습니다.").foregroundStyle(.secondary)
      }
    }.padding(.horizontal, 18).padding(.vertical, 14).background(panel)
  }
  var fields: some View {
    VStack(spacing: 1) {
      if host.configured { updateSettings }
      field("network", "로컬 웹 포트") {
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
      field("antenna.radiowaves.left.and.right", "WebRTC") {
        Text("외부 접속").foregroundStyle(.secondary)
        Spacer()
        Toggle("WebRTC 외부 접속", isOn: $host.rtcEnabled).toggleStyle(.switch).labelsHidden()
          .disabled(!canEditSettings)
      }
      if host.rtcEnabled {
        field("link", "시그널링 서버") {
          Text(signalingOrigin).textSelection(.enabled)
          Spacer()
        }
        Text("연결 정보와 IP가 시그널링 서버에 전달됩니다. 직접 연결이 차단된 네트워크에서는 사용할 수 없습니다.")
          .font(.callout).foregroundStyle(.secondary).padding(12).frame(maxWidth: .infinity, alignment: .leading).background(panel)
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
      }.frame(height: 28).disabled(host.updating)
      ScrollView { fields }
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
            ? "파일 접근은 Mac 또는 등록된 Android 앱에서 승인합니다."
            : "빈 폴더 또는 기존 minicloud 저장소를 선택하세요. 처음 연결하는 기기는 Mac에서 승인하세요.\n암호화 설정은 새 업로드에 적용됩니다. 개별 파일은 웹 상세에서 바꿀 수 있습니다."
        ).foregroundStyle(.secondary)
      }
      Divider()
      HStack {
        if host.configured {
          Button("종료") { NSApp.terminate(nil) }
          Spacer()
          Button(host.report == nil ? "다시 시도" : "서버 재시작") {
            if host.report == nil || confirm(true) { host.start() }
          }.disabled(host.editing || host.updating).buttonStyle(.borderedProminent)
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
            Text((host.report?.Pending ?? []).isEmpty ? "연결 기기" : "연결 기기 •").tag(2)
            Text(host.pending || host.updating ? "설정 •" : "설정").tag(1)
          }.pickerStyle(.segmented).labelsHidden().fixedSize().disabled(host.starting)
        }
      }
      if host.starting {
        ProgressView("저장소와 서버 확인 중…").frame(maxWidth: .infinity, maxHeight: .infinity)
      } else if !host.configured || host.tab == 1 {
        settings
      } else if let report = host.report {
        if host.tab == 2 { access(report) } else { dashboard(report) }
      } else {
        Label("서버가 중지되었습니다. 설정에서 다시 시도하세요.", systemImage: "exclamationmark.triangle").frame(
          maxWidth: .infinity, maxHeight: .infinity)
      }
    }.padding(26).frame(width: 712, height: 552, alignment: .topLeading).tint(accent)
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
    if host.report?.Update?.Status == "installing" { return .terminateNow }
    if host.process != nil && !confirm(false) { return .terminateCancel }
    return .terminateNow
  }
  func applicationWillTerminate(_ notification: Notification) { host.stop() }
}
