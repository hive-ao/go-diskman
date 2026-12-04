# 설계 문서

## 배경

`du`/`df`를 여러 번 실행하며 손으로 큰 디렉토리를 찾아 내려가던 작업을 한 번의 실행으로
대체하기 위한 도구다. 목표는 "용량이 어디에 몰려 있는지"를 사람이 읽기 좋은 트리로 즉시
보여주는 것이지, `du` 전체 출력을 대체하는 범용 파일 브라우저가 아니다.

## 아키텍처

```
cmd/main.go
    └─ internal/cli   (Cobra 루트 커맨드, 플래그 파싱)
          ├─ internal/diskusage  (스캔 + 트리 확장 + 볼륨 조회)
          ├─ internal/output     (human 트리 렌더링 / JSON 인코딩)
          └─ internal/progress   (처리 중 stderr 한 줄 표시)
```

의존 방향은 `cli → diskusage, output, progress`, `output → diskusage`, `progress → output`다. `diskusage`는 어느 쪽도
참조하지 않는 순수 도메인 패키지다.

## 핵심 알고리즘 — 단일 순회 + 표시 필터

전체 파일을 나열하면 신호보다 잡음이 많다. 하지만 **크기 계산 자체를 스킵할 방법은 없다** —
어떤 자식을 "보여줄지" 판단하려면 그 크기를 먼저 알아야 하기 때문이다(threshold를 적용하려면
threshold를 적용할 값이 먼저 있어야 한다). 그래서 이 도구는 "파일 순회"와 "표시 필터"를
분리한다.

1. **순회는 정확히 1번.** `internal/diskusage/tree.go`의 `buildSubtree`는 `filepath.WalkDir`
   한 번으로 하위 전체를 훑으면서, 만난 파일마다 그 파일의 모든 조상 디렉토리(`MaxDepth`
   이내로 이미 만들어진 노드만)에 크기를 누적한다. `MaxDepth`보다 깊은 파일도 크기는
   가장 가까운 상위 노드에 정확히 반영된다 — 노드를 "만들지 않을 뿐" 크기 계산에서
   빠지지 않는다.
2. **표시는 트리 생성 후 필터.** `applyLimits`가 각 레벨을 크기 내림차순 정렬하고,
   `TopN`(기본 10)개를 넘는 항목은 `TruncatedN`/`TruncatedSize`로 접고, 자식 크기가 부모의
   `Threshold`(기본 0.05 = 5%) 미만이면 그 자식의 `Children`을 비운다(크기 자체는 유지) —
   즉 "안 보여줄" 뿐 값은 정확하다.
3. **병렬성은 최상위 레벨에서.** `BuildTree`는 스캔 대상의 직계 자식마다 고루틴을 띄워
   각각 독립적으로 `buildSubtree`를 실행한다.

### 이전 설계의 버그 — depth마다 재순회

최초 구현은 "부모 대비 threshold 이상인 자식만 재귀적으로 펼친다"는 아이디어를 문자
그대로 구현해서, depth를 확장할 때마다 그 자식의 크기를 처음부터 다시 `DirSize`로
계산했다. 결과적으로 depth가 깊어질수록 상위 노드가 포함하는 파일들이 여러 번(최대
`MaxDepth`번) 반복해서 stat 호출되었다 — `/` 같은 큰 트리에서는 이게 치명적이었다(`/System`
하나를 depth 3으로 스캔하는 데 1분 넘게 걸렸다). "각 파일은 정확히 1번만 방문한다"는
불변식을 지키는 것이 이 알고리즘의 핵심이며, 앞으로 트리 확장 로직을 바꿀 때도 이
불변식을 깨서는 안 된다.

## sparse file과 디스크 사용량

**파일 크기는 `os.FileInfo.Size()`(논리/apparent 크기)가 아니라
`syscall.Stat_t.Blocks * 512`(실제 디스크 블록 사용량)로 계산한다.**

이 도구를 처음 Docker Desktop의 `~/Library/Containers/com.docker.docker`에 돌렸을 때
460GB로 나왔다 — `du`로는 42GB였다. Docker Desktop의 VM 디스크 이미지가 sparse file이라
논리 크기는 최대 할당 가능 크기에 가깝게 부풀려져 있고, 실제로 쓰인 블록만 디스크를
차지한다. `info.Size()`를 그대로 쓰면 이런 파일이 하나만 있어도 전체 보고서가 무의미해진다.

`Stat_t.Blocks`는 POSIX 표준상 항상 512바이트 단위이므로 파일시스템의 실제 블록 크기와
무관하게 이식성이 있다. macOS(APFS)·Linux 모두에서 동일하게 동작한다.

이 계산 방식 때문에 테스트에서 파일 크기의 정확한 바이트 수를 기대값으로 쓸 수 없다 —
실제 사용량은 파일시스템 블록 크기(예: APFS 4096B)로 반올림된다. `internal/diskusage`의
테스트는 `diskUsage()`로 실측한 값을 기대값으로 삼는다(`AGENTS.md` 참고).

## 마운트 경계 — macOS APFS firmlink는 device ID로 구분되지 않는다

`du --one-file-system`과 동등하게, 한 파일시스템을 벗어나면 그 안으로 들어가지 않는다.
그렇지 않으면 서로 다른 볼륨의 내용이 하나의 트리에 중복으로 나타난다.

일반적인 유닉스에서는 `stat`의 `st_dev`(디바이스 ID)가 부모와 다르면 마운트 경계로 판단할
수 있다 — `internal/diskusage/scan.go`의 `device()`가 이 방식이고 Linux에서는 이걸로 충분하다.

**macOS는 다르다.** APFS의 "Sealed System Volume"과 그 짝인 Data Volume은 하나의 Volume
Group으로 묶여 있고, `firmlink`(`/System/Volumes/Data` → `/Users`, `/Library`, `/Applications`
등으로 노출)로 연결된다. 이 firmlink는 커널 레벨에서 완전히 투명하게 동작해서, **`stat -f
"%d"`로 확인한 device ID가 시스템 볼륨과 데이터 볼륨에서 동일하다**:

```
$ stat -f "%N dev=%d" / /System /System/Volumes/Data /System/Volumes/VM
/ dev=16777233
/System dev=16777233
/System/Volumes/Data dev=16777233   ← / 와 같은 dev — firmlink라 구분 불가
/System/Volumes/VM dev=16777235     ← 진짜 별도 볼륨은 dev가 다름
```

이 때문에 `device()` 비교만으로는 `/System`을 스캔할 때 `/System/Volumes/Data`(실질적으로
전체 사용자 데이터, 수백 GB)로 그대로 흘러들어가 버렸다 — 처음 발견했을 때 `/System`이
273GB로 나왔다(실제로는 22GB).

**해결**: `internal/diskusage/mounts_darwin.go`의 `mountPoints()`가 `unix.Getfsstat`으로
실제 마운트 테이블(`mount` 명령과 동일한 정보)을 조회해 마운트 지점 경로 집합을 얻는다.
`buildSubtree`는 이 집합에 정확히 일치하는 경로를 만나면(자기 자신은 제외) `SkipDir`한다.
`device()` 비교는 이중 안전장치로 그대로 남겨둔다(Linux 등 다른 환경에서는 이게 유일한
방어선이므로) — `mounts_other.go`(`!darwin`)는 빈 집합을 반환해 그쪽에서는 `device()`만
작동한다.

**이 로직을 건드릴 때 지켜야 할 것**: 마운트 경계 감지를 device ID 비교만으로 "충분하다"고
단순화하지 않는다. macOS에서는 위 이유로 반드시 실패한다.

## 볼륨 요약 (df)

`internal/diskusage/volume.go`의 `Volume()`은 `golang.org/x/sys/unix.Statfs`로 `df`와
동일한 total/used/avail을 구한다. **APFS에서 used는 컨테이너 전체 값**이라(같은 컨테이너의 볼륨이 모두 같은 값),
macOS는 볼륨 자체 사용량 `volumeUsed`(`getattrlist(ATTR_VOL_SPACEUSED)`, `diskutil apfs list`의 「Capacity Consumed」)를 함께 읽는다
(사람 결정 V1 — 둘 다 보인다). 사람 화면은 `총 X · 이 볼륨 A · 컨테이너 전체 사용 Y (N%) · 가용 Z`, 두 값이 같거나 Linux면
`총 · 사용 · 가용` 그대로. JSON `used`의 뜻은 바꾸지 않았다. ⚠️ 공간 부족은 컨테이너 기준(가용을 함께 쓰므로).

- `volumeUsed`는 그 볼륨만의 값이다 — 숨은 공간의 볼륨 사용량(`/`는 System+Data 합)과 달리 합치지 않는다.
- 여러 경로가 같은 볼륨이면 📊를 한 번만 낸다. 키는 **마운트 지점**이다 — macOS는 `Statfs_t.Mntonname`, Linux는 경로에서 위로
  올라가며 마운트 루트(`st_dev`가 부모와 다름 또는 `/`)를 찾는다. 예전 키 `Total`은 APFS 같은 컨테이너의 다른 볼륨을 하나로 합쳤다.
  출력 순서는 경로를 준 순서.

## 병렬 스캔

`ScanChildren`은 디렉토리의 직계 자식마다 고루틴을 띄워 `DirSize`를 병렬로 계산한다.
동시 실행 수는 세마포어로 제한하며 기본값은 `runtime.NumCPU() * 4` — 디스크 I/O 대기가
섞인 작업이라 CPU 코어 수보다 넉넉하게 잡는다.

## 진행 표시

스캔하는 동안 stderr에 한 줄을 100ms마다 다시 그린다: `⠋ 스캔 중 128,402개 · 41.2GB · 12s · ...Caches/go-build`.

- **stderr가 터미널이고 `--agent`가 아닐 때만** 그린다(`progress.Enabled`). stdout은 건드리지 않으므로 `--format json`·파이프
  출력은 그대로이고, 결과를 쓰기 전에 줄을 지운다(`Line.Stop`).
- **%는 내지 않는다.** 스캔 전에는 전체 크기를 모른다. df 사용량을 분모로 한 근사치는 하드링크·권한 거부·마운트 경계 때문에
  어긋나 오해를 산다.
- **순회 코드는 화면을 모른다.** `TreeOptions.Progress`(`diskusage.Progress`)의 원자 카운터(파일 수·바이트·최근 디렉토리)만
  올리고, 그리기는 `internal/progress`의 타이머 고루틴이 카운터를 읽어 한다. 파일마다 화면을 쓰지 않으므로 단일 순회 비용에
  끼어들지 않는다. nil이면 아무것도 세지 않는다.
- 경로는 터미널 폭에 맞춰 **앞을 자르고 끝을 남긴다**(깊은 이름이 위치를 더 잘 말한다). 생략 표시는 ASCII `...`다 — `…`는 East Asian
  ambiguous 문자라 한국어 로케일에서 폭 2로 계산돼 줄이 넘친다. 경로의 제어 문자는 `output.Printable`로 지운다.
- 그리기는 `\r` + 줄 지우기로 직접 한다. bubbletea는 화면 전체를 잡으므로 한 줄 표시에 쓰지 않는다.

## 출력 형식

`internal/output`은 `human`(기본, 터미널 컬러 트리)과 `json` 두 형식을 지원한다. JSON은
구조체(`diskusage.Node`, `diskusage.VolumeInfo`)를 그대로 직렬화한다 — 이후 GUI(Tauri 등)를
만들 때 이 CLI를 서브프로세스로 호출해 같은 스캔 로직을 재사용하려는 목적으로 넣어뒀다.
지금은 소비하는 GUI가 없으므로 이 이상의 API 안정성 보장(버저닝 등)은 하지 않는다.

## 하드링크 — 폴더마다 세고 공유 몫을 함께 보인다

pnpm store·Time Machine·`cp -l`처럼 같은 inode를 여러 경로가 가리키면, 경로마다 그대로 세는 폴더 크기의 합은
실제 디스크 사용량보다 크다. 귀속 방식 셋을 놓고 **Z안**을 골랐다(사람 결정, 논의 `#f1cf9a68`).

| 안 | 내용 | 버린 이유 |
|---|---|---|
| X | 먼저 만난 경로에 귀속 | 병렬 스캔이라 실행마다 값이 바뀐다 |
| Y | 사전순 첫 경로에 귀속 | 결정적이지만 「이 폴더를 지우면 얼마 비나」와 맞지 않는다 |
| **Z** | 폴더마다 그대로 세고, **이 노드 밖과 공유하는 바이트**를 따로 보인다. 결과 합계만 inode 1회 | — |

- **노드 크기의 의미는 그대로다**(그 경로 아래 파일의 실측 사용량 합). `size − shared`가 「이 노드를 지우면 실제로 비는 양」의
  근사다(스캔이 찾은 링크 기준 — 스캔 밖의 링크는 모른다).
- **공유 판정**: `Nlink > 1`인 일반 파일을 `(dev, inode)`로 기록하고, 그 inode의 링크가 노드 안에도 있고 **노드 밖(같은 스캔의
  다른 경로 포함)에도 발견됐으면** 그 inode의 크기를 노드의 `shared`에 더한다. 같은 노드 안의 두 링크는 공유가 아니다.
- **결과 합계**는 여러 경로를 줘도 inode를 한 번만 센다.
- **단일 순회 유지**: 순회 중에는 기록만 하고(동시성 안전한 자료구조), 공유 몫·합계는 모든 경로를 다 돈 뒤 한 번 집계한다.
  재순회하지 않는다. 결과는 실행마다 같아야 한다.

## APFS 복제(clone) — 복제 묶음마다 공유 몫을 한 번 센다 (macOS)

`cp -c`·Finder 복제·앱 코드 서명 캐시·pnpm은 APFS 복제로 블록을 함께 쓴다. inode가 달라 하드링크 처리에 안 걸리고, 파일마다
`Blocks*512`를 세면 합계가 크게 부푼다(실측: `/private/var/folders/…/X` 63만 파일, 1.42TB로 세지만 실제 2.37GB). 조사 `#ed9d733f`(2026-12-02).

- **읽는 값**: `getattrlistbulk`(`FSOPT_ATTR_CMN_EXTENDED`)로 디렉토리마다 한 번에 이름·종류·fileid·할당 크기와 확장 속성
  `ATTR_CMNEXT_PRIVATESIZE`(0x8, 이 파일만 가진 바이트)·`ATTR_CMNEXT_CLONEID`(0x100)를 받는다 — darwin에서 `readdir+lstat`를 대신한다.
  파일 1회 방문은 그대로다. 속성이 안 오면(`returned_attrs`에 없음) 그 파일은 복제 처리 없이 지금처럼 센다.
- **계상**: 하드링크(같은 fileid)는 먼저 기존 inode 처리로 1회. 그다음 파일의 `shared = 할당 − private`를 복제 묶음(CLONEID)에 기록하고,
  합계에는 **묶음마다 shared의 최댓값을 한 번**, private는 파일마다 더한다.
- **노드 「공유」(U안, 사람 결정)**: 하드링크와 같은 뜻 — 묶음의 다른 파일이 **노드 밖(같은 스캔의 다른 경로 포함)에도** 있으면 그 파일의
  shared를 노드 `shared`에 더한다. 화면은 한 숫자 `공유 X`(하드링크+복제), JSON은 `shared`(합)·`sharedHardlink`·`sharedClone`.
  `CLONE_REFCNT`는 부분 수정 뒤 1로 떨어져 믿지 않는다 — 소속은 스캔이 찾은 경로로만 가린다.
- **숨은 공간**은 이 합계(묶음 1회)로 계산한다.
- **한계 — 부분 복제**: 복제 뒤 일부만 고친 파일은 CLONEID가 새로 갈려 원본과 묶이지 않는다. 그 파일이 여전히 함께 쓰는 블록은
  두 번 세진다(합계는 상한). private 합만 쓰면 반대로 과소(하한)다. 실측에서 앱 캐시·Library/Caches는 전체 복제라 이 차이가 작았다.
- Linux(WSL)는 복제 처리가 없다 — 지금 `lstat` 경로 그대로, `sharedClone` 0.

## 권한 거부와 숨은 공간

- **권한 거부 수**: 순회가 권한 때문에 못 읽고 건너뛴 항목 수를 스캔한 경로마다 센다. 0이 아니면 늘 보인다 — 조용히
  건너뛰면 사람은 크기가 작게 나온 이유를 모른다.
- **숨은 공간**: 스캔 경로가 **마운트 루트일 때만** `볼륨 used − 스캔 합계(inode 1회)`를 보인다. 볼륨 used는 볼륨 전체 값이라
  하위 폴더와 비교하면 부풀어 보인다(사람 결정 P안). 판정은 macOS `mountPoints()`(마운트 테이블), Linux는 경로와 부모의
  `st_dev`가 다르거나 경로가 `/`인 경우.
- **원인 안내**(있는 것만): 권한 거부 수, macOS 로컬 스냅샷 수(`tmutil listlocalsnapshots <마운트>`), macOS 비우기 가능
  (purgeable) 공간. Linux(WSL)에는 스냅샷·purgeable 안내가 없다.
- **APFS 볼륨 used는 statfs로 얻을 수 없다** — statfs의 `blocks − bfree`는 같은 컨테이너의 모든 볼륨이 같은 값(컨테이너 전체
  사용량, `diskutil apfs list` 「Capacity In Use By Volumes」)을 낸다(실측 2026-12-02). 그래서 숨은 공간은 `getattrlist(ATTR_VOL_SPACEUSED)`
  (purego)로 볼륨 자체 사용량을 읽는다. 맨 위 📊 볼륨 줄의 「사용」(`Volume()`)은 바꾸지 않았다 — **APFS에서는 컨테이너 전체 값**이다.
- macOS `/`의 볼륨 사용량은 System + Data 볼륨의 합이다 — `/` 스캔은 firmlink로 Data 내용을 함께 걷는다. 스냅샷·purgeable은 Data 기준.
- purgeable = CoreFoundation `kCFURLVolumeAvailableCapacityForImportantUsageKey − kCFURLVolumeAvailableCapacityKey`(purego).
  로컬 스냅샷 수는 `tmutil listlocalsnapshots <마운트>`(5초 상한)의 줄 수.
- **스캔 합계가 볼륨 사용량보다 크면** 숨은 공간 대신 `볼륨 사용량 X보다 스캔 합계가 큼` 안내를 낸다. 복제 묶음 1회 계상(위 「APFS 복제」)
  뒤에는 부분 복제(CLONEID가 갈린 파일)가 남긴 이중 계산 정도만 이 경우를 만든다. 실측(2026-12-02, `#ae4993d8`): Data 볼륨 합계
  174.7GB · 볼륨 345.8GB → 숨은 공간 171.1GB 줄이 나온다(전에는 합계 1.5TB로 이 안내였다).

## 대화형 탐색 (`-i`)

`diskman -i <경로…>`는 스캔을 한 번 하고, 그 트리를 폴더 단위로 드나들며 보는 화면(`internal/tui/browse.go`, bubbletea)을 연다.
보다가 고른 것은 휴지통으로 옮길 수 있다(DaisyDisk의 드릴다운·모아 두기에 해당, `#bf6f7b9b`).

- **스캔(`TreeOptions.Browse`)**: 정적 출력과 같은 단일 순회다(각 파일 1회). 다른 점은 무엇을 노드로 남기느냐뿐이다 —
  `MaxDepth`를 무한으로 두어 **모든 폴더**가 노드가 되고 `--depth`·`--threshold`는 쓰지 않는다. 파일은 폴더마다 큰 것 `--top`개만
  노드가 되고 나머지는 그 폴더의 `TruncatedN`·`TruncatedSize`(파일만 셈)로 접힌다(`foldFiles`). `--top 0`이면 파일도 전부 노드다.
  공유 몫(하드링크·복제)과 숨은 공간은 정적 출력과 같이 `Resolve`·`MeasureHidden`이 채운다.
- **`Resolve` 색인 맵 사전 할당**(`links.go`): browse 트리는 폴더마다 노드가 있어 노드 수가 크다. 색인 맵을 노드 수로 미리 잡아
  단계적 확장이 남기는 쓰레기를 없앤다.
- **첫 화면**: 경로가 하나면 그 폴더, 여럿이면 「스캔한 경로」 목록(합계 = 실행 합계)에서 시작한다.
- **키**: 목록 — `↑↓`/`k j` 이동, `pgup`/`pgdown`, `home`·`g`/`end`·`G`, `enter`/`→`/`l` 들어가기(파일은 들어갈 수 없음),
  `←`/`backspace`/`h` 위로(커서 위치 복원), `space` 담기·빼기, `c` 모아 둔 것, `t` 휴지통으로(확인 `y`), `q`·`ctrl+c` 끝.
  모아 둔 것 화면 — `↑↓`/`k j`, `space` 빼기, `t` 휴지통으로, `c`/`esc`/`←`/`backspace` 목록으로, `q` 끝. 화면 하단 안내에는
  화살표 키만 적혀 있다.
- **담기**: 담을 수 없는 항목은 이유를 상태줄에 보인다(아래 `BrowseBlocked`). 이미 담은 폴더 안의 항목은 담지 않고, 폴더를 담으면
  그 아래에서 먼저 담은 것은 빠진다.
- **옮긴 뒤**: 재스캔하지 않는다. 옮겨진 노드를 트리에서 떼고 조상 크기를 그만큼 줄인다. 못 옮긴 것은 모아 둔 것에 이유와 함께 남는다.
  화면을 닫으면 옮긴 결과를 `clean` 결과와 같은 형식으로 출력하고, `error`가 하나라도 있으면 종료 코드 3(일부 실패).
- **거부**: `--agent`, `--format json`, stdin·stdout 중 하나라도 터미널이 아니면 usage 오류로 시작하지 않는다. root(sudo) 실행은
  보기는 되지만 옮기기는 거부한다(거부 문구는 `clean`과 같은 `refuseRoot` 것이라 「diskman clean은 root…」로 나온다).
- 휴지통 이동의 범위·안전장치·기록은 [design-clean.md](design-clean.md) 「대화형 탐색에서 휴지통으로」.
- **실측**(2026-12-04, `be0dab0`, `/usr/bin/time -l`): 맥 홈(폴더 약 19만·파일 130만) 정적 `diskman ~` 18.7~19.3초·최대 메모리 78~88MB,
  `diskman -i ~` 첫 화면 19.0~19.5초·약 225MB. WSL2 정적 8.7초·330MB, `-i` 10.0~12.4초·820~870MB. 메모리 차이는 폴더마다 노드를
  두기 때문이다 — 줄이는 방법(노드 축소·경로 지연 계산)은 따로 논의한다.

### 스캔 저장본 (`-i`만)

`-i`가 스캔을 마치면 browse 트리를 저장본으로 남기고, 같은 경로 묶음으로 다시 열면 스캔 없이 저장본을 보여 준다(DaisyDisk 축 C,
사람 결정 12-04 — 할일 `#820d6647`, 작업 계획 [20261204-browse-snapshot.md](tasks/20261204-browse-snapshot.md)).
정적 `diskman`·`--format json`·`--agent`는 저장본을 읽지도 쓰지도 않는다 — AI 판단에 오래된 숫자를 섞지 않는다(사람 결정).

- **위치**: `os.UserCacheDir()/diskman` — macOS `~/Library/Caches/diskman`, Linux `$XDG_CACHE_HOME/diskman`(없으면 `~/.cache/diskman`).
  폴더 0700, 파일 0600. 지워져도(`diskman clean` 등) 다음 `-i`가 새로 스캔할 뿐이다.
- **경로 묶음 키**: `browse-<hex16>.gob`, `hex16` = sha256(키 문자열)의 앞 16자. 키 문자열 = 형식 버전 + `--top` 값 + 정규화한 절대 경로
  (`filepath.Abs`→`Clean`, **준 순서 그대로** — 순서가 「스캔한 경로」 목록 순서라서)를 줄바꿈으로 이은 것. browse 트리 모양을 바꾸는
  옵션은 `--top`뿐이다 — `--depth`·`--threshold`는 browse에서 안 쓰고, `--concurrency`·`--no-volume`은 트리를 안 바꾼다.
  심볼릭 링크는 풀지 않는다(스캔도 `Abs` 경로로 한다). 해시 충돌 대비로 헤더에 경로·`--top`을 함께 적고 읽을 때 대조한다.
- **형식**: `encoding/gob` 값 둘을 이어 쓴다(압축 없음 — 첫 화면 시간이 목적이라 풀기 비용을 안 낸다).
  1. 헤더 — `Magic`(`"diskman-browse"`), `Version`(정수, 지금 1), `ScannedAt`(마지막 전체 스캔 시각), `Rescans`(경로 → 그 폴더를 `r`로
     다시 스캔한 시각), `SharedPartial`(아래 공유 몫), `Roots`·`TopN`(키 대조용), `Total`(실행 합계).
  2. 트리 — 저장용 노드(`Node`에서 `Path`만 뺀 필드 전부: 크기·공유 셋·`TruncatedN/Size`·`PermissionDenied`·`VolumeUsed`·`Hidden`·
     `HiddenCauses`·자식). `Path`는 읽을 때 루트는 `Name`, 자식은 `filepath.Join(부모 Path, Name)`으로 다시 만든다(`BuildTree`가 같은
     식으로 만든다 — 노드마다 전체 경로를 적으면 파일이 몇 배 커진다).
  헤더를 먼저 읽어 `Magic`·`Version`·키가 안 맞으면 트리를 읽지 않는다. 형식이 바뀌면 `Version`을 올린다 — 옛 저장본은 새로 스캔된다.
- **쓰기**: 같은 폴더에 임시 파일(`os.CreateTemp`) → 다 쓰고 `Close` → `os.Rename`. 끊겨도 깨진 저장본이 남지 않는다. 쓰기 실패는
  화면 상태줄(또는 화면 전이면 stderr 한 줄)에 알리고 탐색은 계속한다 — 저장본은 편의라서 실패가 실행을 막지 않는다.
- **읽기 실패**(없음·깨짐·버전·키 불일치): 아무 말 없이 새로 스캔한다(진행 표시만 보인다).
- **언제 쓰나**: 첫 스캔이 끝나 화면을 열기 전에 한 번. 화면을 닫을 때 트리가 바뀌었으면(`r`·`R`·휴지통 옮김) 한 번 더. 화면 안에서
  쓰지 않는다 — 화면 갱신과 트리 수정이 한 고루틴(Update)에 있어 저장을 끼우면 화면이 멈추거나 동시 접근이 생긴다. 강제 종료되면
  마지막 저장본(그 전 상태)이 남을 뿐이다.
- **화면 맨 위**: 늘 `전체 N분 전 스캔`(`ScannedAt` 기준, 1분 미만 `방금`, 60분 이상 `N시간 전`, 하루 이상 `N일 전`)을 보인다.
  지금 폴더나 그 조상이 `Rescans`에 있으면 가장 가까운 것의 `이 폴더 N분 전 다시 스캔`을 덧붙인다.
- **`--rescan`**: `-i`와 함께일 때만 — 저장본을 건너뛰고 새로 스캔한 뒤 저장본을 새로 쓴다. `-i` 없이 주면 usage 오류.

**`r` — 지금 폴더만 다시 스캔**

- 지금 화면의 폴더(스택 맨 위)를 `BuildTree(경로, Browse, 같은 TopN, 새 Links)`로 다시 스캔해 부모의 그 자식 자리를 바꾸고, 조상마다
  `새 크기 − 옛 크기`를 더한다. 부모 자식 순서(크기순)를 다시 맞춘다. 「스캔한 경로」 목록 화면이거나, 경로가 하나이고 그 루트에서
  누르면 `R`과 같다. 경로가 여럿인데 한 루트에서 누르면 그 루트만 다시 스캔하고 「스캔한 경로」 합계도 맞춘다.
- **공유 몫(하드링크·복제)**: 다시 스캔한 서브트리에만 `Resolve([새 서브트리], 새 Links)`를 돌린다 — 그 안끼리의 공유는 맞고, **그
  폴더 밖과의 공유는 못 센다**(밖의 Links 기록은 전체 스캔 때 것이라 저장본에 없다). 조상들의 `Shared`는 옛 값 그대로다.
  그래서 `r`을 한 번이라도 하면 `SharedPartial`을 켜고 화면 맨 위에 `공유 몫은 R(전체 재스캔) 때 정확`을 보인다(`R`이 끈다).
  Links 기록까지 저장본에 넣는 안은 버렸다 — 하드링크·복제 경로를 전부 적어 파일·메모리가 늘고, 정확도가 필요한 사람은 `R`로 얻는다.
- **권한 거부 수·숨은 공간**은 루트에만 있는 값이라 `r` 뒤에도 바꾸지 않는다(새 서브트리 루트의 `PermissionDenied`는 0으로 지운다 —
  「루트에만」 규칙을 지킨다). `R`이 다시 잰다. 루트에서 누른 `r`(= 그 루트의 재스캔)은 `MeasureHidden`까지 돌린다.
- 다시 스캔한 폴더 경로와 시각을 `Rescans`에 적는다. 그 아래 경로의 옛 항목은 지운다.

**`R` — 전체 다시 스캔**: 처음 실행과 같은 길(모든 경로 `BuildTree` → `Resolve` → `MeasureHidden`)로 트리를 통째로 바꾸고 `ScannedAt`=지금,
`Rescans` 비움, `SharedPartial` 끔.

**재스캔 중과 그 뒤의 화면 상태**

- 스캔은 `tea.Cmd`로 돌리고, 끝날 때까지 상태줄에 `다시 스캔 중…`을 보이며 `q`·`ctrl+c` 말고는 받지 않는다. 그때 `q`면 결과를 버리고 끝난다.
- 끝나면 스택(지금 보는 폴더까지의 경로)·커서·모아 둔 것을 **경로로** 새 트리에서 다시 찾는다. 없어진 폴더면 남아 있는 가장 가까운 조상으로
  올라가고, 없어진 담은 항목은 빼고 상태줄에 `없어져 뺀 것 N개`를 보인다. `blocked` 캐시는 비운다.

**휴지통 옮기기와 저장본**: 저장본으로 연 뒤 `R`을 하기 전에는 확인 화면의 크기에 `(저장본 기준, N분 전)`을 붙인다. 옮기기 직전 재확인
(`checkBrowse` — 없어진 경로·제외·마운트·심볼릭 링크 거부)은 지금 그대로 통과해야 한다 — 저장본 때문에 줄이지 않는다. 옮긴 뒤 노드를
떼는 것은 지금과 같고, 저장본은 화면을 닫을 때 새로 쓴다(위 「언제 쓰나」).

## 현재 구현 한계

- 심볼릭 링크는 크기 계산에서 제외한다(따라가지 않음) — 순환 참조와 이중 계산을 피하기
  위해서다. 링크가 큰 파일을 가리켜도 이 도구의 트리에는 반영되지 않는다.
- 매 실행마다 전체를 다시 스캔한다(스캔 결과 캐시 없음). `-i` 화면도 시작할 때 한 번 스캔하고, 옮긴 뒤에는 재스캔 없이 트리만 고친다.
- **APFS 부분 복제는 두 번 세진다** — 복제 뒤 일부만 고친 파일은 CLONEID가 갈려 원본과 묶이지 않으므로, 함께 쓰는 블록이
  합계에 두 번 들어간다(합계는 상한, 위 「APFS 복제」). 노드 크기는 하드링크와 같이 파일마다 센 값이라 `크기 − 공유`가 지우면 비는 양의 근사다.
  실측: `/var/folders` 합계 1555.4GB → 40.3GB(2026-12-02).
- macOS 순회는 `getattrlistbulk`, Linux는 `readdir+lstat`다 — 복제 처리는 macOS에만 있다.
- 하드링크 공유 판정은 경로 문자열 기준이라, 심볼릭 링크로 같은 곳을 가리키는 두 경로를 함께 주면 공유로 잡힌다.
  하드링크 경로를 메모리에 모으므로 링크가 아주 많으면 메모리가 그만큼 는다.
