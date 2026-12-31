# WebRTC 외부 접속 설계

외부 접속은 기본 꺼짐이다. WebRTC를 켜면 Mac은 고정 주소 `https://minicloud.hshim.dev`를 사용하고 저장소의 서명 공개키 지문을 `/#rtc=` 뒤에 붙인다. 기존 설정에서 WebRTC가 켜져 있으면 재시작 시 이 주소로 전환한다. 꺼져 있으면 연결하지 않는다. 여러 소유자의 저장소가 하나의 시그널링 배포를 공유한다. 저장소별 Room ID는 Mac이 자동으로 계산한다. 사용자가 방을 등록하거나 서버 환경 변수를 바꿀 필요가 없다. 호스트 주소, 공개키 지문은 파일 접근 자격이 아니다. 외부 파일 접속은 WebRTC만 지원한다. Mac 자체의 로컬 UI와 상태 확인용 HTTP는 루프백 전용이다. 기존 직접 HTTPS 설정과 프록시 호스트 환경 변수는 무시하며 WebRTC로 자동 공개하지 않는다. 저장소와 키, 기존 기기 등록 내역은 보존한다. 이전 HTTPS 주소에서 쓰던 기기는 새 외부 주소로 다시 승인한다. 기존에 설치한 개인 인증서나 신뢰 설정은 자동 삭제하지 않는다. Mac은 수신용 HTTP 포트를 추가로 공개하지 않는다. WebRTC는 ICE 후보로 동적인 UDP 포트를 사용한다.

## 신뢰 범위

외부 브라우저에서는 배포한 웹 코드와 서비스 워커, 배포 계정 및 Cloudflare을 신뢰해야 한다. 이 경로가 변조되면 브라우저 평문이나 승인 절차를 보호할 수 없다. 신뢰하는 배포에서만 사용하고 링크는 Mac에서 직접 확인한다. Android는 내장 클라이언트를 사용한다. 이전 도메인에서 등록한 기기는 새 링크로 다시 승인한다. 연결 상대와 시그널링 운영자는 ICE 후보를 통해 IP와 네트워크 정보를 알 수 있다. 링크를 아는 사람은 연결을 시도할 수 있다. 자신의 화면에서 요청한 번호만 승인한다.

Cloudflare Pages가 웹 앱을 제공한다. Pages Function은 `wss://minicloud.hshim.dev/api/signal` 요청을 서비스 바인딩으로 비공개 Worker에 전달한다. Mac과 접속 기기는 WebSocket 하위 프로토콜에 역할과 Room ID를 보낸다. Room ID는 URL 경로나 쿼리에 넣지 않지만 Cloudflare에 공개되는 연결 정보다. 요청 헤더, 본문, 링크와 SDP를 로그에 기록하지 않는다.

Room ID별 Durable Object가 하나의 인증된 Mac과 연결을 요청한 기기를 이어 준다. Mac은 새로운 소켓마다 서버가 생성한 일회용 난수에 Keychain 신원으로 서명한다. 서버는 서명과 공개키 지문이 일치할 때만 기존 Mac 연결을 교체한다. 클라이언트는 연결할 때만 소켓을 열고 Mac의 응답 서명과 원래 제안, 요청 ID 및 링크의 공개키 지문을 확인한다. 파일 API, 저장 키, 로그인 세션, 파일 경로는 전송하지 않는다. 새 브라우저 등록에는 별도로 소유자 승인이 필요하다.

시그널링은 WebSocket Hibernation을 사용한다. 소켓에 역할, 연결 식별자, 요청 지문 등 전달에 필요한 임시 정보만 연결하고 메시지나 방 목록을 DB에 저장하지 않는다. 브라우저 등록 정보는 Room ID별로 구분한다. 브라우저 배포 출처에 대한 신뢰는 모든 방에 적용된다. 외부 접속 중단이나 직접 연결 실패 시 파일 API를 HTTP나 유료 TURN으로 자동 우회하지 않는다.

## 파일 전송

신뢰할 수 있는 순서 보장 DataChannel을 요청마다 연다. 고정된 minicloud API만 허용하며 URL을 외부로 프록시하지 않는다. 기존 Mac/Android 승인과 세션 인증 및 age 스트림을 그대로 사용한다. 16 KiB 이하 본문 메시지와 수신 확인으로 메모리 사용을 제한한다. 이벤트, 미디어 범위 요청, ZIP도 같은 경로를 쓴다. 중단된 쓰기를 자동 재시도하지 않으며 완료되지 않은 업로드는 기존 정리 절차를 따른다. 기기 해제 후 기존 세션은 폐기되며 이미 받은 사본은 삭제할 수 없다.

## 선택적 소유자 TURN

기본값은 STUN과 직접 연결이다. Mac 소유자가 직접 운영하거나 이용 조건을 확인한 TURN을 Mac 프로세스의 환경 변수로 지정한 경우에만 Mac에서 릴레이 후보를 추가한다. TURN은 DTLS 암호문, 양쪽 IP, 전송 시각과 크기를 볼 수 있다. TURN 계정은 Mac에서만 사용하고 Cloudflare, 브라우저와 Android에 배포하지 않는다. ICE 후보 수집만으로도 할당이 발생한다. 운영자는 해당 계정 트래픽 한도와 접근 정책을 관리해야 한다. 임의의 유료 서비스 가입이나 과금 전환은 없다. 원격 클라이언트 자체가 UDP를 쓸 수 없는 경우는 이 방식으로도 실패할 수 있다.

## 설정

1. Mac에서 저장소를 시작한 뒤 **설정 → 설정 변경 → WebRTC 외부 접속**을 켜고 저장한다. **서버 재시작**을 누른다.
2. 홈에서 WebRTC가 대기 상태가 되면 **외부 주소 복사**를 누른다.
3. 브라우저 또는 Android에 `https://minicloud.hshim.dev/#rtc=…` 전체 주소를 붙여 넣는다. 최초 연결 요청은 두 화면의 번호를 대조한 후 승인한다. 다른 저장소로 전환하면 새 링크를 복사하고 별도로 승인한다. 휴대전화로 새 브라우저를 승인하려면 Android 등록 시 QR 승인 권한을 선택한다.
4. 외부 접속을 끄려면 Mac에서 WebRTC를 끄고 저장한 뒤 서버를 재시작한다. 연결 기기에서 더 이상 쓰지 않는 등록도 해제한다.

시그널링 운영자가 `minicloud-signaling-server`를 Workers와 Pages에 배포하고 Pages에 도메인을 연결한다. 외부 DB나 사용자별 등록은 없다. 사용량 한도는 모든 방이 공유한다. 기존 HTTP 시그널링과 호환되지 않으므로 서버, Mac과 Android를 함께 업데이트한다. 기존 링크는 그대로 사용한다.

### 연결 조건

Mac은 시그널링 WebSocket을 유지하고 끊기면 지연을 늘리며 자동 재연결한다. 시그널링 장애는 로컬 서비스나 이미 연결된 데이터 채널을 종료하지 않는다. Mac이 깨어 있고 앱이 실행 중이어야 한다. 외부 연결은 [Cloudflare STUN](https://developers.cloudflare.com/realtime/turn/faq/)과 브라우저 또는 Android의 ICE를 사용한다. 직접 연결 가능 여부는 네트워크에 따라 다르다. 접속 중 IP 변경으로 연결이 끊기면 다시 연결하고 진행 중인 전송을 확인한다.

선택적 TURN은 Mac 앱을 실행하는 프로세스 환경에 `MINICLOUD_TURN_URL`(예 `turns:turn.example.com:5349?transport=tcp`), `MINICLOUD_TURN_USERNAME`, `MINICLOUD_TURN_PASSWORD` 세 가지를 모두 지정한다. 비밀번호는 운영체제의 비밀 관리 도구를 통해 전달한다. 저장소나 배포 설정에 기록하지 않는다. 설정됨 표시는 자격 증명이나 릴레이 연결 성공을 보증하지 않는다.

## 검증

두 저장소를 같은 상위 폴더에 두고 macOS에서 실행한다. WebRTC 통합 테스트에는 시그널링 저장소에 설치한 Wrangler와 Chrome, Playwright가 필요하다. 테스트는 로컬 Workers 런타임을 루프백에서만 실행한다. 기존 격리 테스트처럼 테스트 저장소 키를 실제 로그인 Keychain에 생성한다.

```sh
(cd rtc && go test -race ./...)
(cd host && go test -race ./... && ./build.sh)
(cd android/protocol && go test ./...)
(cd ../minicloud-signaling-server && npm ci && npm run sync && npm run check)
node host/tests/rtc.cjs
```

Android 전송도 테스트하려면 일회용 에뮬레이터에 디버그 앱과 테스트 APK를 설치한다. 다음 명령은 `adb`가 PATH에 있고 대상 에뮬레이터를 지정한 상태에서 실행한다.

```sh
(cd android && ./gradlew assembleDebug assembleDebugAndroidTest)
adb -s "$RTC_EMULATOR" install -r android/build/outputs/apk/debug/minicloud-debug.apk
adb -s "$RTC_EMULATOR" install -r android/build/outputs/apk/androidTest/debug/minicloud-debug-androidTest.apk
RTC_EMULATOR="$RTC_EMULATOR" node host/tests/rtc.cjs
```

테스트용 시그널링만 adb reverse와 로컬 HTTP를 사용한다. 파일은 WebRTC를 통해 전송한다. 운영 앱 설정은 HTTPS를 요구한다. 공개 배포 후 별도로 LTE/5G, 회사 Wi-Fi, 장시간 대용량 전송, Mac 잠자기 복귀와 네트워크 변경을 확인한다.
