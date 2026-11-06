# clean: 외부 명령 시간 제한 (`docker system df` 무응답에 매달리지 않기)

설계는 [design-clean.md](../design-clean.md) 「규칙 형식 › 제공자」·「설정」이 소유한다. 이 문서는 순서와 완료 기준만 담는다.

## 배경

할일 `#9c0a632a`(논의 세션 관측, 사람 승인 2026-11-06). Docker Desktop이 꺼지고 소켓만 남은 맥에서 `docker system df`가
돌아오지 않아 `diskman clean`(`--agent`·`--format json`)과 MCP `clean_list`가 끝나지 않는다. 하이브 용량 화면(hive `#da56b70f`)이
「훑는 중」에서 멈춰 사람이 규칙을 승인할 수 없다. `perl alarm`(SIGALRM)으로도 docker CLI가 죽지 않았다.

## 지금 (코드)

- `internal/cleanup/provider_docker.go` `Collect`: `exec.Command("docker","system","df",…).Output()` — 시간 제한 없음. docker 규칙이
  둘(`docker-build-cache`·`docker-unused-images`)이라 한 번 실행에 두 번 매달린다.
- `internal/cleanup/inuse.go` `OpenFiles`: `lsof` — 시간 제한 없음(목록 단계에서 돈다).
- 삭제 단계: `dockerProvider.Delete`(`docker … prune`), `delete.go`의 `action: command`(`go clean -cache` 등).

## 정한 것 (계획자)

1. **목록 단계의 외부 명령에 시간 제한**을 둔다 — `docker system df`, `lsof`. 기본 10초, `config.yaml`의 `clean.command_timeout`(기간,
   `10s`·`1m` 형식)으로 바꾼다. 넘기면 자식 프로세스를 죽이고(`exec.CommandContext` — SIGKILL) `cmd.WaitDelay`도 둬서 자식이 잡은
   파이프 때문에 기다림이 이어지지 않게 한다.
2. **docker 규칙은 먼저 데몬을 본다** — `docker version --format {{.Server.Version}}`를 2초 제한으로 **한 실행에 한 번만**(두 docker
   규칙이 결과를 나눠 쓴다). 실패·초과면 `df`를 부르지 않고 항목을 「확인 불가」로 즉시 낸다. 소켓 연결 검사는 따로 두지 않는다 —
   `docker version` 제한이 같은 경우를 덮는다.
3. **상태는 새로 만들지 않고 기존 `unavailable`(확인 불가)을 쓴다.** 원문의 `status: "measure_timeout"` 대신 — 「크기를 알 수 없어
   선택할 수 없다」는 뜻이 같고, TUI·JSON·하이브·`diskman-mcp`가 이미 `unavailable`을 다룬다. 사유는 `note`로 가른다:
   「Docker가 응답하지 않음 — 건너뜀」 / 「`docker system df`가 10초 안에 끝나지 않음」. 다른 규칙은 그대로 낸다.
4. **`lsof` 초과는 기존 「lsof 실패」와 같게 다룬다** — `app`이 있는 항목은 사용 중, stale은 모두 사용 중(안전한 쪽).
5. **`clean.command_timeout`을 못 읽으면 기본값 10초**를 쓴다(시간 제한은 안전장치가 아니라 잠그지 않는다). 형식이 틀리면 경고
   한 줄. `clean.exclude` 읽기 오류의 삭제 차단은 그대로.
6. **삭제 단계는 바꾸지 않는다** — `prune`·`go clean`은 정상으로도 몇 분 걸려 같은 제한을 걸면 도중에 끊긴다. 데몬이 죽은 경우는 2번
   검사가 목록 단계에서 이미 「확인 불가」로 걸러 선택·`--only` 삭제 대상이 되지 않는다.

## 하지 않는 것

- 파일 크기 측정(`diskusage.Measure`)에 시간 제한을 두지 않는다 — 외부 명령이 아니고, 큰 캐시는 정상으로 몇 분 걸린다.
- `diskman-mcp` 설정 스키마에 `command_timeout` 칸을 더하지 않는다(요청 없음).

## 작업

| # | 파일 | 무엇을 |
|---|---|---|
| 1 | `internal/cleanup/` (새 파일 하나 또는 `provider_docker.go`) | 시간 제한 실행 함수, 데몬 검사 1회 공유 |
| 2 | `internal/cleanup/provider_docker.go`·`provider.go` | `Collect`가 검사 → 제한 걸린 `df`, 「확인 불가」 사유 |
| 3 | `internal/cleanup/inuse.go` | `lsof`에 시간 제한 |
| 4 | `internal/cleanup/rule.go` `Env` | 시간 제한 값 전달(0이면 기본 10초) |
| 5 | `internal/config/config.go` | `clean.command_timeout` |
| 6 | `internal/cli/clean.go` | 설정을 `Env`에 싣기 |
| 7 | 테스트 | 아래 완료 기준 |
| 8 | `README.md`(설정 예시가 있으면), `CHANGELOG.md`·`changelog/20261106.md` | |

## 완료 기준

- 멈추는 가짜 `docker`(PATH 앞에 둔 스크립트, `sleep`)로 목록이 제한 시간 + 여유 안에 돌아오고, docker 항목만 `unavailable`+사유,
  다른 규칙 항목은 그대로 나온다. 가짜 docker 프로세스가 남지 않는다.
- 데몬 검사가 한 실행에 한 번만 돈다.
- `clean.command_timeout` 값이 적용되고, 형식 오류면 기본값 + 경고.
- `go build ./...`·`go vet ./...`·`go test ./...` 통과.

## 진행 상태

- [ ] 1~8 — 할일 `#9c0a632a`
