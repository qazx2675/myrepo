# GSearch — 구글 AI 개요 채팅 (Chrome MV3 확장 프로그램)

사내 폐쇄망/보안 환경에서도 일반 Google 검색의 **AI 개요(AI Overview)**를 제미나이 데스크톱 앱처럼 편리하게 사용하고, 질의 전송 전 민감정보를 자동으로 마스킹하는 Chrome Manifest V3 확장 프로그램입니다.

---

## 1. 오프라인 / 폐쇄망 설치 안내

- 이 프로젝트는 **빌드 단계(`npm build`, 번들러 등)가 전혀 없는 순수 Vanilla JS / HTML / CSS** 로 구성되어 있습니다.
- 외부 CDN, 원격 폰트, 외부 스크립트 의존성이 없으므로 `gsearch-chat` 폴더 전체를 그대로 복사해 폐쇄망 PC에 반입한 뒤 즉시 Chrome에 로드할 수 있습니다.

### Chrome에 확장 프로그램 로드하기

1. Chrome 주소창에 `chrome://extensions` 입력 후 이동합니다.
2. 우측 상단의 **개발자 모드(Developer mode)** 토글을 **ON**으로 전환합니다.
3. 좌측 상단의 **압축해제된 확장 프로그램을 로드합니다(Load unpacked)** 버튼을 클릭합니다.
4. 복사한 `gsearch-chat` 폴더를 선택합니다.

---

## 2. 전역 단축키 변경 방법

기본 전역 단축키는 `Ctrl+Space` (`toggle-chat`: 채팅창 소환/숨김)입니다.

- **방법 A**: Chrome 주소창에 `chrome://extensions/shortcuts` 를 입력해 **GSearch — 구글 AI 개요 채팅** 항목의 단축키를 원하는 키 조합으로 변경합니다. (Chrome 창이 포커스되어 있지 않아도 동작하도록 범위를 `전역(Global)`으로 설정할 수 있습니다.)
- **방법 B**: 확장 프로그램 아이콘 우클릭 → **옵션(설정)** 페이지로 이동한 뒤 단축키 설정 바로가기 버튼을 클릭해 `chrome://extensions/shortcuts` 화면으로 이동합니다.

---

## 3. 주요 동작 방식

- **일반 Google 검색 AI 개요 활용 (`udm=50` 미사용)**
  - `udm=50`(AI 모드 전용 파라미터)으로 강제 전환하지 않고, 일반 Google 검색(`www.google.com` / `www.google.co.kr`) 결과 페이지의 **AI 개요** 응답을 안정적으로 추출해 대화형 UI로 보여줍니다.
- **전송 전 인라인 민감정보 자동 마스킹**
  - 사내 IP, 호스트명, 이메일, 전화번호, 사번/토큰 등 민감정보 패턴을 검색어 전송 직전에 인라인으로 탐지 및 마스킹하여 외부 검색 질의 유출을 방지합니다.
- **고정 컨텍스트(Pinned Context) & 로컬 히스토리**
  - 시스템 프롬프트/고정 맥락 및 대화 기록은 외부 서버가 아닌 브라우저 로컬 저장소(`chrome.storage.local`)에만 저장됩니다.
- **PiP 항상 위(Always-on-Top) & `18x20px` 미니 탭**
  - Document Picture-in-Picture 기반 항상 위 플로팅 창과 화면 가장자리의 `18x20px` 초소형 미니 탭을 지원해 작업 중에도 빠르게 채팅창을 열고 접을 수 있습니다.

---

## 4. 단위 테스트 실행

Node.js 환경이 있는 개발 PC에서 아래 명령으로 단위 테스트를 실행할 수 있습니다.

```bash
node --test tests/*.test.mjs
```
