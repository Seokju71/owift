#!/usr/bin/env python3
"""Auto-sync exported (*) Owift API sections into library manuals.

Scans `.ow` files (excluding `*_test.ow` and `*_raw.ow`) and replaces the
content between `<!-- BEGIN AUTO-API -->` and `<!-- END AUTO-API -->` markers.
Usage:
    python3 scripts/gen_lib_docs.py
    make docs
"""

from pathlib import Path
import re

ROOT = Path(__file__).resolve().parent.parent
BEGIN = "<!-- BEGIN AUTO-API -->"
END = "<!-- END AUTO-API -->"

TARGETS = [
    ("libs/vendor/raylib/src", "raylib", "doc/manual/RAYLIB.md", ["raylib", "shapes", "textures", "text", "audio", "models"]),
    ("libs/user/owift_synth/src", "owift_synth", "doc/manual/OWIFT_SYNTH.md", ["dsp", "mixer", "presets"]),
]

RE_TYPE = re.compile(r"^(object|class|enum|protocol)\s+([A-Za-z_][A-Za-z0-9_]*)\*")
RE_FN = re.compile(r"^((?:@noarc\s+|mutating\s+|override\s+)*fn\s+[A-Za-z_][A-Za-z0-9_]*\*(?:\s*\(.*|\s*$))")
RE_LET = re.compile(r"^((?:let|var)\s+[A-Za-z_][A-Za-z0-9_]*\*[^;]*);")


def extract_api(path: Path) -> dict:
    lines = path.read_text(encoding="utf-8").splitlines()
    consts = []
    types = []  # list of (header, [members])
    funcs = []

    depth = 0
    cur_type = None
    in_objc = False
    objc_depth = 0
    i = 0

    while i < len(lines):
        raw = lines[i]
        s = raw.strip()

        if in_objc:
            objc_depth += s.count("{") - s.count("}")
            if objc_depth <= 0:
                in_objc = False
                objc_depth = 0
            i += 1
            continue

        if s.startswith("@objc") and "{" in s:
            objc_depth = s.count("{") - s.count("}")
            if objc_depth > 0:
                in_objc = True
            i += 1
            continue

        if not s or s.startswith("//"):
            i += 1
            continue

        if depth == 0:
            m_type = RE_TYPE.match(s)
            if m_type:
                kind, name = m_type.group(1), m_type.group(2)
                cur_type = (f"{kind} {name}*", [])
                types.append(cur_type)
            elif RE_LET.match(s):
                consts.append(RE_LET.match(s).group(1).strip())
            elif RE_FN.match(s):
                sig = s
                while "{" not in sig and ";" not in sig and i + 1 < len(lines):
                    i += 1
                    sig += " " + lines[i].strip()
                sig = sig.split("{", 1)[0].strip()
                sig = re.sub(r"\s+", " ", sig)
                funcs.append(sig)
        elif depth == 1 and cur_type is not None:
            if RE_LET.match(s):
                cur_type[1].append(RE_LET.match(s).group(1).strip())
            elif RE_FN.match(s):
                sig = s
                while "{" not in sig and ";" not in sig and i + 1 < len(lines):
                    i += 1
                    sig += " " + lines[i].strip()
                sig = sig.split("{", 1)[0].strip()
                sig = re.sub(r"\s+", " ", sig)
                cur_type[1].append(sig)

        depth += s.count("{") - s.count("}")
        if depth <= 0:
            depth = 0
            cur_type = None
        i += 1

    return {"consts": consts, "types": types, "funcs": funcs}


def render_markdown(src_dir: Path, pkg_name: str, preferred_order: list[str]) -> str:
    ow_files = [
        p for p in sorted(src_dir.glob("*.ow"))
        if not p.name.endswith("_test.ow") and not p.name.endswith("_raw.ow")
    ]
    order_map = {name: idx for idx, name in enumerate(preferred_order)}
    ow_files.sort(key=lambda p: (order_map.get(p.stem, 999), p.stem))

    out = [BEGIN, ""]
    out.append(f"> 아래 API 목록은 `make docs` (`scripts/gen_lib_docs.py`)로 `{src_dir.relative_to(ROOT).as_posix()}/*.ow`에서 자동 생성됩니다.")
    out.append("")

    for f in ow_files:
        mod = f.stem
        api = extract_api(f)
        if not api["consts"] and not api["types"] and not api["funcs"]:
            continue
        out.append(f"### `{pkg_name}.{mod}` (`{f.name}`)")
        if api["consts"]:
            out.append("- **상수 / 전역 변수:**")
            for c in api["consts"]:
                out.append(f"  - `{c}`")
        if api["types"]:
            out.append("- **타입 (`object` / `class`):**")
            for tname, members in api["types"]:
                out.append(f"  - `{tname}`")
                for mem in members:
                    out.append(f"    - `{mem}`")
        if api["funcs"]:
            out.append("- **함수:**")
            for fn in api["funcs"]:
                out.append(f"  - `{fn}`")
        out.append("")

    out.append(END)
    return "\n".join(out)


def update_doc(doc_path: Path, block: str) -> None:
    text = doc_path.read_text(encoding="utf-8")
    if BEGIN not in text or END not in text:
        raise SystemExit(f"Missing {BEGIN} / {END} markers in {doc_path}")
    start = text.index(BEGIN)
    end = text.index(END) + len(END)
    updated = text[:start] + block + text[end:]
    doc_path.write_text(updated, encoding="utf-8")
    print(f"Updated {doc_path.relative_to(ROOT)}")


def main() -> None:
    for src_rel, pkg_name, doc_rel, order in TARGETS:
        block = render_markdown(ROOT / src_rel, pkg_name, order)
        update_doc(ROOT / doc_rel, block)


if __name__ == "__main__":
    main()
