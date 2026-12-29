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
- 규칙으로는 못 잡는 **오래되고 큰 파일·폴더**도 찾아 세 번째 그룹(stale)으로 보여 준다. 찾을 곳은 사용자가
  "저장소로 쓰는 경로"로 등록한 곳(홈 바깥 볼륨 포함)이다. 아래 「오래되고 큰 항목 (stale)」.

## 비목표

- 규칙 없이 추측으로 분류하지 않는다. 처음 보는 디렉토리를 휴리스틱으로 safe/review에 넣지 않는다.
  stale 그룹은 분류가 아니다 — "지워도 된다"고 판단하지 않고 날짜·크기라는 사실만 보여 주며, 판단은 사람이 한다.
- 홈 전체의 로그·임시 파일을 이름만 보고 지울 후보로 올리지 않는다(「로그·임시 파일」). 찾아서 보고하는 것까지만 한다.
- 캐시(safe·review)는 휴지통으로 옮기지 않는다 — 공간이 회수되지 않는다. 영구 삭제다. **stale만 휴지통**으로 옮긴다(「오래되고 큰 항목」 › 「휴지통 이동」).
- `sudo`/root 권한이 필요한 영역은 **지우지 않는다** — 크기와 사람이 칠 명령만 보인다(`action: manual`, 아래 「사람 명령 항목」).
  diskman은 여전히 root로 돌지 않고 시스템 영역을 지우지 않는다. macOS의 sudo 영역(`/Library/Caches`·시스템 로그)은 아직 넣지 않았다.
- Linux(WSL)는 [design-wsl.md](design-wsl.md) 「정리 규칙」이 소유한다 — 기본 규칙은 OS별 파일, `os`가 비면 실행 OS.

## 실패로 보는 것 (anti-goals)

- **되돌릴 수 없는 데이터가 safe/review 후보로 나오는 것.** Docker 볼륨, Ollama 모델, 앱 설정·로그인 세션
  (`Application Support/<앱>` 자체, 쿠키·Local Storage·IndexedDB), 문서, 소스 코드. 기능이 동작해도
  이게 한 번이라도 나오면 실패다. (stale 그룹은 원래 사용자 파일을 보여 주는 것이 목적이라 이 원칙의 범위 밖이다.
  대신 체크된 채로 나오거나 비대화형으로 지워지면 실패다.)
- stale 그룹이 등록하지 않은 경로, 또는 `~/Library`·시스템 영역의 항목을 보여 주거나 지우는 것.
- 사용자가 고르지 않은 것이 지워지는 것.
- 실행 중인 앱의 캐시를 지워 앱이 깨지는 것.
- 심볼릭 링크를 따라가 규칙 범위 밖을 지우는 것.

## 사용 흐름

```bash
diskman clean              # 후보 스캔 → 터미널 체크리스트 → 확인 → 삭제
diskman clean --dry-run    # 목록만 출력, 삭제 없음
diskman clean --format json   # 목록을 JSON으로 (삭제 없음)
diskman clean --yes --only go-build-cache,docker-build-cache   # 비대화형 삭제 (스크립트용)
diskman clean --yes --only go-build-cache --format json        # 비대화형 삭제, 결과를 JSON 봉투로 (하이브 데몬 등)
```

- `--yes --format json`의 출력은 `{"ok":true,"data":{"time","results":[{id,paths,freed,outcome,reason}],"total"}}` — `clean-history.jsonl`
  한 줄과 같은 `Run`이다. 삭제 전에 거부되면 `{"ok":false,"error":{code,message}}`. 종료 코드는 [design-agent.md](design-agent.md)
  「종료 코드」(결과 중 `error`가 있으면 3). TTY 없이 지우려면 `agent.delete_requires_tty: false`가 필요하다(「하이브 데몬 호출」).
- 규칙(`rules.yaml`)·설정(`config.yaml`)은 사람이 직접 고치거나, 하이브 MCP 설정 화면이 `diskman-mcp`의 `config` 명령으로 고친다.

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
  action: contents                   # contents(폴더는 두고 안만 삭제) | remove(경로 자체 삭제) | command | files(이름·나이로 고른 파일만 삭제) | manual(지우지 않고 사람 명령만 보임)
  reason: go build가 컴파일 결과를 재사용하려고 쌓는 캐시. 사용자 데이터 없음
  regen: 다음 go build 때 다시 채워짐(첫 빌드가 느려짐)
  # 선택 필드
  command: [go, clean, -cache]       # action: command일 때 실행할 명령 (셸 거치지 않음)
  requires: go                       # 이 실행 파일이 PATH에 없으면 규칙 비활성
  app: Google Chrome                 # 표시용 앱 이름. 사용 중 판정에는 쓰지 않는다(아래 「사용 중 판정」)
  manual_command: "sudo apt-get clean"  # action: manual일 때 필수. 사람이 직접 치는 명령(보이기만 하고 실행하지 않는다)
  name_glob: ["*.log"]               # action: files일 때 필수(manual에서는 선택 — 매칭 파일만 잰다). 파일 이름 패턴(* ?). 이때 older_than은 파일 자신의 mtime
  older_than: 7d                     # 매칭 경로 아래 1단계 항목 중, 그 하위 전체의 가장 최근 mtime이 이보다 오래된 것만 대상
  age_depth: 2                       # older_than 판정(가장 최근 mtime·소켓)을 항목 아래 이 깊이까지만 본다. 0(기본)은 하위 전체
  keep_latest: 1                     # action: remove에서만. 매칭 경로 바로 아래 항목 중 자신의 mtime이 가장 최근인 N개를 뺀 나머지가 대상(옛 버전 정리). older_than과 함께 쓰면 둘 다 만족해야 한다
  clone_shared: true                 # 항목들이 APFS 복제라 블록을 공유할 때. 크기를 합산하지 않고 첫 항목 1개 크기만 표시(note에 밝힘)
  keep_nested: true                  # 다른 항목의 경로 안에 있어도 목록에 남긴다(통째 규칙 옆의 「일부만」 선택지). 합계는 겹치는 항목을 빼고 센다
  marker: [Code Cache]               # 앱 루트(첫 번째 * 에 매칭된 디렉토리) 바로 아래에 이 이름이 하나라도 있어야 매칭으로 인정
  estimate: max                      # action: command일 때 표시 크기의 의미. exact(기본) | max(최대치 — 실제 회수는 이보다 적을 수 있음)
  os: darwin                         # 생략 시 darwin
  disabled: false
```

- `group`은 `action: manual`에서는 쓰지 않는다(로더가 `manual`로 둔다). `manual`에는 `command`·`provider`·`older_than`·`age_depth`·`keep_latest`·`marker`를 쓸 수 없고,
  `manual_command`는 manual이 아닌 규칙에 쓸 수 없다(검증 오류).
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
- `keep_latest: N`은 「현재 버전 N개만 남기고 옛 것을 지운다」다. 항목 자신의 mtime(`Lstat`) 순으로 최신 N개(동률은 이름이 뒤인 쪽)를 후보에서 빼고,
  나머지는 `older_than`과 같이 1단계 항목별로 묶어 보인다. 후보가 없으면(항목이 N개 이하) 목록에 안 나온다. 열린 파일이 있는 항목은 사용 중 판정이 빼고,
  삭제 직전에 최신 N개를 다시 계산해 지금 최신에 든 항목은 지우지 않는다(`isNewestEntry`).
- `age_depth: N`이면 위 판정(가장 최근 mtime·unix 소켓)을 항목과 그 아래 N단계까지만 본다(`diskusage.ActiveShallow`).
  안쪽에서 무엇이 바뀌면 상위 디렉토리 mtime도 바뀌는 거대한 트리(앱 번들 사본 등)에 쓴다 — 하위 전체를 걸으면
  규칙별 시간 상한에 걸려 후보를 하나도 못 낸다. 삭제 직전 재확인도 같은 깊이로 한다. 크기 계산은 여전히 하위 전체다.

### 규칙 추가 절차 (기록을 쌓는 방법)

1. 큰 디렉토리를 발견하면 무엇인지 조사한다(만든 프로그램, 지우면 재생성되는지, 사용자 데이터가 섞이는지).
2. 근거가 분명하면 safe, 재생성 비용이 크거나 판단이 필요하면 review로 기본 목록 YAML에 추가한다.
   `reason`·`regen`에 조사 결과를 적는다. 근거가 약하면 추가하지 않는다.
3. 당장 이 맥에서만 쓰고 싶으면 사용자 목록에 먼저 넣고, 검증되면 기본 목록으로 옮긴다.

`diskman clean --discover`는 규칙에 매칭되지 않는 큰 캐시성 디렉토리(로그·임시 파일 후보는 「로그·임시 파일」)(기본: `~/Library/Caches`,
`~/.cache`, `~/Library/Application Support/*` 아래 이름에 `Cache`가 들어간 디렉토리 중 100MB 이상)를
**읽기 전용으로** 나열한다. 선택·삭제 대상이 아니다. 규칙을 넓힐 다음 후보를 찾는 용도다. (내 결정)

## 오래되고 큰 항목 (stale)

규칙 목록과 별개인 세 번째 그룹이다. 사용자가 등록한 저장소 경로에서 "오래 안 바뀌었고 큰" 파일·폴더를
찾아 보여 준다. 무엇인지·지워도 되는지는 diskman이 판단하지 않는다. 진행 상태는 `docs/tasks/20261023-clean.md` 「남은 일」.

### 설정

`$XDG_CONFIG_HOME/diskman/config.yaml` (없으면 `~/.config/diskman/config.yaml`)의 `stale:` 절 — `agent:`·`clean:` 절과 같은 파일이고
`internal/config`가 읽는다(키·형식 검증). 등록 불가 경로 판정은 안전장치라 `internal/cleanup`이 한다. 규칙 파일(`rules.yaml`)과
별도 파일이다 — 규칙 파일은 규칙의 목록이고, 이 파일은 동작 설정이다. 파일이 없으면 아래 기본값.

```yaml
stale:
  enabled: true                                  # false면 stale 그룹을 찾지 않는다
  paths: [~/Downloads, ~/Desktop, ~/Documents]   # 찾을 곳. 여기 적은 경로 아래만 stale 삭제가 허용된다
  older_than: 180d                               # 하위 전체의 가장 최근 mtime이 이보다 오래된 것
  min_size: 500MB                                # 실제 디스크 사용량이 이 이상인 것. 단위 KB·MB·GB·TB (1024 기준)
  exclude: []                                    # 제외할 이름 또는 경로 glob(* ?). "/" 포함이면 전체 경로, 아니면 이름에 매칭
```

- `paths`는 사용자가 쓴 목록이 기본값을 **통째로 교체**한다(합치지 않는다). `~` 확장, glob 없음.
- 엄격하게 읽는다: 모르는 키·잘못된 기간/크기 형식·등록 불가 경로가 있으면 경고를 출력하고 stale 그룹은
  **스캔하지 않는다**(경고 한 줄만 표시). 오타가 범위를 넓힌 채 삭제하는 것을 막고, `/` 같은 경로를 잘못 적었을 때
  볼륨 전체를 훑는 느린 실행도 막는다. (내 결정)
- 잠금은 **그룹 단위**다. `config.yaml` 오류는 stale만, `rules.yaml` 오류는 safe/review만 막는다. (내 결정)
- 실행 시 덮어쓰기(이번 실행만, 파일은 바꾸지 않음): `--stale-path <경로>`(반복 가능, 주면 `paths`를 교체),
  `--stale-days <N>`(`older_than`을 N일로), `--stale-min <크기>`, `--no-stale`.
  `--stale-path`로 준 경로도 그 실행에서는 등록 경로와 똑같이 삭제 허용 루트가 된다. 등록 불가 경로를 주면 스캔 전에
  오류로 끝낸다(명시적 입력이므로 바로 알린다). (내 결정)

**등록할 수 없는 경로** (설정으로 풀 수 없음, 실제 경로 기준): `/`, `/System`·`/Library`·`/Applications`·`/usr`·
`/bin`·`/sbin`·`/private`·`/opt`와 그 아래 전부, `/Users` 자체, `$HOME` 자체, `~/Library`와 그 아래 전부,
`/Volumes` 자체와 `/Volumes/<볼륨>` 루트(=마운트 지점). `/Volumes/Develop/archive`처럼 볼륨 안의 폴더는 된다.
등록 경로끼리 상하위로 겹치면 상위만 쓴다. (내 결정 — 안전장치라 설정 대상에서 뺐다)

### 찾는 방식

등록 경로마다 **한 번만** 순회하며(`AGENTS.md` 규칙) 각 디렉토리의 실제 크기와 하위 전체의 가장 최근 mtime을
아래에서 위로 모은다. 그다음 위에서 아래로 후보를 고른다.

1. 등록 경로의 직속 항목부터 본다(등록 경로 자체는 후보가 아니다).
2. 항목이 오래됐고(`newest < now - older_than`) `min_size` 이상이면 **후보로 올리고 그 아래로 내려가지 않는다.**
3. 디렉토리인데 오래되지 않았으면 안으로 내려가 1단계 아래에서 2를 반복한다. 파일이면 버린다.
4. 오래됐지만 `min_size` 미만이면 버린다(그 안의 것들은 더 작으므로).
5. `exclude`에 매칭되는 항목은 순회·후보에서 빠진다(크기 합계에도 넣지 않는다).
6. **safe/review 항목의 경로는 stale에서 빠진다.** 이번 실행에서 규칙이 매칭한 경로(측정 경로 포함)는 `exclude`처럼
   다룬다 — 크기·mtime 합산에서 빼고, 그 경로를 품은 상위 디렉토리는 그 경로를 뺀 나머지로 판정한다. 예: `~/go`를
   등록하면 `~/go/pkg/mod`는 review 항목 `go-mod-cache`로만 나오고 stale 후보 `~/go/pkg`에 섞이지 않는다.
   같은 내용이 두 그룹에 나오거나 두 번 세어지지 않게, 그리고 규칙 근거가 있는 쪽을 우선하기 위해서다. (내 결정)

- 결과적으로 같은 내용이 폴더와 그 하위 파일로 두 번 나오지 않는다.
- 심볼릭 링크는 따라가지 않고, 마운트 경계를 넘지 않는다(기존 `diskusage` 경계 판정). 등록 경로 아래에 다른
  볼륨이 마운트돼 있으면 그 아래는 보지 않는다.
- macOS 패키지 디렉토리(`.app`, `.photoslibrary` 등)도 일반 디렉토리처럼 다룬다 — 오래됐으면 통째로 한 항목이다.
- mtime만 쓴다. macOS의 atime은 갱신이 보장되지 않아 쓰지 않는다. 그래서 "오래 안 바뀐 것"이지 "오래 안 연 것"이
  아니다. 화면 도움말에 그렇게 적는다.

### 화면과 동작

```text
 오래되고 큰 항목 — 규칙 없음, 직접 판단                  (180일 이상 · 500MB 이상)
 [ ] old-project          /Volumes/Develop/archive/old-project   12.4GB   2025-11-02
 [ ] ubuntu-22.04.iso     ~/Downloads/ubuntu-22.04.iso            4.7GB   2025-03-18
     └ 마지막 수정 2025-03-18 (219일 전). 무엇인지 diskman은 모른다 — 확인 후 고른다
```

- safe·review 아래 세 번째 그룹. 모든 항목이 **선택 해제** 상태로 시작한다. `a`(그룹 전체 선택)는 이 그룹에서
  동작하지 않는다 — 하나씩 고른다. (내 결정)
- 크기순 정렬, 마지막 수정일 표시. 커서 항목은 경과 일수와 위 안내문을 보여 준다.
- 삭제는 **휴지통 이동**이다(아래 「휴지통 이동」). 영구 삭제 칸·플래그는 없다. 안내·확인 문구도 「휴지통으로 옮김」.
- **`--yes`·`--only`로 지울 수 없다.** `--only stale`·경로 지정 같은 비대화형 경로를 만들지 않는다.
- `--dry-run`·`--format json`에는 나온다. JSON 항목의 `group`은 `"stale"`, `id`는 `"stale"`, 추가 필드 `newest`(RFC3339).
- 사용 중 판정(lsof)은 safe/review와 똑같이 적용한다. 단 `lsof`를 실행할 수 없으면 stale 항목은 **모두 사용 중**으로
  간주해 선택할 수 없게 한다(`app` 유무와 무관 — 사용자 원본 파일이므로 건너뛰는 쪽으로 실패). (내 결정)
- **iCloud 동기화**: 등록 경로가 iCloud Drive 안이거나 "데스크탑 및 문서 폴더" 동기화 대상(`~/Desktop`·`~/Documents`가
  iCloud로 옮겨진 상태)이면 그룹 머리에 "iCloud 동기화 중 — 지우면 다른 기기에서도 사라짐"을 표시한다. 감지 방법은
  빌더에게 맡기되, 판정할 수 없으면 경고를 띄우는 쪽으로 실패한다. 클라우드에만 있는 파일은 실제 사용량이 0이라
  후보에 나오지 않는다. 기본 경로는 그대로 둔다. (내 결정)
  - 감지(`#ef97a339`): 파일시스템만 본다. 등록 경로가 `~/Desktop`·`~/Documents`(또는 그 아래)일 때
    `~/Library/Mobile Documents/com~apple~CloudDocs`가 없으면 경고 없음, 그 안에 `Desktop`·`Documents` 항목이 하나라도 있으면
    동기화 중, ENOENT 아닌 오류(TCC 등)면 「확인할 수 없음」 경고. 근거는 커뮤니티 보고뿐(애플 문서 없음) — 맥 실측에서 어긋나면
    `NSURL isUbiquitousItem`(purego)로 바꾼다.
- 등록 경로 해석(`#ef97a339`): `~` 확장은 `cleanup`이 `Env.Home`으로 한다. 등록 불가에 홈의 상위 경로 전부·모든 마운트 지점·
  `/Volumes`·`/mnt` 직속 전부를 더했다. 읽지 못한 하위 폴더를 품은 디렉토리는 오래됨으로 보지 않는다. `config.yaml` 오류나 등록
  불가 경로가 있으면 `--stale-path`를 줘도 stale은 잠기고, `enabled: false`도 플래그로 켜지지 않는다. `--only`를 주면 stale을 찾지 않는다.
  JSON 항목 `kind`는 `"trash"`, 최상위 `stale` 요약 객체가 붙고, 머리줄 「후보 N개·합계」에는 stale이 들어가지 않는다.
- 등록 경로를 읽을 권한이 없으면(macOS 개인정보 보호 — 터미널에 "파일 및 폴더" 접근 미허용) 그 경로만 경고 한 줄을
  띄우고 건너뛴다.
- 기록(`clean-history.jsonl`)에는 `id: "stale"`로 남긴다. 화면 첫 줄 "지난 정리 이후 +N"에는 **넣지 않는다** —
  다시 차오르는 캐시가 아니어서 의미가 없다.

### 휴지통 이동 (사람 결정 2026-12-02)

stale 항목은 사용자 원본이라 되돌릴 수 있게 **늘 휴지통으로 옮긴다**. safe·review·manual은 그대로 영구 삭제다.

- **macOS**: `NSFileManager trashItemAtURL:resultingItemURL:error:`를 purego로 부른다(cgo·osascript·Finder 경유 없음).
  OS가 볼륨별 `.Trashes`를 고르므로 다른 볼륨(`/Volumes/Develop/...`)도 그 볼륨 휴지통으로 가고 Finder 「되돌려 놓기」가 된다.
- **Linux(WSL)**: freedesktop Trash 규약 — `$XDG_DATA_HOME/Trash`(기본 `~/.local/share/Trash`)의 `files/`로 rename하고
  `info/<이름>.trashinfo`(`Path`·`DeletionDate`)를 쓴다. 이름이 겹치면 `<이름>.2`, `.3`…을 붙인다. 장치 비교는 홈이 아니라
  휴지통 폴더(없으면 가장 가까운 기존 상위)와 한다 — rename이 되는지가 기준이다. 다른 장치면
  「휴지통으로 옮길 수 없음(다른 장치)」으로 건너뛴다(skipped, 볼륨별 `.Trash-<uid>`는 만들지 않는다). 그 밖의 이동 실패는 error.
- **실패하면 영구 삭제로 대체하지 않는다** — 건너뛰고 이유를 낸다.
- 항목 **안에 마운트된 볼륨**이 있으면 옮기지 않는다(「안에 마운트된 볼륨이 있어 옮기지 않음」).
- stale은 `--yes`로 지울 수 없으므로 `--format json` 삭제 결과 봉투가 나오는 CLI 경로가 없다. 결과 구조체(Result·Run)의
  `outcome`·`trashed` 필드와 `clean-history.jsonl`이 기계가 읽는 결과다.
- 결과 줄에서 stale은 id(모두 `stale`) 대신 항목 이름을 보인다. 휴지통 이동만 한 실행은 「회수」 줄을 내지 않는다.
- 맥 실측(2026-12-03): 볼륨 루트(`/Volumes/Develop`)를 `--stale-path`로 주면 「등록할 수 없는 경로 (마운트 지점(볼륨 루트))」로
  거부. iCloud Drive 폴더가 없는 맥에서 `~/Documents`는 경고 없음(감지 규칙대로). 대화형 휴지통 이동은 사람이 실행해 `~/.Trash` 도착·Finder 「되돌려 놓기」를 확인(`trashItemAtURL` 실호출 통과).
  iCloud 사용 맥의 경고는 미확인.
- **제외·규칙 경로를 품은 후보는 옮기지 않는다**(계획자 결정 2026-12-03) — `clean.exclude`·stale `exclude`·safe/review 매칭 경로를
  하위에 품은 stale 후보(예: `~/go/pkg` 아래 `go-mod-cache`)는 통째로 옮기면 제외분이 함께 가므로 선택할 수 없게 표시하고
  삭제 직전에도 「제외·규칙 경로를 품어 휴지통으로 옮길 수 없음」으로 건너뛴다. 남은 부분만 골라 옮기는 기능은 두지 않는다.
- 안전장치(허용 루트·재판정·금지 경로·마운트 지점·`clean.exclude`·`gateDelete`)는 휴지통 이동 직전에도 똑같이 통과해야 한다.
- **결과**: outcome `"trashed"`(새 값), 옮긴 크기는 `trashed` 필드, `freed`는 0. 화면은 「회수」에 넣지 않고 따로
  「휴지통으로 N 옮김」, 끝 요약에 macOS 「Finder에서 휴지통을 비워야 공간이 생김」·Linux 「휴지통(~/.local/share/Trash)을 비워야
  공간이 생김」. 기록도 같은 outcome.
- 기본 규칙 `trash`(휴지통 비우기)는 그대로 `~/.Trash`만 — 다른 볼륨 휴지통으로 넓히지 않는다.

## 대화형 탐색에서 휴지통으로 (`diskman -i`)

`diskman -i`(화면은 [design.md](design.md) 「대화형 탐색」)에서 `space`로 담은 것을 `t`로 휴지통에 옮기는 두 번째 삭제 경로다.
규칙이 아니라 사람이 보고 고른 것이므로 stale처럼 **휴지통 이동만** 한다. 코드는 `cleanup.BrowseBlocked`·`TrashBrowse`·`checkBrowse`,
`cli/browse.go`의 `trashPicked`.

- **담을 수 있는 범위**(`BrowseBlocked`, 행을 표시할 때 부른다 — 하위 순회 없이 싸게): 심볼릭 링크가 아니고 파일·폴더이며,
  `checkPath`(허용 루트·금지 경로·마운트 지점) ∧ stale 「등록할 수 없는 경로」(`staleForbidden` — 루트·홈 자체·홈 상위·마운트 지점·
  macOS `~/Library` 아래·Linux `~/.config`·`~/.local`·`~/.cache` 아래·시스템 최상위 폴더·`/Volumes`·`/mnt` 직속) ∧
  `clean.exclude`·`stale.exclude` 비해당. 결과적으로 `~/Documents`·`~/Desktop`·`~/Downloads` **자체는 담을 수 없고**(금지 경로) 그 아래는 담을 수 있다.
  macOS `/private/tmp`는 `checkPath`는 허용하지만 `staleForbidden`(`/private`)이 막는다.
- **옮기기 직전 재확인**(`checkBrowse`): 같은 판정을 다시 하고, 폴더면 하위를 한 번 더 걷는다(stale 순회를 나이·크기 기준 없이 재사용).
  제외 경로를 품으면 「제외 경로를 품어 휴지통으로 옮길 수 없음」, 마운트된 볼륨을 품으면 「안에 마운트된 볼륨이 있어 옮기지 않음」,
  읽을 수 없는 폴더가 있거나 시간 제한에 걸리면 「다시 확인하지 못함」으로 거부한다. 옮길 크기는 이 순회에서 다시 잰 값이다.
- **설정을 못 읽으면 전부 거부**: `clean.exclude`나 `stale.exclude`를 읽지 못하면 모든 행이 「제외 설정을 읽지 못함」이고 `t`도 거부한다.
- **넣지 않은 판정**: 규칙 경로(safe/review가 덮는 곳, stale의 covered)와 사용 중(lsof) 판정은 하지 않는다. 이 화면은 규칙 수집을
  돌리지 않고, 옮기는 곳이 휴지통이라 되돌릴 수 있기 때문이다.
- **문(gate)**: 옮기기 전에 `refuseRoot`(root 실행이면 거부 — 보기만 된다)와 `gateDelete`(`--agent`·`agent.delete_requires_tty`)를 통과해야 한다.
  `-i` 자체가 `--agent`에서 시작하지 않는다.
- **영구 삭제로 대체하지 않는다**: 다른 장치는 skipped, 그 밖의 이동 실패는 error로 남기고 항목은 제자리에 둔다.
- **기록**: id `browse`(`cleanup.BrowseID`). `t` 한 번이 `clean-history.jsonl` 한 줄(Run)이고, 항목마다 outcome `trashed`·`trashed` 크기·`freed` 0.
  화면 첫 줄 「지난 정리 이후」에는 들어가지 않는다(stale과 같은 이유).

## 로그·임시 파일 (files 규칙과 확장된 discover)

사용자 요구(2026-10-26): 디스크를 정리할 때 로그 파일과 임시 파일도 찾아야 한다. 현재 규칙은 이미 `user-logs-old`
(`~/Library/Logs`), `tmp-old`(`/private/tmp`), `gradle-daemon-old`, `trash`를 갖지만, 이 맥을 읽기 전용으로 조사한 결과
(2026-10-26) **디렉토리 단위 판정 때문에 놓치는 로그가 크다**.

| 놓치는 것 | 크기 | 왜 놓치나 |
|---|---|---|
| `~/.gradle/daemon/8.5` 안의 `daemon-*.out.log` | 버전 디렉토리 2.3GB, 로그 하나가 1.2GB | `gradle-daemon-old`는 버전 디렉토리 **통째로** 7일 미사용일 때만 잡는다. 최근에 쓴 버전은 안의 오래된 로그가 있어도 제외 |
| `~/Library/Logs/JetBrains/<제품>` | 850MB | `user-logs-old`는 1단계 항목의 하위 전체 최신 mtime으로 판정한다. 쓰는 IDE는 항상 최근 파일이 있어 제외 |
| 규칙 밖 위치의 로그·임시 파일(`hs_err_pid*.log`, `*.hprof`, `*.tmp`, `core.*`, 프로젝트 안 `*.log`) | 알 수 없음 | `discover`가 `Cache` 디렉토리만 본다 |

### 해법 1 — 파일 단위 규칙 `action: files` (내 결정)

경로 아래의 **개별 파일**을 이름 패턴과 나이로 고르는 규칙이다. 디렉토리는 지우지 않는다.

```yaml
- id: gradle-daemon-logs
  name: Gradle 데몬 로그(7일 이상)
  group: safe
  paths: [~/.gradle/daemon]            # 이 디렉토리 아래를 재귀로 1회 순회
  action: files
  name_glob: ["daemon-*.out.log"]      # 파일 이름에 매칭(* ?). 하나 이상 필수
  older_than: 7d                       # 그 파일의 mtime. 필수
  reason: 데몬 표준 출력 로그. 1GB 넘게 자라기도 한다
  regen: 데몬이 다시 뜰 때 새 로그를 만든다
```

- 항목 단위는 **규칙 하나(매칭된 파일 전체의 합)**다. 화면은 파일 수와 크기 합계를 보이고, 선택은 규칙 단위다.
  파일별 선택은 하지 않는다(`tmp-old`의 엔트리별 선택은 별도 남은 일).
- 재귀 순회하며 심볼릭 링크는 따라가지 않고 마운트 경계를 넘지 않는다. 일반 파일만 대상이다(소켓·디렉토리 제외).
- 삭제 직전에 각 파일을 다시 판정한다: 여전히 일반 파일이고, mtime이 기준보다 오래됐고, `checkPath`를 통과하는지.
- **사용 중 판정은 파일 단위다.** `lsof`로 열려 있는 파일은 그 파일만 건너뛴다(실행 중인 데몬의 현재 로그는 mtime이 새롭기도
  하다). 열린 파일이 있어도 나머지는 지운다.
- 쓰는 중인 로그를 잘라내지(truncate) 않는다. 지우거나 건너뛸 뿐이다.

### 기본 목록에 추가할 규칙 (내 결정, 근거는 이 맥 조사)

| id | 그룹 | 대상 | 근거 |
|---|---|---|---|
| `gradle-daemon-logs` | safe | `~/.gradle/daemon/*/daemon-*.out.log` 7일 이상 | 위 표 |
| `jetbrains-logs-old` | safe | `~/Library/Logs/JetBrains/*` 아래 `*.log`·`*.log.[0-9]*` 7일 이상 | IDE 로그. 로테이션되어 쌓임 |
| `gradle-worker-classpath` | safe | `~/.gradle/.tmp`의 `gradle-worker-classpath*txt` 7일 이상 | 워커를 띄울 때 클래스패스를 넘기는 임시 파일. 끝나도 남아 이 맥에서 5천 개·142MB (2026-11-03) |
| `google-drive-logs-old` | safe | DriveFS `Logs`의 번호 붙은 로테이션 로그(`drive_fs_*.txt`·`parent_*.txt`·`finder_ext_*.txt`·`startup_trace_*.json`·`structured_log_*_zip*`) 7일 이상 | 지금 쓰는 로그(`drive_fs.txt` 등 번호 없는 것)는 패턴에서 빠진다. 이 맥에서 약 120MB (2026-11-03) |
| `rotated-logs-home` | — | 만들지 않는다 | 홈 전체의 `*.log.N`을 규칙으로 잡으면 프로젝트 데이터와 구분할 근거가 없다. discover로 보고만 한다 |

`gradle-daemon-old`는 그대로 둔다(안 쓰는 버전 디렉토리 통째 삭제). 겹치는 경로는 기존 "같은 범위 중복 제거"가 상위 항목만 남긴다.
`user-logs-old`도 그대로 둔다.

### 해법 2 — discover를 로그·임시 파일까지 확장 (내 결정)

`diskman clean --discover`(읽기 전용)가 규칙에 없는 **로그·임시 후보**도 나열한다. 선택·삭제 대상이 아니라 다음 규칙을 쓸 근거를
찾는 용도라는 성격은 그대로다.

| 종류(`kind`) | 찾는 것 | 찾을 위치 | 기준 |
|---|---|---|---|
| `cache` | `Cache` 디렉토리(기존) | 기존과 같음 | 100MB 이상 |
| `log` | 파일 `*.log`·`*.log.[0-9]*`·`*.log.gz`·`*.out`(`nohup.out` 등)·`hs_err_pid*`·`*.hprof`·`core.[0-9]*` | `$HOME`(3단계 아래 포함)과 `/private/tmp`, `/private/var/tmp` | 50MB 이상 |
| `temp` | 파일 `*.tmp`·`*.temp`·`*.swp`·`*.bak`·`*~`·`*.crdownload`·`*.part` | 같음 | 50MB 이상 |
| `dir` | 디렉토리 이름이 `tmp`·`temp`·`.tmp`·`log`·`logs` | 같음 | 100MB 이상 |

- 이미 규칙이 덮는 경로와 `clean.exclude`에 해당하는 경로는 제외한다. `node_modules`·`.git`·`~/Library/Caches`(캐시 종류가 따로 본다)·`~/Library/CloudStorage`·`~/.Trash`·마운트 경계 밖은 보지 않는다. 홈 아래 6단계까지만 본다.
- 각 후보는 `path`·`size`·`kind`·마지막 수정(`mtime`)을 가진다. 크기순 정렬, 종류별 상위 20개만 표시한다(내 결정). 최상위 항목을 병렬로 순회한다(이 맥에서 홈 약 20만 항목, 추가 시간 약 1.5초).
- 홈 순회는 한 번만 한다(`AGENTS.md`의 1회 방문 규칙). 사용 중 판정·삭제 경로는 이 기능에 없다.
- 프로세스가 스스로 정한 이름에 제어 문자가 있을 수 있으므로 사람용 출력에서 제거한다(`output.printable`).

### 기본 목록에 참고 절로 표시 (내 결정)

`--discover`를 따로 돌리지 않으면 규칙에 없는 로그가 보이지 않아 "로그를 안 찾는다"로 읽혔다(2026-11-03). 그래서 `diskman clean`
기본 목록에도 discover의 `log`·`temp`·`dir` 결과(`cleanup.DiscoverLogsTemp`, 캐시 종류는 뺀다)를 **참고 절**로 붙인다.

- human 목록: 후보 아래 「규칙에 없는 로그·임시 파일 N개 · 합계 (참고용, 삭제 대상 아님)」과 크기순 상위 10개, 넘치면 `--discover` 안내.
- 체크리스트: 선택 줄 위에 한 줄 요약만, 종료(취소·삭제) 뒤 목록을 출력한다. 체크리스트 항목이 아니므로 선택할 수 없다.
- JSON·`--agent`: `unruled` 배열(없으면 `[]`). 필드 추가라 호환된다.
- `--only`·`--yes`에서는 찾지 않는다(대상을 좁힌 실행이고 삭제 경로에 순회 비용을 더하지 않는다).
- 삭제 경로는 바뀌지 않는다. 참고 절의 파일을 지우려면 사람이 직접 지우거나 규칙을 쓴다.

### 해법 3 — 하지 않는 것 (비목표)

- 홈 전체를 로그·임시 패턴으로 **자동 삭제 후보**(safe/review)로 올리지 않는다. 같은 이름의 파일이 사용자 데이터일 수 있다
  (`*.bak`, 프로젝트의 `*.log` 증거 파일, `*.out`). 근거 없이 분류하지 않는다는 원칙(비목표 첫 항목)을 따른다. 사용자가 직접 지우려면
  discover 결과로 규칙을 쓰거나, 등록 경로의 stale 그룹을 쓴다.
- `os.TempDir()`(`/var/folders/.../T`)은 계속 제외한다. 다른 앱의 임시 영역이 섞인다.
- 다른 도구가 소유한 상태·기록 디렉토리(`~/.claude/projects` 10GB는 세션 기록, `~/.hive` 8.7GB)는 규칙으로 잡지 않는다. discover가 `dir`·`log`로
  보여 줄 수는 있다.
- AI 에이전트 모드(`--agent`)에서는 변하지 않는다: `clean`과 `clean --discover`는 조회만, 삭제는 사람이 새 터미널에서
  한다([design-agent.md](design-agent.md)). discover JSON 항목에 `kind`·`mtime`이 추가된다(필드 추가라 호환된다).

## 사람 명령 항목 (`action: manual`)

`sudo`가 있어야 지울 수 있는 시스템 영역(journald·apt 캐시·회전 로그·크래시 덤프)을, 지우지 않고 **크기와 사람이 칠 명령**만 목록에 보인다.

- **선택도 삭제도 안 된다.** 항목 상태는 `manual`(`StatusManual`). 대화형 체크리스트에서 선택할 수 없고(` - `로 표시), `clean --yes --only <id>`는 결과를 `skipped` +
  「사람 명령 항목은 실행하지 않는다」(`ManualSkipReason`)로 내고 아무것도 지우지 않는다. `Delete`가 `action: manual`·`StatusManual`을 맨 앞에서 거절하므로 다른 경로가 생겨도 실행되지 않는다.
  `manual_command`는 어디서도 실행하지 않는다. 삭제 허용 루트 검사(`checkPath`)도 거치지 않는다 — 지우는 코드에 닿지 않기 때문이다.
- **크기는 읽을 수 있는 만큼만 잰다.** 경로 전체(또는 `name_glob`에 맞는 파일만)를 링크·마운트 경계 없이 걷는다. 권한 거부가 섞이면 표시는 「최소 N」(`size_min`),
  하나도 못 읽었으면 크기 없이 명령만 보인다(`size_unknown`, 「크기 모름」). 경로가 없거나 읽을 수 있는데 0이면 목록에 내지 않는다. `clean.exclude`에 걸린 경로는 뺀다.
- **합계에 넣지 않는다.** diskman이 지우는 것이 아니므로 헤더는 `후보 N개 · 합계 …` 옆에 `사람 명령 M개`를 따로 센다. 겹침 제거(`dedupe`)에서도 경로를 차지하지도 빼앗기지도 않는다.
- **화면.** 사람 화면은 목록 끝 「사람이 직접 칠 명령」 구역에 이름·경로·크기와 `↳ <명령>` 줄을 낸다. 체크리스트를 닫은 뒤에도 같은 구역을 다시 찍는다.
- **`--agent`(JSON) 출력.** 모든 항목에 `kind`(`delete`|`manual`)를 싣는다. manual 항목은 `status: "manual"`, `command`, 필요하면 `size_min`·`size_unknown`이 붙는다.
  하이브 같은 소비자는 `kind`로 「지울 수 있는 규칙」과 가른다. `human_command`(삭제 명령)에는 manual을 섞지 않는다.

## 제외 (`clean.exclude`)

사용자가 "이것은 후보에도 나오지 않게, 어떤 규칙이 매칭해도 건드리지 않게" 지정하는 목록이다 (사용자 요구, 2026-10-26). 폴더와 파일 모두
glob으로 쓴다. `config.yaml`(위 stale 설정과 같은 파일)의 `clean.exclude`다.

```yaml
clean:
  exclude:
    - ~/Library/Caches/Google        # 경로 — 그 폴더(또는 파일)와 그 아래 전부
    - ~/work/**/dist                 # ** = 폴더 0개 이상
    - "**/node_modules"              # 맨 앞 **/ = 어느 위치든
    - .git                           # 이름만 — 이름이 같은 폴더·파일이 어디에 있든
    - "*.keep"                       # 이름 glob
```

| 형태 | 매칭 |
|---|---|
| `/`가 없는 이름 (`.git`, `*.keep`, `Docker`) | **경로의 어느 구성 요소든** 이름이 맞으면 제외. 폴더면 그 아래 전부 포함. 홈 아래 경로는 홈 이후 구성 요소만 본다(`Users`나 계정 이름으로 전부 제외되지 않게) |
| `/`·`~`로 시작하는 경로 | 그 경로와 그 아래 전부. 구성 요소 안에서 `*` `?` `[...]`은 `/`를 넘지 않는다. `**`는 구성 요소 0개 이상 |
| `**/`로 시작 | `/**/…`와 같다(어느 위치든) |
| 그 밖의 `/`가 든 상대 경로 | **오류**. 어디 기준인지 모호하기 때문 |

- 경로는 입력 그대로와 심볼릭 링크를 푼 실제 경로를 둘 다 비교한다. 패턴 쪽도 같다 — `~`·`/` 경로 패턴은 글롭 없는 앞부분을
  실경로로 푼 형태를 함께 등록한다(홈이 심볼릭 링크를 낀 경우, 예: macOS `/var` → `/private/var`, 실경로 후보와도 맞게).
- **적용 범위: 모든 곳.** safe·review·files 규칙의 매칭과 항목, `--discover`, 크기 계산, 삭제 직전 재확인. `older_than`·`files` 규칙은
  제외된 항목을 후보에서 뺀다.
- 규칙 항목(`contents`·`remove`) **안에** 제외 대상이 있으면 항목은 남고 크기에서 제외분을 뺀다. 삭제는 제외된 항목을 건너뛰고,
  그것을 품은 상위 폴더도 지우지 않는다(`contents`는 폴더를 두므로 문제없고, `remove`는 비어 있지 않아 남는다).
- **`command` 규칙 항목은 제외분을 지킬 수 없다**(`go clean`·`pnpm store prune`은 자기 디렉토리 전체를 정리한다). 그 항목의
  경로 안에 제외 대상이 하나라도 있으면 항목을 **사용 불가**("제외 설정과 겹쳐 명령으로는 지울 수 없음")로 표시하고, 삭제 직전에
  다시 확인해 건너뛴다. 그 규칙을 쓰고 싶으면 제외를 풀거나 경로 규칙으로 대신한다.
- 엄격하게 읽는다: 모르는 키·빈 패턴·잘못된 glob·위 오류 형태가 있으면 경고를 출력하고 **삭제하지 않는다**(목록만 보여 주고
  `--yes`는 거부). 제외 목록을 모르는 채 지우면 보호하려던 것이 지워질 수 있기 때문이다. 규칙 파일 오류와 같은 방식이다.
- **Windows:** `\`와 `/`를 같게, 대소문자는 가리지 않고, `~\Documents`도 홈 표기로 읽는다. 절대 맞을 수 없는 패턴(제어 문자 — YAML 큰따옴표 안의 `"~\temp"`는 탭이 된다 —, `\\?\` 접두,
  드라이브 문자 없는 `\Users\x`, 이름 끝의 점·공백)은 위와 같이 오류다. 경로는 작은따옴표로 쓴다. 근거와 구현은 [design-windows.md](design-windows.md).
- 에이전트 모드: 제외는 똑같이 적용된다. AI가 제외를 바꾸는 수단은 없다(`config.yaml`은 사용자 소유).
- `stale.exclude`(설계 단계)도 같은 문법을 쓴다. 그 절의 "이름 또는 경로 glob" 설명은 이 절이 소유한다.

## 안전장치

모든 삭제는 아래를 통과해야 한다. 하나라도 걸리면 그 항목은 건너뛰고 이유를 출력한다.

- **허용 루트**: 실제 경로(`filepath.EvalSymlinks` 후)가 `$HOME` 아래이거나 `/private/tmp` 아래여야 한다.
  `os.TempDir()`(macOS에서는 `/var/folders/...`)은 넣지 않는다 — 넣으면 그 아래 다른 앱의 임시 영역까지 허용된다.
  **stale 항목만** 예외로, 허용 루트가 "설정에 등록된 stale 경로(실제 경로) 아래"로 바뀐다. stale 항목은 `$HOME`
  아래라도 등록 경로 밖이면 거부하고, safe/review 항목은 등록 경로로 넓어지지 않는다.
- **stale 항목은 삭제 직전에 다시 판정한다**: 여전히 등록 경로 아래이고, 등록 불가 경로가 아니며, 하위 전체의
  가장 최근 mtime이 수집 때와 같고 여전히 기준보다 오래됐는지. 하나라도 어긋나면 건너뛴다(그새 쓰기 시작한 것).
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
- **Windows에서 달라지는 것**은 [design-windows.md](design-windows.md)가 소유한다 — junction·reparse point는 링크, 대상 위쪽 junction 거부, `/`·`\`·대소문자를 같게 보는 경로 비교,
  `TmpDir`은 늘 `%LOCALAPPDATA%\Temp`, 금지 경로 목록, 소유자 SID, 잠긴 파일은 남기고 계속, 사용 중 판정(`OpenFiles`)의 열린 파일·명령줄 경로. 유닉스 항목은 위 그대로다.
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
  - **목록 단계의 외부 명령은 시간 제한을 둔다** — Docker Desktop이 꺼지고 소켓만 남으면 `docker system df`가 돌아오지 않아
    `clean`·`--agent`·MCP `clean_list`가 끝나지 않는다. docker 규칙은 먼저 `docker version`(2초, 한 실행에 한 번)으로 데몬을 보고,
    `docker system df`·`lsof`는 `clean.command_timeout`(기본 10초) 안에 끝나지 않으면 자식을 죽인다. 초과한 docker 항목은 "확인
    불가"(사유는 `note`), `lsof` 초과는 `lsof` 실패와 같게(사용 중 쪽) 다룬다. 다른 규칙은 그대로 낸다. 삭제 단계(`prune`·
    `action: command`)에는 걸지 않는다 — 정상으로도 몇 분 걸린다.
- **목록 단계의 디렉토리 열기도 시간 제한을 둔다** — macOS 개인정보 보호(TCC) 폴더(`~/Library/Application Support/AddressBook`·
  `~/Library/Mail`·`~/Library/Safari` 등 30여 곳)는 권한 없는 프로세스가 열면 EPERM을 돌려주지 않고 `open()`에서 멈출 수 있다
  (`lstat`은 멈추지 않는다). `filepath.Glob`은 와일드카드 뒤의 고정 이름(`*/Cache`)도 디렉토리를 열어 찾고, 로그·임시 파일 찾기는
  `$HOME` 전체를 걸어 내려가므로 둘 다 여기서 끝나지 않는다.
  - 디렉토리는 `diskusage`의 시간 제한 읽기(2초, 고정값)로만 연다. 넘긴 디렉토리는 그 실행 동안 "막힘"으로 기억해 그 아래를 다시
    열지 않는다(멈춘 `open()`은 되돌릴 수 없어 그 고루틴은 프로세스가 끝날 때까지 남는다).
  - 규칙 경로 펼치기는 고정 이름 구간을 `lstat`으로, 와일드카드 구간만 시간 제한 읽기로 푼다.
  - 로그·임시 파일 찾기의 `$HOME` 걷기는 디렉토리 읽기를 여러 개(64) 동시에 한다 — 막힌 폴더가 수백 곳이면 2초씩 줄줄이 기다리게 되기 때문이다.
  - 막힌 디렉토리는 **경고 한 줄로 요약한다** — `건너뜀: 2초 안에 열리지 않은 폴더 N곳(macOS 개인정보 보호 폴더일 수 있음) — 예: <앞 3곳>`.
    전체 경로 목록은 경고가 아니라 `--agent`·`--format json` 데이터의 `blocked_dirs`(홈은 `~`로 줄인 문자열 배열)에 담고, 사람 화면은 요약 한 줄만 보인다.
    이 맥에서는 482곳(Desktop·Documents·Downloads·`~/Library` 보호 폴더 등)이라 한 줄씩 쓰면 경고가 결과를 덮는다. 나머지 결과는 그대로 낸다.
  - 삭제 단계와 기본 트리 스캔(`diskman <경로>`)에는 이번에 걸지 않는다.
  - Docker 항목의 회수 크기는 **Docker가 보고한 값**이다. Docker Desktop의 VM 디스크는 sparse file이라
    macOS 여유 공간에는 늦게 반영될 수 있다. 화면에 "Docker 회수분은 macOS에 늦게 반영될 수 있음"을 표시한다.
    VM 디스크 축소 단계는 넣지 않는다.

## 진행 표시

`diskman`의 진행 표시(`docs/design.md` 「진행 표시」)와 같은 규칙으로 stderr에만, 터미널이고 `--agent`가 아닐 때만 그린다.

- **후보 찾기·`--discover`**: 일의 양을 미리 모르므로 스피너와 경과 시간만(`⠋ 후보 찾는 중 · 8s`).
- **삭제**: 진행 바 `[██████████████░░░░░░]  70% 7/10 · 3.1GB/4.4GB · <항목 이름>`. 분모는 삭제할(ready) 항목의 목록 크기 합이다.
  - 끝난 항목은 목록 크기만큼, 지우는 중인 항목은 `Env.OnRemoved`가 알린 지운 파일 크기만큼(그 항목 크기까지) 센다. 그래서 바는
    뒤로 가거나 100%를 넘지 않는다. 실제 회수 크기는 지금처럼 결과와 기록이 담당한다.
  - `command`·provider 항목은 파일 단위 보고가 없어 끝날 때 한 번에 오른다.
  - 바가 켜져 있으면 `삭제 중: ...` 줄은 생략한다. 꺼져 있으면(파이프·리다이렉트) 지금처럼 항목마다 한 줄 쓴다.
- `cleanup`은 화면을 모른다 — `Env.OnRemoved(bytes)` 콜백만 노출하고 nil이면 무시한다.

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
| `go-build-cache-stale` | `files` — go-build 아래 `*-a`·`*-d` 중 mtime 3시간 이상, `requires: go` (macOS `~/Library/Caches/go-build`, Linux `~/.cache/go-build`) | Go는 쓰는 캐시 항목의 mtime을 한 시간에 한 번 갱신하므로 몇 시간 넘은 파일은 도는 빌드가 읽지 않는다. 그래서 Go 빌드·시험이 도는 중에도 지울 수 있다(`go-build-cache`는 통째라 못 함). `trim.txt`·`README`·`testexpire.txt` 같은 맨 위 관리 파일은 이름이 달라 제외. 실캐시(파일 31만 개) dry-run 약 5초로 규칙별 상한에 안 걸린다 |
| `docker-build-cache` | provider (21GB) | BuildKit 캐시. 볼륨·이미지 무관 |
| `npm-cache` | `~/.npm/_cacache` contents (3.5GB) | npm이 재다운로드 |
| `npx-cache` | `~/.npm/_npx` contents (2.7GB) | npx 실행 시 재설치 |
| `gradle-caches` | `~/.gradle/caches` contents (4.2GB) | 의존성·빌드 캐시. 재다운로드 |
| `gradle-daemon-old` | `~/.gradle/daemon` 아래 버전 디렉토리 중 7일 이상 쓰이지 않은 것 | 데몬 로그·레지스트리(거의 전부 `*.log`) |
| `uv-cache` | `~/.cache/uv` contents (3.9GB) | 파이썬 패키지 캐시 |
| `pnpm-store` | `pnpm store prune`, `estimate: max` (`~/Library/pnpm/store`, 최대 2.3GB) | 참조 없는 패키지만 제거 |
| `chrome-cache`, `edge-cache` | `~/Library/Caches/Google`, `~/Library/Caches/Microsoft Edge` contents (7.2GB) | 브라우저 HTTP 캐시 |
| `chrome-code-sign-clone` | `$USER_X_DIR/com.google.Chrome.code_sign_clone` 아래 1일 이상 된 항목 (`older_than`, `age_depth: 2`, 열린 사본은 사용 중 판정으로 제외) | Chrome 강제 종료·업데이트 때 남는 앱 사본. `$USER_X_DIR`은 `getconf DARWIN_USER_TEMP_DIR`의 형제 `X`(`Env.UserXDir`)이며 안전장치는 그 폴더 아래만 허용한다 |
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
internal/progress/       후보 찾기 스피너·삭제 진행 바 (stderr)
```

의존 방향: `cli → cleanup, tui, output, progress` / `progress → output` / `cleanup → diskusage` / `tui → cleanup, output`. `cleanup`은 화면을
모른다.

## 결정한 것 (내 결정 — 사용자 확인 전)

- 명령 이름 `diskman clean`. 루트 명령은 지금처럼 경로를 받아 스캔한다. 이름이 `clean`인 디렉토리를
  스캔하려면 `diskman ./clean`.
- 체크리스트 UI는 `charmbracelet/bubbletea` v1 + `bubbles`. 규칙 파일은 YAML(`gopkg.in/yaml.v3`).
- 영구 삭제(휴지통 아님) — stale만 예외로 휴지통 이동(사람 결정 2026-12-02). 삭제 직전 `y/N` 확인 1회. `--yes`는 `--only`와 함께일 때만 허용
  (모든 safe를 무심코 지우는 비대화형 실행 방지). `--yes`는 `--dry-run`·`--format`과 함께 쓸 수 없다.
- 사용자 목록이 같은 `id`의 기본 규칙을 통째로 덮는다.
- stale 기본값: 경로 `~/Downloads`·`~/Desktop`·`~/Documents`, 180일, 500MB, 제외 없음. 설정 파일
  `config.yaml`은 `rules.yaml`과 분리. 등록 불가 경로·비대화형 삭제 금지·`a` 비활성은 설정으로 바꿀 수 없다.

## 빌더에게 맡기는 것

- 화면 세부(색, 정렬, 키 바인딩 추가, 진행률 표시).
- 앱 실행 여부 판정 방법(`ps`/`NSRunningApplication` 동등 수단). 단, 판정할 수 없으면 "실행 중"으로
  간주해 건너뛰는 쪽으로 실패해야 한다.
- 크기 계산 병렬도, 캐시.
- 각 provider의 출력 파싱 방식.
