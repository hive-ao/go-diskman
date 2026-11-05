# clean: Docker 빌드 캐시 전체·설정에 등록한 경로의 파일 정리

설계는 [design-clean.md](../design-clean.md)가 소유한다(「안전장치」·「크기 계산과 기록」·「설정 경로의 파일」 절을 이 작업에서 고치거나 추가한다).
이 문서는 순서만 담는다.

## 배경

2026-11-04 디스크 여유가 59GB(85% 사용)로 줄어 원인을 조사했다. 사용자가 아래 세 가지를 요청했다.

1. 쓰지 않는 Docker 이미지를 찾아서, 사용자가 고르면 지운다. 기본으로 선택하지 않는다. Docker가 없는 PC도 고려한다.
2. 컨테이너에 영향이 없는 Docker 파일(빌드 캐시)도 지울 수 있게 한다.
3. `/Users/Shared/OfficeKeeper/log`(보안 에이전트 로그, 이 맥 11.5GB·70개)처럼 사람마다 다른 경로를 설정에 등록하면,
   그 아래 파일 중 기준 기간보다 오래된 것만 지운다. 기간은 설정으로 정하고 기본은 3일이다.

조사 결과:

- 1은 이미 있다. `docker-unused-images`(review, 기본 선택 안 함, `docker image prune -a -f`)이고, 이 맥에서 12.05GB로 나온다.
  Docker가 없으면 `requires: docker`(`exec.LookPath`)로 규칙이 빠지고, 데몬이 꺼져 있으면 「확인 불가」로 나와 고를 수 없다.
  따라서 1은 새로 만들지 않고 이 동작을 지키는 테스트만 확인한다.
- 2는 `docker-build-cache`(safe, `docker builder prune -f`)가 있지만, 이 명령은 어떤 이미지도 참조하지 않는 캐시만 지운다.
  이 맥의 빌드 캐시 5.47GB 중 회수 가능한 양은 0B로 나와 목록에 보이지 않는다.
- 3은 지금 구조로는 안 된다. `checkPath`의 허용 루트가 `$HOME`·`/private/tmp`뿐이고, `files` 규칙은 내 소유 파일만 고른다.
  OfficeKeeper 로그는 `root:wheel` 소유이지만 권한이 `rw-rw-rw-`이고 폴더도 `rwxrwxrwx`라서 일반 사용자 권한으로 지울 수 있다.

## 결정 (사용자, 2026-11-04)

- 빌드 캐시: 지금의 safe 항목은 그대로 두고, `docker builder prune -a -f` 항목을 **review**(기본 선택 안 함)로 따로 추가한다.
- 설정에 등록한 경로의 항목은 **safe**(기본 선택)다. 사용자가 직접 등록한 경로이기 때문이다.

## 설계안

### 빌드 캐시 전체 (`docker-build-cache-all`)

- 기본 규칙에 review로 추가한다: `provider: docker-build-cache-all`, `requires: docker`.
- provider는 `dockerProvider`를 재사용한다. 실행은 `docker builder prune -a -f`이다.
- 크기는 `docker system df`의 `Build Cache` 행 **Size**(전체)를 쓰고 `estimate: max`로 표시한다. `-a`를 붙여도
  실행 중인 빌드가 쓰는 캐시는 남기 때문에, 실제로 회수되는 양은 이보다 적을 수 있다.
  지금은 `Reclaimable` 열만 읽으므로, 읽을 열을 고를 수 있게 필드를 하나 추가한다.
- 기존 safe `docker-build-cache`와 이 항목을 함께 고르면 둘 다 실행된다(두 번째 명령은 회수량이 0). 따로 막지 않는다.

### 설정에 등록한 경로의 파일 (`clean.files`)

`config.yaml`의 `clean` 절에 추가한다. 이 파일은 사용자 소유이고, AI는 읽기만 한다.

```yaml
clean:
  files:
    - path: /Users/Shared/OfficeKeeper/log   # 필수. 절대 경로 또는 ~
      older_than: 3d                         # 선택. 기본 3d. 파일 자신의 mtime 기준
      name_glob: ["*"]                       # 선택. 기본 ["*"](모든 파일)
```

- 경로마다 항목 하나를 만든다. id는 `config-files`, group은 safe, 이름은 「설정 등록 파일 (경로)」이다.
  `--only config-files`로 고를 수 있다.
- 수집은 기존 `collectFiles`(`action: files`)를 재사용한다. 일반 파일만 대상으로 하고, 폴더는 남긴다. 링크는 따라가지 않고,
  마운트 경계를 넘지 않으며, `clean.exclude`를 지킨다.
- **허용 루트 확장은 이 항목에만 적용한다.** stale과 같은 방식으로, 이 항목의 파일은 「등록 경로(실제 경로) 아래」일 때만 허용한다.
  다른 규칙의 허용 범위는 넓어지지 않는다.
- **소유자 조건**: 이 항목은 「내 소유」 대신 「지금 사용자가 지울 수 있음」(부모 폴더에 쓰기·실행 권한)을 본다.
  등록한 사람이 그 경로를 지우기로 정했기 때문이다. sticky bit가 있는 폴더(`/private/tmp` 등)는 내 소유 파일만 허용한다.
- **등록 불가 경로**(설정 오류로 본다): 상대 경로, `/`, `/System`·`/usr`·`/bin`·`/sbin` 및 그 아래 전부,
  `/Library`·`/Applications`·`/private`·`/private/var`·`/private/etc`·`/Volumes`·`/Users`·`/Users/Shared` 자체,
  `$HOME` 자체와 `forbiddenRel`, 마운트 지점 자체. 「~ 아래만」으로 제한하지 않는다. OfficeKeeper가 `/Users/Shared`에 있기 때문이다.
- 설정 오류(모르는 키, 잘못된 기간, 등록 불가 경로)가 있으면 기존 `clean` 절과 같이 다룬다. 경고를 내고, 그 실행에서는 삭제하지 않는다.
- 삭제 직전에 `checkPath`(등록 경로 기준)와 `fileStillEligible`(소유 조건만 위처럼 바꿈)를 다시 통과해야 한다.
- 사용 중 판정(lsof)은 다른 항목과 똑같이 적용한다. 오늘 쓰는 로그는 3일 조건으로 이미 빠진다.
- 에이전트 모드는 바뀌지 않는다. 목록에는 나오지만 삭제는 사람이 터미널에서 한다.

## 순서

- [ ] Docker provider에 크기 열 선택(`Reclaimable`·`Size`)을 추가하고, `docker-build-cache-all`(review, estimate max)을 기본 규칙에 넣는다.
- [ ] Docker가 없을 때(`requires`)와 데몬이 꺼졌을 때(확인 불가) 동작하는 테스트가 있는지 확인하고, 없으면 추가한다.
- [ ] `config.Clean`에 `files` 목록을 추가한다(엄격 파싱, `older_than` 기본 3d, `name_glob` 기본 `*`, 등록 불가 경로 검증).
- [ ] `cleanup`: 설정 항목 수집, 항목별 허용 루트, 「지울 수 있음」 소유 조건, 삭제 직전 재확인.
- [ ] `cli`: 설정을 `cleanup.Env`로 넘기고, 설정 오류면 삭제를 막는다.
- [ ] 테스트(시나리오는 구현 전에 사용자 승인), README·SKILL·design-clean·CHANGELOG.

## 하지 않는 것

- 멈춘 컨테이너(이 맥 4.9GB)와 볼륨(10.3GB 회수 가능)은 넣지 않는다. 컨테이너와 데이터에 영향이 있다(AGENTS.md: Docker 볼륨 금지).
- OfficeKeeper를 기본 규칙에 넣지 않는다. 사내 보안 에이전트라 사람마다 다르고, 지워도 되는지는 그 PC 주인이 정한다.
- AI가 `config.yaml`을 고치지 않는다. 등록은 사용자가 한다.

## 남은 일

- [ ] OfficeKeeper가 로그 삭제를 문제 삼지 않는지 사내 IT에 확인한다(사용자 몫). diskman 동작과는 무관하다.
