// Takes the README screenshots through Chrome's DevTools protocol, so that the
// graphs have real time to settle and pages can be scrolled first.
// Usage: node capture.mjs <debugging port> <base url> <out dir> <shots.json>
import { writeFile } from "node:fs/promises";

const [port, base, out, spec] = process.argv.slice(2);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

const targets = await (await fetch(`http://127.0.0.1:${port}/json/list`)).json();
const ws = new WebSocket(targets.find((t) => t.type === "page").webSocketDebuggerUrl);
await new Promise((r) => (ws.onopen = r));
let next = 0;
const waiting = new Map();
ws.onmessage = (ev) => {
  const m = JSON.parse(ev.data);
  waiting.get(m.id)?.(m);
};
const send = async (method, params = {}) => {
  const id = ++next;
  const reply = await new Promise((r) => {
    waiting.set(id, r);
    ws.send(JSON.stringify({ id, method, params }));
  });
  if (reply.error) throw new Error(`${method}: ${reply.error.message}`);
  return reply.result;
};

await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: "dark" }] });
for (const { name, hash, script, wait = 3000 } of JSON.parse(spec)) {
  await send("Page.navigate", { url: `${base}/${hash}` });
  await sleep(wait);
  if (script) {
    await send("Runtime.evaluate", { expression: script });
    await sleep(1000);
  }
  const { data } = await send("Page.captureScreenshot", { format: "png" });
  await writeFile(`${out}/${name}.png`, Buffer.from(data, "base64"));
}
ws.close();
