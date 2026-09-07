# go-diskman

디스크 사용량이 몰려 있는 곳을 크기순 트리로 보여주는 CLI. `du`를 여러 번 실행하며 손으로
큰 디렉토리를 찾아 내려가는 작업을 한 번의 실행으로 대체한다.

## 핵심 기능

- 지정한 경로(들)를 스캔해 부모 대비 일정 비율 이상을 차지하는 하위 디렉토리만 재귀적으로
  펼쳐 보여준다 — 전체 파일 목록이 아니라 "용량이 어디 있는지"에 집중한다.
- `df`와 동일한 방식으로 볼륨 전체 용량(총/사용/가용)을 함께 보여준다.
- sparse file(Docker Desktop VM 이미지 등)도 실제 디스크 사용량 기준으로 정확히 계산한다.
- `--format json`으로 다른 프로그램이 소비할 수 있는 출력도 지원한다.

## 기술 스택

Go, `spf13/cobra`, `golang.org/x/sys/unix`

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

## 문서

- [docs/design.md](docs/design.md) — 트리 확장 알고리즘, sparse file 처리, 아키텍처
