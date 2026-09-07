# AGENTS.md

diskman은 지정한 경로들의 디스크 사용량을 크기순 트리로 보여주는 Go CLI다. 단일 바이너리,
설치 불필요.

## 시작 전에 읽을 것

- `README.md` — 사용법, 빠른 시작
- `docs/design.md` — 스캔·트리 확장 알고리즘, 설계 원칙 (구조 변경 작업 전 필수)

## 저장소 성격

- 단일 Go 모듈, `cmd/` + `internal/<도메인>/` 구조. 멀티 모듈 모노레포 아님.
- 모듈 경로: `github.com/syakuis/go-diskman`
- CLI 프레임워크: `spf13/cobra`.
- macOS/Linux 로컬 실행 전용. 서버 배포 없음.

## 패키지 구조

```
cmd/main.go          진입점
internal/diskusage/   디렉토리 크기 계산, 볼륨(df) 조회, 임계치 기반 트리 확장 (도메인)
internal/output/      human(트리)/json 렌더러
internal/cli/         Cobra 커맨드 트리
```

의존 방향: `cli → diskusage, output` / `output → diskusage`. 역방향 의존 금지.

## 지켜야 할 규칙

- **파일 크기는 반드시 실제 디스크 사용량(`syscall.Stat_t.Blocks * 512`)으로 계산한다.**
  `info.Size()`(논리 크기)를 쓰지 않는다 — Docker Desktop의 VM 디스크 이미지 같은 sparse
  file은 논리 크기가 실제 사용량의 10배 이상 부풀려질 수 있다. 근거는
  `docs/design.md`의 "sparse file과 디스크 사용량" 절 참고.
- **트리 확장 로직은 각 파일을 정확히 1번만 방문해야 한다.** depth를 확장할 때마다 하위
  트리를 처음부터 다시 스캔하는 방식으로 되돌리지 않는다 — 최초 구현이 이래서 `/` 같은
  큰 트리에서 치명적으로 느렸다. 근거는 `docs/design.md`의 "핵심 알고리즘" 절 참고.
- **마운트 경계 감지를 `st_dev` 비교만으로 충분하다고 단순화하지 않는다.** macOS APFS는
  System 볼륨과 Data 볼륨이 firmlink로 연결되어 있고 **같은 device ID를 반환**한다 —
  `device()` 비교만 쓰면 `/System`을 스캔할 때 `/System/Volumes/Data`(수백 GB) 전체로
  흘러들어간다. `mounts_darwin.go`의 실제 마운트 테이블 조회(`unix.Getfsstat`)가 반드시
  함께 있어야 한다. 근거는 `docs/design.md`의 "마운트 경계" 절 참고.
- **`internal/diskusage`의 실제 파일시스템 스캔 로직은 `t.TempDir()`로 테스트한다.** 테스트에서
  파일 크기의 정확한 바이트 수를 기대값으로 쓰지 않는다 — 실제 디스크 사용량은 파일시스템
  블록 크기(예: 4096B)로 반올림되므로, `diskUsage()`로 실측한 값을 기대값으로 삼는다.

## 실행·검증

```bash
go build ./...
go vet ./...
go test ./...
./build.sh   # dist/ 빌드 + ~/.local/bin 설치
```

## 팀 공유 지침

다른 AI 도구(Cursor, Copilot 등)도 이 파일을 읽는다. Claude Code 전용 설정은 `CLAUDE.md`
(`@AGENTS.md` 임포트)에 둔다.
