# 버전 관리와 업데이트 신뢰 범위

배포 원본은 공개 저장소 [hyuck0221/minicloud의 GitHub Releases](https://github.com/hyuck0221/minicloud/releases)다. `host/vX.Y.Z`와 `android/vX.Y.Z`를 독립적으로 배포한다. 각 제품은 공개된 정식 릴리스 중 해당 접두사의 숫자 버전만 비교한다. 사용자가 확인할 때만 GitHub에 연결하며 파일 서비스와는 별개다. 새 수신 포트를 열지 않는다.

- Mac의 설정에서 직접 업데이트할 수 있다. 원격 실행은 Mac 소유자가 **연결 기기**에서 별도로 업데이트를 허용한 등록 기기의 인증된 세션에서만 가능하다. 기존 기기의 기본값은 허용 안 함이다. 기기 이름, User-Agent, QR 승인 권한을 설치 권한으로 사용하지 않는다. 기기 해제 시 권한도 삭제된다. 서버는 클라이언트가 지정한 URL, 경로 또는 명령을 실행하지 않는다.
- 업로드 요청이 대기 중이거나 쓰는 중이면 먼저 끝날 때까지 기다린다. 대기열이 비는 시점부터 새 업로드를 막고 Mac에서 다운로드와 검증을 진행한다. Android는 아직 서버에 전달하지 않은 자체 대기열도 먼저 비운다. 설치 시 서비스가 잠시 멈추며 기존 세션은 종료된다.
- 호스트는 최초 설치본에 포함된 Ed25519 공개 키로 릴리스 ZIP의 서명을 검증한 뒤 앱 식별자, 버전과 코드 서명을 확인한다. 최초 설치본과 배포용 서명 키 관리자를 신뢰한다. 키가 없거나 검증이 실패하면 설치하지 않는다. 현재 사용자 권한으로만 앱을 교체하고 새 앱과 서버가 정상적으로 시작되지 않으면 이전 앱으로 되돌린다. 저장소, Keychain 키와 설정은 교체 대상에서 제외한다. 업데이트가 저장소 백업을 대신하지 않는다.
- Android는 같은 패키지와 서명자의 더 높은 버전 APK만 시스템 설치 화면으로 넘긴다. 기기의 외부 앱 설치 허용 및 시스템의 최종 확인이 필요할 수 있다. 배포 키는 소스나 설치본에 넣지 않는다.

## 처음 설치하고 업데이트하기

1. [Releases](https://github.com/hyuck0221/minicloud/releases)에서 가장 높은 정식 `host/v…`의 `minicloud-host.zip`을 받아 압축을 푼다. 이전 앱을 종료한 뒤 사용자 계정으로 쓸 수 있는 로컬 폴더에 `minicloud.app`을 설치한다. Mac의 저장소나 설정 폴더 안에 앱을 넣지 않는다. 처음 설치하거나 업데이트 검증 키가 없는 개발 빌드에서 옮기는 경우에는 이 단계를 직접 진행한다.
2. Mac 앱 **설정 → 호스트 버전 → 업데이트 확인**에서 새 버전이 보이면 해당 버전의 **업데이트**를 누른다. 저장한 서버 설정 변경이 있으면 먼저 적용하거나 취소한다. 서버가 실행 중이어야 한다.
3. Android는 가장 높은 정식 `android/v…`의 `minicloud-android.apk`를 처음 한 번 설치한다. **설정 → Android 앱 → 업데이트 확인 → 업데이트**를 사용한다. 호스트에 연결하지 않아도 된다. 테스트용 APK와 서명이 다르면 교체할 수 없다. [Android 설치와 기기 등록](../android/README.md)
4. 원격 설치를 쓰려면 본인의 Android 앱을 Mac에 기억하도록 등록한다. Mac **연결 기기**에서 해당 기기의 **업데이트 허용**을 켜고 확인한다. Android의 **설정 → Mac 호스트**에서 **상태 새로고침 → 업데이트 확인 → 업데이트**를 누른다. 설치 파일은 Mac이 직접 받는다. 원격 접속은 기존 [WebRTC 설정](WEBRTC.md)을 따른다.

원격 상태 조회는 인증한 기기에서 가능하다. GitHub 확인과 설치 요청은 업데이트를 허용한 기기에서 가능하다. 기억한 브라우저에도 같은 권한을 부여할 수 있으므로 기기를 확인하고 신뢰하는 기기에만 허용한다. 확인과 설치는 다른 파일 작업과 같은 세션 인증과 전송 암호화를 거친다. 설치 요청의 버전이 Mac에서 확인한 최신 버전과 일치해야 한다. 다운로드 전과 설치 직전에 권한을 다시 확인한다. 설치 프로그램에 인계한 뒤에는 권한을 회수해도 진행 중인 설치는 중단되지 않는다.

다른 기기에서 다운로드 중인 파일은 재시작으로 전송이 끊길 수 있다. 업로드 대기는 서버가 접수한 작업을 기준으로 한다. Android에서 직접 시작한 업데이트는 해당 기기의 로컬 전송까지 기다린다. Android에 전송 대기 중인 파일이 있다면 요청이 Mac에 전달될 때까지 앱을 열어 둔다. 설치 중에는 새 업로드를 받지 않는다. 새 서버가 실행되면 Android는 저장된 기기 키로 재연결을 시도한다.

## 배포 전 한 번만 설정할 항목

[저장소의 Actions secrets](https://github.com/hyuck0221/minicloud/settings/secrets/actions)에서 아래 **Repository secrets**를 등록한다. 배포 키와 암호의 백업은 저장소 밖에서 별도로 보호한다. 태그 생성 권한과 워크플로 변경 권한을 배포 담당자로 제한한다. [GitHub의 비밀 값 관리 안내](https://docs.github.com/en/actions/security-for-github-actions/security-guides/using-secrets-in-github-actions)

| 사용처 | 이름 | 값 |
| --- | --- | --- |
| Mac 필수 | `HOST_UPDATE_SEED` | 32바이트 Ed25519 시드를 표준 Base64로 인코딩한 한 줄 |
| Mac 선택 | `MACOS_CERTIFICATE_BASE64` | Developer ID Application 인증서와 개인 키가 든 .p12 파일의 Base64 |
| Mac 선택 | `MACOS_CERTIFICATE_PASSWORD` | 위 .p12의 암호. 두 선택 항목은 함께 설정한다. |
| Android 필수 | `ANDROID_KEYSTORE_BASE64` | Android 릴리스 키 저장소 파일의 Base64 |
| Android 필수 | `ANDROID_KEYSTORE_PASSWORD` | 키 저장소 암호 |
| Android 필수 | `ANDROID_KEY_ALIAS` | 앱 서명 키 별칭 |
| Android 필수 | `ANDROID_KEY_PASSWORD` | 해당 개인 키 암호 |

기존 배포 키가 있으면 그대로 사용한다. 아래는 새 프로젝트에서만 실행하는 예시다. 개인 키를 Git에 추가하지 않는다. GitHub CLI를 사용하지 않는 경우에는 macOS에서 `base64 -i 파일경로`로 키 저장소를 변환해 등록할 수 있다. 시드 파일은 이미 Base64로 인코딩되어 있다.

```sh
umask 077
keys="$(mktemp -d "$HOME/minicloud-signing.XXXXXX")"
openssl rand -base64 32 > "$keys/host.seed"
keytool -genkeypair -storetype PKCS12 -keystore "$keys/android.p12" \
  -alias minicloud -keyalg RSA -keysize 3072 -validity 10000

# 저장소 루트에서 로그인된 GitHub CLI를 사용하는 경우
gh secret set HOST_UPDATE_SEED < "$keys/host.seed"
base64 -i "$keys/android.p12" | tr -d '\n' | gh secret set ANDROID_KEYSTORE_BASE64
gh secret set ANDROID_KEY_ALIAS --body minicloud
# 위 PKCS12 예시는 두 항목에 같은 암호를 입력한다.
gh secret set ANDROID_KEYSTORE_PASSWORD
gh secret set ANDROID_KEY_PASSWORD
```

- Mac 배포는 시드에서 공개 키를 추출해 앱에 넣고 ZIP 원문에 대한 64바이트 서명을 `minicloud-host.zip.sig`로 게시한다. 검증 키가 없는 로컬 빌드는 버전 조회만 지원한다. 개발 빌드에 같은 키를 넣으려면 저장소 루트에서 `MINICLOUD_UPDATE_PUBLIC_KEY="$(HOST_UPDATE_SEED="$(cat "$keys/host.seed")" go run scripts/sign-host.go public)" ./host/build.sh`를 실행한다. 배포 시드를 분실하거나 바꾸면 기존 앱이 새 서명을 거부한다. 신뢰할 수 있는 경로로 새 앱을 직접 설치해야 한다.
- Mac ZIP 서명과 Apple 코드 서명은 별개다. 선택 항목을 생략하면 ad hoc 서명을 적용한다. 외부 배포에는 일관된 Developer ID를 권장한다. 공증은 자동화하지 않는다. macOS의 실행 정책과 로그인 Keychain 상태에 따라 최초 실행이나 재시작 때 Mac 앞에서 승인이 필요할 수 있다. [Apple의 코드 서명과 앱 식별](https://developer.apple.com/documentation/technotes/tn3127-inside-code-signing-requirements/) · [공증 안내](https://developer.apple.com/documentation/security/notarizing-macos-software-before-distribution)
- Android 앱은 설치된 APK와 같은 서명자를 요구한다. 서명 키 분실 시 기존 설치본을 덮어쓰는 업데이트를 배포할 수 없다. [Android 앱 서명 안내](https://developer.android.com/studio/publish/app-signing)

## 태그로 독립 배포

[워크플로](../.github/workflows/release.yml)를 포함한 커밋에서 원하는 제품의 태그만 올린다. 아래 두 예시는 각각 독립적으로 실행한다. 태그 하나당 해당 제품의 테스트와 빌드, 서명, GitHub Release 생성만 수행한다.

```sh
git tag host/v0.2.0
git push origin refs/tags/host/v0.2.0
```

```sh
git tag android/v0.4.0
git push origin refs/tags/android/v0.4.0
```

- 각 숫자는 0~999이며 앞에 불필요한 0을 붙이지 않는다. 이미 게시한 태그와 파일은 재사용하지 않고 더 높은 버전으로 배포한다. Android `versionName`, Mac `CFBundleShortVersionString`과 서버 버전은 접두사를 뺀 `X.Y.Z`다. 빌드 번호는 `5 + X × 1,000,000 + Y × 1,000 + Z`다. Android의 기존 코드 1~4를 유지하기 위한 규칙이다.
- Mac은 Apple Silicon과 Intel을 한 앱에 포함한다. Android는 서명된 APK를 게시한다. 릴리스 목록 전체에서 제품별 정식 버전을 숫자로 비교하므로 다른 제품의 최신 게시 시각이나 저장소의 Latest 표시에 영향받지 않는다. 초안, 사전 릴리스와 형식이 다른 태그는 제외한다. [GitHub 릴리스 API](https://docs.github.com/en/rest/releases/releases) · [릴리스 파일과 SHA-256](https://docs.github.com/en/rest/releases/assets)
- GitHub에 연결할 수 없거나 요청이 제한되면 나중에 다시 확인한다. 기존 앱은 계속 실행된다. 설치 중에는 같은 볼륨에서 앱 폴더를 교환한다. 새 서버가 90초 안에 해당 버전으로 응답하지 않으면 이전 앱으로 복귀를 시도한다. 전원 차단이나 디스크 오류로 앱이 열리지 않으면 저장소·설정·Keychain을 유지한 채 직전 정상 릴리스를 직접 다시 설치한다.
