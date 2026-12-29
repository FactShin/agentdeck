"use strict";

const $ = (id) => document.getElementById(id);

const shortcuts = {
  1: "a1", 2: "a2", 3: "a3", 4: "a4", 5: "a5", 6: "a6",
  q: "c1", w: "c2", e: "c3", r: "c4", s: "c5", f: "c6",
  c: "kp", v: "jp",
  ArrowUp: "ju", ArrowDown: "jd", ArrowLeft: "jl", ArrowRight: "jr",
};
const turns = { z: "kl", x: "kr" };

const controls = new Map();
for (const el of document.querySelectorAll("[data-control]")) controls.set(el.dataset.control, el);
const agents = ["a1", "a2", "a3", "a4", "a5", "a6"].map((name) => controls.get(name));

/* ------------------------------------------------------------- sending --- */

// One request at a time, so that a release never overtakes its press.
let queue = Promise.resolve();

function post(path, body) {
  const sent = queue.then(async () => {
    const answer = await fetch(path, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
    const result = await answer.json().catch(() => ({}));
    if (!answer.ok) throw new Error(result.error || "The simulator did not accept that.");
  });
  queue = sent.catch(() => {});
  return sent;
}

const down = new Set();

function press(control) {
  if (down.has(control)) return;
  down.add(control);
  controls.get(control).classList.add("pressed");
  post("input", { control, kind: "down" }).catch(() => {});
}

function release(control) {
  if (!down.delete(control)) return;
  controls.get(control).classList.remove("pressed");
  post("input", { control, kind: "up" }).catch(() => {});
}

function releaseAll() {
  for (const control of [...down]) release(control);
}

let angle = 0;

function turn(control, steps) {
  angle += (control === "kr" ? 18 : -18) * steps;
  $("mark").style.setProperty("--turn", angle + "deg");
  post("input", { control, kind: "turn", steps }).catch(() => {});
}

/* ----------------------------------------------------- mouse and touch --- */

for (const [control, el] of controls) {
  if (control === "kp") continue;
  el.addEventListener("pointerdown", (event) => {
    if (event.button !== 0) return;
    el.setPointerCapture(event.pointerId);
    press(control);
  });
  for (const end of ["pointerup", "pointercancel", "lostpointercapture"]) {
    el.addEventListener(end, () => release(control));
  }
}

for (const el of document.querySelectorAll("[data-turn]")) {
  el.addEventListener("click", () => turn(el.dataset.turn, 1));
}

// The knob is pressed by a click and turned by dragging around its middle, so
// a press counts only once it is clear that it is not a turn.
const knob = controls.get("kp");
let drag = null;

function pointerAngle(event) {
  const box = knob.getBoundingClientRect();
  return Math.atan2(event.clientY - box.y - box.height / 2, event.clientX - box.x - box.width / 2) * 180 / Math.PI;
}

knob.addEventListener("pointerdown", (event) => {
  if (event.button !== 0) return;
  knob.setPointerCapture(event.pointerId);
  drag = { x: event.clientX, y: event.clientY, from: pointerAngle(event), turned: false };
});
knob.addEventListener("pointermove", (event) => {
  if (!drag) return;
  if (!drag.turned && Math.hypot(event.clientX - drag.x, event.clientY - drag.y) < 6) return;
  drag.turned = true;
  const now = pointerAngle(event);
  const moved = ((now - drag.from + 540) % 360) - 180;
  const steps = Math.trunc(moved / 18);
  if (steps === 0) return;
  drag.from += steps * 18;
  turn(steps > 0 ? "kr" : "kl", Math.abs(steps));
});
knob.addEventListener("pointerup", () => {
  if (drag && !drag.turned) {
    press("kp");
    release("kp");
  }
  drag = null;
});
knob.addEventListener("pointercancel", () => { drag = null; });

let wheel = 0;
document.querySelector(".knob").addEventListener("wheel", (event) => {
  event.preventDefault();
  // A notch is about 100 pixels or 3 lines, a touchpad sends much smaller ones.
  wheel += event.deltaMode === 0 ? event.deltaY / 100 : event.deltaY / 3;
  const steps = Math.trunc(wheel);
  if (steps === 0) return;
  wheel -= steps;
  turn(steps > 0 ? "kr" : "kl", Math.min(Math.abs(steps), 10));
}, { passive: false });

$("pad").addEventListener("contextmenu", (event) => event.preventDefault());

/* ------------------------------------------------------------ keyboard --- */

const keyDown = new Map(); // the physical key and the control it holds down

document.addEventListener("keydown", (event) => {
  if (event.ctrlKey || event.metaKey || event.altKey || event.target.matches("input")) return;
  const key = event.key.length === 1 ? event.key.toLowerCase() : event.key;
  let control = shortcuts[key];
  if (key === " " || key === "Enter") control = event.target.dataset?.control;
  if (control) {
    event.preventDefault();
    if (event.repeat) return;
    keyDown.set(event.code, control);
    press(control);
  } else if (turns[key]) {
    event.preventDefault();
    turn(turns[key], 1);
  }
});
document.addEventListener("keyup", (event) => {
  const control = keyDown.get(event.code);
  if (!control) return;
  event.preventDefault();
  keyDown.delete(event.code);
  release(control);
});
window.addEventListener("blur", releaseAll);
window.addEventListener("pagehide", releaseAll);

/* ------------------------------------------------------- fake sessions --- */

for (const el of document.querySelectorAll("[data-action]")) {
  el.addEventListener("click", async () => {
    const session = Number(document.querySelector("input[name=session]:checked").value);
    try {
      await post("script", { action: el.dataset.action, session });
      $("script-result").textContent = "";
    } catch (err) {
      $("script-result").textContent = err.message;
    }
  });
}

/* ------------------------------------------------------------- drawing --- */

function keyFace(el, hint) {
  const name = document.createElement(el.matches(".agent") ? "span" : "b");
  const key = document.createElement("kbd");
  key.textContent = hint;
  if (!el.matches(".agent")) {
    el.append(name, key);
    return name;
  }
  const lens = document.createElement("span");
  lens.className = "lens";
  for (const layer of ["light", "dip"]) {
    const i = document.createElement("i");
    i.className = layer;
    lens.append(i);
  }
  const row = document.createElement("span");
  row.className = "name";
  row.append(name, key);
  el.append(lens, row);
  return name;
}

const names = new Map();
for (const [hint, control] of Object.entries(shortcuts)) {
  const el = controls.get(control);
  if (el.matches(".agent, .command")) names.set(control, keyFace(el, hint.toUpperCase()));
}

function text(id, value) {
  const el = $(id);
  if (el.textContent !== value) el.textContent = value;
  el.hidden = value === "";
}

function drawLight(light, i) {
  const el = agents[i];
  el.classList.toggle("lit", light.color !== "");
  el.classList.toggle("blink", light.blink);
  el.classList.toggle("codex", light.codex);
  el.classList.toggle("selected", light.selected);
  el.style.setProperty("--c", light.color || "transparent");
  names.get("a" + (i + 1)).textContent = light.text;
  const tool = light.color === "" ? "" : light.codex ? ", Codex" : ", Claude Code";
  el.setAttribute("aria-label", `Agent key ${i + 1}${tool}, ${light.text}${light.selected ? ", selected" : ""}`);
}

function drawCard(card, waiting) {
  text("card-title", card ? card.folder || "Unknown folder" : "No session selected");
  text("card-where", card ? `${card.tool} on ${card.computer}` : "Press a lit key to select its session.");
  text("card-state", card ? card.text : "");
  $("card-lamp").style.setProperty("--c", card?.color || "transparent");

  const request = card?.request;
  $("request").hidden = !request;
  if (request) {
    text("request-title", `Asks for ${request.tool}`);
    text("request-summary", request.detail.includes(request.summary) ? "" : request.summary);
    text("request-detail", request.detail);
    text("request-left", `${request.left} left`);
    text("request-queued", request.queued ? `${request.queued} more after this` : "");
  }
  const others = `${waiting} ${card ? "other " : ""}${waiting === 1 ? "session needs" : "sessions need"} you.`;
  text("waiting", waiting ? others : "");
}

// Tell the simulator which request can be read here. It accepts an approval
// only for that one.
let reported = "";
let showing = "";

function reportShown() {
  const tag = document.visibilityState === "visible" ? showing : "";
  if (tag === reported) return;
  reported = tag;
  post("shown", { tag }).catch(() => { reported = ""; });
}
document.addEventListener("visibilitychange", reportShown);

function drawTyped(state) {
  const items = state.typed.map((typed) => {
    const li = document.createElement("li");
    li.textContent = typed.held ? `${typed.keys} (held)` : typed.keys;
    return li;
  });
  $("typed").replaceChildren(...items);
  $("typed-none").hidden = items.length > 0;
  text("holding", state.holding.length ? `Holding ${state.holding.join(", ")} until you let go.` : "");
}

let nopes = -1;

function drawNope(state) {
  if (nopes >= 0 && state.nopes !== nopes) {
    for (const el of state.nopeKey ? [agents[state.nopeKey - 1]] : agents) {
      el.classList.remove("nope");
      void el.offsetWidth; // starts the blink again if it is still running
      el.classList.add("nope");
      setTimeout(() => el.classList.remove("nope"), 500);
    }
  }
  nopes = state.nopes;
}

let typedBefore = "";

function draw(state) {
  $("link").textContent = state.connected ? "Pad connected" : "The pad is waiting for agentdeck";
  $("link").classList.toggle("bad", !state.connected);
  $("pad").classList.toggle("off", !state.connected);
  state.lights.forEach(drawLight);
  drawNope(state);
  drawCard(state.card, state.waiting);
  $("screen").hidden = !state.screen;
  if (state.screen) $("screen-text").textContent = state.screen.map((row) => row.padEnd(20)).join("\n");
  const typed = JSON.stringify([state.typed, state.holding]);
  if (typed !== typedBefore) drawTyped(state);
  typedBefore = typed;

  const tag = state.card?.request?.tag ?? "";
  if (tag !== showing) {
    showing = tag;
    $("announce").textContent = tag ? `${state.card.folder} asks for ${state.card.request.tool}` : "";
    reportShown();
  }
}

const events = new EventSource("events");
events.addEventListener("setup", (event) => {
  const setup = JSON.parse(event.data);
  for (const [control, label] of Object.entries(setup.labels)) names.get(control).textContent = label;
  $("script").hidden = !setup.script;
  if (!setup.script) $("notice").textContent = "It shows your real sessions.";
  reported = "";
  reportShown();
});
events.addEventListener("state", (event) => draw(JSON.parse(event.data)));
events.addEventListener("error", () => {
  $("link").textContent = "The simulator has stopped. Start it again and open the new address.";
  $("link").classList.add("bad");
  $("pad").classList.add("off");
  releaseAll();
});
