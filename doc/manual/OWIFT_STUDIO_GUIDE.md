# Owift Studio — AI 개발 가이드 (`OWIFT_STUDIO_GUIDE.md`)

> 이 문서를 새 프로젝트 폴더(예: `owift_studio/PROJECT_SPEC.md` 또는 `AGENTS.md`)에 넣어두고 AI 코딩 에이전트에게 첫 컨텍스트로 보여주세요.  
> 기준 버전: **Owift v0.4.0** · `owift_synth` (16ch 칩튠 + 16ch 4-OP FM + `.owins`/`.owbnk`/`.owsong`) · `raylib` 5.5

---

## 1. 프로젝트 목표

**`owift_synth` 전용 큐베이스(Cubase) 스타일 경량 시퀀서 / 피아노롤 에디터**를 순수 Owift로 제작한다.

- **핵심 기능:**
  1. 상단 트랜스포트 바: Play / Stop / Loop / BPM 조절 / 현재 Tick 표시
  2. 좌측 트랙 리스트: 최대 16채널 `chip` / `fm` 트랙 추가·선택, Mute(M) / Solo(S), 볼륨/팬, 악기 선택
  3. 중앙 피아노롤 그리드: 2D `Camera2D` 줌/스크롤, 좌클릭 노트 추가·우클릭 삭제, 길이 조절, 플레이헤드 실시간 이동
  4. 우측/하단 인스펙터: 선택 트랙의 `.owins` 파라미터(파형/듀티/ADSR 또는 4-OP FM 비율·레벨·인덱스·피드백·알고리즘) 실시간 편집
  5. 파일 I/O: `.owins`(단일 악기), `.owbnk`(악기 뱅크), `.owsong`(곡) 열기/저장

---

## 2. `owift.toml` & 권장 디렉터리 구조

Owift v0.4.0은 `import`만으로 `libs/user/owift_synth`, `libs/core/owift_audio`, `libs/vendor/raylib`, `libs/core/std`, macOS 프레임워크를 **모두 자동 탐색·병합**한다. 따라서 `[dependencies]`와 `frameworks`는 적지 않아도 된다.

```toml
# owift.toml
[package]
name = "owift_studio"
entry = "src/main.ow"

[build]
macos_min = "10.13"
arch = "x86_64" # Apple Silicon 전용이면 "arm64" + macos_min = "11.0"
cflags = ["-O3", "-ffast-math", "-march=native"]
```

```text
owift_studio/
├── owift.toml
├── PROJECT_SPEC.md        # 이 문서
├── assets/
│   ├── default.owbnk      # 기본 악기 뱅크
│   └── demo.owsong        # 기본 샘플 곡
└── src/
    ├── main.ow            # 앱 초기화, 메인 루프, 단축키(SPACE 재생/정지 등)
    ├── audio_engine.ow    # owift_audio.out 콜백 + SynthMixer/FmSynth + SongPlayer 관리
    ├── ui_transport.ow    # 상단 Play/Stop/Loop/BPM 바
    ├── ui_tracks.ow       # 좌측 트랙 리스트 (Mute/Solo/엔진/악기)
    ├── ui_pianoroll.ow    # 중앙 피아노롤 그리드 & 노트 편집 & 플레이헤드
    └── ui_instrument.ow   # 우측/하단 악기 파라미터 편집기 (.owins/.owbnk 저장)
```

---

## 3. 사용할 내장/공유 모듈 (`import`)

```owift
import raylib.raylib as rl
import raylib.shapes as sh
import raylib.text as txt
import raylib.models as m3

import owift_audio.out as audio
import owift_synth.dsp as dsp
import owift_synth.mixer as mx
import owift_synth.presets as pr
import owift_synth.fm as fm
import owift_synth.bank as bnk
import owift_synth.sequencer as seq

import std.path as sp
// 선택: 네이티브 열기/저장 다이얼로그가 필요할 때
// import cocoa_ui.dialog as dlg
```

### `owift_synth` 핵심 API 요약
- **`dsp`:** `midi_to_hz(note)`, `WAVE_PULSE`/`TRIANGLE`/`SAW`/`NOISE`, `Adsr`, `OnePoleLPF`, `Instrument`, `Voice`, `FmPreset`, `FmVoice`
- **`mixer` (16ch 칩튠 + SNES풍 에코 + `tanhf` 리미터):**
  - `mixer_init(m, sampleRate)`, `mixer_set_echo(m, delayMs, feedback, wet, cutoffNorm)`
  - `mixer_note_on_inst(m, ch, freq, vel, inst)`, `mixer_note_off(m, ch)`, `mixer_set_channel_pan(m, ch, pan)`
  - `mixer_render(m, outBuf, frames, channels)`
- **`fm` (16ch 4-OP LUT FM, AdLib/OPL2/YM2612 스타일):**
  - `fm_init(s, sampleRate)`, `fm_note_on(s, ch, freq, vel, preset)`, `fm_note_off(s, ch)`, `fm_set_channel_pan(s, ch, pan)`
  - `fm_render(s, outBuf, frames, channels)`
  - 프리셋: `fm_preset_epiano()`, `fm_preset_brass()`, `fm_preset_bass()`, `fm_preset_bell()`, `fm_preset_organ()`
- **`bank` (`.owins` / `.owbnk` JSON):**
  - `InstDef` (`toChip()`, `toFm()`), `InstrumentBank` (`add`, `count`, `find`), `default_bank()`
  - `save_instrument(path, inst)`, `load_instrument(path)`
  - `save_bank(path, ib)`, `load_bank(path)`
- **`sequencer` (`.owsong` JSON + 재생기):**
  - `NoteEvent` (`tick`, `note`, `duration`, `velocity`)
  - `Track` (`name`, `engine`: `"chip"`\|`"fm"`, `channel`, `instrument`, `volume`, `pan`, `mute`, `solo`, `notes`, `addNote`)
  - `Song` (`title`, `bpm`, `ppq`, `loopStart`, `loopEnd`, `tracks`, `addTrack`)
  - `save_song(path, song)`, `load_song(path)`
  - `SongPlayer` (`load(song, bank)`, `play()`, `stop()`, `reset()`, `update(dt, mixerPtr, fmPtr) -> i32`)

> **참고 구현:** `examples/raylib_demo/src/sound.ow`에 `owift_audio.out` + `mixer` + `fm` + `SongPlayer`를 실시간 믹싱하는 완성된 예제가 들어 있다.

---

## 4. 파일 포맷 예시

### `.owsong` (곡 / 시퀀스)
```json
{
  "format": "owsong",
  "version": 1,
  "title": "Wizard Adventure Theme",
  "bpm": 136.0,
  "ppq": 96,
  "loopStart": 0,
  "loopEnd": 768,
  "tracks": [
    {
      "name": "Lead",
      "engine": "chip",
      "channel": 0,
      "instrument": "lead",
      "volume": 0.55,
      "pan": -0.2,
      "mute": false,
      "solo": false,
      "notes": [
        { "tick": 0, "note": 72, "duration": 40, "velocity": 0.85 }
      ]
    }
  ]
}
```

### `.owins` (단일 악기) / `.owbnk` (뱅크)
- `engine`: `"chip"` 또는 `"fm"`
- `"chip"`: `wave`, `duty`, `attack`, `decay`, `sustain`, `release`, `pitchSweep`
- `"fm"`: `algorithm` (`0..3`), `feedback`, `ratio[4]`, `level[4]`, `index[4]`, `decayMul[4]`, `wave[4]`

---

## 5. Owift 실전 코딩 주의사항 (AI 필독)

1. **`[T]` 배열에는 `class : NSObject`만 넣는다.**
   - POD `object`를 `[T]`에 넣으면 `id` 타입 불일치 에러가 난다. 가변 리스트에 담을 데이터(`NoteEvent`, `Track`, `InstDef`, UI 버튼 등)는 `class : NSObject`로 선언한다.
2. **ARC 예약어 프로퍼티 금지.**
   - `class` 필드에 `release`, `retain`, `copy`, `init` 등의 이름을 쓰지 않는다 (`release` → `rel` 사용).
3. **배열 원소 접근 시 지역 변수로 먼저 바인딩한다.**
   - `song.tracks[i].solo`는 `id`로 내려가 컴파일 에러가 날 수 있다 → `let tr = song.tracks[i]; if tr.solo { ... }` 패턴 사용.
4. **모듈명과 같은 변수/파라미터명 금지.**
   - `import owift_synth.bank as bnk`일 때 `let bank = ...`는 괜찮지만, `bank` 모듈 내부에서는 `let ib = ...`처럼 겹치지 않는 이름을 쓴다.
5. **`inout` 파라미터는 `&varName`만 허용한다.**
   - `&(*ptr).field`는 허용되지 않는다 → `var tmp = (*ptr).field; f(&tmp); (*ptr).field = tmp;`로 처리.
6. **중첩 `@cArray<Struct, N>` 주의.**
   - 같은 모듈 안에서 `struct A { @cArray<B, N> }`를 쓰면 헤더 선언 순서 문제가 생긴다. `B`는 별도 모듈(`dsp.ow` 등)로 분리하거나 평탄한 배열 필드를 쓴다.
7. **`std.path` 함수명:**
   - 디렉터리 추출은 `sp.dir(p)` (`dirname` 아님).
8. **실행 경로 독립적 에셋 탐색:**
   - `args()[0]` 실행 파일 위치(`sp.dir(argv[0])`) 기준 경로와 현재 작업 디렉터리 기준 경로를 함께 확인한다.
9. **오디오 콜백 실시간 규칙 & 메모리 크기:**
   - 콜백 함수는 반드시 `@noarc`, 내부 힙 할당/ARC/로그 금지, 256프레임 청크 믹싱 + `tanhf` 소프트 리미팅.
   - `SynthMixer` → `calloc(1, 262144)` (~192KB), `FmSynth` → `calloc(1, 32768)` (~20KB).
   - **반드시 `owift build --release`로 빌드/실행** (`-O0` 디버그 빌드는 `OWIFT_RT_GUARD` 때문에 DSP가 최대 18배 느림).
10. **라이브러리 문서 갱신:**
    - `owift_synth`나 `raylib` 래퍼를 수정했다면 Owift 루트에서 `make docs` 실행.

---

## 6. 단계별 구현 로드맵 (AI에게 순서대로 요청)

- [ ] **Step 1 — 뼈대 & 오디오 재생기:** `audio_engine.ow` + `main.ow`로 `demo.owsong` 로드·재생/정지(`SPACE`), 상단 트랜스포트 바(Play/Stop/Loop/BPM)
- [ ] **Step 2 — 트랙 리스트 UI:** 좌측 패널에 트랙 목록 표시, 트랙 선택, Mute/Solo 토글, 새 트랙 추가(`chip`/`fm`)
- [ ] **Step 3 — 피아노롤 편집기:** 중앙 그리드, 좌클릭 노트 찍기 / 우클릭 삭제 / 휠 스크롤, 플레이헤드 실시간 이동, 미리듣기 음 출력
- [ ] **Step 4 — 인스펙터 & 파일 저장:** 선택 트랙 악기 선택(`.owbnk`), `chip`/`fm` 파라미터 슬라이더 편집, `.owsong`/`.owbnk`/`.owins` 저장·열기

---

## 7. AI에게 처음 보낼 프롬프트 예시

```text
PROJECT_SPEC.md를 읽고 Owift v0.4.0 프로젝트 `owift_studio`의 Step 1부터 구현해줘.
- `owift.toml`은 [dependencies]/[frameworks] 없이 cflags = ["-O3", "-ffast-math", "-march=native"]만 사용해.
- `src/audio_engine.ow`에서 owift_synth(mixer + fm + bank + sequencer)와 owift_audio.out을 연결해.
- `src/ui_transport.ow`와 `src/main.ow`로 Play/Stop/Loop/BPM 조절이 되는 raylib 윈도우를 만들어줘.
- 완료 후 `owift build --release`로 컴파일 확인해줘.
```
