# go-diskman

디스크 사용량이 몰려 있는 곳을 크기순 트리로 보여주는 CLI. `du`를 여러 번 실행하며 손으로
큰 디렉토리를 찾아 내려가는 작업을 한 번의 실행으로 대체한다.

## 핵심 기능

- 지정한 경로(들)를 스캔해 부모 대비 일정 비율 이상을 차지하는 하위 디렉토리만 재귀적으로
  펼쳐 보여준다 — 전체 파일 목록이 아니라 "용량이 어디 있는지"에 집중한다.
- `df`와 동일한 방식으로 볼륨 전체 용량(총/사용/가용)을 함께 보여준다.
- sparse file(Docker Desktop VM 이미지 등)도 실제 디스크 사용량 기준으로 정확히 계산한다.
- `--format json`으로 다른 프로그램이 소비할 수 있는 출력도 지원한다.
- `diskman clean`: 지워도 되는 캐시·앱 데이터를 "지워도 되는 것 / 확인이 필요한 것"으로 나눠 보여 주고,
  체크리스트에서 고른 것만 지운다.

## 기술 스택

Go, `spf13/cobra`, `golang.org/x/sys/unix`, `gopkg.in/yaml.v3`, `charmbracelet/bubbletea`

## 빠른 시작

```bash
./build.sh                          # dist/ 빌드 + ~/.local/bin/diskman 설치
diskman                              # 현재 디렉토리 분석
diskman ~/Library ~/workspace        # 여러 경로 동시 분석
diskman --depth 2 --top 5 ~/Library  # 얕게, 레벨당 5개만
diskman --format json .              # JSON 출력
```

`~/.local/bin`이 `PATH`에 없으면 셸 설정(`~/.zshrc` 등)에 추가한다.

## 옵션

| 플래그 | 기본값 | 설명 |
|---|---|---|
| `-d, --depth` | 4 | 최대 탐색 깊이 |
| `-t, --threshold` | 0.05 | 부모 대비 이 비율(0~1) 이상인 항목만 펼침 |
| `-n, --top` | 10 | 레벨당 최대 표시 개수 (0 = 무제한) |
| `-c, --concurrency` | 0 (자동) | 병렬 스캔 워커 수 |
| `-f, --format` | human | 출력 형식: `human` \| `json` |
| `--no-volume` | false | 볼륨(df) 요약 생략 |

## 디스크 청소 (`diskman clean`)

```bash
diskman clean                  # 후보 → 체크리스트(↑↓ 이동 · space 선택 · a 그룹 전체 · enter 삭제 · q 취소)
diskman clean --dry-run        # 목록만, 삭제 없음
diskman clean --discover       # 규칙에 없는 100MB 이상 캐시 디렉토리 (읽기 전용)
diskman clean --rules          # 적용 중인 규칙과 출처(builtin/user)
diskman clean --yes --only go-build-cache,npm-cache   # 비대화형 삭제
```

| 플래그 | 설명 |
|---|---|
| `--dry-run` | 목록만 출력 |
| `-f, --format` | 목록 형식 `human` \| `json` (삭제하지 않음) |
| `--only <ids>` | 대상 규칙 ID |
| `--yes` | 확인 없이 삭제. `--only` 필수 |
| `--rules` | 병합된 규칙 목록 |
| `--discover` | 규칙에 없는 큰 캐시 후보 |

- 삭제는 휴지통이 아니라 **영구 삭제**다. 지우기 전에 한 번 더 확인한다.
- 실행 중인 프로세스가 파일을 열고 있는 항목은 선택할 수 없다.
- 규칙 추가: 이 맥에서만 쓸 규칙은 `~/.config/diskman/rules.yaml`, 검증된 규칙은
  `internal/cleanup/rules/default.yaml`(빌드 시 포함). 형식은 [docs/design-clean.md](docs/design-clean.md).
- 삭제 기록: `~/.local/state/diskman/clean-history.jsonl`.

## 문서

- [docs/design.md](docs/design.md) — 트리 확장 알고리즘, sparse file 처리, 아키텍처
- [docs/design-clean.md](docs/design-clean.md) — `clean`의 규칙 형식, 안전장치, 기본 규칙 목록
