# Changelog

## 2026-09-07

- 디스크 사용량 크기순 트리 분석 CLI 최초 구현.
- 트리 확장 알고리즘을 depth마다 재순회하던 방식에서 단일 순회 방식으로 재작성 (`/` 스캔 시
  2분+ → 수십 초로 단축).
- macOS APFS firmlink(System/Data 볼륨 공유 device ID) 때문에 발생하던 마운트 경계 오탐 수정.
