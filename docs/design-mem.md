# 설계 — 메모리 조회·프로세스 종료 (`diskman mem`)

## 배경과 의도

2026-10-26 이 맥(48GB)에서 `vm_stat`·`ps`를 손으로 읽어 메모리 사용을 조사했다. 압축기가 11GB를 쓰는데 상위 프로세스는
`claude` 8개 이상(각 500~700MB), Java 2GB, VM 1.4GB, Chrome이었다. 숫자 해석(페이지 크기 환산, 압축·캐시 구분)과
`ps`가 앱 이름을 공백에서 자르는 문제를 사람이 매번 풀어야 했다. `diskman mem`이 그 조사를 대신하고, 필요하면 프로세스를
종료한다. AI 호출 규약은 [design-agent.md](design-agent.md).

## 목표

- 시스템 메모리 현황을 사람이 읽는 단위로 보여 준다: 총량, 앱 메모리, 와이어드, 압축기 점유, 파일 캐시, 여유, 스왑.
- 프로세스를 **앱 단위로 묶어** 큰 순서로 보여 준다(Chrome 헬퍼 수십 개 → "Google Chrome" 한 줄, 하위 프로세스 수 표시).
- 크기는 **공유 메모리를 중복 집계하지 않는 값**(프로세스의 물리 메모리 점유, `phys_footprint` 계열)을 쓴다.
  `ps`의 RSS는 쓰지 않는다 — 합계가 실제와 맞지 않는다. 근거는 이 문서 「크기」.
- 프로세스를 종료한다: SIGTERM → 대기 → 남아 있으면 SIGKILL.
- 앱 단위 종료(그 앱의 프로세스 전부)와 PID 단위 종료를 모두 지원한다.
- `--agent` 규약을 처음부터 따른다.

## 비목표

- 메모리 "청소"(캐시 비우기, `purge`)는 하지 않는다. macOS의 파일 캐시는 필요하면 즉시 회수되고 `purge`는 sudo가 필요하며
  효과가 작다. 회수는 프로세스 종료로 한다.
- 종료 대상 허용·보호 목록을 두지 않는다(사용자 결정). OS 권한이 한계이고 `sudo`로 올리지 않는다.
- 메모리용 TUI(체크리스트)는 이번 범위가 아니다. 종료는 명시적인 인자로 한다. (내 결정)
- Linux는 이번 범위가 아니다. macOS 우선. 구조는 OS별 파일(`_darwin.go`)로 분리해 나중에 확장할 수 있게 한다. (내 결정)

## 실패로 보는 것 (anti-goals)

- 합계가 실제 점유와 크게 어긋나 사용자가 잘못된 프로세스를 끄게 하는 것(RSS 중복 집계).
- `kill(2)`에 PID 0·음수·1을 넘겨 프로세스 그룹·전체에 신호가 가는 것. **입력 검증이며 보호 목록이 아니다** —
  `kill(0)`/`kill(-1)`은 한 프로세스가 아니라 여러 프로세스를 대상으로 하므로 PID로 받지 않는다.
- 조회 시점과 종료 시점 사이에 PID가 재사용돼 다른 프로세스가 종료되는 것.
- 종료 결과를 알 수 없는 것(성공/권한 거부/이미 없음/신호 무시를 구분하지 못함).

## 사용 흐름

```bash
diskman mem                       # 현황 + 앱별 상위 (human)
diskman mem --top 20              # 앱 수
diskman mem --pids                # 앱 안의 프로세스(PID)까지 펼침
diskman mem kill 41993 8130       # PID 종료 (확인 프롬프트 후)
diskman mem kill --app "Google Chrome"   # 앱의 프로세스 전부
diskman --agent mem               # JSON
diskman --agent mem kill 41993    # 프롬프트 없이 종료, JSON 결과
```

`mem kill`은 `--dry-run`을 지원한다(내 결정): 신호를 보내지 않고 대상으로 확정된 프로세스(`--app` 확장 포함)와 합계를 돌려준다.
AI의 흐름은 `--dry-run` → 사용자에게 대상 설명 → `mem kill`이다. 사용자 동의는 도구 밖 대화에서 받는다.

`--app` 매칭(내 결정): 표시 이름과 대소문자를 무시한 **완전 일치**다. 일치하는 앱이 없으면 종료 코드 1(`failed`, 메시지에 가까운
이름 후보)이고 아무것도 종료하지 않는다.

### 작업 디렉토리와 활동량

- 프로세스마다 작업 디렉토리(`cwd`, `PROC_PIDVNODEPATHINFO`)를 읽는다. 같은 프로그램의 세션(`claude` 28개)을 어느 프로젝트의
  것인지 구분하는 단서다. 다른 사용자 프로세스는 비어 있다.
- 점유 메모리를 **쓰는 중인지 잡고만 있는지는 OS가 알려 주지 않는다**(페이지를 마지막으로 만진 시각을 제공하지 않는다).
  가장 가까운 관찰은 CPU 시간이다. 프로세스마다 누적 CPU(`cpu_seconds`, user+system, mach 시간을 timebase로 환산)를 읽고,
  `--sample N`이면 N초 뒤 다시 읽어 `cpu_delta_seconds`를 채운다(PID 재사용은 시작 시각으로 거른다). 코어 1개의 1% 미만이면
  human 출력에 "유휴"를 붙인다. 이것은 추정이며 종료 판단은 사람이 한다. (내 결정: 한계 0~60초)

### 조회 출력 (human)

```text
메모리 48.0GB   사용 38.7GB · 파일 캐시 11.2GB · 여유 1.0GB   (압축기 11.4GB · 스왑 0)

 앱                       점유      프로세스
 claude (CLI)             4.5GB     8
 Java (corretto-17)       2.0GB     1
 Virtualization VM        1.4GB     1
 Google Chrome            1.9GB     34
```

### 종료

| 항목 | 동작 |
|---|---|
| 신호 | SIGTERM을 보내고 최대 5초(내 결정) 기다린다. 살아 있으면 SIGKILL. 그 시점도 결과에 남긴다 |
| 확인 | human 모드: 대상(이름·PID·점유)과 합계를 보여 주고 `y/N`. `--yes`로 생략. `--agent`: 프롬프트 없음 |
| 대상 | PID(여러 개) 또는 `--app <이름>`. 둘을 같이 쓰지 않는다 |
| 거부 | `diskman` 자신. PID ≤ 1. 그 외에는 앱 차원의 거부가 없다 — OS가 `EPERM`을 주면 그 결과를 보고한다 |
| 표시 | 대상이 이 호출을 한 프로세스의 **조상**(AI를 실행 중인 `claude` 세션 등)이면 결과에 `ancestor_of_caller: true`. 막지는 않는다 |
| 결과 | 대상마다 `terminated`(TERM으로 종료) · `killed`(KILL로 종료) · `already_gone` · `permission_denied` · `error` |
| 종료 코드 | 전부 성공 0, 일부 실패 3, 전부 실패 1 |

- 종료 직전에 프로세스를 **다시 읽어** 이름·시작 시각이 조회 때와 같은지 확인한다(PID 재사용 방지). 다르면 건드리지 않고
  `already_gone`처럼 보고한다. 조회 JSON에 `start_time`을 포함하고, `mem kill`이 받는 PID는 현재 프로세스 테이블에서 다시 읽는다.
  구체적인 수단(시작 시각 비교 등)은 빌더에게 맡긴다.
- 모든 종료 시도는 [design-agent.md](design-agent.md) 「기록」대로 남긴다. 기록은 **신호를 보내기 전에** 쓴다(호출한 세션의
  조상을 종료하면 이 프로세스도 죽을 수 있다). `--app`이 호출자의 조상을 포함해도 막지 않고 `ancestor_of_caller`로 표시한다.

## 크기

- 프로세스별 점유: macOS `proc_pid_rusage`의 `ri_phys_footprint`(Activity Monitor의 "메모리" 열과 같은 계열). 권한이 없어
  읽지 못한 프로세스(다른 사용자·root)는 `footprint: null`로 표시하고 합계에서 뺀다.
- 접근 방법(스파이크 확인, 2026-10-26): `ebitengine/purego`로 `libSystem`의 `proc_listallpids`·`proc_pid_rusage`(flavor 0,
  `rusage_info_v0`의 `ri_phys_footprint`)·`proc_pidpath`·`host_statistics64`를 **cgo 없이**(`CGO_ENABLED=0`) 읽을 수 있다. cgo·`ps`
  대체는 필요 없다. 이 맥에서 프로세스 1834개 중 1509개를 읽었고 나머지 325개는 권한 때문에 읽지 못했다(`footprint: null`).
  RSS와 차이가 크다: Virtualization VM이 RSS 1.4GB, footprint 6.8GB.
- 시스템 현황: `host_statistics64`(`vm_statistics64`)와 `sysctl`(`hw.memsize`, `vm.swapusage`). 페이지 크기는 하드코딩하지
  않고 시스템에서 읽는다(Apple Silicon은 16KB).
- 분류(Activity Monitor와 같은 의미): 사용 = 앱 메모리 + 와이어드 + 압축기 점유. 파일 캐시는 따로. 환산은 근사치이고 화면에
  "근사"를 표시한다.
- 앱 묶음: 실행 경로에서 가장 바깥 `*.app` 번들로 묶는다. 번들이 없으면 `argv[0]`의 기본 이름(`KERN_PROCARGS2`)으로 묶는다 — 커널의 프로세스 이름(`proc_name`)과 경로의 마지막
  요소는 실행 파일 이름이라 `claude` CLI가 버전 디렉토리 이름(`2.1.310`)으로 나온다(2026-10-26 확인). 다른 사용자 프로세스처럼
  `argv[0]`을 못 읽으면 커널 이름을 쓰고, 그것이 잘렸으면(31자) 경로의 마지막 요소를 쓴다. 표시 이름은 번들 이름
  (`Google Chrome`). `ps`처럼 공백에서 자르지 않는다. 같은 이름의 CLI 프로세스(`claude`)는 하나로 묶는다. 시스템 프로세스 이름이 길면 표시에서 줄인다.

## 안전·권한

- 같은 사용자의 프로세스는 종료할 수 있고, 다른 사용자·root 프로세스는 OS가 거부한다. 거부는 실패가 아니라 `permission_denied`
  결과다.
- **root로 실행하면 거부한다**(사용자 결정, `clean`과 같은 규칙). `mem kill`은 유효 UID가 0이면 아무것도 종료하지 않고
  "root로는 실행하지 않는다" 오류로 끝난다(`--agent`에서는 `refused`, 종료 코드 4). 조회(`mem`)는 root여도 막지 않는다.
  권한 상승으로 OS 권한 한계를 넘지 않는다는 원칙을 구조로 지키기 위해서다.

## 구조

```text
internal/memusage/        시스템 현황, 프로세스 목록·앱 묶음, 종료 (도메인)
  stats_darwin.go         host_statistics64·sysctl
  proc_darwin.go          프로세스 열거·footprint·시작 시각·조상 판정
  kill.go                 신호·대기·재검증·기록
internal/cli/mem.go       mem, mem kill 서브커맨드
internal/output/mem.go    human 렌더러 (JSON은 agent 봉투)
```

의존 방향: `cli → memusage, output, agent` / `output → memusage`. `memusage`는 화면을 모른다.
테스트에서는 프로세스 목록·신호 전송을 인터페이스로 바꿔 실제 프로세스를 건드리지 않는다. 종료 테스트는 테스트가 직접
띄운 `sleep` 자식 프로세스만 대상으로 한다.

## 결정한 것 (내 결정 — 사용자 확인 전)

- 명령 이름 `diskman mem`. 바이너리 이름 `diskman`은 유지한다(디스크 외 기능이 붙은 불일치는 알고 가는 것).
- 종료 대기 5초, TERM → KILL 자동 승격.
- 크기는 `phys_footprint`. 앱 묶음은 `.app` 번들 우선.
- 메모리 TUI 없음. macOS 우선.

## 빌더에게 맡기는 것

- `purego`로 정해졌다(「크기」). 새 의존성이므로 `go.mod`에 추가할 때 버전을 확인한다(스파이크는 v0.8.4). 대상은 실행 중인
  맥의 아키텍처(arm64 확인됨, amd64는 빌드만 통과하면 된다). `vm_statistics64` 구조체의 필드 배치는 스파이크 코드와 `<mach/vm_statistics.h>`를 대조해 확정한다.
- human 렌더러의 열 구성·정렬·색.
- 조상 판정 방법(`ppid` 체인).
