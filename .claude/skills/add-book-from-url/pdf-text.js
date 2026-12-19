// Extract the text of a small PDF (e.g. a Springer Front Matter) inside the
// built-in browser, on a page of the same site, so the site's own session is
// used. Paste into javascript_tool after setting PDF_URL. Returns one string
// per content stream (roughly one per page), separated by "=====".
// Spaces between words are often lost and some symbols (σ, μ, ×) come out as
// control characters: restore them by hand and note guesses in review_notes.
const PDF_URL = '/content/pdf/bfm:ISBN/1'; // e.g. bfm:978-3-319-22750-4/1

const buf = new Uint8Array(await (await fetch(PDF_URL)).arrayBuffer());
const raw = new TextDecoder('latin1').decode(buf);

async function inflate(bytes) {
  for (const fmt of ['deflate', 'deflate-raw']) {
    try {
      const input = fmt === 'deflate-raw' ? bytes.slice(2) : bytes;
      const reader = new Blob([input]).stream()
        .pipeThrough(new DecompressionStream(fmt)).getReader();
      const chunks = [];
      try {
        for (;;) {
          const { done, value } = await reader.read();
          if (done) break;
          chunks.push(value);
        }
      } catch {} // trailing bytes after the deflate data: keep what we got
      if (chunks.length) return new TextDecoder('latin1').decode(await new Blob(chunks).arrayBuffer());
    } catch {}
  }
  return null;
}

function text(content) {
  let out = '';
  const ops = /\[(.*?)\]\s*TJ|\((.*?)(?<!\\)\)\s*Tj|(T\*|Td|TD|Tm)/gs;
  let m;
  while ((m = ops.exec(content))) {
    if (m[3]) { out += '\n'; continue; }
    const body = m[1] ?? '(' + m[2] + ')';
    const parts = /\(((?:\\.|[^\\)])*)\)|(-?\d+\.?\d*)/g;
    let p;
    while ((p = parts.exec(body))) {
      if (p[1] !== undefined) {
        out += p[1]
          .replace(/\\(\d{3})/g, (_, d) => String.fromCharCode(parseInt(d, 8)))
          .replace(/\\(.)/g, '$1');
      } else if (parseFloat(p[2]) < -250) {
        out += ' '; // a large kern is usually a word space
      }
    }
  }
  return out.replace(/\n\s*\n+/g, '\n');
}

const pages = [];
const streams = /stream\r?\n/g;
let s;
while ((s = streams.exec(raw))) {
  const start = s.index + s[0].length;
  const content = await inflate(buf.slice(start, raw.indexOf('endstream', start)));
  if (content && /\bBT\b/.test(content)) pages.push(text(content));
}
pages.join('\n=====\n');
