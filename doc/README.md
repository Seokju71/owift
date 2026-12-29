# Owift 문서 인덱스 (`doc/README.md`)

> **기준 버전:** Owift **v0.4.0** (`owiftc 0.4.0-selfhosted`)  
> 이 문서는 `doc/` 내부 문서를 역할별로 분류한 마스터 인덱스입니다. 기존 `roadmap/`·`improvements/` 7개 문서는 [ROADMAP.md](ROADMAP.md)로, `spec/` 3개 문서는 [SPEC.md](SPEC.md)로 통합되었습니다.

---

## 디렉터리 구조

```text
doc/
├── README.md                          # 문서 분류 안내 (현재 파일)
├── SPEC.md                            # 통합 언어 명세서 · 모듈 별칭 · Cocoa 호환성 스펙
├── ROADMAP.md                         # 통합 로드맵 · 완료 마일스톤 · 개선 내역 · Non-Goals
└── manual/                            # 사용자 매뉴얼 & 라이브러리 API 레퍼런스
    ├── MANUAL.md
    ├── CORE_LIBS.md
    ├── RAYLIB.md
    ├── OWIFT_SYNTH.md
    ├── OWIFT_STUDIO_GUIDE.md
    ├── SELF_HOSTING_GUIDE.md
    └── WRAPPING_GUIDE.md
```

---

## 문서 목록 및 상태

### 1. 통합 스펙 & 로드맵
- [SPEC.md](SPEC.md) — v0.4.0 통합 언어 명세서 & AI 참조 스펙 (모듈 별칭 v1.0 및 `cocoa_ui` macOS 10.9+ 호환성 규칙 포함)
- [ROADMAP.md](ROADMAP.md) — 남은 과제(`owiftc` 2~4단계), 완료된 마일스톤(P0~P5, 래퍼 7종, 셀프 호스팅, Apple Silicon 지원), `@objc` 축소 성과, Non-Goals

### 2. 사용자 매뉴얼 (`manual/`)
- [x] [MANUAL.md](manual/MANUAL.md) — Owift v0.4.0 문법 매뉴얼, CLI, AI 코딩 체크리스트
- [x] [CORE_LIBS.md](manual/CORE_LIBS.md) — `libs/core/` 표준 라이브러리(`std.*`) 및 프레임워크 래퍼 API 레퍼런스
- [x] [RAYLIB.md](manual/RAYLIB.md) — `libs/vendor/raylib/` 2D/3D 게임 래퍼 매뉴얼 (`make docs` 자동 갱신)
- [x] [OWIFT_SYNTH.md](manual/OWIFT_SYNTH.md) — `libs/user/owift_synth/` `@noarc` 64보이스 칩튠(PolyBLEP AA) + 64보이스 4-OP LUT FM(총 128보이스) + 샘플-정확 시퀀서 매뉴얼 (`make docs` 자동 갱신)
- [x] [OWIFT_STUDIO_GUIDE.md](manual/OWIFT_STUDIO_GUIDE.md) — 별도 프로젝트에서 `owift_synth`용 큐베이스 스타일 시퀀서를 만들 때 AI에 전달할 가이드
- [x] [SELF_HOSTING_GUIDE.md](manual/SELF_HOSTING_GUIDE.md) — `owiftc 0.4.0-selfhosted` 부트스트랩(Stage 0 → 1 → 2 → 3) 및 CLI 사용 가이드
- [x] [WRAPPING_GUIDE.md](manual/WRAPPING_GUIDE.md) — 프레임워크 / C 라이브러리 래핑 가이드
