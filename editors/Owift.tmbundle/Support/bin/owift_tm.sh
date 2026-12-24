#!/usr/bin/env bash
set -uo pipefail

ACTION="${1:-run}"

# Ensure common macOS toolchains are on PATH when launched from GUI TextMate
export PATH="/usr/local/owift/bin:$HOME/.owift/bin:$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin:$HOME/go/bin:$PATH"

html_escape() {
	perl -pe 's/&/&amp;/g; s/</&lt;/g; s/>/&gt;/g; s/"/&quot;/g;'
}

find_project_root() {
	local dir="${TM_DIRECTORY:-}"
	if [[ -z "$dir" && -n "${TM_FILEPATH:-}" ]]; then
		dir="$(dirname "$TM_FILEPATH")"
	fi
	if [[ -z "$dir" ]]; then
		dir="${TM_PROJECT_DIRECTORY:-$PWD}"
	fi

	local cur="$dir"
	while [[ "$cur" != "/" && -n "$cur" ]]; do
		if [[ -f "$cur/owift.toml" ]]; then
			echo "$cur"
			return 0
		fi
		cur="$(dirname "$cur")"
	done
	return 1
}

find_owift() {
	local search_dir="${1:-$PWD}"
	if [[ -n "${TM_OWIFT:-}" && -x "$TM_OWIFT" ]]; then
		echo "$TM_OWIFT"
		return 0
	fi
	if command -v owift >/dev/null 2>&1; then
		command -v owift
		return 0
	fi
	local cur="$search_dir"
	while [[ "$cur" != "/" && -n "$cur" ]]; do
		if [[ -x "$cur/bin/owift" ]]; then
			echo "$cur/bin/owift"
			return 0
		fi
		cur="$(dirname "$cur")"
	done
	if [[ -n "${TM_PROJECT_DIRECTORY:-}" && -x "$TM_PROJECT_DIRECTORY/bin/owift" ]]; then
		echo "$TM_PROJECT_DIRECTORY/bin/owift"
		return 0
	fi
	return 1
}

PROJECT_ROOT="$(find_project_root || true)"
if [[ -n "$PROJECT_ROOT" ]]; then
	MODE="project"
	WORK_DIR="$PROJECT_ROOT"
	TARGET_ARG=""
	TARGET_LABEL="$(basename "$PROJECT_ROOT") (owift.toml)"
else
	MODE="single"
	if [[ -z "${TM_FILEPATH:-}" ]]; then
		echo "<html><body><pre style='color:#c00'>Error: Save the file or open a project with owift.toml first.</pre></body></html>"
		exit 1
	fi
	WORK_DIR="${TM_DIRECTORY:-$(dirname "$TM_FILEPATH")}"
	TARGET_ARG="$TM_FILEPATH"
	TARGET_LABEL="$(basename "$TM_FILEPATH")"
fi

OWIFT_BIN="$(find_owift "$WORK_DIR" || true)"

case "$ACTION" in
	run)          TITLE="Owift Run" ;;
	build)        TITLE="Owift Build" ;;
	build-release) TITLE="Owift Build (Release)" ;;
	run-app)      TITLE="Owift Build &amp; Run App" ;;
	check)        TITLE="Owift Check" ;;
	test)         TITLE="Owift Test" ;;
	fmt)          TITLE="Owift Format" ;;
	clean)        TITLE="Owift Clean" ;;
	*)            TITLE="Owift" ;;
esac

cat <<EOF
<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<title>${TITLE}</title>
<style>
  :root { color-scheme: light dark; }
  body {
    font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", sans-serif;
    margin: 0;
    padding: 16px;
    background: #ffffff;
    color: #1d1d1f;
  }
  .header {
    display: flex;
    justify-content: space-between;
    align-items: baseline;
    margin-bottom: 10px;
  }
  h1 { font-size: 15px; margin: 0; font-weight: 600; }
  .meta {
    font-size: 12px;
    color: #6e6e73;
    padding-bottom: 10px;
    margin-bottom: 12px;
    border-bottom: 1px solid #d2d2d7;
  }
  .owift-output {
    font-family: "SF Mono", Menlo, Monaco, Consolas, monospace;
    font-size: 12px;
    line-height: 1.5;
    margin: 0;
    padding: 12px;
    background: #f5f5f7;
    color: #1d1d1f;
    border: 1px solid #e5e5ea;
    border-radius: 6px;
    white-space: pre-wrap;
    word-break: break-word;
  }
  .line-err { color: #d70015; font-weight: 600; }
  .line-warn { color: #b25000; }
  .footer {
    margin-top: 10px;
    font-size: 12px;
    font-weight: 600;
  }
  .ok { color: #248a3d; }
  .err { color: #d70015; }
  a { color: #0066cc; text-decoration: underline; }
  @media (prefers-color-scheme: dark) {
    body { background: #1e1e1e !important; color: #f2f2f7 !important; }
    .meta { color: #a1a1a6; border-bottom-color: #38383a; }
    .owift-output { background: #141414; color: #f2f2f7; border-color: #38383a; }
    .line-err { color: #ff6961; }
    .line-warn { color: #ffd60a; }
    .ok { color: #32d74b; }
    .err { color: #ff453a; }
    a { color: #64d2ff; }
  }
</style>
</head>
<body>
  <div class="header">
    <h1>${TITLE}</h1>
  </div>
  <div class="meta">Target: <code>$(printf '%s' "$TARGET_LABEL" | html_escape)</code> &middot; Dir: <code>$(printf '%s' "$WORK_DIR" | html_escape)</code></div>
  <div class="owift-output">
EOF

if [[ -z "$OWIFT_BIN" ]]; then
	cat <<EOF
<span class="line-err">owift binary not found.</span>
Searched PATH, ~/go/bin/owift, and ancestor bin/owift directories.
Set TM_OWIFT in TextMate Preferences &rarr; Variables to point to your owift binary.
</div>
  <div class="footer err">Failed (owift not found)</div>
</body>
</html>
EOF
	exit 1
fi

cd "$WORK_DIR" || exit 1

CMD=("$OWIFT_BIN")
case "$ACTION" in
	run)
		CMD+=("run")
		[[ -n "$TARGET_ARG" ]] && CMD+=("$TARGET_ARG")
		;;
	build)
		CMD+=("build")
		[[ -n "$TARGET_ARG" ]] && CMD+=("$TARGET_ARG")
		;;
	build-release)
		CMD+=("build" "--release")
		[[ -n "$TARGET_ARG" ]] && CMD+=("$TARGET_ARG")
		;;
	run-app)
		CMD+=("build" "--app")
		[[ -n "$TARGET_ARG" ]] && CMD+=("$TARGET_ARG")
		;;
	check)
		CMD+=("check")
		[[ -n "$TARGET_ARG" ]] && CMD+=("$TARGET_ARG")
		;;
	test)
		CMD+=("test")
		[[ -n "$TARGET_ARG" ]] && CMD+=("$TARGET_ARG")
		;;
	fmt)
		CMD+=("fmt")
		[[ -n "$TARGET_ARG" ]] && CMD+=("$TARGET_ARG")
		;;
	clean)
		CMD+=("clean")
		;;
	*)
		echo "Unknown action: $ACTION"
		exit 1
		;;
esac

export WORK_DIR
TMP_OUT="$(mktemp -t owift_tm_out)"
trap 'rm -f "$TMP_OUT"' EXIT

# Stream output with unbuffered HTML escaping and txmt:// error links
"${CMD[@]}" 2>&1 | tee "$TMP_OUT" | perl -pe '
  BEGIN { $| = 1; $wd = $ENV{"WORK_DIR"} // ""; }
  s/&/&amp;/g;
  s/</&lt;/g;
  s/>/&gt;/g;
  s{((?:[A-Za-z0-9_./~-]+\.ow)):(\d+)(?::(\d+))?}{
    my ($f, $l, $c) = ($1, $2, $3 // 1);
    my $abs = ($f =~ m{^/}) ? $f : "$wd/$f";
    $abs =~ s/([^A-Za-z0-9_.~\/-])/sprintf("%%%02X", ord($1))/ge;
    "<a href=\"txmt://open?url=file://$abs&line=$l&column=$c\">$f:$l" . (defined $3 ? ":$3" : "") . "</a>"
  }ge;
  if (/\berror\b/i) {
    $_ = "<span class=\"line-err\">$_</span>";
  } elsif (/\bwarning\b/i) {
    $_ = "<span class=\"line-warn\">$_</span>";
  }
'
STATUS="${PIPESTATUS[0]}"

if [[ "$ACTION" == "run-app" && "$STATUS" -eq 0 ]]; then
	APP_PATH="$(sed -n 's/^Built: //p' "$TMP_OUT" | tail -n 1)"
	if [[ -n "$APP_PATH" ]]; then
		echo "Opening: $(printf '%s' "$APP_PATH" | html_escape)"
		open "$APP_PATH" || STATUS=$?
	else
		echo "<span class=\"line-warn\">Could not determine .app bundle path from build output.</span>"
	fi
fi

echo "</div>"
if [[ "$STATUS" -eq 0 ]]; then
	echo "<div class=\"footer ok\">Succeeded (exit 0)</div>"
else
	echo "<div class=\"footer err\">Failed (exit ${STATUS})</div>"
fi
echo "</body></html>"
exit 0
