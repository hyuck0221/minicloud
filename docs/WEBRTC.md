# WebRTC 외부 접속 설계

외부 접속은 기본 꺼짐이다. WebRTC를 켜면 Mac은 고정 주소 `https://minicloud.hshim.dev`를 사용하고 저장소의 서명 공개키 지문을 `/#rtc=` 뒤에 붙인다. 기존 설정에서 WebRTC가 켜져 있으면 재시작 시 이 주소로 전환한다. 꺼져 있으면 연결하지 않는다. 한 배포에 한 저장소를 허용한다. 호스트 주소, 공개키 지문은 파일 접근 자격이 아니다. 로컬 HTTP, 직접 HTTPS, 사설 프록시, 저장소 키와 복구 조건은 바뀌지 않는다. Mac은 수신용 HTTP 포트를 추가로 공개하지 않는다. WebRTC는 ICE 후보로 동적인 UDP 포트를 사용한다.

## 신뢰 범위

외부 브라우저에서는 배포한 웹 코드와 서비스 워커, 배포 계정 및 Vercel을 신뢰해야 한다. 이 경로가 변조되면 브라우저 평문이나 승인 절차를 보호할 수 없다. 신뢰하는 배포에서만 사용하고 링크는 Mac에서 직접 확인한다. Android는 내장 클라이언트를 사용한다. 이전 도메인에서 등록한 기기는 새 링크로 다시 승인한다. 연결 상대와 시그널링 운영자는 ICE 후보를 통해 IP와 네트워크 정보를 알 수 있다. 링크를 아는 사람은 연결을 시도할 수 있다. 자신의 화면에서 요청한 번호만 승인한다.

Vercel에는 웹 정적 파일과 /api/signal만 둔다. Redis에 수십 초 동안 연결 제안 및 응답(SDP와 ICE 후보)을 보관한다. 호스트는 기존 Keychain 신원으로 요청과 응답에 서명한다. 클라이언트는 링크의 공개키 지문과 해당 요청에 대한 응답 서명을 확인한다. 신호 서버에 파일 API, 저장 키, 로그인 세션, 파일 경로를 전송하지 않는다. 시그널링과 STUN이 불가능하거나 방화벽이 직접 연결을 차단하면 접속에 실패할 수 있다. 유료 TURN 또는 일반 HTTP 프록시로 자동 우회하지 않는다.

## 파일 전송

신뢰할 수 있는 순서 보장 DataChannel을 요청마다 연다. 고정된 minicloud API만 허용하며 URL을 외부로 프록시하지 않는다. 기존 Mac/Android 승인과 세션 인증 및 age 스트림을 그대로 사용한다. 16 KiB 이하 본문 메시지와 수신 확인으로 메모리 사용을 제한한다. 이벤트, 미디어 범위 요청, ZIP도 같은 경로를 쓴다. 중단된 쓰기를 자동 재시도하지 않으며 완료되지 않은 업로드는 기존 정리 절차를 따른다. 기기 해제 후 기존 세션은 폐기되며 이미 받은 사본은 삭제할 수 없다.

## 선택적 소유자 TURN

기본값은 STUN과 직접 연결이다. Mac 소유자가 직접 운영하거나 이용 조건을 확인한 TURN을 Mac 프로세스의 환경 변수로 지정한 경우에만 Mac에서 릴레이 후보를 추가한다. TURN은 DTLS 암호문, 양쪽 IP, 전송 시각과 크기를 볼 수 있다. TURN 계정은 Mac에서만 사용하고 Vercel, 브라우저와 Android에 배포하지 않는다. ICE 후보 수집만으로도 할당이 발생한다. 운영자는 해당 계정 트래픽 한도와 접근 정책을 관리해야 한다. 임의의 유료 서비스 가입이나 과금 전환은 없다. 원격 클라이언트 자체가 UDP를 쓸 수 없는 경우는 이 방식으로도 실패할 수 있다.

## 설정

1. 로컬 저장소를 시작하고 Mac **설정 → 설정 변경 → WebRTC**를 켠다. **Room ID 복사**로 현재 저장소의 43자 지문을 얻는다. WebRTC 활성화 전에는 외부 서비스에 연결하지 않는다.
2. 별도 저장소 `minicloud-signaling-server`를 Vercel에 배포한다. 루트의 README에 따라 Upstash Redis Free의 `UPSTASH_REDIS_REST_URL`, `UPSTASH_REDIS_REST_TOKEN`과 Mac의 `MINICLOUD_ROOM`을 Production에 설정한다. Redis는 함수 인스턴스가 달라도 연결 제안과 응답을 전달한다. 한 프로젝트는 한 저장소만 취급한다.
3. Vercel 프로젝트에 `minicloud.hshim.dev`를 연결하고 DNS와 HTTPS가 준비되면 Mac에서 WebRTC 설정을 저장하고 서버를 다시 시작한다. 주소 입력은 필요 없다. 대기열 조회가 성공하면 대시보드에서 **외부 주소 복사**를 누른다. 이전 저장소와 다른 저장소로 전환할 때는 Room ID를 다시 설정한다.
4. 브라우저 또는 Android에 `https://minicloud.hshim.dev/#rtc=…` 전체 주소를 붙여 넣는다. 첫 요청 시 두 화면의 번호를 대조한 후 승인한다. 기존 HTTPS 주소로 등록한 Android는 외부 주소로 별도 등록해야 한다. 휴대전화로 새 브라우저를 승인하려면 기기 등록 시 QR 승인 권한을 선택한다.
5. 외부 접속을 끄려면 Mac에서 WebRTC를 끄고 변경을 저장한 뒤 서버를 재시작한다. 연결 기기에서 더 이상 쓰지 않는 등록도 해제한다.

### 연결 조건

시그널링은 8초 간격으로 조회하고 장애 시 25초 간격으로 다시 시도한다. 신호 서버가 중단되어도 로컬 파일 서버는 계속 동작한다. Mac이 깨어 있고 앱이 실행 중이어야 한다. 외부 연결은 [Cloudflare STUN](https://developers.cloudflare.com/realtime/turn/faq/)과 브라우저 또는 Android의 ICE를 사용한다. 직접 연결 가능 여부는 네트워크에 따라 다르다. 접속 중 IP 변경으로 연결이 끊기면 다시 연결하고 진행 중인 전송을 확인한다.

선택적 TURN은 Mac 앱을 실행하는 프로세스 환경에 `MINICLOUD_TURN_URL`(예 `turns:turn.example.com:5349?transport=tcp`), `MINICLOUD_TURN_USERNAME`, `MINICLOUD_TURN_PASSWORD` 세 가지를 모두 지정한다. 비밀번호는 운영체제의 비밀 관리 도구를 통해 전달한다. 저장소나 배포 설정에 기록하지 않는다. 설정됨 표시는 자격 증명이나 릴레이 연결 성공을 보증하지 않는다.

## 검증

두 저장소를 같은 상위 폴더에 두고 macOS에서 실행한다. WebRTC 통합 테스트에는 Redis 서버와 redis-cli, Chrome 및 Playwright가 필요하다. Redis는 임시 Unix 소켓으로만 열고 시그널링 테스트 서버는 루프백에만 연다. 기존 격리 테스트처럼 테스트 저장소 키를 실제 로그인 Keychain에 생성한다.

```sh
(cd rtc && go test -race ./...)
(cd host && go test -race ./... && ./build.sh)
(cd android/protocol && go test ./...)
(cd ../minicloud-signaling-server && npm run sync && npm run check)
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
