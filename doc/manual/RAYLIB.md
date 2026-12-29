# Raylib 래퍼 매뉴얼 (`doc/manual/RAYLIB.md`)

> **패키지 위치:** `libs/vendor/raylib/` (raylib 5.5 정적 라이브러리 내장, macOS 10.9+)  
> **자동 갱신:** `raylib` 모듈(`.ow`)의 공개 API(`*`)를 추가·수정한 뒤 `make docs`를 실행하면 하단 API 레퍼런스가 자동 업데이트됩니다.

---

## 1. 시작하기 (`owift.toml` 설정 불필요)

Owift는 `import raylib.<모듈>` 구문을 자동 탐색하여 `libs/vendor/raylib/`의 소스, `libraylib.a`, 필요한 macOS 프레임워크(`Cocoa`, `OpenGL`, `IOKit`, `CoreVideo`, `CoreAudio`, `AudioToolbox`)를 자동으로 병합·링크합니다.

```owift
import raylib.raylib as rl
import raylib.shapes as sh
import raylib.textures as tx
import raylib.text as txt
import raylib.audio as au
import raylib.models as m3
```

---

## 2. 사용 예시

### 2.1 기본 윈도우 + 도형 + 텍스트
```owift
import raylib.raylib as rl
import raylib.shapes as sh

fn main() -> void {
    rl.init_window(800, 500, "Owift + raylib");
    rl.set_target_fps(60);

    let bg = rl.rgb(22, 26, 38);
    let accent = rl.rgb(70, 175, 255);
    let white = rl.rgb(240, 245, 255);

    while !rl.window_should_close() {
        rl.begin_drawing();
        rl.clear_bg(bg);
        sh.draw_rect_rounded(40.0f32, 40.0f32, 220.0f32, 100.0f32, 0.25f32, 8, accent);
        rl.draw_text("Hello Owift!", 64, 78, 24, white);
        rl.end_drawing();
    }
    rl.close_window();
}
```

### 2.2 스프라이트(`Texture2D`) 로딩 및 좌우 반전
```owift
import raylib.raylib as rl

let white = rl.rgb(255, 255, 255);
if let tex = rl.load_texture("assets/wizard.png") {
    defer { tex.unload(); }
    var srcW: f32 = 32.0f32;
    if facingLeft { srcW = -32.0f32; }
    rl.draw_texture_pro(
        tex,
        0.0f32, 0.0f32, srcW, 32.0f32,
        px, py, 64.0f32, 64.0f32,
        32.0f32, 32.0f32, 0.0f32,
        white
    );
}
```

### 2.3 사운드 & BGM (`raylib.audio`, 내부 `miniaudio` 사용)
```owift
import raylib.audio as au

au.init_audio();
defer { au.close_audio(); }

if let sfx = au.load_sound("assets/hit.wav") {
    sfx.setVolume(0.7f32);
    sfx.play();
}
if let bgm = au.load_music("assets/theme.ogg") { // .xm / .mod 트래커도 지원
    bgm.setVolume(0.4f32);
    bgm.play();
    // 게임 루프 안에서 매 프레임 호출: bgm.update();
}
```

### 2.4 2D / 3D 카메라 (`raylib.models`)
```owift
import raylib.raylib as rl
import raylib.models as m3

let cam = m3.Camera3D(
    posX: 6.0f32, posY: 5.0f32, posZ: 8.0f32,
    targetX: 0.0f32, targetY: 0.0f32, targetZ: 0.0f32,
    upX: 0.0f32, upY: 1.0f32, upZ: 0.0f32,
    fovy: 45.0f32,
    projection: m3.CAMERA_PERSPECTIVE
);
m3.begin_mode_3d(cam);
m3.draw_cube(0.0f32, 0.5f32, 0.0f32, 1.0f32, 1.0f32, 1.0f32, rl.rgb(90, 180, 255));
m3.draw_grid(10, 1.0f32);
m3.end_mode_3d();
```

---

## 3. 테스트 및 참고 예제
- 모듈 단위 테스트: `./bin/owift test libs/vendor/raylib`
- 모듈화된 2D 마법사 데모: `examples/raylib_demo/` (`wizard.ow`, `coin.ow`, `effects.ow`, `sound.ow`, `main.ow` — `owift_synth` 실시간 BGM/SFX 연동, `owift.toml` 내 `[dependencies]`/`frameworks` 불필요)

---

## 4. API 레퍼런스 (자동 생성)

<!-- BEGIN AUTO-API -->

> 아래 API 목록은 `make docs` (`scripts/gen_lib_docs.py`)로 `libs/vendor/raylib/src/*.ow`에서 자동 생성됩니다.

### `raylib.raylib` (`raylib.ow`)
- **상수 / 전역 변수:**
  - `let KEY_SPACE*: i32 = 32`
  - `let KEY_ESCAPE*: i32 = 256`
  - `let KEY_ENTER*: i32 = 257`
  - `let KEY_RIGHT*: i32 = 262`
  - `let KEY_LEFT*: i32 = 263`
  - `let KEY_DOWN*: i32 = 264`
  - `let KEY_UP*: i32 = 265`
  - `let KEY_A*: i32 = 65`
  - `let KEY_D*: i32 = 68`
  - `let KEY_S*: i32 = 83`
  - `let KEY_W*: i32 = 87`
  - `let KEY_R*: i32 = 82`
- **타입 (`object` / `class`):**
  - `object RGBA*`
    - `var r*: i32`
    - `var g*: i32`
    - `var b*: i32`
    - `var a*: i32`
  - `class Texture*`
    - `fn width*() -> i32`
    - `fn height*() -> i32`
    - `fn isValid*() -> bool`
    - `fn unload*() -> void`
- **함수:**
  - `fn rgba*(r: i32, g: i32, b: i32, a: i32) -> RGBA`
  - `fn rgb*(r: i32, g: i32, b: i32) -> RGBA`
  - `fn init_window*(width: i32, height: i32, title: String) -> void`
  - `fn close_window*() -> void`
  - `fn window_should_close*() -> bool`
  - `fn set_target_fps*(fps: i32) -> void`
  - `fn begin_drawing*() -> void`
  - `fn end_drawing*() -> void`
  - `fn frame_time*() -> f32`
  - `fn fps*() -> i32`
  - `fn screen_width*() -> i32`
  - `fn screen_height*() -> i32`
  - `fn is_key_down*(key: i32) -> bool`
  - `fn is_key_pressed*(key: i32) -> bool`
  - `fn mouse_x*() -> i32`
  - `fn mouse_y*() -> i32`
  - `fn is_mouse_pressed*(button: i32) -> bool`
  - `fn clear_bg*(c: RGBA) -> void`
  - `fn draw_rect*(x: i32, y: i32, w: i32, h: i32, c: RGBA) -> void`
  - `fn draw_rect_lines*(x: i32, y: i32, w: i32, h: i32, c: RGBA) -> void`
  - `fn draw_circle*(cx: i32, cy: i32, radius: f32, c: RGBA) -> void`
  - `fn draw_line*(x1: i32, y1: i32, x2: i32, y2: i32, c: RGBA) -> void`
  - `fn draw_text*(text: String, x: i32, y: i32, fontSize: i32, c: RGBA) -> void`
  - `fn measure_text*(text: String, fontSize: i32) -> i32`
  - `fn draw_fps*(x: i32, y: i32) -> void`
  - `fn check_collision_circles*(x1: f32, y1: f32, r1: f32, x2: f32, y2: f32, r2: f32) -> bool`
  - `fn check_collision_recs*(x1: f32, y1: f32, w1: f32, h1: f32, x2: f32, y2: f32, w2: f32, h2: f32) -> bool`
  - `fn random_int*(minVal: i32, maxVal: i32) -> i32`
  - `fn load_texture*(path: String) -> Texture?`
  - `fn draw_texture*(tex: Texture, x: i32, y: i32, tint: RGBA) -> void`
  - `fn draw_texture_ex*(tex: Texture, x: f32, y: f32, rotation: f32, scale: f32, tint: RGBA) -> void`
  - `fn draw_texture_pro*( tex: Texture, srcX: f32, srcY: f32, srcW: f32, srcH: f32, dstX: f32, dstY: f32, dstW: f32, dstH: f32, originX: f32, originY: f32, rotation: f32, tint: RGBA ) -> void`

### `raylib.shapes` (`shapes.ow`)
- **함수:**
  - `fn draw_pixel*(x: i32, y: i32, c: rl.RGBA) -> void`
  - `fn draw_line_ex*(x1: f32, y1: f32, x2: f32, y2: f32, thick: f32, c: rl.RGBA) -> void`
  - `fn draw_line_bezier*(x1: f32, y1: f32, x2: f32, y2: f32, thick: f32, c: rl.RGBA) -> void`
  - `fn draw_circle_lines*(cx: i32, cy: i32, radius: f32, c: rl.RGBA) -> void`
  - `fn draw_circle_gradient*(cx: i32, cy: i32, radius: f32, inner: rl.RGBA, outer: rl.RGBA) -> void`
  - `fn draw_circle_sector*(cx: f32, cy: f32, radius: f32, startAngle: f32, endAngle: f32, segments: i32, c: rl.RGBA) -> void`
  - `fn draw_ellipse*(cx: i32, cy: i32, rx: f32, ry: f32, c: rl.RGBA) -> void`
  - `fn draw_ellipse_lines*(cx: i32, cy: i32, rx: f32, ry: f32, c: rl.RGBA) -> void`
  - `fn draw_ring*(cx: f32, cy: f32, innerR: f32, outerR: f32, startAngle: f32, endAngle: f32, segments: i32, c: rl.RGBA) -> void`
  - `fn draw_ring_lines*(cx: f32, cy: f32, innerR: f32, outerR: f32, startAngle: f32, endAngle: f32, segments: i32, c: rl.RGBA) -> void`
  - `fn draw_rect_gradient_v*(x: i32, y: i32, w: i32, h: i32, top: rl.RGBA, bottom: rl.RGBA) -> void`
  - `fn draw_rect_gradient_h*(x: i32, y: i32, w: i32, h: i32, left: rl.RGBA, right: rl.RGBA) -> void`
  - `fn draw_rect_lines_ex*(x: f32, y: f32, w: f32, h: f32, thick: f32, c: rl.RGBA) -> void`
  - `fn draw_rect_rounded*(x: f32, y: f32, w: f32, h: f32, roundness: f32, segments: i32, c: rl.RGBA) -> void`
  - `fn draw_rect_rounded_lines*(x: f32, y: f32, w: f32, h: f32, roundness: f32, segments: i32, c: rl.RGBA) -> void`
  - `fn draw_triangle*(x1: f32, y1: f32, x2: f32, y2: f32, x3: f32, y3: f32, c: rl.RGBA) -> void`
  - `fn draw_triangle_lines*(x1: f32, y1: f32, x2: f32, y2: f32, x3: f32, y3: f32, c: rl.RGBA) -> void`
  - `fn draw_poly*(cx: f32, cy: f32, sides: i32, radius: f32, rotation: f32, c: rl.RGBA) -> void`
  - `fn draw_poly_lines*(cx: f32, cy: f32, sides: i32, radius: f32, rotation: f32, thick: f32, c: rl.RGBA) -> void`
  - `fn check_point_rec*(px: f32, py: f32, x: f32, y: f32, w: f32, h: f32) -> bool`
  - `fn check_point_circle*(px: f32, py: f32, cx: f32, cy: f32, radius: f32) -> bool`
  - `fn check_circle_rec*(cx: f32, cy: f32, radius: f32, x: f32, y: f32, w: f32, h: f32) -> bool`

### `raylib.textures` (`textures.ow`)
- **상수 / 전역 변수:**
  - `let FILTER_POINT*: i32 = 0`
  - `let FILTER_BILINEAR*: i32 = 1`
  - `let FILTER_TRILINEAR*: i32 = 2`
  - `let WRAP_REPEAT*: i32 = 0`
  - `let WRAP_CLAMP*: i32 = 1`
- **타입 (`object` / `class`):**
  - `class Image*`
    - `fn isValid*() -> bool`
    - `fn width*() -> i32`
    - `fn height*() -> i32`
    - `fn resize*(newW: i32, newH: i32) -> void`
    - `fn flipHorizontal*() -> void`
    - `fn flipVertical*() -> void`
    - `fn crop*(x: f32, y: f32, w: f32, h: f32) -> void`
    - `fn exportTo*(path: String) -> bool`
    - `fn unload*() -> void`
  - `class RenderTexture*`
    - `fn isValid*() -> bool`
    - `fn begin*() -> void`
    - `fn end*() -> void`
    - `fn unload*() -> void`
- **함수:**
  - `fn load_image*(path: String) -> Image?`
  - `fn gen_image_color*(w: i32, h: i32, c: rl.RGBA) -> Image?`
  - `fn gen_image_checker*(w: i32, h: i32, checksX: i32, checksY: i32, c1: rl.RGBA, c2: rl.RGBA) -> Image?`
  - `fn load_texture_from_image*(img: Image) -> rl.Texture?`
  - `fn set_texture_filter*(tex: rl.Texture, filter: i32) -> void`
  - `fn set_texture_wrap*(tex: rl.Texture, wrap: i32) -> void`
  - `fn load_render_texture*(w: i32, h: i32) -> RenderTexture?`

### `raylib.text` (`text.ow`)
- **타입 (`object` / `class`):**
  - `class Font*`
    - `fn isValid*() -> bool`
    - `fn baseSize*() -> i32`
    - `fn unload*() -> void`
- **함수:**
  - `fn load_font*(path: String) -> Font?`
  - `fn load_font_ex*(path: String, fontSize: i32) -> Font?`
  - `fn draw_text_ex*(font: Font, text: String, x: f32, y: f32, fontSize: f32, spacing: f32, c: rl.RGBA) -> void`
  - `fn draw_text_pro*(font: Font, text: String, x: f32, y: f32, originX: f32, originY: f32, rotation: f32, fontSize: f32, spacing: f32, c: rl.RGBA) -> void`
  - `fn measure_text_ex*(font: Font, text: String, fontSize: f32, spacing: f32) -> (f32, f32)`

### `raylib.audio` (`audio.ow`)
- **타입 (`object` / `class`):**
  - `class Sound*`
    - `fn isValid*() -> bool`
    - `fn play*() -> void`
    - `fn stop*() -> void`
    - `fn pause*() -> void`
    - `fn resume*() -> void`
    - `fn isPlaying*() -> bool`
    - `fn setVolume*(vol: f32) -> void`
    - `fn setPitch*(pitch: f32) -> void`
    - `fn setPan*(pan: f32) -> void`
    - `fn unload*() -> void`
  - `class Music*`
    - `fn isValid*() -> bool`
    - `fn play*() -> void`
    - `fn stop*() -> void`
    - `fn pause*() -> void`
    - `fn resume*() -> void`
    - `fn update*() -> void`
    - `fn isPlaying*() -> bool`
    - `fn setVolume*(vol: f32) -> void`
    - `fn setPitch*(pitch: f32) -> void`
    - `fn setPan*(pan: f32) -> void`
    - `fn timeLength*() -> f32`
    - `fn timePlayed*() -> f32`
    - `fn seek*(pos: f32) -> void`
    - `fn unload*() -> void`
- **함수:**
  - `fn init_audio*() -> void`
  - `fn close_audio*() -> void`
  - `fn is_audio_ready*() -> bool`
  - `fn set_master_volume*(vol: f32) -> void`
  - `fn load_sound*(path: String) -> Sound?`
  - `fn load_music*(path: String) -> Music?`

### `raylib.models` (`models.ow`)
- **상수 / 전역 변수:**
  - `let CAMERA_PERSPECTIVE*: i32 = 0`
  - `let CAMERA_ORTHOGRAPHIC*: i32 = 1`
- **타입 (`object` / `class`):**
  - `object Camera2D*`
    - `var offsetX*: f32`
    - `var offsetY*: f32`
    - `var targetX*: f32`
    - `var targetY*: f32`
    - `var rotation*: f32`
    - `var zoom*: f32`
  - `object Camera3D*`
    - `var posX*: f32`
    - `var posY*: f32`
    - `var posZ*: f32`
    - `var targetX*: f32`
    - `var targetY*: f32`
    - `var targetZ*: f32`
    - `var upX*: f32`
    - `var upY*: f32`
    - `var upZ*: f32`
    - `var fovy*: f32`
    - `var projection*: i32`
- **함수:**
  - `fn begin_mode_2d*(cam: Camera2D) -> void`
  - `fn end_mode_2d*() -> void`
  - `fn begin_mode_3d*(cam: Camera3D) -> void`
  - `fn end_mode_3d*() -> void`
  - `fn draw_line_3d*(x1: f32, y1: f32, z1: f32, x2: f32, y2: f32, z2: f32, c: rl.RGBA) -> void`
  - `fn draw_point_3d*(x: f32, y: f32, z: f32, c: rl.RGBA) -> void`
  - `fn draw_cube*(x: f32, y: f32, z: f32, w: f32, h: f32, len: f32, c: rl.RGBA) -> void`
  - `fn draw_cube_wires*(x: f32, y: f32, z: f32, w: f32, h: f32, len: f32, c: rl.RGBA) -> void`
  - `fn draw_sphere*(x: f32, y: f32, z: f32, radius: f32, c: rl.RGBA) -> void`
  - `fn draw_sphere_wires*(x: f32, y: f32, z: f32, radius: f32, rings: i32, slices: i32, c: rl.RGBA) -> void`
  - `fn draw_cylinder*(x: f32, y: f32, z: f32, rTop: f32, rBot: f32, h: f32, slices: i32, c: rl.RGBA) -> void`
  - `fn draw_cylinder_wires*(x: f32, y: f32, z: f32, rTop: f32, rBot: f32, h: f32, slices: i32, c: rl.RGBA) -> void`
  - `fn draw_plane*(cx: f32, cy: f32, cz: f32, sx: f32, sz: f32, c: rl.RGBA) -> void`
  - `fn draw_grid*(slices: i32, spacing: f32) -> void`

<!-- END AUTO-API -->
