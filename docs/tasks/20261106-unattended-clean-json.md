# clean: 비대화형 삭제 결과를 JSON으로 (`clean --yes --only --format json`)

설계는 [design-agent.md](../design-agent.md) 「하이브 데몬 호출」과 [design-clean.md](../design-clean.md) 「사용 흐름」이 소유한다.
이 문서는 순서와 완료 기준만 담는다.

## 배경

하이브 용량 설정에서 사람이 승인한 규칙 id로 하이브 데몬이 `diskman clean --yes --only <id…>`를 쳐서 비운다(사람 결정
2026-11-06). 데몬은 규칙별로 비운 양과 실패를 읽어 알림을 만들어야 하는데, 지금은 `--yes`와 `--format`을 함께 쓰면
거부되고, 삭제 결과는 사람용 글로만 나온다.

원문 할일: `#5f633ba4`. 하이브 쪽은 hive `#da56b70f`(화면·데몬 호출·알림)이다.

## 정한 것 (계획자)

1. **`--yes --only <id…> --format json`을 허용한다.** `--format human`(기본)은 지금 그대로다. `--dry-run`과 `--yes`를 함께 쓰면 지금처럼 거부한다.
2. **출력 모양은 에이전트 봉투와 같다** — 성공은 `{"ok":true,"data":<Run>}`, 실패는 `{"ok":false,"error":{code,message,human_command?}}`.
   `data`는 `clean-history.jsonl`의 한 줄과 같은 `cleanup.Run`(`time`·`results[{id,paths,freed,outcome,reason}]`·`total`)이다.
   이유: 데몬도 `diskman-mcp`도 이미 봉투를 푸는 코드를 갖고 있어, 모양이 하나여야 소비하는 쪽이 갈리지 않는다.
3. **봉투는 표준 출력에만 쓴다.** 「삭제 중」 줄을 표준 출력에 섞지 않는다(진행 바는 지금처럼 stderr, TTY가 아니면 그리지 않는다).
4. **삭제 전에 거부되는 경우도 봉투로 낸다** — TTY 가드(`refused`, 4)·규칙/제외 설정 읽기 오류(`failed`, 1)·없는 규칙 id(`usage`, 2).
5. **종료 코드**: 결과 중 하나라도 `outcome: error`면 `partial`(3), 아니면 0(`skipped`는 실패가 아니다). 사람용 `--format human`의
   `--yes`도 같은 기준으로 맞춘다 — 종료 코드는 형식과 상관없이 같다([design-agent.md](../design-agent.md) 「종료 코드」).
   기록을 못 남기면 지금처럼 `failed`(1).
6. **바꾸지 않는 것**: 에이전트 모드 판정(`detect_env`), `gateDelete`, `delete_requires_tty`의 뜻과 기본값. `--agent`에서는 이 조합도
   지금처럼 `refused`(4)다.

## 하지 않는 것

- 하이브 표준 `config` 명령은 이 저장소에 만들지 않는다 — 하이브 설계 원칙(원본은 하이브를 모른다, 공식 프로그램은 래퍼가 표준을 구현한다,
  사람 결정 2026-11-05)에 따라 `go-mcp-server` `services/diskman-mcp`가 맡는다. 그쪽 할일은 go-mcp-server 계획자에게 넘겼다.
- `delete_requires_tty`를 데몬용으로 우회하는 플래그·환경 변수·pty 사용 안내를 만들지 않는다(「하이브 데몬 호출」).
- SKILL.md는 고치지 않는다 — `--yes`는 사람·데몬 경로라 AI 사용법이 아니다.

## 작업

| # | 파일 | 무엇을 |
|---|---|---|
| 1 | `internal/cli/clean.go` | `--yes`+`--format json` 허용, 삭제 결과·삭제 전 거부를 봉투로, 종료 코드 3 |
| 2 | `internal/output/clean.go` | 필요하면 결과 JSON 쓰기(사람용 `WriteCleanResults`는 그대로) |
| 3 | `internal/cli/clean_test.go` | 아래 완료 기준 |
| 4 | `README.md` | `clean` 플래그 표의 `--format` 설명(「삭제하지 않음」 문구 고침)과 예시 한 줄 |
| 5 | `CHANGELOG.md`, `changelog/20261106.md` | 변경 로그 |

## 완료 기준

- `cleanup.Env`를 `t.TempDir()` 아래로 바꾼 상태에서, `delete_requires_tty: false` 설정 + 비TTY로 `clean --yes --only <id> --format json`이
  대상을 지우고 표준 출력에 봉투 하나만 내며, `data.results`의 `freed`·`outcome`이 실제와 맞는다.
- 기본 설정(`delete_requires_tty: true`)·비TTY에서는 지우지 않고 `refused` 봉투 + 종료 코드 4.
- `--agent`와 함께 쓰면 지우지 않고 `refused`(4) — 기존 테스트가 그대로 통과한다.
- 없는 id면 `usage`(2) 봉투, 아무것도 지우지 않는다.
- `go build ./...`·`go vet ./...`·`go test ./...` 통과.

## 진행 상태

- [x] 1~5 — 할일(이 문서를 가리키는 go-diskman 할일)
