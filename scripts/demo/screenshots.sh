#!/bin/sh
# Rebuild docs/screenshots from a throwaway demo library. Needs Google Chrome.
# The PDF page needs any public-domain PDF: by default FIPS 203 from
# https://doi.org/10.6028/NIST.FIPS.203, passed as the first argument.
set -eu
cd "$(dirname "$0")/../.."
pdf=${1:-$HOME/Books/NIST.FIPS.203.pdf}
chrome=${CHROME:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}
port=7898
work=$(mktemp -d)
pid=
browser=
debug=9333
trap 'for p in $pid $browser; do kill "$p" 2>/dev/null; done; sleep 1; rm -rf "$work"' EXIT

# Nothing of the real configuration, catalog or cache is used.
export XDG_CONFIG_HOME="$work/config" XDG_DATA_HOME="$work/data" XDG_CACHE_HOME="$work/cache"
export BOOKSHELF_DB="$work/demo.db" BOOKSHELF_EMBED_MODEL=off
mkdir -p "$XDG_CONFIG_HOME/bookshelf" "$work/pdf" docs/screenshots
cp "$pdf" "$work/pdf/NIST.FIPS.203.pdf"
printf 'pdf_root = "%s"\npapers_root = "%s"\n' "$work/pdf" "$work/pdf" >"$XDG_CONFIG_HOME/bookshelf/config.toml"

go build -o "$work/bookshelf" ./cmd/bookshelf
go run ./scripts/demo -db "$BOOKSHELF_DB"
command -v pdftotext >/dev/null && "$work/bookshelf" index-pages >/dev/null
"$work/bookshelf" serve --addr 127.0.0.1:$port --no-covers >"$work/serve.log" 2>&1 &
pid=$!
sleep 2

base=http://127.0.0.1:$port
id() { "$work/bookshelf" list --json | python3 -I -c 'import json,sys
d=json.load(sys.stdin); d=d if isinstance(d,list) else d["books"]
print(next(b["id"] for b in d if b["title"]==sys.argv[1]))' "$1"; }
book=$(id "Designing Data-Intensive Applications")
paper=$("$work/bookshelf" papers --json | python3 -I -c 'import json,sys
d=json.load(sys.stdin); d=d if isinstance(d,list) else d.get("papers", d.get("books"))
print(next(b["id"] for b in d if b["title"].startswith("FIPS")))')
path=$(curl -sf $base/api/paths | python3 -I -c 'import json,sys; print(json.load(sys.stdin)["paths"][0]["id"])')

"$chrome" --headless=new --hide-scrollbars --user-data-dir="$work/chrome" \
	--remote-debugging-port=$debug about:blank >"$work/chrome.log" 2>&1 &
browser=$!
sleep 3

scroll() { printf "document.querySelectorAll('%s').forEach(e=>e.open=true);document.querySelector('%s').scrollIntoView();window.scrollBy(0,-20)" "$1" "$2"; }
node scripts/demo/capture.mjs $debug $base docs/screenshots "[
 {\"name\":\"library\",\"hash\":\"#/\"},
 {\"name\":\"reading\",\"hash\":\"#/reading\"},
 {\"name\":\"quiz\",\"hash\":\"#/book/$book?quizzes\",\"script\":\"$(scroll .quiz '#quizzes')\"},
 {\"name\":\"book\",\"hash\":\"#/book/$book\",\"script\":\"$(scroll '.toc details' '.toc')\"},
 {\"name\":\"path\",\"hash\":\"#/path/$path\"},
 {\"name\":\"graph\",\"hash\":\"#/graph?area=computer-science\",\"wait\":9000},
 {\"name\":\"search\",\"hash\":\"#/search?q=encapsulation\"},
 {\"name\":\"pdf\",\"hash\":\"#/pdf/$paper?page=11\",\"wait\":5000}
]"
d=docs/screenshots
go run ./scripts/demo/gif -o $d/tour.gif $d/library.png $d/reading.png $d/book.png \
	$d/quiz.png $d/path.png $d/graph.png $d/search.png $d/pdf.png
echo "Screenshots in $d"
