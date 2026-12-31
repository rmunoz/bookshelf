// bookshelf web UI: a read-only view of the catalog. Hash routes:
//   #/, #/library            library (?area=&topic=&level=&format=&sort=added)
//   #/reading                books in progress, log and recent notes
//   #/review                 books flagged for review and what they miss
//   #/book/<id>              book page
//   #/graph                  library graph (?area=&topic=&mode=topics|books)
//   #/search?q=              full-text search
//   #/wishlist?publisher=    books to maybe buy
//   #/papers                 scientific papers
//   #/paths, #/path/<id>     saved learning paths and their progress
import { renderGraph, legend, RELATION_KINDS } from "./graph.js";

const app = document.getElementById("app");
const state = { config: null, taxonomy: null, topics: new Map(), areas: new Map(), graph: null };

// ---------- helpers

const esc = (s) =>
  String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);

// html`...` escapes interpolated values; nest with raw() for trusted markup.
const RAW = Symbol("raw");
const raw = (s) => ({ [RAW]: s });
function html(strings, ...vals) {
  let out = strings[0];
  vals.forEach((v, i) => {
    const part = Array.isArray(v) ? v.map((x) => (x?.[RAW] ?? esc(x))).join("") : v?.[RAW] ?? esc(v);
    out += part + strings[i + 1];
  });
  return raw(out);
}
const show = (markup) => { app.innerHTML = markup[RAW]; };

async function api(path) {
  const res = await fetch(`/api/${path}`);
  const body = await res.json();
  if (!res.ok) throw new Error(body.error || res.statusText);
  return body;
}

function query(params) {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) if (v) q.set(k, v);
  const s = q.toString();
  return s ? `?${s}` : "";
}

const plural = (n, w) => `${n} ${w}${n === 1 ? "" : "s"}`;
const areaName = (slug) => state.areas.get(slug)?.name ?? slug;
const topicName = (slug) => state.topics.get(slug)?.name ?? slug;
const areaColor = (slug) => `var(--area-${slug}, var(--area-nonfiction))`;
const relLabel = (k) => k.replace("_", "-");
const READING = { want: "☆ want to read", reading: "◐ reading", finished: "✓ finished", abandoned: "✕ abandoned", reference: "⌕ reference" };
const stars = (n) => (n ? "★".repeat(n) + "☆".repeat(5 - n) : "");
function readingDates(r) {
  if (r.started_on && r.finished_on) return `${r.started_on} → ${r.finished_on}`;
  if (r.started_on) return `since ${r.started_on}`;
  return r.finished_on || "";
}
const fmtDate = (iso) => new Date(iso).toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric" });

function topicPath(slug) {
  const out = [];
  for (let t = state.topics.get(slug); t; t = state.topics.get(t.parent)) out.unshift(t);
  return out;
}

async function loadTaxonomy() {
  const [config, tax] = await Promise.all([api("config"), api("taxonomy")]);
  state.config = config;
  document.getElementById("version").textContent = config.version;
  state.taxonomy = tax;
  state.areas = new Map(tax.areas.map((a) => [a.slug, a]));
  state.topics.clear();
  const walk = (ts) => ts.forEach((t) => { state.topics.set(t.slug, t); walk(t.children || []); });
  walk(tax.topics);
}

// Total books under a topic, subtopics included (books may repeat).
function topicTotal(t) {
  return (t.books || 0) + (t.children || []).reduce((n, c) => n + topicTotal(c), 0);
}

// ---------- covers

function cover(b, large = false) {
  const authors = (b.authors || []).map((a) => a.name ?? a).join(", ");
  const drawn = html`<div class="drawn"><div><div class="t">${b.title}</div><div class="rule"></div></div><div class="a">${authors}</div></div>`;
  const img = state.config?.covers && b.isbn13
    ? html`<img loading="lazy" alt="" src="/api/covers/${b.isbn13}?size=${large ? "L" : "M"}" onerror="this.remove()">`
    : raw("");
  return html`<div class="cover${large ? " large" : ""}" style="--c:${raw(areaColor(b.area))}">${drawn}${img}</div>`;
}

function card(b, extra = raw("")) {
  return html`<a class="card" href="#/book/${b.id}">
    ${cover(b)}
    <div class="title">${b.title}</div>
    <div class="authors">${b.authors.join(", ")}</div>
    <div class="row">${b.published_year || ""}${b.level ? html` <span class="badge">${b.level}</span>` : ""}${b.reading ? html` <span class="badge reading-${b.reading}">${READING[b.reading]}</span>` : ""}${b.notes ? html` <span title="${plural(b.notes, "note")}">✎ ${b.notes}</span>` : ""}${b.needs_review ? html` <span class="flag" title="Needs review">⚑</span>` : ""}</div>
    ${extra}
  </a>`;
}

// ---------- library

function sidebar(f) {
  const areas = state.taxonomy.areas.filter((a) => a.books > 0 || a.slug === f.area);
  const link = (patch) => `#/library${query({ ...f, ...patch })}`;
  const total = areas.reduce((sum, a) => sum + a.books, 0);
  const tree = (ts) => html`<ul>${ts.map((t) => html`<li>
      <a href="${link({ topic: t.slug === f.topic ? "" : t.slug })}" class="${t.slug === f.topic ? "on" : ""}">${t.name}<span class="count">${topicTotal(t) || ""}</span></a>
      ${t.children?.length ? tree(t.children) : ""}
    </li>`)}</ul>`;
  const topicsFor = f.area ? state.taxonomy.topics.filter((t) => t.area === f.area) : state.taxonomy.topics;
  const byArea = f.area ? [[f.area, topicsFor]] : [...state.areas.keys()].map((a) => [a, topicsFor.filter((t) => t.area === a)]).filter(([, ts]) => ts.length);
  const chips = (key, values) => html`<div class="chips">${values.map((v) => html`<a class="chip ${f[key] === v ? "on" : ""}" href="${link({ [key]: f[key] === v ? "" : v })}">${v}</a>`)}</div>`;

  return html`<aside class="sidebar">
    <h3>Areas</h3>
    <ul class="side-list">
      <li><a href="${link({ area: "", topic: "" })}" class="${!f.area ? "on" : ""}">All areas<span class="count">${total}</span></a></li>
      ${areas.map((a) => html`<li><a href="${link({ area: a.slug === f.area ? "" : a.slug, topic: "" })}" class="${a.slug === f.area ? "on" : ""}"><span class="dot" style="background:${raw(areaColor(a.slug))}"></span>${a.name}<span class="count">${a.books}</span></a></li>`)}
    </ul>
    ${byArea.map(([a, ts]) => html`<h3>${f.area ? "Topics" : areaName(a)}</h3><div class="side-list">${tree(ts)}</div>`)}
    <h3>Level</h3>${chips("level", state.config.levels)}
    <h3>Format</h3>${chips("format", state.config.formats)}
    <h3>Reading</h3>${chips("reading", [...state.config.reading, "none"])}
  </aside>`;
}

async function libraryView(params) {
  const f = {
    area: params.get("area") || "", topic: params.get("topic") || "",
    level: params.get("level") || "", format: params.get("format") || "",
    reading: params.get("reading") || "", sort: params.get("sort") || "",
  };
  const { books } = await api(`books${query(f)}`);
  const topic = f.topic ? state.topics.get(f.topic) : null;
  const title = topic ? topic.name : f.area ? areaName(f.area) : "Library";
  const crumbs = topic
    ? html`<div class="crumbs"><a href="#/library${query({ area: topic.area })}">${areaName(topic.area)}</a>${topicPath(f.topic).slice(0, -1).map((t) => html` › <a href="#/library${query({ topic: t.slug })}">${t.name}</a>`)}</div>`
    : raw("");
  const lede = topic?.description ? html`<p class="lede">${topic.description}</p>` : f.area && state.areas.get(f.area)?.description ? html`<p class="lede">${state.areas.get(f.area).description}</p>` : raw("");
  const graphLink = `#/graph${query({ area: f.area, topic: f.topic })}`;

  show(html`<div class="library">
    ${sidebar(f)}
    <section>
      ${crumbs}
      <div class="page-head"><h1>${title}</h1><span class="muted">${plural(books.length, "book")}</span>
        <div class="actions"><span class="seg">${[["", "By title"], ["added", "Recently added"]].map(([v, label]) => html`<a class="${f.sort === v ? "on" : ""}" href="#/library${query({ ...f, sort: v })}">${label}</a>`)}</span>
        <a class="btn" href="${graphLink}">◎ View as graph</a></div></div>
      ${lede}
      ${books.length ? html`<div class="grid">${books.map((b) => card(b, f.sort ? html`<div class="row">added ${fmtDate(b.added_at)}</div>` : raw("")))}</div>` : html`<div class="empty">No books here yet.</div>`}
    </section>
  </div>`);
}

// ---------- book

function tocList(entries, depth = 0, noted = new Set(), marks = new Map(), linked = new Set(), due = new Map()) {
  return html`<ul>${entries.map((e) => {
    const kind = e.kind || (depth === 0 ? "chapter" : "section");
    const mark = noted.has(e.id) ? html` <button class="note-mark" data-note="${e.id}" title="You have notes here">✎</button>` : "";
    const inside = (es = []) => es.some((c) => linked.has(c.id) || inside(c.children));
    const link = linked.has(e.id) ? html` <button class="link-mark" data-link="${e.id}" title="Connects to another book">↔</button>` : inside(e.children) ? html` <span class="link-mark inside" title="A section inside connects to another book">↔</span>` : "";
    const row = (cls) => html`<div class="entry ${cls}" id="toc-${e.id}"><span class="label">${e.label || ""}</span><span>${e.title}${mark}${link}${due.has(e.id) ? quizTag(due.get(e.id)) : ""}${marks.get(e.id) === "done" ? html` <span class="read-mark" title="Read">✓</span>` : marks.get(e.id) === "skipped" ? html` <span class="muted">skipped</span>` : ""}</span><span class="page">${e.page_start || ""}</span></div>`;
    if (e.children?.length) {
      return html`<li class="k-${kind}"><details ${raw(depth === 0 ? "" : "")}><summary>${row("")}</summary>${tocList(e.children, depth + 1, noted, marks, linked, due)}</details></li>`;
    }
    return html`<li class="k-${kind}">${row("leaf")}</li>`;
  })}</ul>`;
}

function relationChip(r) {
  const incoming = r.endsWith(" (incoming)");
  const kind = r.replace(" (incoming)", "");
  const text = incoming ? `${relLabel(kind)} of this` : relLabel(kind);
  return html`<span class="chip rel-chip" style="background:var(--rel-${raw(kind)})">${incoming ? "← " : "→ "}${text}</span>`;
}

async function bookView(id, openNotes = false, openQuizzes = false) {
  const ref = encodeURIComponent(id);
  const [b, { related, links }, usage] = await Promise.all([api(`books/${ref}`), api(`books/${ref}/related`), api(`books/${ref}/usage`)]);
  const latest = usage.readings[0];
  const notedEntries = new Set(usage.notes.map((n) => n.entry_id).filter(Boolean));
  const linked = new Set(links.map((l) => l.entry?.id).filter(Boolean));
  const marks = new Map([...(usage.progress?.done || []).map((e) => [e, "done"]), ...(usage.progress?.skipped || []).map((e) => [e, "skipped"])]);
  const scheduled = new Map(usage.reviews.filter((r) => r.entry && r.due).map((r) => [r.entry.id, r]));
  const taken = usage.reviews.filter((r) => r.quizzes);
  document.title = `${b.title} · bookshelf`;
  const authors = b.authors.map((a) => (a.role && a.role !== "author" ? `${a.name} (${a.role})` : a.name)).join(", ");
  const facts = [
    ["Edition", b.edition], ["Published", [b.publisher, b.published_year].filter(Boolean).join(", ")],
    ["Venue", b.paper?.venue], ["DOI", b.paper?.doi], ["arXiv", b.paper?.arxiv], ["ePrint", b.paper?.eprint],
    ["Pages", b.page_count], ["ISBN", b.isbn13 || b.isbn10], ["Series", b.series ? `${b.series.name}${b.series.position ? ` #${b.series.position}` : ""}` : ""],
    ["Owned", [...new Set(b.copies.map((c) => c.format))].join(", ") || (b.wish ? "No: on your wish list" : "—")], ["Language", b.language && b.language !== "en" ? b.language : ""],
  ].filter(([, v]) => v);
  const topics = b.topics.map((t, i) => html`<a class="chip ${i === 0 ? "primary" : ""}" href="#/library${query({ topic: t })}" title="${topicPath(t).map((x) => x.name).join(" › ")}">${topicName(t)}</a>`);
  const tocCount = (es) => es.reduce((n, e) => n + 1 + tocCount(e.children || []), 0);

  show(html`<article class="book">
    <div class="book-side">
      ${cover(b, true)}
      <dl class="facts">${facts.map(([k, v]) => html`<dt>${k}</dt><dd>${v}</dd>`)}</dl>
      ${b.paper && b.copies.some((c) => c.format === "pdf") ? html`<a class="btn" href="#/pdf/${b.id}?page=1">Read PDF</a>` : ""}
      ${b.source_url ? html`<a class="btn" href="${b.source_url}" target="_blank" rel="noopener noreferrer">${b.paper ? "Source" : "Publisher page"} ↗</a>` : ""}
    </div>
    <div>
      <div class="crumbs"><a href="#/library${query({ area: b.area })}">${areaName(b.area)}</a></div>
      <h1>${b.title}</h1>
      ${b.subtitle ? html`<div class="subtitle">${b.subtitle}</div>` : ""}
      <div class="byline">${authors}</div>
      <div class="chips">${topics}${b.level ? html`<span class="badge">${b.level}</span>` : ""}${b.needs_review ? html`<span class="chip flag" title="${(b.review_notes || []).join("\n")}">⚑ needs review</span>` : ""}</div>
      ${latest ? html`<p class="reading-line"><span class="badge reading-${latest.status}">${READING[latest.status]}</span> ${readingDates(latest)} <span class="stars">${stars(latest.rating)}</span>${usage.readings.length > 1 ? html` <span class="muted">· read ${usage.readings.filter((r) => r.status === "finished").length}×</span>` : ""}</p>` : ""}
      ${usage.progress ? html`<div class="book-progress">${progressBar(usage.progress.percent, 100)}<span class="muted">${usage.progress.percent}% read</span></div>` : ""}
      ${b.description ? html`<p class="prose">${b.description}</p>` : ""}
      ${b.prerequisites ? html`<p class="prose muted"><strong>Prerequisites.</strong> ${b.prerequisites}</p>` : ""}

      <section class="section">
        <h2>Connections <span class="muted" style="font-size:14px;font-family:var(--sans);font-weight:400">through topics and relations</span>
          <span class="actions"><span class="seg" id="ego-mode"><button data-mode="topics" class="on">Topics</button><button data-mode="books">Books</button></span>
          <a class="btn" href="#/graph${query({ area: b.area })}">Whole library ↗</a></span></h2>
        <div class="panel graph-box small" id="ego"></div>
        <div id="ego-legend"></div>
      </section>

      ${b.toc?.length ? html`<section class="section">
        <h2>Contents <span class="muted" style="font-size:14px;font-family:var(--sans);font-weight:400">${plural(tocCount(b.toc), "entry").replace("entrys", "entries")}</span>
          <span class="actions"><button class="btn" id="toc-toggle">Expand all</button></span></h2>
        <div class="panel toc">${tocList(b.toc, 0, notedEntries, marks, linked, scheduled)}</div>
      </section>` : ""}

      ${links.length ? html`<section class="section">
        <h2>Chapter links <span class="muted" style="font-size:14px;font-family:var(--sans);font-weight:400">${plural(links.length, "link")}</span></h2>
        <div class="notes">${links.map((l, i) => linkCard(l, links[i - 1]?.entry?.id !== l.entry?.id))}</div>
      </section>` : ""}

      <section class="section">
        <h2>Related books</h2>
        ${related.length ? html`<div class="related">${related.map((r) => card(r.book, html`<div class="why">
            ${(r.relations || []).map(relationChip)}
            ${(r.shared_topics || []).map((t) => html`<span class="chip">${topicName(t)}</span>`)}
            ${(r.near_topics || []).map((t) => html`<span class="chip muted">≈ ${topicName(t)}</span>`)}
          </div>`))}</div>` : html`<p class="muted">No related books yet: they appear as you add books with nearby topics.</p>`}
      </section>

      ${usage.notes.length ? html`<details class="section fold" id="notes">
        <summary><h2>Your notes <span class="muted" style="font-size:14px;font-family:var(--sans);font-weight:400">${plural(usage.notes.length, "note")}</span></h2></summary>
        <div class="notes">${usage.notes.map(noteCard)}</div>
      </details>` : ""}

      ${taken.length ? html`<details class="section fold" id="quizzes">
        <summary><h2>Past quizzes <span class="muted" style="font-size:14px;font-family:var(--sans);font-weight:400">${plural(taken.reduce((n, r) => n + r.quizzes, 0), "quiz").replace("quizs", "quizzes")}</span></h2></summary>
        <div class="notes">${taken.map(quizHistory)}</div>
      </details>` : ""}
    </div>
  </article>`);

  app.querySelectorAll("button.link-mark").forEach((m) => m.addEventListener("click", (ev) => {
    ev.preventDefault();
    document.getElementById(`link-${m.dataset.link}`)?.scrollIntoView({ behavior: "smooth", block: "center" });
  }));
  app.querySelectorAll(".note-mark").forEach((m) => m.addEventListener("click", (ev) => {
    ev.preventDefault();
    document.getElementById("notes").open = true;
    document.getElementById(`note-${m.dataset.note}`)?.scrollIntoView({ behavior: "smooth", block: "center" });
  }));
  app.querySelectorAll(".quiz-tag").forEach((t) => t.addEventListener("click", (ev) => {
    // Inside a <summary>: do not also fold the chapter.
    ev.stopPropagation();
  }));
  const toggle = document.getElementById("toc-toggle");
  toggle?.addEventListener("click", () => {
    const all = app.querySelectorAll(".toc details");
    const open = toggle.textContent === "Expand all";
    all.forEach((d) => (d.open = open));
    toggle.textContent = open ? "Collapse all" : "Expand all";
  });

  const drawEgo = async (mode) => {
    const g = await api(`graph${query({ book: b.id, mode })}`);
    state.graph?.destroy();
    const box = document.getElementById("ego");
    state.graph = renderGraph(box, g, { onClick: openNode, labels: true, modifierZoom: true, label: `Connections of ${b.title}` });
    box.insertAdjacentHTML("beforeend", `<div class="graph-hint">drag · ⌘/ctrl + scroll to zoom · click to open</div>`);
    document.getElementById("ego-legend").innerHTML = legend(g);
  };
  const seg = document.getElementById("ego-mode");
  seg.addEventListener("click", (ev) => {
    const btn = ev.target.closest("button");
    if (!btn) return;
    seg.querySelectorAll("button").forEach((x) => x.classList.toggle("on", x === btn));
    drawEgo(btn.dataset.mode);
  });
  await drawEgo("topics");
  const notes = document.getElementById("notes");
  if (openNotes && notes) {
    notes.open = true;
    notes.scrollIntoView();
  }
  const quizzes = document.getElementById("quizzes");
  if (openQuizzes && quizzes) {
    quizzes.open = true;
    quizzes.scrollIntoView();
  }
}

function openNode(n) {
  location.hash = n.kind === "book" ? `#/book/${n.id}` : `#/library${query({ topic: n.slug })}`;
}

const entryName = (e) => [e.label, e.title].filter(Boolean).join(" ");

// linkCard shows a chapter link; anchor marks the first one of its chapter.
function linkCard(l, anchor = false) {
  return html`<div class="panel note" id="${anchor && l.entry ? `link-${l.entry.id}` : ""}">
    <div class="note-head"><span class="where">${l.entry ? entryName(l.entry) : "Whole book"} ↔ <a href="#/book/${l.book_id}">${l.title}</a>${l.other_entry ? ` › ${entryName(l.other_entry)}` : ""}</span>${l.other_entry?.page_start ? html`<span class="muted">p. ${l.other_entry.page_start}</span>` : ""} <span class="badge">${l.read ? "read" : "not read yet"}</span></div>
    <div class="note-body">${l.note}</div>
  </div>`;
}

function noteCard(n, withBook = false) {
  const where = [withBook ? html`<a href="#/book/${n.book_id}">${n.book_title}</a>` : "", n.entry_title ? html`<span>${[n.entry_label, n.entry_title].filter(Boolean).join(" ")}</span>` : ""].filter(Boolean);
  return html`<div class="panel note" id="${n.entry_id ? `note-${n.entry_id}` : ""}">
    <div class="note-head">${where.length ? html`<span class="where">${where.map((w, i) => html`${i ? " › " : ""}${w}`)}</span>` : ""}<span class="muted">${n.page ? `p. ${n.page} · ` : ""}${n.source === "voice" ? "🎙 " : ""}${fmtDate(n.created_at)}</span> ${n.lang && n.lang !== "en" ? html`<span class="badge" title="Written in this language">${n.lang}</span>` : ""}</div>
    <div class="note-body" lang="${n.lang || "en"}">${n.body}</div>
    ${n.body_en ? html`<details class="note-en"><summary>English rendering</summary><div class="note-body">${n.body_en}</div></details>` : ""}
  </div>`;
}

// A day without a time reads the same in every time zone.
const fmtDay = (day) => new Date(day).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric", timeZone: "UTC" });

function quizTag(r) {
  return html` <span class="badge quiz-tag ${r.is_due ? "due" : ""}">↻ ${r.is_due ? "quiz due" : `next quiz ${fmtDay(r.due)}`}</span>`;
}

const tallyText = (t) => ["good", "partial", "missed"].filter((k) => t[k]).map((k) => `${t[k]} ${k}`).join(", ");

// dueCard shows one review that is due, without its questions.
function dueCard(r) {
  const what = r.entry ? entryName(r.entry) : "the whole book";
  return html`<article class="panel due-card">
    <div class="note-head"><span class="where">↻ Due for a quiz: ${what}</span><span class="muted">due ${fmtDay(r.due)}</span></div>
    <div><a href="#/book/${r.book_id}">${r.book_title}</a></div>
    ${r.last ? html`<p>Last time (${fmtDay(r.last.on)}): ${tallyText(r.last)}
      ${r.last.reread?.length ? html`<br><span class="muted">Worth rereading: ${r.last.reread.map(entryName).join(" · ")}</span>` : ""}
      <br><a href="#/book/${r.book_id}?quizzes">Past quizzes →</a></p>` : ""}
    <p class="muted">To answer, tell Claude: <code>quiz me</code></p>
  </article>`;
}

// quizHistory lists the quizzes on one chapter, each folded.
function quizHistory(r) {
  return html`<div class="panel note">
    <div class="note-head"><span class="where">${r.entry ? entryName(r.entry) : "Whole book"}</span><span class="muted">${r.is_due ? `due since ${fmtDay(r.due)}` : r.due ? `next ${fmtDay(r.due)}` : "no more quizzes"}</span></div>
    ${r.sessions.map((q) => html`<details class="quiz">
      <summary>${fmtDay(q.on)} <span class="badge outcome-${q.outcome}">${q.outcome}</span></summary>
      ${q.answers.map((a, i) => html`<div class="answer">
        <div><strong>${i + 1}. ${a.question}</strong> <span class="badge outcome-${a.outcome}">${a.outcome}</span></div>
        <div class="note-body" lang="${a.lang}">${a.answer || "I did not know."}</div>
        <div class="muted">${a.feedback}${a.section ? ` Reread ${entryName(a.section)}.` : ""}</div>
      </div>`)}
    </details>`)}
  </div>`;
}

function continueCard(it) {
  const at = (e) => html`${[e.label, e.title].filter(Boolean).join(" ")}`;
  const link = `#/book/${it.book.id}`;
  return html`<article class="panel continue">
    <a href="${link}">${cover(it.book)}</a>
    <div>
      <h3><a href="${link}">${it.book.title}</a></h3>
      <div class="muted">${it.book.authors.join(", ")}${it.reading.started_on ? ` · since ${it.reading.started_on}` : ""}</div>
      ${it.percent != null ? html`<div class="book-progress">${progressBar(it.percent, 100)}<span class="muted">${it.percent}% read</span></div>` : ""}
      ${it.next ? html`<p class="next">${it.chapter ? html`<span class="muted">${at(it.chapter)}</span><br>` : ""}<strong>Next:</strong> ${at(it.next)}${it.next.page_start ? html` <span class="muted">· p. ${it.next.page_start}</span>` : ""}</p>` : ""}
      ${it.links?.length ? html`<p class="muted">Connects to other books:</p><div class="notes">${it.links.map((l) => linkCard(l))}</div>` : ""}
      ${it.notes.length ? html`<div class="notes">${it.notes.map((n) => noteCard(n))}</div>
        ${it.note_count > it.notes.length ? html`<p><a href="${link}?notes">All ${it.note_count} notes →</a></p>` : ""}` : html`<p class="muted">No notes yet.</p>`}
    </div>
  </article>`;
}

// followUpList shows what is left to come back to, grouped by the book it came from.
function followUpList(items) {
  const at = (e) => (e ? [e.label, e.title].filter(Boolean).join(" ") : "");
  const books = Map.groupBy(items, (f) => f.book_id);
  return html`<div class="notes">${[...books.values()].map((group) => html`<div class="panel note">
    <div class="note-head"><span class="where"><a href="#/book/${group[0].book_id}">${group[0].book_title}</a></span></div>
    ${group.map((f) => html`<div class="follow-up">${f.text} <span class="badge">${f.kind}</span><br>
      <span class="muted">${f.entry ? `From ${at(f.entry)} · ` : ""}${f.target ? html`→ <a href="#/book/${f.target.book_id}">${f.target.title}</a>${f.target.entry ? ` › ${at(f.target.entry)}` : ""}${f.target.wished ? " (wish list)" : ""}` : "Nothing you own covers it"}</span></div>`)}
  </div>`)}</div>`;
}

// A day as the server writes it, in local time.
const isoDay = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;

// describeDay says what was done on one day of the activity grid.
function describeDay(day) {
  if (!day) return "nothing recorded";
  const books = (day.books || []).map((b) => {
    const parts = [b.whole ? "finished" : "", b.chapters ? plural(b.chapters, "chapter") : "", b.sections ? plural(b.sections, "section") : "",
      b.notes ? plural(b.notes, "note") : "", b.quizzes ? (b.quizzes === 1 ? "1 quiz" : `${b.quizzes} quizzes`) : ""].filter(Boolean);
    return `${b.title}: ${parts.join(", ")}${b.paths ? ` (path: ${b.paths.join(", ")})` : ""}`;
  });
  return [...books, ...(day.tasks || []).map((t) => `${t.task} (path: ${t.path})`)].join(" · ");
}

// activityGrid draws the last year, a column per week and today in the last one.
function activityGrid(days) {
  const byDate = new Map(days.map((d) => [d.date, d]));
  const today = new Date();
  today.setHours(12, 0, 0, 0); // noon: clock changes never skip a day
  const start = new Date(today);
  start.setDate(start.getDate() - today.getDay() - 52 * 7);
  const level = (n) => (n >= 6 ? 4 : n >= 4 ? 3 : n >= 2 ? 2 : n ? 1 : 0);
  const cells = [];
  const months = [];
  let month = -1;
  let total = 0;
  for (const d = new Date(start), i = { n: 0 }; d <= today; d.setDate(d.getDate() + 1), i.n++) {
    const week = Math.floor(i.n / 7);
    const info = byDate.get(isoDay(d));
    if (info) total++;
    // Name a month over its first full column, leaving room for the word.
    if (d.getDay() === 0 && d.getMonth() !== month) {
      month = d.getMonth();
      if (months.length && week - months.at(-1).week < 3) months.pop();
      if (week < 51) months.push({ week, name: d.toLocaleDateString(undefined, { month: "short" }) });
    }
    const text = `${d.toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" })}: ${describeDay(info)}`;
    cells.push(html`<rect class="l${level(info?.count || 0)}" x="${week * 12}" y="${16 + d.getDay() * 12}" width="10" height="10" rx="2" data-text="${text}"><title>${text}</title></rect>`);
  }
  return html`<div class="panel activity">
    <div class="note-head"><span class="where">Last 12 months</span></div>
    <div class="activity-scroll"><svg viewBox="0 0 634 100" role="img" aria-label="Activity in the last 12 months: something done on ${plural(total, "day")}">
      ${months.map((m) => html`<text x="${m.week * 12}" y="10">${m.name}</text>`)}${cells}</svg></div>
    <div class="activity-foot"><span id="activity-day" class="muted">Point at a day to see what you did</span>
      <span class="muted activity-key">Less ${[0, 1, 2, 3, 4].map((l) => html`<i class="l${l}"></i>`)} More</span></div>
  </div>`;
}

async function readingView() {
  const [{ books }, { log }, { notes }, { follow_ups: followUps }, { reviews: due }, { days }] = await Promise.all([api("continue"), api("reading"), api("notes?limit=20"), api("followups"), api("reviews"), api("activity")]);
  // The books in progress already show their notes.
  const current = new Set(books.map((it) => it.book.id));
  const others = notes.filter((n) => !current.has(n.book_id));
  const col = (status, title, empty) => {
    const items = log.filter((it) => it.reading.status === status);
    return html`<section class="col"><h2>${title} <span class="muted">${items.length || ""}</span></h2>
      ${items.length ? html`<div class="shelf">${items.map((it) => card(it.book, html`<div class="row">${readingDates(it.reading)} <span class="stars">${stars(it.reading.rating)}</span></div>`))}</div>` : html`<p class="muted">${empty}</p>`}
    </section>`;
  };
  // Overdue quizzes do not pile up: only the oldest one shows.
  show(html`<div class="page-head"><h1>Continue reading</h1></div>
    <section class="col">${activityGrid(days)}</section>
    ${due.length ? html`<section class="col">${dueCard(due[0])}</section>` : ""}
    <section class="col">${books.length ? html`<div class="continue-list">${books.map(continueCard)}</div>` : html`<p class="muted">Nothing in progress. Log a book with: bookshelf read <book></p>`}</section>
    ${followUps.length ? html`<section class="col"><h2>Open follow-ups <span class="muted">${followUps.length}</span></h2>${followUpList(followUps)}</section>` : ""}
    ${col("want", "Up next", "Nothing queued: bookshelf read <book> want")}
    ${col("finished", "Finished", "Nothing finished yet.")}
    ${log.some((it) => ["abandoned", "reference"].includes(it.reading.status)) ? html`${col("reference", "For reference", "")}${col("abandoned", "Set aside", "")}` : ""}
    ${others.length ? html`<section class="col"><h2>Notes on other books</h2><div class="notes">${others.map((n) => noteCard(n, true))}</div></section>` : ""}`);
  const shown = document.getElementById("activity-day");
  app.querySelector(".activity svg").addEventListener("pointerover", (ev) => {
    if (ev.target.dataset.text) shown.textContent = ev.target.dataset.text;
  });
  // On a narrow screen, start at today.
  const scroll = app.querySelector(".activity-scroll");
  scroll.scrollLeft = scroll.scrollWidth;
}

// ---------- papers

async function papersView() {
  const { books } = await api(`books${query({ kind: "paper" })}`);
  show(html`<div class="page-head"><h1>Papers</h1><span class="muted">${plural(books.length, "paper")}</span></div>
    ${books.length ? html`<div class="shelf">${books.map((b) => card(b, b.paper.venue ? html`<div class="why muted">${b.paper.venue}</div>` : raw("")))}</div>` : html`<div class="empty">No papers yet. Put a PDF in your papers folder and ask Claude to add it.</div>`}`);
}

// ---------- wish list

const PRIORITIES = ["high", "medium", "low"];

async function wishlistView(params) {
  const publisher = params.get("publisher") || "";
  const { books: all } = await api(`books${query({ wished: "true" })}`);
  const publishers = [...new Set(all.map((b) => b.publisher).filter(Boolean))].sort();
  const books = all.filter((b) => !publisher || b.publisher === publisher)
    .sort((x, y) => PRIORITIES.indexOf(x.wish.priority) - PRIORITIES.indexOf(y.wish.priority) || x.title.localeCompare(y.title));
  show(html`<div class="page-head"><h1>Wish list</h1><span class="muted">${plural(books.length, "book")}</span></div>
    ${publishers.length > 1 ? html`<div class="chips">${publishers.map((p) => html`<a class="chip ${p === publisher ? "on" : ""}" href="#/wishlist${p === publisher ? "" : query({ publisher: p })}">${p}</a>`)}</div>` : ""}
    ${books.length ? html`<section class="section"><div class="shelf">${books.map((b) => card(b, html`<div class="why">
        <span class="badge">${b.wish.priority} priority</span>${b.publisher ? html` <span class="muted">${b.publisher}</span>` : ""}
        ${b.wish.note ? html`<div class="muted">${b.wish.note}</div>` : ""}</div>`))}</div></section>` : html`<div class="empty">Nothing on the wish list. Ask Claude to add a book you are thinking of buying.</div>`}`);
}

// ---------- review queue

async function reviewView() {
  const { books } = await api("review");
  show(html`<div class="page-head"><h1>Review queue</h1><span class="muted">${plural(books.length, "book")}</span></div>
    ${books.length ? html`<p class="muted">To clear one, tell Claude what the printed book says.</p>
      <div class="results">${books.map((it) => html`<a class="panel result" href="#/book/${it.book.id}">
        ${cover(it.book)}
        <div>
          <h3>${it.book.title}</h3>
          <div class="muted">${it.book.authors.join(", ")}</div>
          ${it.notes.length ? html`<ul>${it.notes.map((n) => html`<li>${n}</li>`)}</ul>` : ""}
          ${it.missing.length ? html`<div class="chips">${it.missing.map((m) => html`<span class="chip flag">no ${m}</span>`)}</div>` : ""}
        </div></a>`)}</div>` : html`<div class="empty">Nothing to review.</div>`}`);
}

// ---------- learning paths

const progressBar = (done, total) => html`<div class="progress" role="progressbar" aria-valuemin="0" aria-valuemax="${total}" aria-valuenow="${done}"><span style="width:${total ? Math.round((100 * done) / total) : 0}%"></span></div>`;

function itemText(it) {
  if (it.task) {
    return it.url ? html`<a href="${it.url}" target="_blank" rel="noopener noreferrer">${it.task} ↗</a>` : html`<span>${it.task}</span>`;
  }
  const entry = [it.entry_label, it.entry_title].filter(Boolean).join(" ");
  const chapter = entry && it.pdf_page ? html`<a href="${pdfHref(it)}" title="Open in the PDF">${entry}</a>` : entry;
  return html`<span>${it.paper ? html`<span class="badge">paper</span> ` : ""}<a href="#/book/${it.book_id}">${it.book_title}</a>${entry ? html` · ${chapter}` : ""}</span>`;
}

const pdfHref = (it) => `#/pdf/${it.book_id}?page=${it.pdf_page}${it.page_start ? `&printed=${it.page_start}` : ""}`;

function itemPages(it) {
  if (!it.page_start) return it.paper && it.pdf_page ? html`<a href="${pdfHref(it)}" title="Open the paper">PDF ↗</a>` : "";
  const pages = it.page_end && it.page_end !== it.page_start ? `pp. ${it.page_start}–${it.page_end}` : `p. ${it.page_start}`;
  return it.pdf_page ? html`<a href="${pdfHref(it)}" title="Open in the PDF">${pages} ↗</a>` : pages;
}

async function pathsView() {
  const { paths } = await api("paths");
  show(html`<div class="page-head"><h1>Learning paths</h1><span class="muted">${plural(paths.length, "path")}</span></div>
    ${paths.length ? html`<div class="paths">${paths.map((p) => html`<a class="panel path-card" href="#/path/${p.id}">
        <h2>${p.title}</h2>
        ${p.goal ? html`<p class="muted">${p.goal}</p>` : ""}
        ${progressBar(p.done, p.total)}
        <div class="muted">${p.done} of ${p.total} done</div>
        ${p.next ? html`<div><strong>Next:</strong> ${p.next.task || [p.next.book_title, p.next.entry_label, p.next.entry_title].filter(Boolean).join(" · ")}</div>` : html`<div>✓ Complete</div>`}
      </a>`)}</div>` : html`<div class="empty">No learning paths yet. Ask Claude for one and have it saved.</div>`}`);
}

async function pathView(ref) {
  const p = await api(`paths/${encodeURIComponent(ref)}`);
  document.title = `${p.title} · bookshelf`;
  const item = (it) => html`<li class="${it.done_on ? "done" : ""} ${it.skipped ? "done" : ""} ${it.id === p.next?.id ? "next" : ""}">
      <span class="mark" title="${it.done_on ? `Done ${it.done_on}` : it.skipped ? "Skipped" : "Pending"}">${it.done_on ? "✓" : it.skipped ? "–" : "○"}</span>
      <div>${itemText(it)}${it.companion ? html` <span class="badge">optional</span>` : ""}${it.id === p.next?.id ? html` <span class="badge">next up</span>` : ""}
        ${it.note ? html`<div class="muted">${it.note}</div>` : ""}</div>
      <span class="page">${itemPages(it)}</span>
    </li>`;
  show(html`<article class="path">
    <div class="crumbs"><a href="#/paths">Learning paths</a></div>
    <h1>${p.title}</h1>
    ${p.goal ? html`<p class="prose">${p.goal}</p>` : ""}
    ${progressBar(p.done, p.total)}
    <p class="muted">${p.done} of ${p.total} done · to tick something off, tell Claude what you finished</p>
    ${p.steps.map((st) => html`<section class="section">
      <h2>${st.number}. ${st.title} <span class="muted step-meta">${[st.estimate, st.total ? `${st.done}/${st.total}` : ""].filter(Boolean).join(" · ")}</span></h2>
      ${st.goal ? html`<p class="muted">${st.goal}</p>` : ""}
      <ul class="panel path-items">${st.items.map(item)}</ul>
    </section>`)}
    ${p.gaps?.length ? html`<section class="section"><h2>Gaps</h2><ul>${p.gaps.map((g) => html`<li>${g}</li>`)}</ul></section>` : ""}
  </article>`);
}

// ---------- graph

async function graphView(params) {
  const f = { area: params.get("area") || "", topic: params.get("topic") || "", mode: params.get("mode") || "topics", min: params.get("min") || "0.3" };
  const set = (patch) => { location.hash = `#/graph${query({ ...f, ...patch })}`; };
  const areas = state.taxonomy.areas.filter((a) => a.books > 0);

  show(html`<div class="graph-page">
    <div class="page-head" style="margin-bottom:8px"><h1>${f.topic ? topicName(f.topic) : f.area ? areaName(f.area) : "The whole library"}</h1>
      <span class="muted" id="graph-count"></span></div>
    <div class="toolbar">
      <span class="seg" id="mode">
        <button data-mode="topics" class="${f.mode === "topics" ? "on" : ""}" title="Books linked through their topic nodes">Through topics</button>
        <button data-mode="books" class="${f.mode === "books" ? "on" : ""}" title="Books linked directly when their topics are close">Book to book</button>
      </span>
      <label>Area <select id="area"><option value="">All</option>${areas.map((a) => html`<option value="${a.slug}" ${raw(a.slug === f.area ? "selected" : "")}>${a.name}</option>`)}</select></label>
      ${f.topic ? html`<a class="chip" href="#/graph${query({ ...f, topic: "" })}">${topicName(f.topic)} ✕</a>` : ""}
      ${f.mode === "books" ? html`<label>Closeness ≥ <input id="min" type="range" min="0.1" max="1" step="0.05" value="${f.min}"> <span id="min-v">${f.min}</span></label>` : ""}
      <label>Find <input id="find" type="search" placeholder="title or author"></label>
    </div>
    <div class="panel graph-box" id="graph"></div>
    <div id="graph-legend"></div>
  </div>`);

  document.getElementById("mode").addEventListener("click", (ev) => {
    const btn = ev.target.closest("button");
    if (btn) set({ mode: btn.dataset.mode });
  });
  document.getElementById("area").addEventListener("change", (ev) => set({ area: ev.target.value, topic: "" }));
  const min = document.getElementById("min");
  min?.addEventListener("input", () => (document.getElementById("min-v").textContent = min.value));
  min?.addEventListener("change", () => set({ min: min.value }));

  const g = await api(`graph${query({ area: f.area, topic: f.topic, mode: f.mode, min_similarity: f.mode === "books" ? f.min : "" })}`);
  const nb = g.nodes.filter((n) => n.kind === "book").length;
  const nt = g.nodes.length - nb;
  document.getElementById("graph-count").textContent = `${plural(nb, "book")}${nt ? ` · ${plural(nt, "topic")}` : ""}`;
  const box = document.getElementById("graph");
  state.graph = renderGraph(box, g, { onClick: openNode });
  box.insertAdjacentHTML("beforeend", `<div class="graph-hint">drag · scroll to zoom · click to open</div>`);
  document.getElementById("graph-legend").innerHTML = legend(g);
  document.getElementById("find").addEventListener("input", (ev) => state.graph.highlight(ev.target.value));
}

// ---------- search

function mark(text, q) {
  const words = q.toLowerCase().match(/[\p{L}\p{N}]{3,}/gu) || [];
  let out = esc(text);
  for (const w of words) out = out.replace(new RegExp(`(${w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")})`, "gi"), "<mark>$1</mark>");
  return raw(out);
}

async function searchView(params) {
  const q = params.get("q") || "";
  document.getElementById("search-input").value = q;
  if (!q.trim()) return show(html`<div class="empty">Type something to search.</div>`);
  let res, pages = { results: [], pdf: false };
  try {
    [res, pages] = await Promise.all([
      api(`search${query({ q })}`),
      api(`search/pages${query({ q })}`).catch(() => pages), // page text is optional
    ]);
  } catch (err) {
    return show(html`<div class="error">Search failed: ${err.message}</div>`);
  }
  const semNote = { on: "words + meaning", empty: "words only · run bookshelf embed for meaning", unavailable: "words only · Ollama unavailable" }[res.semantic] || "";
  show(html`<div class="page-head"><h1>“${q}”</h1><span class="muted">${plural(res.count, "book")}${semNote ? ` · ${semNote}` : ""}</span></div>
    ${res.count ? html`<div class="results">${res.results.map((r) => html`<a class="panel result" href="#/book/${r.book.id}">
      ${cover(r.book)}
      <div>
        <h3>${mark(r.book.title, q)}${r.match === "meaning" ? html` <span class="badge" title="Found by meaning, not by words">≈ by meaning</span>` : ""}</h3>
        <div class="muted">${r.book.authors.join(", ")}${r.book.published_year ? ` · ${r.book.published_year}` : ""}</div>
        ${r.entries?.length ? html`<ul>${r.entries.map((e) => html`<li><span class="label muted">${e.label || ""}</span> ${mark(e.title, q)} ${e.page_start ? html`<span class="muted">p. ${e.page_start}</span>` : ""}
            ${e.path?.length ? html`<div class="path">${e.path.join(" › ")}</div>` : ""}</li>`)}</ul>` : ""}
        ${r.more_entries ? html`<div class="muted" style="font-size:13px">+ ${plural(r.more_entries, "more match")}</div>` : ""}
        ${r.notes?.length ? html`<ul class="note-hits">${r.notes.map((n) => html`<li><span class="muted">✎ your note${n.entry_title ? ` on ${[n.entry_label, n.entry_title].filter(Boolean).join(" ")}` : ""}${n.page ? ` · p. ${n.page}` : ""}${n.lang !== "en" ? ` · ${n.lang}` : ""}</span><div class="snip">${snippet(n.snippet)}</div></li>`)}</ul>
          ${r.more_notes ? html`<div class="muted" style="font-size:13px">+ ${plural(r.more_notes, "more note")}</div>` : ""}` : ""}
      </div></a>`)}</div>` : pages.count ? "" : html`<div class="empty">Nothing found. Try other words, or <code>"exact phrase"</code>, <code>prefix*</code>, <code>a OR b</code>.</div>`}
    ${pages.count ? pageResults(pages, q) : ""}`);
}

// Matches of the text of the user's PDFs (bookshelf index-pages), with a link
// that opens the PDF at the page when the server can serve the files.
function snippet(text) {
  return raw(esc(text).replace(/\[/g, "<mark>").replace(/\]/g, "</mark>"));
}

function pageResults(pages, q) {
  return html`<h2 class="section-title">In the text of your PDFs <span class="muted">${plural(pages.count, "book")}</span></h2>
    <div class="results">${pages.results.map((r) => html`<div class="panel result">
      <a href="#/book/${r.book.id}">${cover(r.book)}</a>
      <div>
        <h3><a href="#/book/${r.book.id}">${r.book.title}</a></h3>
        <div class="muted">${r.book.authors.join(", ")}${r.book.published_year ? ` · ${r.book.published_year}` : ""}</div>
        <ul class="page-hits">${r.pages.map((p) => {
          const where = html`<span class="pg">${p.printed_page ? `p. ${p.printed_page}` : `PDF p. ${p.pdf_page}`}</span>${p.section ? html` <span class="sec">${p.section}</span>` : ""}`;
          return html`<li>${pages.pdf
            ? html`<a class="hit" href="#/pdf/${r.book.id}${query({ page: p.pdf_page, q, printed: p.printed_page || "" })}">${where}<div class="snip">${snippet(p.snippet)}</div></a>`
            : html`<div class="hit">${where}<div class="snip">${snippet(p.snippet)}</div></div>`}</li>`;
        })}</ul>
        ${r.more_pages ? html`<div class="muted" style="font-size:13px">+ ${plural(r.more_pages, "more page")}</div>` : ""}
      </div></div>`)}</div>`;
}

// The browser's own PDF viewer, opened at a page. The server streams the file
// with Range support, so a page deep in a large book loads without the rest.
async function pdfView(ref, params) {
  const page = Math.max(1, parseInt(params.get("page"), 10) || 1);
  const q = params.get("q") || "";
  const printed = params.get("printed");
  const b = await api(`books/${encodeURIComponent(ref)}`);
  document.title = `${b.title} · bookshelf`;
  const src = `/api/books/${encodeURIComponent(b.id)}/pdf#page=${page}`;
  show(html`<div class="pdf-bar">
      <a href="${q ? `#/search${query({ q })}` : `#/book/${b.id}`}">← ${q ? "Results" : "Book"}</a>
      <a href="#/book/${b.id}" class="pdf-title">${b.title}</a>
      <span class="muted">PDF page ${page}${printed ? ` · printed page ${printed}` : ""}</span>
      <a href="${src}" target="_blank" rel="noopener">Open in a new tab ↗</a>
    </div>
    <iframe class="pdf-frame" title="${b.title}" src="${src}"></iframe>`);
}

// ---------- router

async function route() {
  state.graph?.destroy();
  state.graph = null;
  document.title = "bookshelf";
  const [path, qs] = location.hash.replace(/^#/, "").split("?");
  const params = new URLSearchParams(qs || "");
  const parts = (path || "/").split("/").filter(Boolean);
  document.querySelectorAll("[data-nav]").forEach((a) =>
    a.classList.toggle("active", a.dataset.nav === (["library", "graph", "paths", "wishlist", "papers", "review"].includes(parts[0]) ? parts[0] : parts[0] === "path" ? "paths" : parts[0] === "reading" ? "reading" : parts[0] ? "" : "library")));
  try {
    if (!state.taxonomy) await loadTaxonomy();
    switch (parts[0]) {
      case undefined:
      case "library": return await libraryView(params);
      case "book": return await bookView(decodeURIComponent(parts[1] || ""), params.has("notes"), params.has("quizzes"));
      case "graph": return await graphView(params);
      case "search": return await searchView(params);
      case "pdf": return await pdfView(decodeURIComponent(parts[1] || ""), params);
      case "reading": return await readingView();
      case "paths": return await pathsView();
      case "wishlist": return await wishlistView(params);
      case "papers": return await papersView();
      case "review": return await reviewView();
      case "path": return await pathView(decodeURIComponent(parts[1] || ""));
      default: show(html`<div class="empty">Page not found.</div>`);
    }
  } catch (err) {
    show(html`<div class="error">${err.message}</div>`);
  } finally {
    // ?notes and ?quizzes have already scrolled to their section.
    if (!params.has("notes") && !params.has("quizzes")) window.scrollTo(0, 0);
  }
}

document.getElementById("search-form").addEventListener("submit", (ev) => {
  ev.preventDefault();
  const q = document.getElementById("search-input").value.trim();
  if (q) location.hash = `#/search${query({ q })}`;
});
window.addEventListener("hashchange", route);
route();

export { RELATION_KINDS };
