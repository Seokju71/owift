# `owift_synth` 매뉴얼 (`doc/manual/OWIFT_SYNTH.md`)

> **패키지 위치:** `libs/user/owift_synth/` (순수 `@noarc`, 0할당, **64보이스 칩튠 신스(PolyBLEP AA) + SNES풍 에코 믹서 + 64보이스 4-OP LUT FM 엔진 = 총 128보이스** + `@noarc` 32샘플 샘플-정확 시퀀서)  
> **컴파일 옵션:** `owift.toml`에 `cflags = ["-O3", "-ffast-math"]` 기본 적용  
> **자동 갱신:** `owift_synth` 모듈(`.ow`)의 공개 API(`*`)를 추가·수정한 뒤 `make docs`를 실행하면 하단 API 레퍼런스가 자동 업데이트됩니다.

---

## 1. 아키텍처 개요

```text
libs/user/owift_synth/
├── owift.toml          # [build].cflags = ["-O3", "-ffast-math"]
└── src/
    ├── dsp.ow          # @noarc 오실레이터(PolyBLEP AA Pulse/Saw, Tri, 15-bit LFSR Noise), ADSR, OnePoleLPF, Instrument, Voice
    ├── mixer.ow        # 64보이스 풀 + 스테레오 팬/볼륨 + SNES풍 필터 에코 딜레이 + 보이스별 실측 피크 + tanhf 리미터
    ├── presets.ow      # 바로 쓸 수 있는 레트로/SNES풍 악기·드럼·효과음 프리셋 9종
    ├── fm.ow           # @noarc 64채널 × 4오퍼레이터 LUT FM 엔진 (OPL2 4파형, 4알고리즘, 고음역 키-스케일링, 프리셋 5종)
    ├── engine.ow       # @noarc 32샘플(0.725ms) 샘플-정확 시퀀서 + 락프리 더블버퍼 + 실시간 트랙 믹서 + 하드-니 마스터 리미터 + reconfigure()
    ├── bank.ow         # .owins / .owbnk JSON 악기·뱅크 직렬화 (default_bank() 14종 내장)
    ├── sequencer.ow    # .owsong JSON 시퀀서 포맷 & SongPlayer (Mute/Solo/Loop, chip+fm 라우팅)
    └── synth_test.ow   # 오실레이터/MIDI/멀티보이스/에코/피치 스윕/4-OP FM/뱅크·시퀀서 왕복 테스트
assets/
    └── wizard_theme.owsong  # raylib_demo에서 재생하는 4트랙 샘플 곡
```

- **엔진과 시퀀서 분리:** `mixer.ow`는 곡 구조를 모르고 `mixer_note_on` / `mixer_note_on_inst` / `mixer_note_off` 이벤트만 받습니다. 추후 MML 파서, 트래커 시퀀서, MIDI 파일 플레이어(`owift_audio.midi` 포함)를 어떤 방식으로 붙여도 엔진 코드는 그대로 유지됩니다.
- **실시간 안전성:** `dsp_x86_64.o`, `mixer_x86_64.o`, `fm_x86_64.o` 모두 `objc_retain` / `objc_release` / `objc_msgSend` 심볼이 **0개**입니다.
- **실측 성능 (48 kHz, 128 samples/block, `-O3 -ffast-math -march=native`):** 16채널 × 4오퍼레이터 FM 풀가동 기준 **`sinf()` 직접 호출 95.7 µs (3.59%) → 1024-entry LUT 22.3 µs (0.84%)**.

---

## 2. 사용 예시

### 2.1 자동 `import` + 프리셋 연주 & 렌더링
`owift.toml`에 `[dependencies]`를 적지 않아도 단일 파일/프로젝트에서 바로 사용할 수 있습니다.

```owift
import owift_synth.dsp as dsp
import owift_synth.mixer as mx
import owift_synth.presets as pr

extern "C" fn calloc(count: usize, size: usize) -> @cPtr;
extern "C" fn free(ptr: @cPtr) -> void;

fn main() -> void {
    let rawM = calloc(1 as usize, 262144 as usize);
    let rawBuf = calloc(512 as usize, 4 as usize);
    defer {
        free(rawM);
        free(rawBuf);
    }

    var m = rawM as @cPtr<mx.SynthMixer>;
    var buf = rawBuf as @cPtr<f32>;

    mx.mixer_init(m, 48000.0 as f32);
    mx.mixer_set_echo(m, 180.0 as f32, 0.38 as f32, 0.28 as f32, 0.08 as f32);

    // 16보이스(ch 0..15) 자유 배정: 예) BGM(0..9) + 드럼/SFX(10..15)
    mx.mixer_note_on_inst(m, 0, dsp.midi_to_hz(64.0 as f32), 0.7 as f32, pr.lead());
    mx.mixer_note_on_inst(m, 1, dsp.midi_to_hz(48.0 as f32), 0.8 as f32, pr.bass());
    mx.mixer_note_on_inst(m, 10, 160.0 as f32, 0.9 as f32, pr.kick());
    mx.mixer_note_on_inst(m, 12, 987.0 as f32, 0.6 as f32, pr.sfx_coin());

    mx.mixer_render(m, buf, 256, 2);
}
```

### 2.2 `owift_audio.out` 실시간 콜백 연결
```owift
import owift_audio.out as audio
import owift_synth.mixer as mx

let (devOpt, err) = audio.open_output(48000.0, 2, mx.mixer_render_callback, rawM);
```

### 2.3 16채널 4-OP FM (`owift_synth.fm`, AdLib/OPL2/YM2612 스타일)
```owift
import owift_synth.dsp as dsp
import owift_synth.fm as fm

// rawFm = calloc(1, 32768), rawBuf = calloc(512, 4)
var s = rawFm as @cPtr<fm.FmSynth>;
var buf = rawBuf as @cPtr<f32>;

fm.fm_init(s, 48000.0 as f32);
fm.fm_note_on(s, 0, dsp.midi_to_hz(60.0 as f32), 0.8 as f32, fm.fm_preset_epiano());
fm.fm_note_on(s, 1, dsp.midi_to_hz(64.0 as f32), 0.7 as f32, fm.fm_preset_brass());
fm.fm_render(s, buf, 256, 2);
```
> 칩튠 + 4-OP FM을 동시에 믹싱하는 실전 예제는 [examples/raylib_demo/src/sound.ow](../../examples/raylib_demo/src/sound.ow)를 참고하세요.

### 2.4 `.owins` / `.owbnk` / `.owsong` 포맷 & `SongPlayer`
```owift
import owift_synth.bank as bnk
import owift_synth.sequencer as seq

let bank = bnk.default_bank();
let (songOpt, err) = seq.load_song("libs/user/owift_synth/assets/wizard_theme.owsong");
if let song = songOpt {
    let player = seq.SongPlayer();
    player.load(song, bank);
    player.play();
    // 매 프레임 호출: player.update(dt, mixerPtr, fmPtr);
}
```
- **`.owins`:** 단일 악기 프리셋 JSON (`engine`: `"chip"` \| `"fm"`)
- **`.owbnk`:** 여러 `.owins`를 묶은 악기 뱅크 JSON (`default_bank()`로 14종 기본 생성)
- **`.owsong`:** BPM, PPQ, 루프 구간, 트랙 목록(채널·악기·볼륨·팬·Mute/Solo), 노트 이벤트 JSON

---

## 3. 내장 프리셋 요약 (`owift_synth.presets`)

| 분류 | 함수 | 특징 |
| :--- | :--- | :--- |
| 악기 | `lead()` | 25% 펄스파, 선명한 레트로 멜로디 |
| 악기 | `flute()` | 삼각파, 부드러운 Attack & 에코 친화 |
| 악기 | `pad()` | 톱니파, 느린 Attack / 긴 Release |
| 악기 | `bass()` | 50% 펄스파, 펀치감 있는 베이스 |
| 드럼 | `kick()` | 삼각파, `-480 Hz/s` 급하강 피치 스윕 |
| 드럼 | `snare()` | 15-bit LFSR 노이즈, 짧은 Decay |
| 드럼 | `hihat()` | 15-bit LFSR 노이즈, 초단기 Decay |
| SFX | `sfx_coin()` | 펄스파, `+1600 Hz/s` 상승 스윕 |
| SFX | `sfx_magic()` | 25% 펄스파, `-1100 Hz/s` 하강 스윕 |

---

## 4. 테스트 실행
```bash
./bin/owift test libs/user/owift_synth
```

---

## 5. API 레퍼런스 (자동 생성)

<!-- BEGIN AUTO-API -->

> 아래 API 목록은 `make docs` (`scripts/gen_lib_docs.py`)로 `libs/user/owift_synth/src/*.ow`에서 자동 생성됩니다.

### `owift_synth.dsp` (`dsp.ow`)
- **상수 / 전역 변수:**
  - `let WAVE_PULSE*: i32 = 0`
  - `let WAVE_TRIANGLE*: i32 = 1`
  - `let WAVE_SAW*: i32 = 2`
  - `let WAVE_NOISE*: i32 = 3`
  - `let ENV_OFF*: i32 = 0`
  - `let ENV_ATTACK*: i32 = 1`
  - `let ENV_DECAY*: i32 = 2`
  - `let ENV_SUSTAIN*: i32 = 3`
  - `let ENV_RELEASE*: i32 = 4`
- **타입 (`object` / `class`):**
  - `object Adsr*`
    - `var stage*: i32`
    - `var level*: f32`
    - `var attack*: f32`
    - `var decay*: f32`
    - `var sustain*: f32`
    - `var release*: f32`
    - `@noarc mutating fn init_defaults*() -> void`
    - `@noarc mutating fn note_on*() -> void`
    - `@noarc mutating fn note_off*() -> void`
    - `@noarc mutating fn step*(sampleRate: f32) -> f32`
  - `object OnePoleLPF*`
    - `var a0*: f32`
    - `var b1*: f32`
    - `var z1*: f32`
    - `@noarc mutating fn set_cutoff*(cutoffNorm: f32) -> void`
    - `@noarc mutating fn step*(x: f32) -> f32`
  - `object Instrument*`
    - `var wave*: i32`
    - `var duty*: f32`
    - `var attack*: f32`
    - `var decay*: f32`
    - `var sustain*: f32`
    - `var release*: f32`
    - `var pitchSweep*: f32`
  - `object Voice*`
    - `var active*: bool`
    - `var wave*: i32`
    - `var phase*: f32`
    - `var freq*: f32`
    - `var pitchSweep*: f32`
    - `var duty*: f32`
    - `var volume*: f32`
    - `var pan*: f32`
    - `var lfsr*: ui32`
    - `var noiseHold*: f32`
    - `var env*: Adsr`
  - `object FmPreset*`
    - `var algorithm*: i32`
    - `var feedback*: f32`
    - `var ratio*: @cArray<f32, 4>`
    - `var level*: @cArray<f32, 4>`
    - `var index*: @cArray<f32, 4>`
    - `var decayMul*: @cArray<f32, 4>`
    - `var wave*: @cArray<i32, 4>`
  - `object FmVoice*`
    - `var active*: bool`
    - `var releasing*: bool`
    - `var algorithm*: i32`
    - `var feedback*: f32`
    - `var prev0*: f32`
    - `var volume*: f32`
    - `var pan*: f32`
    - `var phase*: @cArray<f32, 4>`
    - `var inc*: @cArray<f32, 4>`
    - `var env*: @cArray<f32, 4>`
    - `var envMul*: @cArray<f32, 4>`
    - `var level*: @cArray<f32, 4>`
    - `var index*: @cArray<f32, 4>`
    - `var wave*: @cArray<i32, 4>`
- **함수:**
  - `@noarc fn midi_to_hz*(note: f32) -> f32`
  - `@noarc fn osc_pulse*(phase: f32, duty: f32) -> f32`
  - `@noarc fn osc_triangle*(phase: f32) -> f32`
  - `@noarc fn osc_saw*(phase: f32) -> f32`
  - `@noarc fn poly_blep*(t: f32, dt: f32) -> f32`
  - `@noarc fn osc_saw_aa*(phase: f32, dt: f32) -> f32`
  - `@noarc fn osc_pulse_aa*(phase: f32, duty: f32, dt: f32) -> f32`
  - `@noarc fn osc_noise_step*(lfsr: inout ui32) -> f32`

### `owift_synth.mixer` (`mixer.ow`)
- **상수 / 전역 변수:**
  - `let MAX_VOICES*: i32 = 64`
  - `let ECHO_MAX_SAMPLES*: i32 = 24000`
- **타입 (`object` / `class`):**
  - `object SynthMixer*`
    - `var sampleRate*: f32`
    - `var masterVol*: f32`
    - `var echoDelaySamples*: i32`
    - `var echoFeedback*: f32`
    - `var echoWet*: f32`
    - `var echoWriteIdx*: i32`
    - `var echoLpfL*: dsp.OnePoleLPF`
    - `var echoLpfR*: dsp.OnePoleLPF`
    - `var echoBufL*: @cArray<f32, 24000>`
    - `var echoBufR*: @cArray<f32, 24000>`
    - `var voices*: @cArray<dsp.Voice, 64>`
    - `var voicePeakL*: @cArray<f32, 64>`
    - `var voicePeakR*: @cArray<f32, 64>`
- **함수:**
  - `@noarc fn mixer_set_echo*(var m: @cPtr<SynthMixer>, delayMs: f32, feedback: f32, wet: f32, cutoffNorm: f32) -> void`
  - `@noarc fn mixer_init*(var m: @cPtr<SynthMixer>, sampleRate: f32) -> void`
  - `@noarc fn mixer_note_on*(var m: @cPtr<SynthMixer>, ch: i32, freq: f32, velocity: f32, wave: i32) -> void`
  - `@noarc fn mixer_note_on_inst*(var m: @cPtr<SynthMixer>, ch: i32, freq: f32, velocity: f32, inst: dsp.Instrument) -> void`
  - `@noarc fn mixer_note_off*(var m: @cPtr<SynthMixer>, ch: i32) -> void`
  - `@noarc fn mixer_set_channel_pan*(var m: @cPtr<SynthMixer>, ch: i32, pan: f32) -> void`
  - `@noarc fn mixer_set_channel_duty*(var m: @cPtr<SynthMixer>, ch: i32, duty: f32) -> void`
  - `@noarc fn mixer_set_channel_env*(var m: @cPtr<SynthMixer>, ch: i32, attack: f32, decay: f32, sustain: f32, release: f32) -> void`
  - `@noarc fn mixer_render*(var m: @cPtr<SynthMixer>, var outBuf: @cPtr<f32>, frames: i32, channels: i32) -> void`
  - `@noarc fn mixer_render_callback*(userData: @cPtr, outBuf: @cPtr, frames: i32, channels: i32) -> void`

### `owift_synth.presets` (`presets.ow`)
- **함수:**
  - `@noarc fn lead*() -> dsp.Instrument`
  - `@noarc fn flute*() -> dsp.Instrument`
  - `@noarc fn pad*() -> dsp.Instrument`
  - `@noarc fn bass*() -> dsp.Instrument`
  - `@noarc fn kick*() -> dsp.Instrument`
  - `@noarc fn snare*() -> dsp.Instrument`
  - `@noarc fn hihat*() -> dsp.Instrument`
  - `@noarc fn sfx_coin*() -> dsp.Instrument`
  - `@noarc fn sfx_magic*() -> dsp.Instrument`

### `owift_synth.bank` (`bank.ow`)
- **타입 (`object` / `class`):**
  - `class InstDef*`
    - `var name*: String = ""`
    - `var engine*: String = "chip"`
    - `var wave*: i32 = 0`
    - `var duty*: f32 = 0.5 as f32`
    - `var attack*: f32 = 0.008 as f32`
    - `var decay*: f32 = 0.12 as f32`
    - `var sustain*: f32 = 0.55 as f32`
    - `var rel*: f32 = 0.16 as f32`
    - `var pitchSweep*: f32 = 0.0 as f32`
    - `var algorithm*: i32 = 1`
    - `var feedback*: f32 = 0.1 as f32`
    - `var fmRatio*: [f32] = [1.0f32, 1.0f32, 2.0f32, 1.0f32]`
    - `var fmLevel*: [f32] = [0.8f32, 0.9f32, 0.5f32, 0.9f32]`
    - `var fmIndex*: [f32] = [0.35f32, 0.0f32, 0.25f32, 0.0f32]`
    - `var fmDecayMul*: [f32] = [0.9997f32, 0.9999f32, 0.9992f32, 0.99985f32]`
    - `var fmWave*: [i32] = [0, 0, 0, 0]`
    - `fn toChip*() -> dsp.Instrument`
    - `fn toFm*() -> dsp.FmPreset`
  - `class InstrumentBank*`
    - `var name*: String = "default"`
    - `var items*: [InstDef] = []`
    - `fn add*(inst: InstDef) -> void`
    - `fn count*() -> i64`
    - `fn find*(name: String) -> InstDef?`
- **함수:**
  - `fn make_chip_def*(name: String, inst: dsp.Instrument) -> InstDef`
  - `fn make_fm_def*(name: String, p: dsp.FmPreset) -> InstDef`
  - `fn default_bank*() -> InstrumentBank`
  - `fn inst_to_json*(inst: InstDef) -> json.JsonValue`
  - `fn inst_from_json*(obj: json.JsonValue) -> InstDef?`
  - `fn save_instrument*(path: String, inst: InstDef) -> (bool, NSError?)`
  - `fn load_instrument*(path: String) -> (InstDef?, NSError?)`
  - `fn save_bank*(path: String, ib: InstrumentBank) -> (bool, NSError?)`
  - `fn load_bank*(path: String) -> (InstrumentBank?, NSError?)`

### `owift_synth.engine` (`engine.ow`)
- **상수 / 전역 변수:**
  - `let SEQ_VOICE_COUNT*: i32 = 48`
- **함수:**
  - `fn init*() -> bool`
  - `fn reconfigure*(deviceId: i32, sampleRate: f32, bufferFrames: i32, bitDepth: i32) -> bool`
  - `fn shutdown*() -> void`
  - `fn seq_begin*() -> void`
  - `fn seq_add_event*(startBeat: f64, endBeat: f64, pitch: i32, trackIdx: i32, isFm: bool, vel01: f32, pan: f32, instName: String) -> void`
  - `fn seq_commit*() -> void`
  - `fn seq_set_track_mix*(trackIdx: i32, audible: bool, vol: f32) -> void`
  - `fn seq_set_transport*(playing: bool, looping: bool, bpm: f32, loopStart: f64, loopEnd: f64) -> void`
  - `fn seq_seek*(beat: f64) -> void`
  - `fn seq_get_playhead*() -> f64`
  - `fn seq_get_track_peaks*(isFm: bool, trackIdx: i32) -> (f32, f32)`
  - `fn note_on*(isFm: bool, ch: i32, midiNote: i32, vel01: f32, pan: f32, instName: String) -> void`
  - `fn note_off*(isFm: i32, ch: i32) -> void`
  - `fn all_notes_off*() -> void`
  - `fn set_master*(gain: f32) -> void`
  - `fn set_echo*(wet: f32, cutoff: f32) -> void`
  - `fn get_peaks*() -> (f32, f32)`
  - `fn get_voice_peaks*(isFm: bool, ch: i32) -> (f32, f32)`
  - `fn load_bank*(path: String) -> bool`

### `owift_synth.fm` (`fm.ow`)
- **상수 / 전역 변수:**
  - `let FM_MAX_VOICES*: i32 = 64`
  - `let FM_LUT_SIZE*: i32 = 1024`
  - `let FM_LUT_MASK*: i32 = 1023`
  - `let FM_WAVE_SINE*: i32 = 0`
  - `let FM_WAVE_HALF*: i32 = 1`
  - `let FM_WAVE_ABS*: i32 = 2`
  - `let FM_WAVE_QUARTER*: i32 = 3`
  - `let FM_ALG_SERIAL*: i32 = 0`
  - `let FM_ALG_STACK2*: i32 = 1`
  - `let FM_ALG_BRANCH*: i32 = 2`
  - `let FM_ALG_ADDITIVE*: i32 = 3`
- **타입 (`object` / `class`):**
  - `object FmSynth*`
    - `var sampleRate*: f32`
    - `var masterVol*: f32`
    - `var lut*: @cArray<f32, 1024>`
    - `var voices*: @cArray<dsp.FmVoice, 64>`
    - `var voicePeakL*: @cArray<f32, 64>`
    - `var voicePeakR*: @cArray<f32, 64>`
- **함수:**
  - `@noarc fn fm_init*(var s: @cPtr<FmSynth>, sampleRate: f32) -> void`
  - `@noarc fn fm_note_on*(var s: @cPtr<FmSynth>, ch: i32, freq: f32, velocity: f32, preset: dsp.FmPreset) -> void`
  - `@noarc fn fm_note_on_ptr*(var s: @cPtr<FmSynth>, ch: i32, freq: f32, velocity: f32, preset: inout dsp.FmPreset) -> void`
  - `@noarc fn fm_note_off*(var s: @cPtr<FmSynth>, ch: i32) -> void`
  - `@noarc fn fm_set_channel_pan*(var s: @cPtr<FmSynth>, ch: i32, pan: f32) -> void`
  - `@noarc fn fm_render*(var s: @cPtr<FmSynth>, var outBuf: @cPtr<f32>, frames: i32, channels: i32) -> void`
  - `@noarc fn fm_render_callback*(userData: @cPtr, outBuf: @cPtr, frames: i32, channels: i32) -> void`
  - `@noarc fn fm_preset_epiano*() -> dsp.FmPreset`
  - `@noarc fn fm_preset_brass*() -> dsp.FmPreset`
  - `@noarc fn fm_preset_bass*() -> dsp.FmPreset`
  - `@noarc fn fm_preset_bell*() -> dsp.FmPreset`
  - `@noarc fn fm_preset_organ*() -> dsp.FmPreset`

### `owift_synth.sequencer` (`sequencer.ow`)
- **타입 (`object` / `class`):**
  - `class NoteEvent*`
    - `var tick*: i32 = 0`
    - `var note*: i32 = 60`
    - `var duration*: i32 = 48`
    - `var velocity*: f32 = 0.8 as f32`
  - `class Track*`
    - `var name*: String = "Track"`
    - `var engine*: String = "chip"`
    - `var channel*: i32 = 0`
    - `var instrument*: String = "lead"`
    - `var volume*: f32 = 0.8 as f32`
    - `var pan*: f32 = 0.0 as f32`
    - `var mute*: bool = false`
    - `var solo*: bool = false`
    - `var notes*: [NoteEvent] = []`
    - `fn addNote*(tick: i32, note: i32, duration: i32, velocity: f32) -> void`
  - `class Song*`
    - `var title*: String = "Untitled"`
    - `var bpm*: f32 = 136.0 as f32`
    - `var ppq*: i32 = 96`
    - `var loopStart*: i32 = 0`
    - `var loopEnd*: i32 = 1536`
    - `var tracks*: [Track] = []`
    - `fn addTrack*(t: Track) -> void`
  - `class SongPlayer*`
    - `var song*: Song? = nil`
    - `var bank*: bnk.InstrumentBank? = nil`
    - `var playing*: bool = false`
    - `var looping*: bool = true`
    - `var currentTick*: f32 = 0.0 as f32`
    - `var lastTick*: i32 = -1`
    - `fn load*(song: Song, bank: bnk.InstrumentBank) -> void`
    - `fn reset*() -> void`
    - `fn play*() -> void`
    - `fn stop*() -> void`
    - `fn update*(dt: f32, var mixerPtr: @cPtr<mx.SynthMixer>, var fmPtr: @cPtr<fm.FmSynth>) -> i32`
- **함수:**
  - `fn save_song*(path: String, song: Song) -> (bool, NSError?)`
  - `fn load_song*(path: String) -> (Song?, NSError?)`

<!-- END AUTO-API -->
