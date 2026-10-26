# Changelog

## 2026-10-26

- clean: 로그·임시 파일 찾기(`action: files` 규칙, 확장된 `--discover`)와 `clean.exclude` 제외 설정(폴더·파일 glob) 추가.
- `diskman mem` 추가: 앱 단위 메모리 점유 조회(`phys_footprint`)와 프로세스 종료(`mem kill`), 종료 기록.
- `mem`에 작업 디렉토리·CPU 활동량(`--sample`) 추가, AI용 Skill(`skills/diskman/SKILL.md`) 추가.
- AI 에이전트 모드 `--agent` 추가: JSON 봉투·종료 코드 고정, 에이전트 모드에서 `clean` 삭제 거부, TTY 없는 삭제 거부 설정.

## 2026-10-23

- `diskman clean` 추가: 규칙 목록으로 지워도 되는 캐시·앱 데이터를 "지워도 되는 것 / 확인이 필요한 것"으로
  나눠 보여 주고, 터미널 체크리스트에서 고른 것만 영구 삭제. 기본 규칙 24개, 사용자 규칙 파일, 삭제 기록.

## 2026-10-22

- 스캔 중 사라진 항목 때문에 디렉토리 전체가 0B로 표시되던 버그 수정 (`/private` 44GB가 0B로
  나오던 문제).

## 2026-09-07

- 디스크 사용량 크기순 트리 분석 CLI 최초 구현.
- 트리 확장 알고리즘을 depth마다 재순회하던 방식에서 단일 순회 방식으로 재작성 (`/` 스캔 시
  2분+ → 수십 초로 단축).
- macOS APFS firmlink(System/Data 볼륨 공유 device ID) 때문에 발생하던 마운트 경계 오탐 수정.
