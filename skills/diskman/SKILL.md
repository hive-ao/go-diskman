---
name: diskman
description: Use when the user asks why the disk or memory is full, what takes space or RAM, which cache can be cleaned, which app or Claude session holds memory, or wants processes terminated on this Mac or inside WSL2. Reads disk usage and memory (read-only) and terminates processes; it never deletes files — deletion is always handed to the user as a command to run in a regular terminal.
---

# diskman

디스크 사용량 트리, 지워도 되는 캐시 후보(`clean`), 메모리 점유와 프로세스 종료(`mem`)를 AI가 호출하는 CLI.
macOS와 WSL2(Linux). WSL에서는 VM 안 디스크·프로세스만 보이고, WSL2면 결과 warnings에 vhdx 공간 회수 안내가 붙는다(Windows 쪽 공간은 사용자가 Windows에서 줄인다). 세부 플래그는 `diskman <명령> --help`가 정본이다 — 여기에 옮겨 적지 않는다.

## 사전 확인

- `which diskman` — 없으면 저장소에서 `./build.sh`(`~/.local/bin`에 설치)를 사용자에게 안내한다.
- **항상 `--agent`를 붙인다.** 출력이 JSON 봉투 하나로 고정되고, 프롬프트·TUI가 없고, 종료 코드가 예측 가능하다.
  (`CLAUDECODE` 환경 변수 때문에 붙이지 않아도 에이전트 모드가 되지만 명시한다.)

## 명령

| 하고 싶은 것 | 호출 |
|---|---|
| 큰 디렉토리 찾기 | `diskman --agent [경로…]` |
| 지워도 되는 캐시 후보 | `diskman --agent clean` (`--rules`: 규칙 목록, `--discover`: 규칙에 없는 큰 캐시) |
| 메모리 현황·앱별 점유 | `diskman --agent mem --top 20 --pids` (`--sample 5`: 5초간 CPU로 유휴 추정) |
| 종료 대상 미리 보기 | `diskman --agent mem kill <pid…> --dry-run` 또는 `--app "<앱 이름>" --dry-run` |
| 프로세스 종료 | `diskman --agent mem kill <pid…>` 또는 `--app "<앱 이름>"` |

## 응답과 종료 코드

```json
{ "ok": true,  "data": { } }
{ "ok": false, "error": { "code": "refused", "message": "…", "human_command": "diskman clean --yes --only a,b" }, "data": { } }
```

| 코드 | `error.code` | 의미 |
|---|---|---|
| 0 | — | 성공 |
| 1 | `failed` | 실행 실패(예: 앱 이름 불일치, 전부 종료 실패) |
| 2 | `usage` | 인자 오류(PID 1 이하 등) |
| 3 | `partial` | 일부만 성공 — `data.results`에 대상별 결과 |
| 4 | `refused`·`not_allowed` | 에이전트 모드에서 거부(`not_allowed`는 허용 목록에 없음) — `human_command`를 사용자에게 전한다 |

## 항상 거부되는 것

- **삭제.** `clean --yes`는 어떤 조합으로도 거부(4)된다. `--agent`를 빼거나 환경 변수를 비워 우회하지 않는다 —
  삭제는 stdin이 터미널일 때만 되므로 Claude Code의 `!`로도 안 된다. **사용자가 Claude Code 밖의 일반 터미널에서** 실행한다.
- `mem kill`: root(sudo) 실행, PID 0·음수·1, diskman 자신.
- `mem kill`(`--dry-run` 제외)은 사람이 `~/.config/hive-cli/allow.yaml`의 `diskman:` 목록에 `mem kill`을 넣었을 때만 실행된다. 없으면 `not_allowed`(4)로 끝난다 — `human_command`를 사용자에게 주고, 허용 목록 파일은 고치지 않는다.
- `~/.config/diskman/config.yaml`(`agent` 절, `clean.exclude`)은 사용자 소유다. 읽어도 고치지 않는다. 제외하고 싶은 것이 있으면 사용자에게 `clean.exclude`에 적을 glob을 알려 준다.

## 삭제가 필요할 때

1. `diskman --agent clean`으로 후보를 조회한다. `data.items[]`에 `size`·`reason`·`regen`·`status`가 있다.
2. 용량 큰 순으로 무엇이 왜 지워도 되는지(`reason`) 보여 준다. `needs_manual_review: true`는 사람이 판단할 항목이다.
3. `data.human_command`(safe 항목 전체)를 그대로 사용자에게 주고 **새 터미널에서 실행하라고** 한다. 일부만 원하면 `--only <ID,…>`로 줄인 명령을 만들어 준다.
4. 스스로 실행하지 않는다. 지우기는 영구 삭제다.
   `kind: "manual"` 항목(Linux sudo 영역: journald·apt 캐시 등)은 diskman이 지우지 않는다. `command`를 사용자에게 그대로 건네 직접 치게 하고 `human_command`와 섞지 않는다. `size_min`은 크기가 최소치, `size_unknown`은 읽지 못했다는 뜻이다.
5. `clean` 목록의 `data.unruled`와 `--discover`의 `log`·`temp`·`dir` 후보는 **지울 후보가 아니라 단서**다. 무엇인지 모르는 파일이므로 지우라고 권하지 말고, 사용자에게 크기·위치·`mtime`을 보여 주고 판단을 맡긴다.

## 메모리를 정리할 때

1. `mem --pids --sample 5`로 조회한다. `cwd`로 어느 프로젝트의 세션인지, `cpu_delta_seconds`가 0에 가까우면 유휴(메모리를
   잡고만 있는 것)로 본다. 점유가 "쓰는 중"인지는 OS가 알려 주지 않는다 — CPU 활동은 추정일 뿐이다.
2. 종료 후보와 이유를 사용자에게 설명하고 **동의를 받은 뒤** `--dry-run`으로 대상을 확인하고 종료한다. 종료는 저장 안 된 작업을 잃게 한다.
3. 결과의 `ancestor_of_caller: true`는 이 호출을 한 세션 자신(상위 프로세스)이라는 뜻이다. 종료하면 지금 대화가 끊긴다 — 대상에 있으면
   먼저 사용자에게 알린다. `permission_denied`(다른 사용자·root)는 정상 결과다.
4. 모든 종료는 `~/.local/state/diskman/mem-history.jsonl`에 남는다(`agent: true`).

## 흔한 실수

- 점유는 RSS가 아니라 `footprint`(공유 메모리 중복 없음)다. `ps`의 값과 달라도 이상이 아니다.
- 앱 이름은 `.app` 번들 이름(`Google Chrome`) 또는 `argv[0]`(`claude`)이다. `--app`은 완전 일치(대소문자 무시)다.
- 경고는 `warnings[]`에 온다(stderr 아님).
