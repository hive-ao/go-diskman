# clean: 규칙에 없는 로그·임시 파일을 기본 화면에 표시

설계는 [design-clean.md](../design-clean.md) 「로그·임시 파일」이 소유한다. 이 문서는 순서만 담는다.

## 배경

`diskman clean`을 돌려도 로그·임시 파일이 안 보인다는 사용자 지적(2026-11-03). 조사 결과 규칙(`user-logs-old`·`tmp-old`·
`gradle-daemon-logs`)은 동작하지만 이 맥에서 7일 넘은 대상이 없거나 다른 항목(`jetbrains-old-versions`)에 묶여 나왔고,
실제 큰 로그·임시 폴더(`~/.hive/launchd.err.log` 184MB, `~/.gradle/.tmp` 148MB, DriveFS `Logs` 136MB)는 규칙이 없어
`--discover`를 따로 돌려야만 보였다.

## 순서

- [x] `cleanup.DiscoverLogsTemp` — discover에서 캐시 종류를 뺀 로그·임시·tmp/log 폴더만(캐시 측정 비용 없이).
- [x] `clean` 기본 목록(human·json·`--agent`)에 「규칙에 없는 로그·임시 파일」 참고 절 추가. 선택·삭제 대상 아님.
  대화형은 체크리스트 아래 한 줄 요약, 종료 뒤 목록 출력. `--yes`·`--only`·`--discover`에서는 찾지 않는다.
- [x] 기본 규칙 `gradle-worker-classpath`(safe, `~/.gradle/.tmp`의 `gradle-worker-classpath*txt` 7일 이상, 이 맥 142MB),
  `google-drive-logs-old`(safe, DriveFS `Logs`의 번호 붙은 로테이션 로그 7일 이상, 이 맥 약 120MB).
- [x] 테스트, README·SKILL·design-clean·CHANGELOG.

## 하지 않는 것

- `~/.hive/launchd.err.log`는 규칙에 넣지 않는다. 계속 쓰이는 파일이라 지워도 공간이 회수되지 않는다. hive 쪽 로그 로테이션의 몫이다.

## 남은 일

- [ ] 실제 터미널에서 `diskman clean` 체크리스트의 요약 줄과 종료 뒤 목록 표시 확인(AI 세션은 TTY가 없어 human 화면을 못 봤다. 테스트로만 확인).
