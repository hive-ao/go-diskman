# 설계 — AI 에이전트 모드 (`--agent`)

## 배경과 의도

diskman은 사람이 터미널에서 쓰는 도구로 출발했다. 이제 AI(Claude Code 등)가 셸에서 직접 호출해 "디스크·메모리가
부족한 이유를 조사하고, 할 수 있는 조치는 하고, 못 하는 조치는 사람에게 안내"하는 흐름을 지원한다.

핵심은 **AI에게 맡기는 일과 사람만 하는 일의 경계**다. 경계는 사용자가 정했다.

| | AI가 직접 실행 | 사람만 실행 (AI는 명령을 안내) |
|---|---|---|
| 조회 | 디스크 트리, 볼륨, clean 후보·규칙·discover, 메모리 현황·프로세스 | |
| 종료 | 프로세스 종료(`mem kill`) — 공용 허용 목록(`~/.config/hive-cli/allow.yaml`)에 `mem kill`이 있을 때만. 대상 PID 보호 목록은 없고 OS 권한이 한계 | 허용 목록에 없을 때의 `mem kill` |
| 삭제 | | `clean`의 모든 삭제 (safe·review·stale·command·provider, stale 휴지통 이동 포함) |

## 목표

- `--agent` 하나로 모든 명령이 JSON 고정·비대화형·예측 가능한 종료 코드가 된다.
- `--agent`에서는 삭제 경로가 **존재하지 않는다**. 플래그 조합으로 열리는 길이 없다.
- 삭제가 필요할 때 AI가 사람에게 줄 **실행 명령을 JSON으로 제공**한다. AI는 그것을 **별도 터미널에서 실행하라고** 전달한다(Claude Code의 `!`는 안 된다 — 「삭제 차단 방식」).
- AI가 한 종료는 **사람이 나중에 확인할 수 있게 기록**한다.
- `skills/diskman/SKILL.md`로 AI가 언제·어떻게 쓰는지 알 수 있다(`~/.claude/guidelines/cli-skill.md`).

## 비목표

- AI에게 삭제 권한을 주지 않는다. `--yes`·`--only`·`--agent` 어떤 조합으로도 AI가 삭제를 실행하는 길을 만들지 않는다.
- 종료 **대상**(앱·PID)에 허용·보호 목록을 두지 않는다(사용자 결정). 막는 것은 OS 권한이고, 권한 상승(`sudo`)은 하지 않는다.
- ~~MCP 서버는 만들지 않는다.~~ 사람 결정(2026-11-05 "go-diskman go-sysman 도 mcp 가 필요하다")으로 바뀌었다. MCP(`hive-ao/go-mcp-server` `services/diskman-mcp`)는 이 저장소 밖에 두고 `diskman --agent`를 부른다. 이 저장소는 콘솔 도구로 그대로 남는다.

### `mem kill` 허용 목록 (사람 결정 2026-11-04)

- 결정 원문: "명령에서 되돌릴수 없는 기능을 제공해서는 안된다 … 기본은 삭제는 제공하지 않지만 설정으로 허가한다면 열어주는 거다 … 이건 이미 개발된 것들도 포함되는 거다."
- 프로세스 종료는 되돌릴 수 없다(작업 상태가 사라진다). 그래서 `--agent`의 `mem kill`(`--dry-run` 제외)은 기본으로 막는다. hive CLI 공용 허용 목록 파일에 사람이 `mem kill`을 넣었을 때만 연다.
  ```yaml
  # ~/.config/hive-cli/allow.yaml (환경변수로 경로를 바꿀 수 없다 — 홈은 계정 정보에서 읽는다)
  diskman:
    - mem kill
  ```
- 막히면 `not_allowed`(종료 코드 4, `refused`와 같다)로 끝나고, `human_command`에 사람이 직접 칠 명령을 넣는다.
- 파일이 없으면 막힌다. 읽지 못하거나 YAML이 깨졌으면 `failed`로 끝나고 아무것도 열지 않는다. 환경 변수나 플래그로는 열 수 없다.
- 사람이 터미널에서 쓰는 `mem kill`은 이 허용 목록과 상관없이 지금처럼 확인을 거쳐 실행된다.
- 파일 형식은 go-platform-cli `pkg/guard`와 같다. 하지만 그 비공개 모듈에 의존하지 않고 `internal/allow`에서 직접 읽는다.
- `clean` 삭제는 지금처럼 에이전트 모드에서 늘 거부한다. 허용 목록으로도 열지 않는다(「삭제 차단 방식」).

## 실패로 보는 것 (anti-goals)

- `--agent` 실행으로 파일·디렉토리가 하나라도 지워지는 것(기록 파일 추가는 제외).
- `--agent`에서 `clean`이 TUI나 `y/N` 프롬프트를 열어 AI 호출이 멈추는 것.
- 종료 대상 PID가 0·음수·1이라 `kill(2)`가 프로세스 그룹이나 시스템 전체에 신호를 보내는 것.
- AI가 한 종료가 기록 없이 사라지는 것.
- 에러가 사람용 문장으로만 나와 AI가 성공/실패를 구분하지 못하는 것.

## `--agent` 규약

루트 영속 플래그(`diskman --agent …`, 모든 서브커맨드에서 유효).

- 출력은 항상 JSON(`--format json`을 대체한다. 기존 `--format json`은 그대로 유지).
- 프롬프트·TUI·색·진행률을 쓰지 않는다. stderr에도 사람용 장식을 쓰지 않는다.
- stdout에는 JSON 문서 **하나**만 나온다.

### 응답 봉투

```json
{ "ok": true,  "data": { } }
{ "ok": false, "error": { "code": "refused", "message": "…", "human_command": "diskman clean" } }
```

- `error.code`: `usage`(잘못된 인자) · `refused`(에이전트 모드에서 항상 거부) · `failed`(실행 실패) · `partial`(일부만 성공).
- `error.human_command`: 사람이 해야 할 일이 있을 때만 있다. 그대로 셸에 붙여 넣어 실행할 수 있는 한 줄.

### 에이전트 모드 판정과 파싱 오류 (내 결정)

- `--agent` 플래그 또는 환경 변수 `DISKMAN_AGENT=1`이면 에이전트 모드다. 플래그 파싱 전에 argv를 먼저 훑어 판정한다.
- cobra의 파싱 오류(모르는 플래그·잘못된 인자)도 에이전트 모드에서는 봉투(`usage`, 종료 코드 2)로 나온다. cobra의 자체 usage·에러
  출력은 끈다. `--help`는 사람용 텍스트 그대로 둔다.

### 종료 코드 (내 결정)

| 코드 | 의미 |
|---|---|
| 0 | 성공 |
| 1 | 실행 실패(`failed`) |
| 2 | 인자 오류(`usage`) |
| 3 | 일부만 성공(`partial`, 예: PID 3개 중 1개가 권한 거부) |
| 4 | 에이전트 모드에서 거부(`refused`) |

종료 코드와 `error.code`는 항상 일치한다. 에이전트 모드가 아니어도 같은 코드를 쓴다(잘못된 플래그는 1이 아니라 2).

## 명령별 `--agent` 동작

| 명령 | `--agent`에서 |
|---|---|
| `diskman [경로…]` | 기존 JSON 트리. 봉투로 감싼다 |
| `diskman clean` | **목록만**(`--dry-run`과 같다). 후보마다 `human_command` 안내 포함 |
| `diskman clean --rules`·`--discover` | 읽기 전용이라 허용 |
| `diskman clean --yes`·`--only`로 삭제 | **거부(4)**. `error.human_command`에 사람이 실행할 명령을 담는다 |
| `diskman mem …` | 조회 허용, 종료는 허용 목록에 `mem kill`이 있을 때만([design-mem.md](design-mem.md)) |

### `clean`의 에이전트 모드 계약 (내 결정)

- `--agent clean`(삭제 플래그 없음) → 종료 코드 0, `data`에 후보 목록과 `human_command`.
- `--agent clean --yes`(+`--only …`) → 종료 코드 4, `error.code: refused`. 후보 목록은 싣지 않는다.
  `error.human_command`는 AI가 요청한 `--only` ID를 그대로 담은 `diskman clean --yes --only <ids>`다(사용 중 항목은 사람이 실행할 때 도구가 건너뛴다)
  (`--agent` 없이). 요청에 `--only`가 없었거나 stale 등 `--yes`로 안내할 수 없는 항목이면 `diskman clean`(체크리스트).
- 삭제 외 플래그(`--rules`·`--discover`·`--dry-run`)는 평소대로 동작한다.

### 삭제 차단 방식

- **코드 경로로 막는다.** `cli`의 `clean`은 에이전트 모드에서 `cleanup`의 삭제 실행 함수를 부르기 전에 거부를 반환한다. 삭제
  실행기는 에이전트 모드 플래그를 받지 않으므로 "플래그를 잘못 넘겨 열리는" 경로가 없다. 테스트가 `--agent --yes --only`로
  `t.TempDir()` 아래 대상이 남아 있음을 확인한다.
- **경계는 diskman 설정이 소유한다**(사용자 결정). Claude Code의 `settings.json` 같은 외부 도구 설정에 두지 않는다.
  `config.yaml`([design-clean.md](design-clean.md) 「설정」과 같은 파일)에 `agent` 절을 둔다:

  ```yaml
  agent:
    detect_env: [DISKMAN_AGENT, CLAUDECODE]   # 이 환경 변수 중 하나라도 있으면 --agent 없이도 에이전트 모드
    delete_requires_tty: true                 # 삭제는 stdin이 터미널일 때만. false면 스크립트가 --yes로 지울 수 있다
  ```

  - `detect_env`: AI가 `--agent`를 빼먹어도 에이전트 모드가 된다. 이 세션의 Bash 도구 환경에는 `CLAUDECODE`가 설정돼 있고
    stdin은 TTY가 아니다(2026-10-26 확인).
  - `delete_requires_tty`: 삭제 실행 직전 stdin이 터미널이 아니면 거부(종료 코드 4)한다. AI의 Bash 도구는 TTY가 없다.
  - 엄격하게 읽는다(`config.yaml` 오류 시 에이전트 규칙은 **가장 안전한 쪽**, 즉 둘 다 켜짐으로 간주한다).
- **한계**: 설정 파일을 AI가 고칠 수 있으면 경계도 같이 풀린다. 설정은 사용자가 직접 바꾸는 파일이라는 전제이고, SKILL.md에
  "`~/.config/diskman/config.yaml`을 수정하지 않는다"를 명시한다. 이 한계도 "항상 거부되는 커맨드" 절에 적는다.
- **확인된 사실(2026-10-26)**: Claude Code의 `!` 실행도 `CLAUDECODE`가 설정돼 있고 stdin이 TTY가 아니다. AI의 Bash 도구와
  구분되지 않는다. 따라서 위 두 설정이 켜진 기본값에서는 `!`로 실행한 삭제도 거부된다. 이를 받아들인다 — **삭제는 Claude Code
  밖의 일반 터미널에서만** 한다. 그래서 `human_command`·SKILL.md의 안내 문구는 "새 터미널에서 실행"이다.

### `clean` 삭제 안내 (`human_command`)

- `data` 최상위에 `human_command`: 후보 중 safe 그룹 전체를 지우는 명령(`diskman clean --yes --only <id,…>`). 사람이 **Claude
  Code 밖의 일반 터미널**에서 실행하는 것이 전제라 `--agent` 없이 쓰는 형태다.
- review·stale 항목은 `--only`로 안내하지 않는다. stale은 원래 `--yes`로 지울 수 없다([design-clean.md](design-clean.md)).
  그런 항목은 `human_command: "diskman clean"`(체크리스트)로 안내하고, JSON에는 항목마다 `needs_manual_review: true`.
- 사용 중이라 선택할 수 없는 항목은 안내 명령에 넣지 않는다.
- AI는 이 명령을 **실행하지 않고** 사용자에게 보여 준다.

## 하이브 데몬 호출 (사람 결정 2026-11-06)

- 결정 원문: "하이브 데몬이 사람이 승인한 규칙 id로 `diskman clean --yes --only`를 비에이전트 모드로 쳐서 지운다 — 설정으로 허가한
  사람 경로로 보고 diskman 설계 문서에 「하이브 데몬 호출」을 명시한다".
- 흐름: 사람이 하이브 설정 › 운영 › 용량에서 후보(`clean_list` — safe 기본 체크, review 추가 선택)를 보고 규칙 id 묶음을 승인한다.
  하이브 데몬은 그 id만으로 `diskman clean --yes --only <id,…> --format json`을 실행한다. 승인하지 않은 규칙은 데몬이 지우지 않는다.
- **사람 경로로 본다.** 데몬 프로세스에는 `detect_env`(`DISKMAN_AGENT`·`CLAUDECODE`)가 없어 에이전트 모드가 아니다. 지울 대상은
  사람이 승인한 id이고, 삭제 직전 안전장치(`checkPath`·제외·사용 중 재확인)는 터미널에서 칠 때와 같다.
- **AI 세션은 이 길을 쓰지 못한다.** AI의 셸에는 `CLAUDECODE`가 있어 `--yes`가 `refused`(4)로 끝난다. 이 절은 「목표」의 「`--agent`에서는
  삭제 경로가 존재하지 않는다」를 바꾸지 않는다 — 데몬 경로는 diskman 안에 새 분기를 만들지 않고 기존 사람 경로를 그대로 쓴다.
- **TTY 가드는 설정으로 연다.** 데몬은 stdin이 터미널이 아니므로 기본값(`delete_requires_tty: true`)에서는 거부된다. 데몬 자동 삭제를
  쓰려면 사람이 `config.yaml`의 `agent.delete_requires_tty`를 `false`로 바꾼다 — 「기본은 막고 설정으로 허가하면 연다」(사람 결정
  2026-11-04, 「`mem kill` 허용 목록」)와 같은 방식이다. diskman은 데몬용 우회(플래그·환경 변수)를 두지 않고, 호출하는 쪽이 의사
  터미널(pty)로 가드를 흉내 내는 것도 이 결정과 맞지 않는다.
  - 이 설정이 꺼져 있으면 TTY 없는 사람 스크립트도 `--yes`로 지울 수 있다. AI는 `detect_env`가 여전히 막는다.
  - **`delete_requires_tty` 한 칸만 하이브 표준 `config`에 내놓는다**(사람 채택 2026-11-06 09:56). 하이브 설정 › 운영 › 용량의
    「데몬이 승인한 규칙을 자동으로 지우도록 허용」 스위치가 `diskman-mcp config apply`로 이 칸을 `false`로 쓴다. MCP 도구로는
    내놓지 않는다(하이브 표준 원칙 7 — `config`는 CLI에만).
  - **`detect_env`는 어떤 설정 경로에도 내놓지 않고 apply가 그대로 보존한다.** AI 삭제를 막는 마지막 가드가 이것이라, 이 칸까지
    열리면 「`--agent`에서는 삭제 경로가 존재하지 않는다」가 설정 하나로 풀린다.
- 결과는 에이전트 봉투와 같은 모양으로 표준 출력에 낸다(`{ok, data: Run}` — `clean-history.jsonl` 한 줄과 같은 `Run`). 실패가
  하나라도 있으면 `partial`(3). 삭제 전 거부도 봉투(`refused`·`failed`·`usage`)로 낸다. 형식은 [design-clean.md](design-clean.md) 「사용 흐름」.
- 규칙·경로(glob) 편집은 하이브 MCP 설정 화면이 `diskman-mcp`의 표준 `config` 명령으로 `rules.yaml`·`config.yaml`을 고친다.
  하이브 표준 접점은 원본이 아니라 래퍼가 구현한다는 하이브 설계 원칙에 따라 이 저장소에는 `config` 명령을 두지 않는다.

## 기록 — AI가 한 종료

AI가 한 일을 사람이 사후에 알 수 있어야 한다. `clean-history.jsonl`과 같은 방식으로 종료 기록을 남긴다.

- 위치: `$XDG_STATE_HOME/diskman/mem-history.jsonl` (없으면 `~/.local/state/diskman/`).
- **PID마다** 두 줄(내 결정): 신호를 보내기 **전**에 `event: "attempt"`, 끝난 뒤에 `event: "result"`. 호출한 세션 자신의 조상을
  종료해 결과 줄을 못 쓰는 경우에도 시도는 남는다.
- 필드: `ts`, `event`, `agent`(true/false), `pid`, `name`, `path`, `start_time`, 그리고 `result` 줄에는 `signal`(TERM/KILL)·`result`.
- 입력 검증에서 거부된 요청(PID ≤ 1, 자기 자신)은 신호를 보낸 적이 없으므로 기록하지 않는다. `already_gone`은 `result`만 기록한다.
- 회전하지 않는다(append 전용, 한 줄이 작다).
- `--agent` 조회는 기록하지 않는다(파괴적 동작만).

## Skill

- `skills/diskman/SKILL.md` — `cli-skill.md`의 본문 구성을 따른다(사전 확인, 항상 `--agent`, 커맨드 표, 종료 코드, JSON 계약,
  **항상 거부되는 커맨드**, 대표 워크플로우).
- 대표 워크플로우는 두 가지: ① 디스크 부족 → `diskman` 트리 → `clean` 후보 → **사용자에게 삭제 명령 안내**,
  ② 메모리 부족 → `mem` 조회 → 사용자에게 종료 후보 설명 → `mem kill`.
- 설치: `build.sh`가 바이너리 설치 뒤 `~/.claude/skills/diskman`을 `skills/diskman`으로 심볼릭 링크한다(사용자 결정). 같은 링크면
  건너뛰고, 다른 것이 있으면 덮어쓰지 않고 경고만 한다. `~/.claude`가 없으면 하지 않는다. 경로 별칭(`/Volumes/...` 대 `/Users/...`)이
  달라도 같은 디렉토리면 같은 링크로 본다(`pwd -P`).
- README의 명령 표·`--agent` 절이 바뀌면 SKILL.md도 같은 커밋에서 갱신한다.

## 구조

```text
internal/cli/cliutil/ 응답 봉투, 종료 코드, 에러 코드 (go-cli.md 관례: cliutil에 공유 헬퍼)
internal/config/      config.yaml의 agent 절 로드(엄격 검증, 오류 시 안전한 기본값)
internal/cli/        --agent 영속 플래그, 서브커맨드별 분기, 거부 처리
skills/diskman/      SKILL.md
```

의존 방향은 기존 규칙을 따른다(`cli → cliutil, config`, 역방향 금지). `cliutil`·`config`는 도메인 패키지를 import하지 않는다.

## 결정한 것 (내 결정 — 사용자 확인 전)

- 플래그 이름 `--agent`(`cli-skill.md` 관례). 봉투 구조·종료 코드 값.
- 삭제 안내는 safe 그룹만 `--only` 명령으로, 나머지는 체크리스트로.
- 종료 기록 파일은 `clean` 기록과 분리한 `mem-history.jsonl`.

## 빌더에게 맡기는 것

- 봉투·`data` 스키마의 세부 필드 이름과 기존 `--format json` 출력과의 매핑.
- `human_command`의 인용·이스케이프(경로·ID에 공백이 있는 경우).
