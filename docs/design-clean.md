# 설계 — 디스크 청소 (`diskman clean`)

## 배경과 의도

`diskman /`으로 용량이 어디 몰려 있는지는 보이지만, 그중 **무엇을 지워도 되는지**는 사람이 경로를
하나씩 보며 판단해야 했다. 2026-10-22 실제로 Docker 빌드 캐시(21GB)와 `go-build`(38GB)를 손으로
찾아 지웠다. `diskman clean`은 그 판단을 대신해 주는 디스크 청소기다.

- 지워도 되는 후보를 **찾아서 보여 주고**, 사용자가 **고른 것만** 지운다.
- 무엇을 지워도 되는지는 **규칙 목록**이 정한다. 규칙은 조사로 근거를 확인한 것만 담고, 시간이 지나며
  계속 쌓아 범위를 넓힌다.

## 목표

- 후보를 두 그룹으로 나눠 보여 준다.
  - **지워도 되는 것(safe)** — 지우면 다음 사용 때 자동으로 다시 생긴다. 사용자 데이터가 아니다.
  - **확인이 필요한 것(review)** — 지워도 될 가능성이 높지만 사람이 판단해야 한다(재생성 비용이 크거나,
    아직 쓰는 중일 수 있거나, 내용이 사람마다 다르다).
- 항목을 **세부 단위**로 고를 수 있다. `~/Library/Caches` 한 덩어리가 아니라 `go-build`, Google,
  JetBrains처럼 규칙이 매칭한 각 경로가 한 항목이다.
- 앱 데이터 안의 지워도 되는 부분(Electron 앱의 `Cache`·`Code Cache` 등, 예전 버전 IDE 데이터)도 찾는다.
- 규칙은 두 곳에서 온다. **기본 목록**(저장소, 바이너리에 embed)과 **사용자 목록**(그 맥의 설정 파일,
  재빌드 없이 추가). 둘 다 되어야 한다(사용자 요구).
- 무엇을 언제 얼마나 지웠는지 기록을 남기고, 다음 실행 때 "지난 정리 후 다시 얼마나 찼는지"를 보여 준다.

## 비목표

- 규칙 없이 추측으로 분류하지 않는다. 처음 보는 디렉토리를 휴리스틱으로 safe/review에 넣지 않는다.
- 휴지통으로 옮기지 않는다. 캐시를 휴지통에 넣으면 공간이 회수되지 않는다. 영구 삭제다.
- `sudo`/root 권한이 필요한 영역(`/Library/Caches`, 시스템 로그 등)은 다루지 않는다.
- Linux 지원은 이번 범위가 아니다. 규칙 경로가 macOS 기준이다. 다만 규칙에 `os` 필드를 두어
  나중에 확장할 수 있게 한다.

## 실패로 보는 것 (anti-goals)

- **되돌릴 수 없는 데이터가 후보로 나오는 것.** Docker 볼륨, Ollama 모델, 앱 설정·로그인 세션
  (`Application Support/<앱>` 자체, 쿠키·Local Storage·IndexedDB), 문서, 소스 코드. 기능이 동작해도
  이게 한 번이라도 나오면 실패다.
- 사용자가 고르지 않은 것이 지워지는 것.
- 실행 중인 앱의 캐시를 지워 앱이 깨지는 것.
- 심볼릭 링크를 따라가 규칙 범위 밖을 지우는 것.

## 사용 흐름

```bash
diskman clean              # 후보 스캔 → 터미널 체크리스트 → 확인 → 삭제
diskman clean --dry-run    # 목록만 출력, 삭제 없음
diskman clean --format json   # 목록을 JSON으로 (삭제 없음)
diskman clean --yes --only go-build-cache,docker-build-cache   # 비대화형 삭제 (스크립트용)
```

### 화면 (대화형, 기본)

```text
🧹 지난 정리(10-22 17:02) 이후 +31.0GB 다시 참   ·   후보 합계 92.4GB

 지워도 되는 것                                         선택 61.2GB
 [x] Go 빌드 캐시            ~/Library/Caches/go-build          31.0GB
 [x] Docker 빌드 캐시        docker builder prune               21.0GB
 [x] Go 모듈 캐시            ~/go/pkg/mod                        7.0GB
 [x] Chrome 캐시             ~/Library/Caches/Google             4.0GB
 [ ] Edge 캐시               ~/Library/Caches/Microsoft Edge     3.2GB   ⏸ 실행 중 — 건너뜀
 ...
 확인이 필요한 것
 [ ] IntelliJ 2025.3 데이터  ~/Library/Application Support/JetBrains/IntelliJIdea2025.3  817MB
     └ 현재 2026.1 사용 중. 예전 버전 설정을 다시 가져올 일이 없으면 삭제
 [ ] 오래된 임시 파일         /private/tmp (7일 이상)            28.3GB
 ...
 ↑↓ 이동 · space 선택 · a 그룹 전체 · enter 삭제 · q 취소
```

- 커서가 있는 항목은 규칙의 `reason`(왜 지워도 되나)과 `regen`(지우면 어떻게 되나)을 아래에 보여 준다.
- safe 그룹은 처음부터 선택, review 그룹은 선택 해제 상태로 시작한다.
- 실행 중인 앱의 항목은 선택할 수 없고 이유를 표시한다.
- enter → 선택 항목과 합계를 다시 보여 주고 `y/N` 확인 → 삭제 진행(항목별 결과 출력) → 기록 저장.
- stdout이 터미널이 아니면 대화형으로 들어가지 않고 `--dry-run`처럼 목록만 출력한다.

## 규칙 목록

### 위치와 병합

| 출처 | 위치 | 반영 |
|---|---|---|
| 기본 목록 | 저장소 `internal/cleanup/rules/*.yaml`, `go:embed`로 바이너리에 포함 | 빌드 시 |
| 사용자 목록 | `$XDG_CONFIG_HOME/diskman/rules.yaml` (없으면 `~/.config/diskman/rules.yaml`) | 실행 시 |

- 같은 `id`가 양쪽에 있으면 **사용자 목록이 이긴다**(통째로 교체). 사용자가 기본 규칙을 끄려면
  같은 `id`로 `disabled: true`를 쓴다. (내 결정)
- 사용자 목록 파일이 없으면 무시. 파일은 **엄격하게** 읽는다: 모르는 키(`older_tan` 같은 오타), 잘못된
  `group`·`action`, 빠진 `id`·`reason`·`paths`·`command`는 오류다. 오류가 있으면 파일 전체를 버리고, 경고를
  출력한 뒤 **삭제하지 않고** 기본 규칙으로 목록만 보여 준다(`--yes`는 거부). 오타가 규칙을 넓히거나 사용자가
  꺼 둔 기본 규칙을 되살린 채 삭제하는 일을 막기 위해서다.
- `diskman clean --rules`는 병합된 규칙 목록과 각 규칙의 출처를 출력한다.

### 규칙 형식

```yaml
- id: go-build-cache                 # 고유 ID, kebab-case. 기록·--only·사용자 덮어쓰기의 키
  name: Go 빌드 캐시                   # 화면 표시 이름
  group: safe                        # safe | review
  paths:                             # 대상 경로. ~ 확장, glob(* ?) 지원. 매칭된 경로마다 항목 1개
    - ~/Library/Caches/go-build
  action: contents                   # contents(폴더는 두고 안만 삭제) | remove(경로 자체 삭제) | command
  reason: go build가 컴파일 결과를 재사용하려고 쌓는 캐시. 사용자 데이터 없음
  regen: 다음 go build 때 다시 채워짐(첫 빌드가 느려짐)
  # 선택 필드
  command: [go, clean, -cache]       # action: command일 때 실행할 명령 (셸 거치지 않음)
  requires: go                       # 이 실행 파일이 PATH에 없으면 규칙 비활성
  app: Google Chrome                 # 표시용 앱 이름. 사용 중 판정에는 쓰지 않는다(아래 「사용 중 판정」)
  older_than: 7d                     # 매칭 경로 아래 1단계 항목 중, 그 하위 전체의 가장 최근 mtime이 이보다 오래된 것만 대상
  marker: [Code Cache]               # 앱 루트(첫 번째 * 에 매칭된 디렉토리) 바로 아래에 이 이름이 하나라도 있어야 매칭으로 인정
  estimate: max                      # action: command일 때 표시 크기의 의미. exact(기본) | max(최대치 — 실제 회수는 이보다 적을 수 있음)
  os: darwin                         # 생략 시 darwin
  disabled: false
```

- glob은 `*`·`?`만 지원한다. 중괄호(`{a,b}`)는 쓰지 않고 경로를 나눠 적는다.
- `app`에 glob 캡처를 쓸 수 있다: `app: "{1}"` → 첫 번째 `*`에 매칭된 이름(예: `Notion`). 표시용이다.
- `marker`는 범용 glob이 엉뚱한 폴더를 잡지 않게 하는 장치다. 기준은 **앱 루트**(첫 번째 `*`에 매칭된
  디렉토리)다. 예: Electron 캐시 규칙은 앱 루트 바로 아래에 `Code Cache`나 `GPUCache`나 `Local State`가
  있을 때만 Electron 앱의 캐시로 본다.
- 같은 규칙에서 같은 앱(`app`)으로 매칭된 경로들은 한 항목으로 합친다(앱의 `Cache`·`Code Cache`·`GPUCache`가 한 줄).
- `older_than`이 있는 규칙은 매칭 경로 아래 **내 소유인** 1단계 항목마다 **하위 전체에서 가장 최근 mtime**을 보고,
  그것이 기준보다 오래된 항목들만 하나로 묶어 보여 준다(크기는 합계). 디렉토리 자신의 mtime은 깊은 곳의
  쓰기를 반영하지 않으므로 쓰지 않는다. 판정은 기준보다 새로운 항목을 만나는 즉시 멈추고(`diskusage.NewerThan`),
  오래된 항목만 크기를 잰다 — 쓰는 중인 큰 디렉토리를 끝까지 훑지 않는다.
  예: `/private/tmp/claude-501` 안에 지금 세션이 쓰는 파일이 있으면 `claude-501` 전체가 후보에서 빠진다.

### 규칙 추가 절차 (기록을 쌓는 방법)

1. 큰 디렉토리를 발견하면 무엇인지 조사한다(만든 프로그램, 지우면 재생성되는지, 사용자 데이터가 섞이는지).
2. 근거가 분명하면 safe, 재생성 비용이 크거나 판단이 필요하면 review로 기본 목록 YAML에 추가한다.
   `reason`·`regen`에 조사 결과를 적는다. 근거가 약하면 추가하지 않는다.
3. 당장 이 맥에서만 쓰고 싶으면 사용자 목록에 먼저 넣고, 검증되면 기본 목록으로 옮긴다.

`diskman clean --discover`는 규칙에 매칭되지 않는 큰 캐시성 디렉토리(기본: `~/Library/Caches`,
`~/.cache`, `~/Library/Application Support/*` 아래 이름에 `Cache`가 들어간 디렉토리 중 100MB 이상)를
**읽기 전용으로** 나열한다. 선택·삭제 대상이 아니다. 규칙을 넓힐 다음 후보를 찾는 용도다. (내 결정)

## 안전장치

모든 삭제는 아래를 통과해야 한다. 하나라도 걸리면 그 항목은 건너뛰고 이유를 출력한다.

- **허용 루트**: 실제 경로(`filepath.EvalSymlinks` 후)가 `$HOME` 아래이거나 `/private/tmp` 아래여야 한다.
  `os.TempDir()`(macOS에서는 `/var/folders/...`)은 넣지 않는다 — 넣으면 그 아래 다른 앱의 임시 영역까지 허용된다.
- **금지 경로**: 아래 경로 자체는 어떤 규칙이 매칭해도 대상이 아니다. `$HOME`, `~/Library`,
  `~/Library/Caches`, `~/Library/Application Support`, `~/Library/Containers`, `~/Documents`,
  `~/Desktop`, `~/Downloads`, `/private/tmp` 자체. (`contents` action으로 `~/Library/Caches/<x>` 안을
  비우는 것은 된다. `~/Library/Caches` 자체를 비우는 규칙은 거부한다.)
- **마운트 지점은 대상이 아니다.** 경로가 마운트 테이블에 있거나 부모와 device가 다르면 거부한다
  (`/private/tmp` 아래 sshfs·디스크 이미지 마운트를 비우지 않게).
- **root로 실행하지 않는다.** `sudo`는 HOME을 유지할 수 있어 root 소유 임시 항목이 후보가 되고 `lsof`도 root
  기준이 된다.
- **`older_than` 항목은 삭제 직전에 다시 판정한다**(내 소유·그새 변경 없음·소켓 없음). unix 소켓이 든
  항목(ssh-agent, tmux)은 후보에서 뺀다. 사용 중인 엔트리는 묶음에서 빼고 나머지만 남긴다.
- **심볼릭 링크를 따라가지 않는다.** 삭제 순회 중 만난 링크는 링크만 지우고 대상은 건드리지 않는다.
- **마운트 경계를 넘지 않는다.** 기존 `diskusage`의 경계 판정을 재사용한다.
- **사용 중 판정**: 앱 이름 매칭이 아니라 **열린 파일**로 판정한다. 후보 수집 뒤와 삭제 직전에
  `lsof`로 현재 사용자 프로세스의 열린 파일 경로를 한 번에 모으고, 항목 경로 아래에 열린 파일이 하나라도
  있으면 "사용 중"으로 선택 불가·건너뜀 처리한다. 단, `action: command` 항목과 경로가 없는 provider 항목(Docker)은
  검사하지 않는다 — 그 도구(`go clean`, `docker prune`)가 동시 사용을 스스로 처리하고, 이 맥처럼 `go` 프로세스가
  늘 떠 있으면 `go-build`를 영영 지울 수 없게 되기 때문이다. 디렉토리 이름(`Code`)과 앱 이름(`Visual Studio Code`)이
  달라도, 한 규칙이 여러 앱을 덮어도 동작한다. `lsof`를 실행할 수 없으면 `app`이 지정된 항목은 모두
  사용 중으로 간주한다(건너뛰는 쪽으로 실패).
- 삭제 중 권한 오류·사라진 파일은 건너뛰고 계속한다. 항목별로 회수한 실제 크기를 집계한다.
- **같은 범위 중복 제거**: 두 규칙이 겹치는 경로를 매칭하면(한쪽이 다른 쪽 하위) 상위 항목만 남긴다.
  크기가 두 번 세어지지 않게.

## 크기 계산

- 경로 항목은 기존 `diskusage`의 방식(실제 블록 사용량, 파일당 1회 방문, 마운트 경계)으로 계산한다.
  여러 항목을 병렬로 계산한다.
- `action: command` 항목의 크기는 규칙의 `paths`로 잰다(예: go 규칙은 `go env GOCACHE` 결과 경로).
  명령이 일부만 지우는 경우(`pnpm store prune`)는 `estimate: max`로 선언하고 화면에 "최대 2.3GB"처럼 표시한다.
  명령은 측정한 경로 밖을 건드리면 안 된다. 그런 명령은 규칙으로 쓰지 않고 경로 규칙으로 대신한다.
- **기록하는 회수 크기**: 경로·command 항목은 삭제 전후에 `paths`를 다시 재서 그 차이를 기록한다.
  Docker처럼 경로로 잴 수 없는 도구는 코드에 들어간 **제공자(provider)**가 크기와 실행을 담당한다.
  - `docker-build-cache`: 크기는 `docker system df` 빌드 캐시의 RECLAIMABLE, 실행은
    `docker builder prune -f`(`-a` 없음). 볼륨·이미지·컨테이너는 건드리지 않는다.
  - 제공자 규칙도 YAML에 `provider: docker-build-cache`로 선언하고, 사용자 목록에서 끄거나 group을
    바꿀 수 있다. 새 제공자는 코드 추가가 필요하다.
  - Docker 데몬이 꺼져 있으면 항목을 "확인 불가"로 표시하고 선택할 수 없게 한다.
  - Docker 항목의 회수 크기는 **Docker가 보고한 값**이다. Docker Desktop의 VM 디스크는 sparse file이라
    macOS 여유 공간에는 늦게 반영될 수 있다. 화면에 "Docker 회수분은 macOS에 늦게 반영될 수 있음"을 표시한다.
    VM 디스크 축소 단계는 넣지 않는다.

## 기록

- 위치: `$XDG_STATE_HOME/diskman/clean-history.jsonl` (없으면 `~/.local/state/diskman/`).
- 실행 1회마다 한 줄: 시각, 삭제한 항목별 `id`·경로·회수 크기·결과(ok/skipped/error와 이유), 합계.
- 화면 첫 줄의 "지난 정리 이후 +N" 은 지난 기록에서 **삭제했던 항목들의 현재 크기 합**이다.
- 기록은 삭제 결과만 담는다. 규칙 목록 자체의 이력은 git(기본 목록)이 담당한다.

## 초기 기본 목록

2026-10-22~23 이 맥을 읽기 전용으로 조사해 확인한 것. 괄호는 조사 당시 크기.

### safe

| id | 경로 / 방식 | 근거 |
|---|---|---|
| `go-build-cache` | `go clean -cache` (`~/Library/Caches/go-build`, 31GB) | 컴파일 캐시 |
| `docker-build-cache` | provider (21GB) | BuildKit 캐시. 볼륨·이미지 무관 |
| `npm-cache` | `~/.npm/_cacache` contents (3.5GB) | npm이 재다운로드 |
| `npx-cache` | `~/.npm/_npx` contents (2.7GB) | npx 실행 시 재설치 |
| `gradle-caches` | `~/.gradle/caches` contents (4.2GB) | 의존성·빌드 캐시. 재다운로드 |
| `gradle-daemon-old` | `~/.gradle/daemon` 아래 버전 디렉토리 중 7일 이상 쓰이지 않은 것 | 데몬 로그·레지스트리(거의 전부 `*.log`) |
| `uv-cache` | `~/.cache/uv` contents (3.9GB) | 파이썬 패키지 캐시 |
| `pnpm-store` | `pnpm store prune`, `estimate: max` (`~/Library/pnpm/store`, 최대 2.3GB) | 참조 없는 패키지만 제거 |
| `chrome-cache`, `edge-cache` | `~/Library/Caches/Google`, `~/Library/Caches/Microsoft Edge` contents (7.2GB) | 브라우저 HTTP 캐시 |
| `jetbrains-caches` | `~/Library/Caches/JetBrains/*` contents, app: IntelliJ (3.5GB) | 인덱스 캐시. 재인덱싱 |
| `electron-app-cache` | `~/Library/Application Support/*/Cache`, `…/*/Code Cache`, `…/*/GPUCache`, `…/*/CachedData` (경로 4개), marker로 Electron 확인, app `{1}` (약 4GB) | Chromium HTTP·코드 캐시 |
| `vscode-vsix-cache` | `~/Library/Application Support/*/CachedExtensionVSIXs` contents (약 600MB) | 설치 끝난 확장의 설치 파일 |
| `homebrew-cache` | `~/Library/Caches/Homebrew` contents (291MB) | 다운로드된 bottle. `brew cleanup`은 Cellar의 예전 버전까지 지우므로 쓰지 않는다 |
| `user-logs` | `~/Library/Logs/*` 아래 7일 이상 된 항목 (848MB+) | 앱 로그 |
| `trash` | `~/.Trash` contents | 휴지통 |

### review

| id | 경로 | 왜 확인이 필요한가 |
|---|---|---|
| `go-mod-cache` | `go clean -modcache` (`~/go/pkg/mod`, 7.0GB) | 오프라인 빌드·사설 모듈 재다운로드 비용 |
| `playwright-browsers` | `~/Library/Caches/ms-playwright*` (5.5GB) | 재설치 필요(`npx playwright install`), 버전 고정 |
| `puppeteer-browsers` | `~/.cache/puppeteer` (1.0GB) | 위와 같음 |
| `jetbrains-old-versions` | `~/Library/Application Support/JetBrains/<제품><버전>` 중 같은 제품의 최신 버전이 아닌 것 (817MB) | 예전 설정을 다시 쓸 수 있음. provider로 구현(최신 판정 필요) |
| `jdtls-workspace` | `~/Library/Caches/jdtls-*` (1.2GB) | Java LSP 인덱스. 재인덱싱 시간 |
| `docker-unused-images` | provider: 어떤 컨테이너도 안 쓰는 이미지 (19.6GB 회수 가능) | 다시 pull·빌드 필요. 볼륨 무관 |
| `tmp-old` | `/private/tmp/*` 중 소유자가 나이고 7일 이상 수정 없는 항목 (claude-501 28GB 포함) | 다른 프로그램이 쓰는 중일 수 있음 |
| `electron-service-worker-cache` | `~/Library/Application Support/*/Service Worker/CacheStorage`, marker 동일 (약 400MB) | PWA·앱의 오프라인 데이터가 들어 있을 수 있음 |

넣지 않은 것: `rustup` 기본이 아닌 툴체인(기본 판정 provider 필요, 다음 후보), `~/.ollama`(모델, 재다운로드 비용 큼·사용자 선택물), `~/.cache/id-privacy-ocr*`(무엇인지
미확인), Docker 볼륨·컨테이너, `~/Library/Containers/com.docker.docker` 자체.
→ 조사 후 근거가 생기면 추가한다.

## 구조

```text
internal/cleanup/        규칙 로드·병합, 후보 수집, 안전장치, 삭제 실행, 기록 (도메인)
  rules/*.yaml           기본 목록 (embed)
  provider*.go           docker·jetbrains 코드 제공자
internal/cli/clean.go    clean 서브커맨드, 플래그
internal/tui/            체크리스트 화면
internal/output/clean.go --dry-run / json / 결과 렌더링
```

의존 방향: `cli → cleanup, tui, output` / `cleanup → diskusage` / `tui → cleanup, output`. `cleanup`은 화면을
모른다.

## 결정한 것 (내 결정 — 사용자 확인 전)

- 명령 이름 `diskman clean`. 루트 명령은 지금처럼 경로를 받아 스캔한다. 이름이 `clean`인 디렉토리를
  스캔하려면 `diskman ./clean`.
- 체크리스트 UI는 `charmbracelet/bubbletea` v1 + `bubbles`. 규칙 파일은 YAML(`gopkg.in/yaml.v3`).
- 영구 삭제(휴지통 아님). 삭제 직전 `y/N` 확인 1회. `--yes`는 `--only`와 함께일 때만 허용
  (모든 safe를 무심코 지우는 비대화형 실행 방지). `--yes`는 `--dry-run`·`--format`과 함께 쓸 수 없다.
- 사용자 목록이 같은 `id`의 기본 규칙을 통째로 덮는다.

## 빌더에게 맡기는 것

- 화면 세부(색, 정렬, 키 바인딩 추가, 진행률 표시).
- 앱 실행 여부 판정 방법(`ps`/`NSRunningApplication` 동등 수단). 단, 판정할 수 없으면 "실행 중"으로
  간주해 건너뛰는 쪽으로 실패해야 한다.
- 크기 계산 병렬도, 캐시.
- 각 provider의 출력 파싱 방식.
