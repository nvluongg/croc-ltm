"use strict";
// Trang theo dõi của croc group. Đầu vào duy nhất là các dòng log JSONL của người gửi
// (src/group/eventlog.go), tới qua /events. apply() cập nhật trạng thái theo từng
// dòng, render() vẽ lại. Tên máy và tên file do người khác đặt, nên chỉ đưa vào trang
// bằng textContent, không bao giờ bằng innerHTML.

const HELD = -1, ORIGIN = 0, NONE = -2;
const MIB = 1 << 20;
const RATE_WINDOW = 2500; // ms: tốc độ là trung bình của chừng này thời gian gần nhất

const $ = id => document.getElementById(id);
const num = (x, digits = 0) => x.toLocaleString("vi-VN", { minimumFractionDigits: digits, maximumFractionDigits: digits });

let S, pinned = null, hovered = null, scheduled = false;

function reset() {
  S = {
    mode: "live", file: "", bytes: 0, chunks: 0, throttle: 0,
    members: new Map(), clusters: [], events: [],
    flow: new Map(),   // "từ>tới" → số chunk
    recent: [],        // [{t, flow}] trong RATE_WINDOW gần nhất
    relayed: new Set(),// "a-b" (a < b): đang nối qua relay
    linked: new Set(), // "a-b": đang nối với nhau
    originBytes: 0, created: 0, started: 0, last: 0, over: "",
  };
}

const pair = (a, b) => Math.min(a, b) + "-" + Math.max(a, b);
const nameOf = id => id === ORIGIN ? "Người gửi" : id === HELD ? "có sẵn" : "#" + id + " " + (S.members.get(id)?.name ?? "");
const short = (s, n) => s.length > n ? s.slice(0, n - 1) + "…" : s;

function member(id) {
  let m = S.members.get(id);
  if (!m) {
    m = { id, name: "", status: "waiting", have: 0, src: new Int16Array(S.chunks).fill(NONE) };
    S.members.set(id, m);
  }
  return m;
}

// ---------------------------------------------------------------- đọc log

function apply(line) {
  const t = Date.parse(line.t);
  S.last = t;
  const say = (text, bad) => S.events.push({ t, text, bad });
  switch (line.event) {
    case "group_created":
      Object.assign(S, { file: line.file, bytes: line.bytes, chunks: line.chunks ?? 0, throttle: line.throttleBps, created: t });
      break;
    case "member_joined":
      member(line.member).name = line.name;
      say(`${nameOf(line.member)} vào nhóm`);
      break;
    case "cluster_formed":
      S.clusters = line.clusters ?? [];
      if (S.clusters.length > 1) say(`Có ${S.clusters.length} mạng: ` + S.clusters.map(c => c.label + " (" + c.members.map(nameOf).join(", ") + ")").join("; "));
      break;
    case "group_started":
      S.started = t;
      for (const m of S.members.values()) if (m.status === "waiting") m.status = "receiving";
      say(`Bắt đầu gửi cho ${line.memberCount} máy`);
      break;
    case "swarm_progress":
      progress(line, t);
      break;
    case "swarm_member_done":
      member(line.member).status = "done";
      say(`${nameOf(line.member)} nhận đủ sau ${num(line.elapsedMs / 1000, 1)} s, SHA-256 khớp`);
      break;
    case "swarm_bad_chunk":
      say(`${nameOf(line.reporter)} phát hiện ${nameOf(line.member)} gửi chunk ${line.chunk} sai SHA-256: bỏ chunk và ngắt máy đó`, true);
      break;
    case "holder_banned":
      member(line.member).banned = true;
      say(`Cấm ${nameOf(line.member)}: nhiều máy cùng báo gửi chunk sai`, true);
      break;
    case "transfer_failed":
      member(line.target).status = "failed";
      say(`${nameOf(line.target)} không nhận được: ${line.reason}`, true);
      break;
    case "member_offline": {
      const m = member(line.member);
      m.gone = true;
      if (m.status !== "done") m.status = "offline";
      say(m.status === "done" ? `${nameOf(m.id)} nhận xong và rời nhóm` : `${nameOf(m.id)} mất kết nối; các máy khác gửi bù phần của máy này`, m.status !== "done");
      break;
    }
    case "swarm_handover":
      S.over = "Người gửi đã thoát, các máy còn lại tự chia tiếp";
      say(S.over);
      break;
    case "group_finished":
      S.over = "Đã xong";
      say(`Cả nhóm xong sau ${num(line.totalMs / 1000, 1)} s`);
      break;
    case "group_aborted":
      S.over = "Người gửi đã dừng giữa chừng";
      say(S.over, true);
      break;
  }
}

function progress(line, t) {
  S.originBytes = line.originBytes;
  S.linked.clear();
  S.relayed.clear();
  for (const p of line.progress) {
    const m = member(p.id);
    m.have = p.have;
    if (m.status === "waiting") m.status = "receiving"; // vào sau khi nhóm đã bắt đầu
    if (m.gone) continue;
    for (const other of p.connected ?? []) if (!S.members.get(other)?.gone) S.linked.add(pair(p.id, other));
    for (const other of p.relayed ?? []) S.relayed.add(pair(p.id, other));
  }
  const flow = new Map();
  for (let i = 0; i + 2 < line.got.length; i += 3) {
    const [to, chunk, from] = [line.got[i], line.got[i + 1], line.got[i + 2]];
    member(to).src[chunk] = from;
    if (from === HELD) continue;
    const key = from + ">" + to;
    flow.set(key, (flow.get(key) ?? 0) + 1);
    S.flow.set(key, (S.flow.get(key) ?? 0) + 1);
  }
  S.recent.push({ t, flow });
  while (S.recent.length > 1 && t - S.recent[0].t >= RATE_WINDOW) S.recent.shift();
}

// linkRates: byte/s của từng mũi tên; đã kết thúc thì là tổng số chunk của cả lần gửi.
function linkRates() {
  if (S.over) return S.flow;
  const total = new Map();
  for (const { flow } of S.recent) for (const [key, n] of flow) total.set(key, (total.get(key) ?? 0) + n);
  const seconds = Math.max(1, S.recent.length ? (S.last - S.recent[0].t) / 1000 + 1 : 1);
  for (const [key, n] of total) total.set(key, n * S.bytes / S.chunks / seconds);
  return total;
}

// ---------------------------------------------------------------- vẽ

function schedule() {
  if (scheduled) return;
  scheduled = true;
  requestAnimationFrame(() => { scheduled = false; render(); });
}

const focused = () => hovered ?? pinned;

function render() {
  const members = [...S.members.values()];
  const n = members.length;
  $("file").textContent = S.file || "Đang chờ dữ liệu…";
  $("sub").textContent = S.file ? `${num(S.bytes / MIB, 1)} MiB, ${num(S.chunks)} chunk` + (S.throttle ? `, mỗi máy gửi tối đa ${num(S.throttle / MIB, 1)} MiB/s` : "") : "";
  $("state").textContent = S.lost ? "✕ Mất kết nối với chương trình croc" : S.over ? "■ " + S.over
    : (S.mode === "replay" ? "▶ Đang phát lại" : "● Trực tiếp") + (S.started ? "" : ", đang chờ thành viên");

  // Các con số
  $("t-up").textContent = S.started ? num(S.originBytes / Math.max(S.bytes, 1), 2) + " lần" : "–";
  $("t-up-note").textContent = S.started ? `${num(S.originBytes / MIB, 1)} MiB. Tự gửi cho từng máy thì cần ${n} lần` : "so với cỡ dữ liệu";
  let shared = 0, moved = 0;
  for (const [key, count] of S.flow) { moved += count; if (!key.startsWith("0>")) shared += count; }
  $("t-share").textContent = moved ? num(100 * shared / moved) + " %" : "–";
  $("t-share-note").textContent = moved ? `${num(shared)} trong ${num(moved)} chunk đã nhận` : "không phải từ người gửi";
  const done = members.filter(m => m.status === "done").length;
  $("t-done").textContent = `${done}/${n} máy`;
  const failed = members.filter(m => m.status === "failed" || m.status === "offline").length;
  $("t-done-note").textContent = failed ? `${failed} máy hỏng hoặc mất kết nối` : done ? "SHA-256 khớp bản gốc" : "tính cả bước kiểm tra SHA-256";
  $("t-time").textContent = S.started ? num((S.last - S.started) / 1000, 1) + " s" : "–";
  $("t-time-note").textContent = "tính từ lúc bắt đầu gửi";

  renderNet();
  renderMaps(members);
  renderMatrix(members);
  renderEvents();
}

const NS = "http://www.w3.org/2000/svg";
function el(parent, tag, attrs, text) {
  const e = document.createElementNS(NS, tag);
  for (const k in attrs) e.setAttribute(k, attrs[k]);
  if (text !== undefined) e.textContent = text;
  parent.append(e);
  return e;
}

// layout: mỗi mạng một khung, các khung xếp vòng tròn; máy trong khung cũng vậy.
function layout() {
  const known = new Set();
  const nets = S.clusters.map(c => ({ label: c.label, ids: c.members.filter(id => (id === ORIGIN || S.members.has(id)) && !known.has(id) && known.add(id)) })).filter(c => c.ids.length);
  // Máy chưa nằm trong cụm nào (đang chờ, hoặc đã rớt trước khi chia lại cụm).
  const rest = [ORIGIN, ...S.members.keys()].filter(id => !known.has(id));
  if (rest.length) (nets.length ? nets[0] : (nets.push({ label: "", ids: [] }), nets[0])).ids.push(...rest);
  for (const net of nets) {
    const count = net.ids.length, r = count < 2 ? 0 : Math.max(66, count * 104 / (2 * Math.PI));
    net.at = net.ids.map((id, i) => {
      const a = -Math.PI / 2 + 2 * Math.PI * i / count;
      return { id, x: 1.45 * r * Math.cos(a), y: r * Math.sin(a), above: count > 1 && Math.sin(a) < -.1 };
    });
    const reach = f => Math.max(...net.at.map(p => Math.abs(f(p))));
    net.w = reach(p => p.x) + 58;
    net.h = reach(p => p.y) + 50;
  }
  const w = Math.max(...nets.map(c => c.w)), h = Math.max(...nets.map(c => c.h));
  const step = Math.sin(Math.PI / nets.length);
  nets.forEach((net, i) => {
    const a = (nets.length === 2 ? Math.PI : -Math.PI / 2) + 2 * Math.PI * i / nets.length;
    net.cx = nets.length === 1 ? 0 : (w + 50) / step * Math.cos(a);
    net.cy = nets.length === 1 ? 0 : (h + 30) / step * .75 * Math.sin(a);
  });
  const at = new Map();
  for (const net of nets) for (const p of net.at) at.set(p.id, { x: net.cx + p.x, y: net.cy + p.y, above: p.above });
  return { nets, at };
}

const R = 25; // bán kính một máy

function renderNet() {
  const svg = $("net"), focus = focused();
  const refocus = svg.contains(document.activeElement) ? document.activeElement.dataset.id : null;
  svg.replaceChildren();
  const { nets, at } = layout();
  const edge = (f, g) => g(...nets.map(f));
  const x0 = edge(c => c.cx - c.w, Math.min) - 8, x1 = edge(c => c.cx + c.w, Math.max) + 8;
  const y0 = edge(c => c.cy - c.h, Math.min) - 22, y1 = edge(c => c.cy + c.h, Math.max) + 8;
  svg.setAttribute("viewBox", `${x0} ${y0} ${x1 - x0} ${y1 - y0}`);
  if (nets.length > 1) for (const c of nets) el(svg, "rect", { class: "net-box", x: c.cx - c.w, y: c.cy - c.h, width: 2 * c.w, height: 2 * c.h, rx: 12 });
  if (!S.over) for (const key of S.linked) {
    const [a, b] = key.split("-").map(id => at.get(+id));
    if (a && b) el(svg, "line", { class: "idle", x1: a.x, y1: a.y, x2: b.x, y2: b.y });
  }
  const rates = linkRates(), top = Math.max(1, ...rates.values());
  $("net-note").textContent = S.over ? "Tổng cả lần gửi. Mũi tên dày hơn là gửi nhiều chunk hơn. Bấm vào một máy để chỉ xem máy đó."
    : "Mũi tên dày hơn là đang gửi nhanh hơn. Bấm vào một máy để chỉ xem máy đó.";
  // Mũi tên của người gửi vẽ sau cùng để không bị che.
  for (const [key, rate] of [...rates].sort((a, b) => a[0].startsWith("0>") - b[0].startsWith("0>"))) {
    const [from, to] = key.split(">").map(Number), a = at.get(from), b = at.get(to);
    if (!a || !b) continue;
    const kind = from === ORIGIN ? "origin" : "member", width = 1 + 5 * rate / top;
    const g = el(svg, "g", { class: focus !== null && focus !== from && focus !== to ? "dim" : "" });
    // Cong nhẹ sang một bên, để hai chiều giữa hai máy không đè lên nhau.
    const d = Math.hypot(b.x - a.x, b.y - a.y) || 1, ux = (b.x - a.x) / d, uy = (b.y - a.y) / d;
    const bend = Math.min(26, d * .13), cx = (a.x + b.x) / 2 - uy * bend, cy = (a.y + b.y) / 2 + ux * bend;
    const start = toward(a, { x: cx, y: cy }, R + 3), tipAt = toward(b, { x: cx, y: cy }, R + 4);
    const size = 6 + width, base = toward(tipAt, { x: cx, y: cy }, size);
    el(g, "path", { class: `link ${kind}` + (S.relayed.has(pair(from, to)) ? " relay" : ""), d: `M${start.x} ${start.y}Q${cx} ${cy} ${base.x} ${base.y}` }).style.strokeWidth = width;
    const vx = (tipAt.x - base.x) / size, vy = (tipAt.y - base.y) / size, half = size * .6;
    el(g, "path", { class: "head " + kind, d: `M${tipAt.x} ${tipAt.y}L${base.x - vy * half} ${base.y + vx * half}L${base.x + vy * half} ${base.y - vx * half}Z` });
    const hit = el(g, "path", { d: `M${start.x} ${start.y}Q${cx} ${cy} ${tipAt.x} ${tipAt.y}`, fill: "none", stroke: "transparent", "stroke-width": 16 });
    const way = S.relayed.has(pair(from, to)) ? "qua relay" : "nối thẳng";
    tip(hit, () => `${nameOf(from)} → ${nameOf(to)}: ` + (S.over ? "" : num(rate / MIB, 1) + " MiB/s, ") + `tổng ${num(S.flow.get(key) ?? 0)} chunk, ${way}`);
  }
  if (nets.length > 1) for (const c of nets) el(svg, "text", { class: "small", x: c.cx, y: c.cy - c.h - 6 }, "Mạng " + c.label);
  for (const [id, p] of at) {
    const m = S.members.get(id), share = m ? m.have / Math.max(S.chunks, 1) : 1;
    const g = el(svg, "g", { class: "node" + (focus === id ? " focus" : "") + (m?.gone && m.status !== "done" ? " gone" : ""), transform: `translate(${p.x} ${p.y})`, tabindex: 0, role: "button", "data-id": id });
    el(g, "circle", { class: "body", r: R });
    if (m && share > 0) {
      const round = 2 * Math.PI * (R - 5);
      el(g, "circle", { class: "ring", r: R - 5, transform: "rotate(-90)", "stroke-dasharray": `${round * share} ${round}` });
    }
    const inside = !m ? "gốc" : m.status === "done" ? "✓" : m.status === "failed" || m.status === "offline" ? "✕" : num(Math.floor(100 * share)) + "%";
    el(g, "text", { y: 5 }, inside);
    el(g, "text", { y: p.above ? -R - 8 : R + 17 }, short(nameOf(id), 15));
    g.setAttribute("aria-label", nameOf(id) + (m ? `, ${num(100 * share)} %` : ""));
    tip(g, () => nameOf(id) + (m ? `: ${num(m.have)}/${num(S.chunks)} chunk` + (m.banned ? ", bị cấm vì gửi chunk sai" : "") : ""));
    const pin = () => { pinned = pinned === id ? null : id; schedule(); };
    g.addEventListener("click", pin);
    g.addEventListener("keydown", e => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); pin(); } });
    if (refocus === String(id)) g.focus();
  }
}

function toward(from, to, dist) {
  const d = Math.hypot(to.x - from.x, to.y - from.y) || 1;
  return { x: from.x + (to.x - from.x) * dist / d, y: from.y + (to.y - from.y) * dist / d };
}

// ---------------------------------------------------------------- bản đồ chunk

const maps = new Map(); // id → {row, who, note, canvas, grid}

function renderMaps(members) {
  const css = getComputedStyle(document.documentElement);
  const color = { [ORIGIN]: css.getPropertyValue("--origin"), [HELD]: css.getPropertyValue("--held") };
  const memberColor = css.getPropertyValue("--member"), empty = css.getPropertyValue("--empty");
  const focus = focused();
  for (const [id, map] of maps) if (!S.members.has(id)) { map.row.remove(); maps.delete(id); }
  let held = false, bucketed = 1;
  for (const m of members) {
    let map = maps.get(m.id);
    if (!map) {
      const row = document.createElement("div"), label = document.createElement("div");
      const who = document.createElement("p"), note = document.createElement("p"), canvas = document.createElement("canvas");
      row.className = "map"; who.className = "who"; note.className = "note";
      label.append(who, note);
      row.append(label, canvas);
      $("maps").append(row);
      map = { row, who, note, canvas };
      maps.set(m.id, map);
      tip(canvas, e => describeCell(m.id, e));
    }
    map.who.textContent = map.who.title = nameOf(m.id);
    map.note.textContent = stateText(m);
    if (!S.chunks) continue;

    // Ô to nhất mà cả bản đồ vẫn vừa chiều cao dành cho mỗi máy; file quá nhiều chunk
    // thì một ô gộp vài chunk.
    const width = map.canvas.clientWidth, budget = Math.min(110, Math.max(34, 440 / members.length));
    let size = 18, per = 1;
    const fits = () => Math.ceil(Math.ceil(S.chunks / per) / Math.floor(width / size)) * size <= budget;
    while (size > 4 && !fits()) size--;
    while (!fits() && per < S.chunks) per++;
    bucketed = Math.max(bucketed, per);
    const cols = Math.floor(width / size), rows = Math.ceil(Math.ceil(S.chunks / per) / cols), scale = devicePixelRatio || 1;
    map.grid = { size, per, cols };
    map.canvas.style.height = rows * size + "px";
    map.canvas.width = width * scale;
    map.canvas.height = rows * size * scale;
    const ctx = map.canvas.getContext("2d");
    ctx.scale(scale, scale);
    const cell = size - (size >= 7 ? 2 : 1);
    for (let i = 0; i * per < S.chunks; i++) {
      const src = majority(m.src, i * per, Math.min((i + 1) * per, S.chunks));
      const x = i % cols * size, y = Math.floor(i / cols) * size;
      ctx.globalAlpha = 1;
      ctx.fillStyle = empty;
      ctx.fillRect(x, y, cell, cell);
      if (src === NONE) continue;
      held ||= src === HELD;
      // Đang chọn một máy: chỉ tô rõ các chunk đi ra từ máy đó.
      ctx.globalAlpha = focus !== null && focus !== src && focus !== m.id ? .15 : 1;
      ctx.fillStyle = color[src] ?? memberColor;
      ctx.fillRect(x, y, cell, cell);
    }
  }
  $("key-held").hidden = !held;
  $("map-note").textContent = !S.chunks ? "" : focus !== null ? `Đang tô rõ các chunk đi ra từ ${nameOf(focus)} và bản đồ của chính máy đó.`
    : (bucketed > 1 ? `Mỗi ô là ${bucketed} chunk.` : "Mỗi ô là một chunk.") + " Đưa chuột vào ô để biết nhận từ máy nào.";
}

const stateText = m => {
  const percent = num(Math.floor(100 * m.have / Math.max(S.chunks, 1))) + " %";
  switch (m.status) {
    case "waiting": return "đang chờ";
    case "done": return "✓ đã đủ" + (m.banned ? ", bị cấm" : "");
    case "failed": return `✕ ${percent}` + (m.banned ? ", bị cấm" : ", hỏng");
    case "offline": return `✕ ${percent}, mất kết nối`;
  }
  return percent;
};

// majority: nguồn hay gặp nhất trong các chunk của một ô; NONE nếu quá nửa chưa có.
function majority(src, from, to) {
  if (to - from === 1) return src[from];
  const count = new Map();
  let best = NONE;
  for (let i = from; i < to; i++) {
    count.set(src[i], (count.get(src[i]) ?? 0) + 1);
    if (count.get(src[i]) > (count.get(best) ?? 0)) best = src[i];
  }
  return best;
}

function describeCell(id, e) {
  const map = maps.get(id), m = S.members.get(id);
  if (!map?.grid || !m) return "";
  const { size, per, cols } = map.grid, box = map.canvas.getBoundingClientRect();
  const col = Math.floor((e.clientX - box.left) / size), row = Math.floor((e.clientY - box.top) / size);
  const first = (row * cols + col) * per;
  if (col < 0 || col >= cols || row < 0 || first >= S.chunks) return "";
  const src = majority(m.src, first, Math.min(first + per, S.chunks));
  const what = per > 1 ? `Chunk ${first}–${Math.min(first + per, S.chunks) - 1}` : `Chunk ${first}`;
  return `${what}: ` + (src === NONE ? "chưa có" : src === HELD ? "có sẵn từ lần tải trước" : (per > 1 ? "phần lớn " : "") + "nhận từ " + nameOf(src));
}

// ---------------------------------------------------------------- bảng và sự kiện

function renderMatrix(members) {
  const table = $("matrix");
  table.replaceChildren();
  if (!members.length) return;
  const row = (cells, tag) => {
    const tr = table.insertRow();
    cells.forEach((text, i) => {
      const c = document.createElement(i === 0 ? "th" : tag);
      c.textContent = text;
      tr.append(c);
    });
  };
  row(["từ \\ tới", ...members.map(m => short(nameOf(m.id), 15)), "tổng gửi"], "th");
  for (const from of [ORIGIN, ...members.map(m => m.id)]) {
    const counts = members.map(m => S.flow.get(from + ">" + m.id) ?? 0);
    row([short(nameOf(from), 15), ...counts.map((c, i) => members[i].id === from ? "–" : num(c)), num(counts.reduce((a, b) => a + b, 0))], "td");
  }
}

let drawnEvents = 0;
function renderEvents() {
  const list = $("events");
  if (drawnEvents > S.events.length) { list.replaceChildren(); drawnEvents = 0; }
  for (; drawnEvents < S.events.length; drawnEvents++) {
    const { t, text, bad } = S.events[drawnEvents];
    const li = document.createElement("li"), time = document.createElement("time"), span = document.createElement("span");
    time.textContent = S.started && t >= S.started ? "+" + num((t - S.started) / 1000, 1) + " s" : "";
    span.textContent = text;
    if (bad) span.className = "bad";
    li.append(time, span);
    list.prepend(li); // mới nhất ở trên
  }
}

// ---------------------------------------------------------------- chú thích khi đưa chuột

function tip(target, text) {
  target.addEventListener("pointermove", e => {
    const t = text(e), box = $("tip");
    box.hidden = !t;
    box.textContent = t;
    box.style.left = Math.min(e.clientX + 14, innerWidth - box.offsetWidth - 8) + "px";
    box.style.top = Math.min(e.clientY + 16, innerHeight - box.offsetHeight - 8) + "px";
  });
  target.addEventListener("pointerleave", () => { $("tip").hidden = true; });
}

// ---------------------------------------------------------------- kết nối

reset();
const source = new EventSource("events");
source.addEventListener("mode", e => {
  // Vừa nối, hoặc vừa nối lại: máy chủ gửi lại từ đầu.
  reset();
  S.mode = e.data;
  schedule();
});
source.addEventListener("message", e => { apply(JSON.parse(e.data)); schedule(); });
source.addEventListener("end", () => { source.close(); schedule(); });
source.addEventListener("error", () => { S.lost = !S.over; schedule(); });
addEventListener("resize", schedule);
matchMedia("(prefers-color-scheme: dark)").addEventListener("change", schedule);
