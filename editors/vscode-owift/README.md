# owift Language Support for VS Code

`.ow` (owift) 소스 파일의 문법 강조, 괄호 자동 닫기, 주석 토글(`⌘/`), 코드 스니펫을 제공하는 VS Code 확장입니다.

## 주요 기능
- **선언/식별자 구분:** `func`, `class`, `enum`, `let`/`var`, `weak` 선언 및 호출부 색상 분리
- **제어문/예약어 강조:** `if`/`else`, `for`/`in`, `break`/`continue`, `return`, `import`, `self`/`super`, `true`/`false`/`nil`
- **문자열 보간 & 탈출구 강조:** `"value=${expr}"` 내부 표현식 및 `@objc { ... }` 블록 내부의 `$심볼` 보간 하이라이팅
- **Cocoa 타입/함수 강조:** `NS*`, `CG*`, `CF*` 클래스, `Selector`, `NSMakeRect`, `print` 등
- **스니펫:** `func`, `class`, `for`, `forin`, `objc`, `cocoaapp`

## 설치 방법 (로컬 즉시 적용, Node/npm 불필요)

터미널에서 아래 명령어 한 줄로 VS Code 확장 폴더에 심볼릭 링크(또는 복사)를 걸고 VS Code를 재시작(`Developer: Reload Window`)하면 바로 적용됩니다.

```bash
# VS Code
ln -sfn "$(pwd)/editors/vscode-owift" "$HOME/.vscode/extensions/owift-language"

# (참고) Cursor / Antigravity 등 다른 VS Code 기반 에디터에 복사할 경우:
# cp -R editors/vscode-owift "$HOME/.vscode/extensions/owift-language"
```

## `.vsix` 패키지로 배포하고 싶을 때 (선택)
```bash
cd editors/vscode-owift
npx @vscode/vsce package
code --install-extension owift-language-0.1.0.vsix
```
