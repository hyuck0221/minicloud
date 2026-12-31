import AppKit
import SwiftUI

func localIPv4Addresses() -> [String] {
  var interfaces: UnsafeMutablePointer<ifaddrs>?
  guard getifaddrs(&interfaces) == 0, let interfaces else { return [] }
  defer { freeifaddrs(interfaces) }
  var addresses = Set<String>()
  var current: UnsafeMutablePointer<ifaddrs>? = interfaces
  while let interface = current {
    let info = interface.pointee
    current = info.ifa_next
    guard let address = info.ifa_addr, address.pointee.sa_family == AF_INET,
      info.ifa_flags & UInt32(IFF_UP) != 0, info.ifa_flags & UInt32(IFF_LOOPBACK) == 0
    else { continue }
    var buffer = [CChar](repeating: 0, count: Int(INET_ADDRSTRLEN))
    guard getnameinfo(address, socklen_t(address.pointee.sa_len), &buffer, socklen_t(buffer.count),
                      nil, 0, NI_NUMERICHOST) == 0
    else { continue }
    let ip = buffer.withUnsafeBufferPointer { String(cString: $0.baseAddress!) }
    if !ip.hasPrefix("169.254.") { addresses.insert(ip) }
  }
  return addresses.sorted()
}

struct BrowserTrust: Decodable {
  let Certificate: Data
  let Fingerprint: String

  func appleProfile() throws -> Data {
    let identifier = "org.minicloud.host.ca." + Fingerprint.lowercased()
    let payload: [String: Any] = [
      "PayloadType": "com.apple.security.root",
      "PayloadIdentifier": identifier + ".certificate",
      "PayloadUUID": UUID().uuidString,
      "PayloadDisplayName": "minicloud Local CA",
      "PayloadVersion": 1,
      "PayloadContent": Certificate,
    ]
    let profile: [String: Any] = [
      "PayloadType": "Configuration",
      "PayloadIdentifier": identifier,
      "PayloadUUID": UUID().uuidString,
      "PayloadDisplayName": "minicloud Local CA",
      "PayloadDescription": "이 Mac의 minicloud HTTPS에 연결하기 위한 신뢰용 인증서",
      "PayloadVersion": 1,
      "PayloadContent": [payload],
    ]
    return try PropertyListSerialization.data(fromPropertyList: profile, format: .xml, options: 0)
  }
}

struct TrustGuide: View {
  enum Device: String, CaseIterable {
    case android = "Android"
    case appleMobile = "iPhone·iPad"
    case mac = "Mac"
    case windows = "Windows"

    var instruction: String {
      switch self {
      case .android:
        "설정에서 ‘CA 인증서 설치’를 검색해 내보낸 .cer 파일을 선택하세요. Pixel에서는 보안 및 개인정보 보호 → 추가 보안 설정 → 암호화 및 사용자 인증 정보 → 인증서 설치 → CA 인증서에 있습니다."
      case .appleMobile:
        "옮긴 .mobileconfig 파일을 열고 설정 → 일반 → VPN 및 기기 관리에서 프로파일을 설치하세요. 그다음 설정 → 일반 → 정보 → 인증서 신뢰 설정에서 minicloud CA의 완전한 신뢰를 켜세요."
      case .mac:
        "키체인 접근에서 로그인 키체인에 .cer 파일을 가져오세요. minicloud Local CA를 열고 신뢰 설정에서 SSL을 ‘항상 신뢰’로 변경하세요."
      case .windows:
        ".cer 파일을 열고 인증서 설치를 선택하세요. 저장 위치는 ‘현재 사용자’, 인증서 저장소는 ‘신뢰할 수 있는 루트 인증 기관’을 선택하세요."
      }
    }
  }

  let url: String
  let trust: BrowserTrust
  @Environment(\.dismiss) private var dismiss
  @ViewState private var device = Device.android
  @ViewState private var exportError = ""

  private func export() {
    exportError = ""
    let panel = NSSavePanel()
    panel.nameFieldStringValue = device == .appleMobile ? "minicloud-ca.mobileconfig" : "minicloud-ca.cer"
    guard panel.runModal() == .OK, let destination = panel.url else { return }
    do {
      let data = device == .appleMobile ? try trust.appleProfile() : trust.Certificate
      try data.write(to: destination, options: .atomic)
    } catch {
      exportError = "인증서를 저장할 수 없습니다. 다른 폴더를 선택하세요."
    }
  }

  var body: some View {
    VStack(alignment: .leading, spacing: 14) {
      Text("기기 연결 안내").font(.title2.bold())
      Text(url).font(.system(.body, design: .monospaced)).textSelection(.enabled)
        .accessibilityLabel("접속 주소 \(url)")

      Picker("접속 기기", selection: $device) {
        ForEach(Device.allCases, id: \.self) { Text($0.rawValue).tag($0) }
      }.pickerStyle(.segmented)

      Text("1. 이 Mac에서 신뢰용 인증서를 내보내고 USB나 AirDrop처럼 신뢰할 수 있는 방법으로 접속 기기에 옮기세요.")
      Button("신뢰용 인증서 내보내기…", action: export).buttonStyle(.borderedProminent)
      if !exportError.isEmpty {
        Label(exportError, systemImage: "exclamationmark.triangle").foregroundStyle(.red)
      }
      Text("2. \(device.instruction)").fixedSize(horizontal: false, vertical: true)
      Text("3. 브라우저에서 위 주소를 열고, Mac 앱의 ‘연결 기기’에서 번호를 확인해 승인하세요.")
        .fixedSize(horizontal: false, vertical: true)

      Divider()
      Text("이 인증서를 설치하면 기기가 이 minicloud CA가 서명한 인증서를 신뢰합니다. 이 Mac에서 직접 내보낸 파일을 사용하고, 접속을 그만 쓰면 기기에서 제거하세요.")
        .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
      Text("SHA-256 지문").font(.caption).foregroundStyle(.secondary)
      Text(trust.Fingerprint).font(.system(.caption, design: .monospaced)).textSelection(.enabled)
      HStack {
        Spacer()
        Button("닫기") { dismiss() }.keyboardShortcut(.cancelAction)
      }
    }.padding(24).frame(width: 550, alignment: .leading)
  }
}
