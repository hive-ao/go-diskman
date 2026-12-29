# 작업 목록

## 디스크 청소

- [ ] diskman clean 구현 ([20261023-clean.md](20261023-clean.md)) — 완료 21 · 남음 9, 「남은 일」 참고

- [x] clean: 로그·임시 파일 찾기 ([20261026-clean-logs-temp.md](20261026-clean-logs-temp.md)) — 설계: [design-clean.md](../design-clean.md) 「로그·임시 파일」
- [x] clean: 규칙에 없는 로그·임시 파일을 기본 목록에 표시, Gradle 워커·Google Drive 로그 규칙 ([20261103-clean-unruled.md](20261103-clean-unruled.md))
- [ ] clean: Docker 빌드 캐시 전체(review), 설정에 등록한 경로의 파일 정리(`clean.files`) ([20261104-clean-docker-config-files.md](20261104-clean-docker-config-files.md))
- [x] clean: 비대화형 삭제 결과를 JSON 봉투로(`--yes --only --format json`, 하이브 데몬 호출) ([20261106-unattended-clean-json.md](20261106-unattended-clean-json.md)) — 설계: [design-agent.md](../design-agent.md) 「하이브 데몬 호출」
- [x] clean: 목록 단계 외부 명령 시간 제한(`docker system df` 무응답) ([20261106-clean-command-timeout.md](20261106-clean-command-timeout.md)) — 설계: [design-clean.md](../design-clean.md) 「제공자」
- [ ] clean: 목록 단계 디렉토리 열기 시간 제한(macOS 보호 폴더 `open()` 멈춤, `clean_list` 15분 초과) ([20261107-clean-open-timeout.md](20261107-clean-open-timeout.md)) — 설계: [design-clean.md](../design-clean.md) 「크기 계산」

## AI 에이전트·메모리

- [x] AI 에이전트 모드(`--agent`) + 메모리(`mem`) + Skill ([20261026-agent-mem.md](20261026-agent-mem.md)) — 설계: [design-agent.md](../design-agent.md), [design-mem.md](../design-mem.md)

## 화면

- [ ] 처리 중 진행 표시 — 스캔 스피너·clean 삭제 바 ([20261103-progress.md](20261103-progress.md)) — 터미널 확인 남음
- [x] `-i` 스캔 저장본 — r·R·--rescan (`#820d6647`, [20261204-browse-snapshot.md](20261204-browse-snapshot.md)) — 설계: [design.md](../design.md) 「스캔 저장본」

## 허용 목록·MCP

- [x] `--agent` `mem kill` 허용 목록 (사람 결정 2026-11-04·05) — 설계: [design-agent.md](../design-agent.md) 「`mem kill` 허용 목록」, MCP: `hive-ao/go-mcp-server` `services/diskman-mcp`

## WSL(Linux)

- [x] WSL2 안에서 디스크·정리·메모리 쓰기 — Linux 규칙·vhdx 안내·/proc 메모리 ([20261108-wsl.md](20261108-wsl.md)) — 설계: [design-wsl.md](../design-wsl.md)

## Windows

- [ ] Windows 네이티브 `diskman clean` — 안전장치·사용 중 판정·규칙 파일 ([20261229-windows-clean.md](20261229-windows-clean.md)) — 구현·검증 끝, 사람이 일반 터미널 삭제 1회·맥 `go test` 확인 남음 — 설계: [design-windows.md](../design-windows.md)

## 스캔 정확도

- [x] 하드링크 공유 몫·권한 거부 수·마운트 루트 숨은 공간 ([20261202-scan-accuracy.md](20261202-scan-accuracy.md)) — 설계: [design.md](../design.md) 「하드링크」·「권한 거부와 숨은 공간」
- [x] 조사: APFS 복제(clone) 파일 과대 계상 줄이기 ([20261202-apfs-clone.md](20261202-apfs-clone.md))
- [x] 📊 볼륨 줄에 APFS 볼륨 자체 사용량, 볼륨별 중복 제거 ([20261202-volume-own-used.md](20261202-volume-own-used.md))
