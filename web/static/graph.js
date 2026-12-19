// A small force-directed graph renderer for SVG: no dependencies.
// renderGraph(box, {nodes, edges}, options) draws into box and returns a
// controller with highlight(text) and destroy().

const SVG = "http://www.w3.org/2000/svg";

const REST = { tagged: 80, subtopic: 60, similar: 120, rel: 130 };
const STRENGTH = { tagged: 0.7, subtopic: 1, similar: 0.5, rel: 0.6 };
export const RELATION_KINDS = ["prerequisite", "follow_up", "companion", "alternative", "new_edition"];

function el(name, attrs = {}, parent) {
  const e = document.createElementNS(SVG, name);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
  if (parent) parent.appendChild(e);
  return e;
}

function edgeClass(kind) {
  return RELATION_KINDS.includes(kind) ? "rel" : kind;
}

export function renderGraph(box, data, opts = {}) {
  const tooltip = document.getElementById("tooltip");
  const width = box.clientWidth || 800;
  const height = box.clientHeight || 500;
  box.replaceChildren();

  const nodes = data.nodes.map((n) => ({ ...n }));
  const byId = new Map(nodes.map((n) => [n.id, n]));
  const edges = data.edges
    .filter((e) => byId.has(e.source) && byId.has(e.target))
    .map((e) => ({ ...e, s: byId.get(e.source), t: byId.get(e.target), cls: edgeClass(e.kind) }));

  if (!nodes.length) {
    box.innerHTML = `<div class="empty">Nothing to show yet.</div>`;
    return { destroy() {}, highlight() {} };
  }

  // Neighbors, for hover highlighting.
  const adj = new Map(nodes.map((n) => [n.id, new Set()]));
  for (const e of edges) {
    adj.get(e.s.id).add(e.t.id);
    adj.get(e.t.id).add(e.s.id);
  }
  const degree = (n) => adj.get(n.id).size;
  for (const e of edges) e.k = (STRENGTH[e.cls] ?? 0.5) / Math.max(1, Math.min(degree(e.s), degree(e.t)));
  const radius = (n) =>
    n.kind === "topic" ? 7 + 2.2 * Math.sqrt(Math.max(n.books || 0, degree(n))) : n.center ? 12 : 7;

  // One anchor per area, on a circle, so areas form their own clusters.
  const areaList = [...new Set(nodes.map((n) => n.area))].sort();
  const spread = areaList.length > 1 ? 32 * Math.sqrt(nodes.length) : 0;
  const anchors = new Map(areaList.map((a, i) => {
    const ang = (2 * Math.PI * i) / areaList.length - Math.PI / 2;
    return [a, { x: spread * Math.cos(ang), y: spread * Math.sin(ang) }];
  }));

  // Initial positions: a phyllotaxis spiral, center node in the middle.
  nodes.forEach((n, i) => {
    const r = 14 * Math.sqrt(i + 0.5);
    const a = i * Math.PI * (3 - Math.sqrt(5));
    const anchor = anchors.get(n.area);
    n.x = n.center ? 0 : anchor.x + r * Math.cos(a);
    n.y = n.center ? 0 : anchor.y + r * Math.sin(a);
    n.vx = n.vy = 0;
    n.r = radius(n);
  });

  // --- SVG scaffolding
  const svg = el("svg", { role: "img", "aria-label": opts.label || "Graph of books and topics" }, box);
  const defs = el("defs", {}, svg);
  for (const k of RELATION_KINDS) {
    const m = el("marker", {
      id: `arrow-${k}`, viewBox: "0 0 10 10", refX: 9, refY: 5,
      markerWidth: 7, markerHeight: 7, orient: "auto-start-reverse",
    }, defs);
    el("path", { d: "M0,0 L10,5 L0,10 z", fill: `var(--rel-${k})` }, m);
  }
  const view = el("g", {}, svg);
  const gEdges = el("g", {}, view);
  const gNodes = el("g", {}, view);

  for (const e of edges) {
    const cls = ["g-edge", e.cls];
    if (e.primary) cls.push("primary");
    e.line = el("line", { class: cls.join(" ") }, gEdges);
    if (e.cls === "rel") {
      e.line.style.stroke = `var(--rel-${e.kind})`;
      e.line.setAttribute("marker-end", `url(#arrow-${e.kind})`);
    }
    if (e.kind === "similar") e.line.setAttribute("stroke-width", 0.6 + 3 * e.weight);
  }
  for (const n of nodes) {
    const g = el("g", { class: `g-node ${n.kind}${n.center ? " center" : ""}`, tabindex: 0 }, gNodes);
    const color = `var(--area-${n.area}, var(--area-nonfiction))`;
    const c = el("circle", { r: n.r }, g);
    if (n.kind === "topic") c.style.stroke = color;
    else c.style.fill = color;
    const t = el("text", { x: n.r + 4, y: 4 }, g);
    t.textContent = n.kind === "book" && n.label.length > 40 ? n.label.slice(0, 38) + "…" : n.label;
    n.g = g;
  }

  // --- View transform (pan & zoom)
  let k = 1, tx = width / 2, ty = height / 2;
  const applyView = () => {
    view.setAttribute("transform", `translate(${tx},${ty}) scale(${k})`);
    svg.classList.toggle("labels-on", opts.labels === true || k > 1.35 || nodes.length <= 40);
  };
  applyView();

  // --- Simulation
  let alpha = 1, frame = 0, running = true, dragged = null;
  function tick() {
    const n = nodes.length;
    // Repulsion: every pair (fine for a few hundred nodes).
    for (let i = 0; i < n; i++) {
      const a = nodes[i];
      for (let j = i + 1; j < n; j++) {
        const b = nodes[j];
        let dx = b.x - a.x, dy = b.y - a.y;
        let d2 = dx * dx + dy * dy;
        if (d2 < 0.01) { dx = Math.random() - 0.5; dy = Math.random() - 0.5; d2 = 0.25; }
        const d = Math.sqrt(d2);
        const charge = (a.kind === "topic" || b.kind === "topic" ? 150 : 100) * alpha;
        const f = charge / d;
        const fx = (dx / d) * f, fy = (dy / d) * f;
        a.vx -= fx; a.vy -= fy; b.vx += fx; b.vy += fy;
        // Collision
        const min = a.r + b.r + 6;
        if (d < min) {
          const push = ((min - d) / d) * 0.5;
          a.vx -= dx * push; a.vy -= dy * push; b.vx += dx * push; b.vy += dy * push;
        }
      }
    }
    // Springs.
    for (const e of edges) {
      const rest = e.kind === "similar" ? REST.similar * (1.3 - e.weight) : REST[e.cls] ?? 90;
      const dx = e.t.x - e.s.x, dy = e.t.y - e.s.y;
      const d = Math.sqrt(dx * dx + dy * dy) || 1;
      const f = ((d - rest) / d) * e.k * alpha * d * 0.5;
      const fx = (dx / d) * f, fy = (dy / d) * f;
      e.s.vx += fx; e.s.vy += fy; e.t.vx -= fx; e.t.vy -= fy;
    }
    // Gravity and integration.
    for (const p of nodes) {
      const anchor = anchors.get(p.area);
      p.vx -= (p.x - anchor.x) * 0.02 * alpha;
      p.vy -= (p.y - anchor.y) * 0.02 * alpha;
      if (p === dragged || (p.center && opts.pinCenter !== false)) { p.vx = p.vy = 0; continue; }
      p.vx *= 0.6; p.vy *= 0.6;
      p.x += Math.max(-30, Math.min(30, p.vx));
      p.y += Math.max(-30, Math.min(30, p.vy));
    }
    alpha *= 0.975;
  }

  function draw() {
    for (const e of edges) {
      let { x: x1, y: y1 } = e.s, { x: x2, y: y2 } = e.t;
      if (e.cls === "rel") {
        // Stop the arrow at the target's edge.
        const dx = x2 - x1, dy = y2 - y1, d = Math.hypot(dx, dy) || 1;
        x2 -= (dx / d) * (e.t.r + 3); y2 -= (dy / d) * (e.t.r + 3);
      }
      e.line.setAttribute("x1", x1.toFixed(1)); e.line.setAttribute("y1", y1.toFixed(1));
      e.line.setAttribute("x2", x2.toFixed(1)); e.line.setAttribute("y2", y2.toFixed(1));
    }
    for (const p of nodes) p.g.setAttribute("transform", `translate(${p.x.toFixed(1)},${p.y.toFixed(1)})`);
  }

  function loop() {
    if (!running) return;
    // Settle faster at the start: several ticks per frame.
    const steps = frame < 20 ? 4 : 1;
    for (let i = 0; i < steps; i++) tick();
    draw();
    frame++;
    if (!interacted && frame % 12 === 0) fit();
    if (alpha > 0.004) requestAnimationFrame(loop);
    else if (!interacted) fit();
  }
  let interacted = false;
  function fit() {
    let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
    for (const p of nodes) {
      x0 = Math.min(x0, p.x - p.r); y0 = Math.min(y0, p.y - p.r);
      x1 = Math.max(x1, p.x + p.r + 60); y1 = Math.max(y1, p.y + p.r);
    }
    const w = box.clientWidth || width, h = box.clientHeight || height;
    k = Math.min(2, 0.9 * Math.min(w / (x1 - x0 || 1), h / (y1 - y0 || 1)));
    tx = w / 2 - k * (x0 + x1) / 2;
    ty = h / 2 - k * (y0 + y1) / 2;
    applyView();
  }
  function reheat(a = 0.3) {
    const wasIdle = alpha <= 0.004;
    alpha = Math.max(alpha, a);
    if (wasIdle) requestAnimationFrame(loop);
  }
  requestAnimationFrame(loop);

  // --- Interaction
  const toGraph = (ev) => {
    const rect = svg.getBoundingClientRect();
    return { x: (ev.clientX - rect.left - tx) / k, y: (ev.clientY - rect.top - ty) / k };
  };

  svg.addEventListener("wheel", (ev) => {
    // Embedded graphs let the page scroll; zoom needs ctrl/⌘ (or a pinch).
    if (opts.modifierZoom && !ev.ctrlKey && !ev.metaKey) return;
    ev.preventDefault();
    interacted = true;
    const rect = svg.getBoundingClientRect();
    const mx = ev.clientX - rect.left, my = ev.clientY - rect.top;
    const nk = Math.max(0.15, Math.min(5, k * Math.exp(-ev.deltaY * 0.0015)));
    tx = mx - ((mx - tx) * nk) / k;
    ty = my - ((my - ty) * nk) / k;
    k = nk;
    applyView();
  }, { passive: false });

  let pan = null, moved = false;
  svg.addEventListener("pointerdown", (ev) => {
    moved = false;
    interacted = true;
    const node = nodeAt(ev.target);
    svg.setPointerCapture(ev.pointerId);
    svg.classList.add("dragging");
    if (node) { dragged = node; reheat(0.25); }
    else pan = { x: ev.clientX - tx, y: ev.clientY - ty };
  });
  svg.addEventListener("pointermove", (ev) => {
    if (dragged) {
      const p = toGraph(ev);
      dragged.x = p.x; dragged.y = p.y; moved = true;
      if (alpha <= 0.004) draw();
      reheat(0.15);
    } else if (pan) {
      tx = ev.clientX - pan.x; ty = ev.clientY - pan.y; moved = true;
      applyView();
    } else {
      hover(nodeAt(ev.target), ev);
    }
  });
  const end = (ev) => {
    const node = dragged;
    dragged = null; pan = null;
    svg.classList.remove("dragging");
    if (node && !moved) opts.onClick?.(node, ev);
  };
  svg.addEventListener("pointerup", end);
  svg.addEventListener("pointercancel", end);
  svg.addEventListener("pointerleave", () => hover(null));
  svg.addEventListener("keydown", (ev) => {
    if (ev.key === "Enter") {
      const node = nodeAt(ev.target);
      if (node) opts.onClick?.(node, ev);
    }
  });

  const nodeOfG = new Map(nodes.map((n) => [n.g, n]));
  function nodeAt(target) {
    const g = target?.closest?.(".g-node");
    return g ? nodeOfG.get(g) : null;
  }

  let hovered = null;
  function hover(node, ev) {
    if (node !== hovered) {
      hovered = node;
      svg.classList.toggle("dim", !!node);
      for (const n of nodes) n.g.classList.toggle("hl", !!node && (n === node || adj.get(node.id).has(n.id)));
      for (const e of edges) e.line.classList.toggle("hl", !!node && (e.s === node || e.t === node));
    }
    if (!node) { tooltip.hidden = true; return; }
    const sub = node.kind === "book"
      ? [node.sub, node.year, node.level].filter(Boolean).join(" · ")
      : `topic · ${node.books || 0} book${node.books === 1 ? "" : "s"} here`;
    tooltip.innerHTML = "";
    const title = document.createElement("div");
    title.textContent = node.label;
    const s = document.createElement("div");
    s.className = "s";
    s.textContent = sub;
    tooltip.append(title, s);
    tooltip.hidden = false;
    tooltip.style.left = `${ev.clientX + 14}px`;
    tooltip.style.top = `${ev.clientY + 14}px`;
  }

  const onResize = () => fit();
  window.addEventListener("resize", onResize);

  return {
    highlight(text) {
      const q = text.trim().toLowerCase();
      for (const n of nodes) {
        const hit = q && (n.label.toLowerCase().includes(q) || (n.sub || "").toLowerCase().includes(q));
        n.g.classList.toggle("match", !!hit);
      }
    },
    fit,
    destroy() {
      running = false;
      tooltip.hidden = true;
      window.removeEventListener("resize", onResize);
    },
  };
}

// legend returns HTML for the edge and node legend of a graph.
export function legend(data) {
  const kinds = new Set(data.edges.map((e) => e.kind));
  const line = (style) => `<svg viewBox="0 0 26 10"><line x1="1" y1="5" x2="25" y2="5" style="${style}"/></svg>`;
  const items = [];
  if (data.nodes.some((n) => n.kind === "topic")) {
    items.push(`<div class="item"><svg viewBox="0 0 26 10"><circle cx="13" cy="5" r="4" fill="none" stroke="var(--muted)" stroke-width="2"/></svg>topic</div>`);
    items.push(`<div class="item">${line("stroke:var(--muted);stroke-opacity:.6")}primary topic</div>`);
    items.push(`<div class="item">${line("stroke:var(--muted);stroke-opacity:.6;stroke-dasharray:3 3")}other topic</div>`);
  }
  if (kinds.has("similar")) items.push(`<div class="item">${line("stroke:var(--accent);stroke-width:2.5")}shared topics</div>`);
  for (const k of RELATION_KINDS) {
    if (kinds.has(k)) items.push(`<div class="item">${line(`stroke:var(--rel-${k});stroke-width:2`)}${k.replace("_", "-")}</div>`);
  }
  return items.length ? `<div class="legend">${items.join("")}</div>` : "";
}
