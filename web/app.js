const $ = (id) => document.getElementById(id);
const wait = (ms) => new Promise((done) => setTimeout(done, ms));
const calm = matchMedia("(prefers-reduced-motion: reduce)");
const root = document.documentElement;

// The inks for everything that is not the artwork itself.
const themes = {
  vault: ["#0c2a30", "#1b4148", "#f6b93b", "#e4572e"],
  cipher: ["#10194f", "#222e78", "#ff9a5c", "#2f4fe0"],
  hash: ["#3b0d2c", "#5a2247", "#ff9d7e", "#e0355f"],
  firewall: ["#2a0b12", "#4b1c24", "#ffc22e", "#e8411f"],
  tunnel: ["#0b2b3a", "#1c4556", "#7fe0c3", "#f26b3a"],
  mesh: ["#1c0b33", "#371f57", "#ff7fa3", "#e0477a"],
};

async function api(path, body) {
  const options = body ? { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) } : {};
  let reply;
  try {
    reply = await fetch(path, options);
  } catch {
    throw Object.assign(new Error("We can't reach the post office. Check your connection and try again."), { status: 0 });
  }
  const data = await reply.json().catch(() => ({}));
  if (!reply.ok) throw Object.assign(new Error(data.error || "Something went wrong. Try again."), { status: reply.status });
  return data;
}

/* ---------- The lock ---------- */

const SIZE = 1024; // every message is padded to this, so its length gives nothing away
const toBase64 = (bytes) => btoa(String.fromCharCode(...bytes));
const fromBase64 = (text) => Uint8Array.from(atob(text), (letter) => letter.charCodeAt(0));
const toHex = (bytes) => [...bytes].map((n) => n.toString(16).padStart(2, "0")).join("");
const random = (length) => crypto.getRandomValues(new Uint8Array(length));
const tidy = (text) => text.replace(/\s+/g, " ").trim();
const fingerprint = async (sealed) => toHex(new Uint8Array(await crypto.subtle.digest("SHA-256", sealed)));

// A secret locks one card. It must never lock two different messages that leave the browser.
let secret;
const newSecret = () => { secret = { key: random(32), nonce: random(12), used: false }; };
newSecret();

const importKey = (raw, use) => crypto.subtle.importKey("raw", raw, "AES-GCM", false, [use]);

async function lock(words) {
  const { key, nonce } = secret;
  const padded = new Uint8Array(SIZE).fill(32);
  const text = new TextEncoder().encode(JSON.stringify(words));
  if (text.length > SIZE) throw new Error("That message is too long to fit on the card.");
  padded.set(text);
  const locked = await crypto.subtle.encrypt({ name: "AES-GCM", iv: nonce }, await importKey(key, "encrypt"), padded);
  const sealed = new Uint8Array(nonce.length + locked.byteLength);
  sealed.set(nonce);
  sealed.set(new Uint8Array(locked), nonce.length);
  return sealed;
}

// Fails if the key is wrong or if even one bit of the card has changed.
async function unlock(sealed, key) {
  const text = await crypto.subtle.decrypt({ name: "AES-GCM", iv: sealed.slice(0, 12) }, await importKey(key, "decrypt"), sealed.slice(12));
  return JSON.parse(new TextDecoder().decode(text));
}

const toLink = (key) => toBase64(key).replaceAll("+", "-").replaceAll("/", "_").replace("=", "");
function fromLink(text) {
  try {
    const key = fromBase64(text.replaceAll("-", "+").replaceAll("_", "/"));
    return key.length === 32 ? key : null;
  } catch {
    return null;
  }
}

/* ---------- The poster ---------- */

let designs = [];
let design;
let print = ""; // the fingerprint of what is on the card right now

const artURL = (id, number) => `/art/${id}.svg?print=${number}`;
const stampURL = (id) => `${artURL(id, "9f3a22c1".repeat(8))}&stamp`;
const groups = (text) => text.match(/.{4}/g).join(" ");

// Fills the screen with the part of the drawing worth seeing, and fits the name to it.
function frame(set) {
  const { width, height } = $("scene").getBoundingClientRect();
  if (!width) return;
  const scale = Math.max(width / 1600, height / 1000);
  const w = width / scale;
  const h = height / scale;
  const focus = w < 900 ? 1235 : 800; // on a phone, look at the main picture
  const left = Math.min(Math.max(focus - w / 2, 0), 1600 - w);
  const top = (1000 - h) / 2;
  for (const svg of set.querySelectorAll("svg")) svg.setAttribute("viewBox", `${left} ${top} ${w} ${h}`);

  // The name keeps clear of the postcard. When the card flies off, it takes the whole width.
  const name = set.querySelector("[data-width]");
  const desk = $("desk");
  const wide = width > 760;
  const side = Math.min(Math.max(width * 0.04, 18), 64);
  const beside = wide && !desk.hidden && !desk.classList.contains("away");
  const right = beside ? desk.offsetLeft - 44 : width - side;
  const across = (right - side) / scale / Number(name.dataset.width);
  const down = Math.min(across * (beside ? 2 : 1.25), wide ? 1.12 : 0.8);
  let foot = 575; // just behind the foreground
  if (!wide) foot = desk.hidden || desk.classList.contains("away") ? 545 : top + ($("flip").getBoundingClientRect().top - $("scene").getBoundingClientRect().top - 16) / scale;
  name.style.transform = `translate(${left + side / scale}px, ${foot - 300 * down}px) scale(${Math.min(across, down)}, ${down})`;
}
const reframe = () => $("scene").querySelectorAll(".set").forEach(frame);

let drawing = 0;
async function paint(id, number, still) {
  const turn = ++drawing;
  const text = await (await fetch(artURL(id, number))).text();
  if (turn !== drawing) return;
  const art = new DOMParser().parseFromString(text, "image/svg+xml").documentElement;
  const set = document.createElement("div");
  set.className = still ? "set still" : "set";
  for (const group of art.querySelectorAll("[data-layer]")) {
    const layer = document.createElement("div");
    layer.className = "layer";
    layer.dataset.layer = group.dataset.layer;
    layer.style.setProperty("--depth", group.dataset.depth);
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    if (group.dataset.layer === "sky") svg.append(document.importNode(art.querySelector("defs"), true));
    svg.append(document.importNode(group, true));
    layer.append(svg);
    set.append(layer);
  }
  for (const old of $("scene").children) {
    old.classList.add("leaving");
    setTimeout(() => old.remove(), 700);
  }
  $("scene").prepend(set); // the old one fades out on top
  frame(set);
}

function choose(id) {
  design = designs.find((w) => w.id === id);
  const [ground, lift, accent, spot] = themes[id];
  root.style.setProperty("--ground", ground);
  root.style.setProperty("--lift", lift);
  root.style.setProperty("--accent", accent);
  root.style.setProperty("--spot", spot);
  for (const button of $("designs").children) {
    const chosen = button.dataset.design === id;
    button.setAttribute("aria-checked", chosen);
    button.tabIndex = chosen ? 0 : -1;
  }
  $("stamp").src = stampURL(id);
  $("send").textContent = `Send for ${money(design.pence)}`;
  $("facts").replaceChildren(
    Object.assign(document.createElement("b"), { textContent: design.line }),
    Object.assign(document.createElement("span"), { textContent: design.key }),
  );
  return paint(id, print);
}

const money = (pence) => `£${(pence / 100).toFixed(2)}`;

function buildPicker() {
  for (const w of designs) {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "design";
    button.dataset.design = w.id;
    button.setAttribute("role", "radio");
    button.setAttribute("aria-label", w.name);
    const picture = Object.assign(new Image(), { src: stampURL(w.id), alt: "" });
    button.append(picture, Object.assign(document.createElement("span"), { textContent: w.name }));
    button.addEventListener("click", () => choose(w.id));
    $("designs").append(button);
  }
  $("designs").addEventListener("keydown", (event) => {
    const step = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[event.key];
    if (!step) return;
    event.preventDefault();
    const at = designs.indexOf(design);
    const next = designs[(at + step + designs.length) % designs.length];
    choose(next.id);
    $("designs").querySelector(`[data-design=${next.id}]`).focus();
  });
}

// Layers drift with the pointer.
const drift = { x: 0, y: 0, toX: 0, toY: 0, moving: false };
function drifting() {
  drift.x += (drift.toX - drift.x) * 0.07;
  drift.y += (drift.toY - drift.y) * 0.07;
  $("scene").style.setProperty("--mx", drift.x.toFixed(4));
  $("scene").style.setProperty("--my", drift.y.toFixed(4));
  drift.moving = Math.abs(drift.toX - drift.x) + Math.abs(drift.toY - drift.y) > 0.002;
  if (drift.moving) requestAnimationFrame(drifting);
}
$("hero").addEventListener("pointermove", (event) => {
  if (calm.matches || event.pointerType === "touch") return;
  drift.toX = (event.clientX / innerWidth) * 2 - 1;
  drift.toY = (event.clientY / innerHeight) * 2 - 1;
  if (!drift.moving) {
    drift.moving = true;
    requestAnimationFrame(drifting);
  }
});
const resized = new ResizeObserver(reframe);
resized.observe($("scene"));
resized.observe($("desk"));
new ResizeObserver(() => root.style.setProperty("--facts", `${$("facts").offsetHeight}px`)).observe($("facts")); // the ground continues behind the words

/* ---------- Writing ---------- */

const ideas = [
  "The wifi password is on the back of the fridge. Do not tell Dave.",
  "I am the one who pushed to production on a Friday.",
  "The biscuits are behind the printer paper. Nobody looks there.",
  "Meet me by the server room at noon. Bring snacks and a long cable.",
  "I still use my cat's name as a password. Please do not tell the cat.",
  "The surprise party is on Thursday. Act surprised.",
  "It was DNS. It is always DNS.",
];
let lastIdea;
$("muse").addEventListener("click", () => {
  const fresh = ideas.filter((idea) => idea !== lastIdea);
  lastIdea = fresh[Math.floor(Math.random() * fresh.length)];
  $("message").value = lastIdea;
  if (!$("to").value) $("to").value = "You";
  if (!$("from").value) $("from").value = "Me";
  measure();
  changed();
});

const written = () => ({ to: tidy($("to").value), from: tidy($("from").value), message: tidy($("message").value) });

// Locks what has been written so far and draws the picture that belongs to it.
let looks = 0;
async function preview(still) {
  const look = ++looks;
  const found = await fingerprint(await lock(written()));
  if (look !== looks) return;
  print = found;
  $("street").textContent = groups(print.slice(0, 32));
  if (design) await paint(design.id, print, still);
}

let pausing;
function changed() {
  if (secret.used) { // this one has left the browser already, so the next message needs its own
    newSecret();
    ticket = null;
  }
  clearTimeout(pausing);
  pausing = setTimeout(() => preview(true), 140);
}
for (const id of ["message", "to", "from"]) $(id).addEventListener("input", changed);

// Handwriting gets smaller as the message gets longer, so it always fits the card.
function measure() {
  const box = $("message");
  $("count").textContent = `${180 - box.value.length} left`;
  box.style.fontSize = "";
  shrink(box, parseFloat(getComputedStyle(box).fontSize));
}
function shrink(box, size) {
  while (box.scrollHeight > box.clientHeight + 1 && size > 13) box.style.fontSize = `${--size}px`;
}
$("message").addEventListener("input", () => {
  measure();
  $("problem").textContent = "";
});
addEventListener("resize", measure);

/* ---------- Sending ---------- */

let mine = null; // the card being followed
let ticket = null; // kept until a card is accepted, so trying again never makes two
let draft; // what was written, to put back if the card has to be sent again

$("form").addEventListener("submit", async (event) => {
  event.preventDefault();
  if ($("send").disabled) return;
  if (!tidy($("message").value)) {
    $("problem").textContent = "Write a message first, or let us write it for you.";
    $("message").focus();
    return;
  }
  $("send").disabled = true;
  $("problem").textContent = "";
  ticket ??= toHex(random(16));
  try {
    clearTimeout(pausing);
    await preview(true); // so the picture is the one that belongs to this message
    const start = performance.now();
    const sealed = await lock(written());
    const took = performance.now() - start;
    secret.used = true;
    const key = secret.key;
    const noise = toBase64(sealed);
    mine = await api("/api/cards", { key: ticket, design: design.id, sealed: noise, method: new FormData($("form")).get("method") });
    ticket = null;
    follow(mine, { key, noise, took });
  } catch (error) {
    if (error.status && error.status < 500 && error.status !== 429) ticket = null; // it was refused, so the next one is new
    $("problem").textContent = error.message;
  } finally {
    $("send").disabled = false;
  }
});

// Runs draw(0) to draw(1).
async function animate(length, draw) {
  if (calm.matches) return draw(1);
  const start = performance.now();
  for (let share = 0; share < 1;) {
    await new Promise(requestAnimationFrame);
    share = Math.min((performance.now() - start) / length, 1);
    draw(share);
  }
}

// The handwriting turns into the locked message, letter by letter.
async function scramble(noise) {
  const box = $("message");
  const words = box.value;
  draft = { message: words, to: $("to").value, from: $("from").value };
  box.classList.add("noise");
  box.style.fontSize = "";
  const shown = noise.slice(0, 420);
  await animate(1100, (share) => {
    const done = Math.round(share * shown.length);
    box.value = shown.slice(0, done) + words.slice(done);
    if (share > 0.6) $("to").value = $("from").value = "\u2022\u2022\u2022\u2022\u2022\u2022";
  });
}

function unscramble() {
  $("message").classList.remove("noise");
  if (draft) for (const id of ["message", "to", "from"]) $(id).value = draft[id];
  draft = null;
}

function hold(on) {
  for (const id of ["message", "to", "from"]) $(id).readOnly = on;
  for (const button of $("designs").children) button.disabled = on;
  $("till").hidden = on;
  $("track").hidden = !on;
}

const seconds = (ms) => (ms < 995 ? `${Math.max(1, Math.round(ms))} ms` : `${(ms / 1000).toFixed(1)} s`);
const counters = { payments: "Payments", press: "The print room", courier: "The courier" };

function step(name, state, note = "") {
  const line = $("steps").querySelector(`[data-step=${name}]`);
  line.className = state;
  line.querySelector("span").textContent = note;
}

// Waits until the card has reached a state, and says so if a closed counter is holding it up.
async function reached(id, wanted, line) {
  const order = ["posted", "paid", "printed", "delivered"];
  for (let tries = 0; ; tries++) {
    try {
      const now = await api(`/api/cards/${id}`);
      if (now.state === "declined" || now.state === "lost" || order.indexOf(now.state) >= order.indexOf(wanted)) {
        $("news").textContent = "";
        step(line, "now");
        return now;
      }
      const courierShut = office?.services.some((s) => s.name === "courier" && !s.open);
      const holding = courierShut ? "courier" : now.waitingOn;
      if (holding) {
        step(line, "now held", "Waiting");
        $("news").textContent = `${counters[holding]} ${holding === "courier" ? "has stopped" : "is closed"}. Your card is safe on the queue.`;
      } else if (tries > 24) {
        $("news").textContent = "It's busy today. Your card is still on the queue.";
      }
    } catch (error) {
      if (error.status === 404) throw error;
      $("news").textContent = "We lost sight of your card for a moment. Looking again.";
    }
    await wait(tries < 20 ? 500 : 1500);
  }
}

async function follow(posted, { key, noise, took }) {
  const id = posted.id;
  const target = designs.find((w) => w.id === posted.design);
  hold(true);
  $("after").hidden = true;
  $("news").textContent = "";
  $("rubber").hidden = true;
  $("desk").classList.remove("landed");
  $("card").classList.add("posted");
  $("postday").textContent = new Date().toLocaleDateString("en-GB", { day: "numeric", month: "short" });
  for (const name of ["locked", "paid", "printed", "moving"]) step(name, "");

  try {
    step("locked", "now");
    await scramble(noise);
    step("locked", "done", seconds(took));

    // Each step really happens as soon as it can. The page shows them one at a time, no
    // faster than you can read, with the time each really took.
    step("paid", "now");
    let [card] = await Promise.all([reached(id, "paid", "paid"), wait(1100)]);
    if (card.state !== "paid" && card.state !== "printed" && card.state !== "delivered") return failed(card);
    step("paid", "done", seconds(card.times.paid - card.times.posted));

    step("printed", "now");
    [card] = await Promise.all([reached(id, "printed", "printed"), wait(1000)]);
    if (card.state === "lost") return failed(card);
    step("printed", "done", seconds(card.times.printed - card.times.paid));

    await load($("front"), `/api/cards/${id}/front.svg`);
    $("card").classList.add("turned");
    await wait(1300);

    root.style.setProperty("--long", `${target.seconds}s`);
    step("moving", "now");
    const journey = fly($("front").src);
    [card] = await Promise.all([reached(id, "delivered", "moving"), journey]);
    root.style.removeProperty("--long");
    if (card.state === "lost") return failed(card);
    step("moving", "done", seconds(card.times.delivered - card.times.printed));
    landed(card, key);
  } catch (error) {
    $("news").textContent = error.message;
    finish([["Start again", reset, "send"]]);
  }
}

// Loads a print. The print room also hands them out, so if it is closed, keep asking.
async function load(picture, src) {
  for (let tries = 0; tries < 20; tries++) {
    picture.src = tries ? `${src}?again=${tries}` : src;
    try {
      await picture.decode();
      return;
    } catch {
      $("facts").textContent = "The print room is closed for a moment. Waiting for it to hand over the card.";
      await wait(1500);
    }
  }
}

// The card leaves the desk and shrinks away into the picture.
async function fly(src) {
  const from = $("flip").getBoundingClientRect();
  const body = $("scene").querySelector(".set:not(.leaving) [data-layer=far]")?.getBoundingClientRect();
  $("desk").classList.add("away");
  reframe();
  if (calm.matches || !body) return;
  const plane = Object.assign(new Image(), { src, className: "flying", alt: "" });
  Object.assign(plane.style, { left: `${from.left}px`, top: `${from.top}px`, width: `${from.width}px` });
  document.body.append(plane);
  const x = Math.min(innerWidth * 0.76, innerWidth - 60) - (from.left + from.width / 2);
  const y = innerHeight * 0.2 - (from.top + from.height / 2);
  await plane.animate([
    { transform: "none" },
    { transform: `translate(${-from.width * 0.35}px, ${y * 0.35}px) scale(.62) rotate(-13deg)`, offset: 0.35 },
    { transform: `translate(${x * 0.2 - from.width * 0.25}px, ${y * 0.95}px) scale(.24) rotate(9deg)`, offset: 0.72 },
    { transform: `translate(${x}px, ${y}px) scale(.015) rotate(26deg)` },
  ], { duration: 2900, easing: "cubic-bezier(.45, .05, .4, 1)" }).finished;
  plane.remove();
}

function landed(card, key) {
  $("desk").classList.remove("away");
  $("desk").classList.add("landed");
  reframe();
  $("news").textContent = "Delivered. The key is inside the link, and we never saw it. Only share it with the person it's for.";
  const link = `${location.origin}/c/${card.id}#${toLink(key)}`;
  finish([
    ["Open the card", link, "send"],
    ["Copy link", async (button) => {
      try {
        await navigator.clipboard.writeText(link);
        button.textContent = "Copied";
      } catch {
        prompt("Copy this link", link);
      }
    }],
    ["Send another", reset],
  ]);
}

function failed(card) {
  if (card.state === "declined") {
    step("paid", "done", "Declined");
    $("rubber").hidden = false;
    $("news").textContent = "That card was empty. Nothing was charged or printed.";
    finish([["Try the working card", () => {
      reset(true);
      document.querySelector("[name=method][value=good]").checked = true;
      $("send").focus();
    }, "send"]]);
    return;
  }
  $("news").textContent = "Your card got lost in the post. We're sorry. Please send it again.";
  finish([["Try again", () => reset(true), "send"]]);
}

function finish(actions) {
  $("after").replaceChildren(...actions.map(([label, action, look = "ghost"]) => {
    const linked = typeof action === "string";
    const item = document.createElement(linked ? "a" : "button");
    item.className = look;
    item.textContent = label;
    if (linked) item.href = action;
    else {
      item.type = "button";
      item.addEventListener("click", () => action(item));
    }
    return item;
  }));
  $("after").hidden = false;
}

function reset(keep) {
  mine = null;
  $("card").classList.remove("posted", "turned");
  $("desk").classList.remove("landed", "away");
  $("rubber").hidden = true;
  hold(false);
  unscramble();
  if (keep !== true) $("message").value = "";
  newSecret();
  preview();
  measure();
}

/* ---------- Reading a card ---------- */

async function read(id) {
  $("desk").hidden = true;
  $("designs").hidden = true;
  let card;
  try {
    card = await api(`/api/cards/${id}`);
  } catch (error) {
    print = await fingerprint(random(32));
    choose("vault");
    $("facts").textContent = error.message;
    return;
  }
  if (print !== card.print) {
    print = card.print;
    choose(card.design);
  }
  const say = (bold, plain = "") => $("facts").replaceChildren(
    Object.assign(document.createElement("b"), { textContent: bold }), Object.assign(document.createElement("span"), { textContent: plain }));
  document.title = "Hush: a locked postcard";
  $("heading").textContent = "A locked postcard";
  if (card.state !== "printed" && card.state !== "delivered") {
    if (card.state === "declined" || card.state === "lost") say("This card was never delivered.");
    else {
      say("This card is still on its way.", "It will open by itself.");
      setTimeout(() => read(id), 1500);
    }
    return;
  }

  const sides = [`/api/cards/${id}/front.svg`, `/api/cards/${id}/back.svg`];
  const sealed = fromBase64(card.sealed);
  const key = fromLink(location.hash.slice(1));
  const box = $("read-message");
  $("read-front").alt = `The front of the card: ${design.name}, drawn from the locked message`;
  $("read-stamp").src = `${artURL(card.design, card.print)}&stamp`;
  await load($("read-front"), sides[0]);

  const turned = (on) => $("reader-in").classList.toggle("turned", on);
  let showing = 0; // so an older animation stops when a newer one starts
  function showNoise(noise, digest) {
    showing++;
    $("read-rubber").hidden = true;
    box.classList.add("noise");
    box.style.fontSize = "";
    box.textContent = noise.slice(0, 1100);
    $("read-to").textContent = $("read-from").textContent = "\u2022\u2022\u2022\u2022\u2022\u2022";
    $("read-print").textContent = groups(digest.slice(0, 32));
  }
  async function open() {
    let words;
    try {
      words = key && await unlock(sealed, key);
    } catch { /* the wrong key */ }
    if (!words) {
      say(key ? "That key does not fit this card." : "You have the card, but not the key.", key ? "Check that you copied the whole link." : "This is all anyone sees without the full link, and that includes us.");
      return;
    }
    const mineNow = ++showing;
    const noise = box.textContent;
    await animate(1500, (share) => {
      if (mineNow !== showing) return;
      const done = Math.round(share * words.message.length);
      const left = Math.round((1 - share) * (noise.length - done));
      box.textContent = words.message.slice(0, done) + noise.slice(done, done + left);
    });
    if (mineNow !== showing) return;
    box.classList.remove("noise");
    box.textContent = words.message;
    shrink(box, parseFloat(getComputedStyle(box).fontSize));
    $("read-to").textContent = words.to || "You";
    $("read-from").textContent = words.from || "Someone";
    say("Unlocked in your browser.", "The key came from your link. We store the noise, never the words.");
  }

  showNoise(card.sealed, card.print);
  $("reading").hidden = false;
  $("tamper").hidden = !key;
  $("reader").onclick = $("turn").onclick = () => turned();
  $("save").onclick = () => save(sides, card);

  // Changes one bit of a copy, like somebody meddling with it on the way, then tries to open it.
  let broken = false;
  $("tamper").onclick = async () => {
    broken = !broken;
    $("tamper").textContent = broken ? "Put it back" : "Tamper with it";
    if (!broken) {
      $("read-front").src = sides[0];
      showNoise(card.sealed, card.print);
      paint(card.design, card.print, true);
      turned(true);
      await wait(700);
      return broken ? undefined : open();
    }
    const copy = sealed.slice();
    const at = 60 + random(1)[0]; // somewhere you can see it
    copy[at] ^= 1 << (random(1)[0] % 8);
    const digest = await fingerprint(copy);
    showNoise(toBase64(copy), digest);
    const letter = [...toBase64(copy)].findIndex((one, i) => one !== card.sealed[i]);
    const flagged = Object.assign(document.createElement("mark"), { textContent: box.textContent[letter] });
    box.replaceChildren(box.textContent.slice(0, letter), flagged, box.textContent.slice(letter + 1));
    $("read-front").src = artURL(card.design, digest);
    paint(card.design, digest, true);
    turned(true);
    try {
      await unlock(copy, key);
    } catch {
      $("read-rubber").hidden = false;
      say(`We changed 1 bit out of ${(sealed.length * 8).toLocaleString("en-GB")}.`, "Your browser noticed and refused to open it. The picture changed too, so turn it over.");
    }
  };

  await wait(2000);
  if (broken) return;
  turned(true);
  await wait(1300);
  if (!broken) open();
}

async function save(sides, card) {
  $("save").disabled = true;
  try {
    const canvas = Object.assign(document.createElement("canvas"), { width: 1600, height: 2040 });
    const pen = canvas.getContext("2d");
    pen.fillStyle = themes[card.design][0];
    pen.fillRect(0, 0, 1600, 2040);
    for (const [i, src] of sides.entries()) {
      const picture = Object.assign(new Image(1600, 1000), { src });
      await picture.decode();
      pen.drawImage(picture, 0, i * 1040, 1600, 1000);
    }
    const file = await new Promise((done) => canvas.toBlob(done, "image/png"));
    const link = Object.assign(document.createElement("a"), { href: URL.createObjectURL(file), download: `hush-${card.design}-${card.no}.png` });
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 10000);
  } finally {
    $("save").disabled = false;
  }
}

/* ---------- The sorting office ---------- */

let office = null;
const tiles = new Map();
const roomFor = { posted: 16, paid: 16, printed: 16, delivered: 20 };

function tile(card) {
  let element = tiles.get(card.no);
  if (!element) {
    element = document.createElement("div");
    element.className = "tile";
    const name = designs.find((w) => w.id === card.design)?.name;
    element.append(Object.assign(new Image(), { src: artURL(card.design, card.print), alt: `Card ${card.no}, ${name}`, title: `No. ${card.no}, ${name}` }));
    tiles.set(card.no, element);
  }
  element.classList.toggle("mine", mine?.no === card.no);
  return element;
}

function sort(cards) {
  const before = new Map([...tiles].filter(([, el]) => el.isConnected).map(([no, el]) => [no, el.getBoundingClientRect()]));
  for (const shelf of document.querySelectorAll("[data-shelf]")) {
    const state = shelf.dataset.shelf;
    const here = cards.filter((c) => c.state === state);
    if (state !== "delivered") here.reverse(); // oldest first, like a real pile
    const shown = here.slice(0, here.length > roomFor[state] ? roomFor[state] - 1 : roomFor[state]).map(tile);
    if (here.length > roomFor[state]) shown.push(Object.assign(document.createElement("div"), { className: "more", textContent: `+${here.length - shown.length}` }));
    const slots = shelf.querySelector(".slots");
    if (shown.length !== slots.children.length || shown.some((el, i) => el !== slots.children[i])) slots.replaceChildren(...shown);
  }
  const known = new Set(cards.map((c) => c.no));
  for (const no of tiles.keys()) if (!known.has(no)) tiles.delete(no);

  if (calm.matches || document.hidden) return;
  for (const [no, element] of tiles) {
    if (!element.isConnected) continue;
    const to = element.getBoundingClientRect();
    if (to.top > innerHeight || to.bottom < 0) continue;
    const from = before.get(no);
    if (!from) element.animate([{ transform: "translateY(-26px) scale(.6)", opacity: 0 }, {}], { duration: 420, easing: "cubic-bezier(.2,.8,.2,1)" });
    else if (Math.abs(from.left - to.left) + Math.abs(from.top - to.top) > 2) {
      element.animate([
        { transform: `translate(${from.left - to.left}px, ${from.top - to.top}px) scale(${from.width / to.width})`, zIndex: 3 },
        { transform: "none", zIndex: 3 },
      ], { duration: 620, easing: "cubic-bezier(.3,.7,.2,1)" });
    }
  }
}

function show(news) {
  office = news;
  sort(news.cards);
  $("waiting").textContent = news.waiting;
  $("waiting-word").textContent = news.waiting === 1 ? "job on the queue" : "jobs on the queue";
  $("moving-state").textContent = "Held by the queue until they arrive";
  $("delivered-state").textContent = `${news.delivered.toLocaleString("en-GB")} of ${news.posted.toLocaleString("en-GB")} cards so far`;
  $("environment").textContent = { local: "Running on your own machine.", dev: "The queue, the records and the prints are real. Running in dev.", prod: "The queue, the records and the prints are real. Running in prod." }[news.environment] ?? "";
  $("office-problem").textContent = news.trouble.length ? `We can't reach the ${news.trouble.join(" or the ")} right now. Trying again.` : "";
  for (const service of news.services) {
    const box = document.querySelector(`[data-service=${service.name}]`);
    if (!box) continue;
    const button = box.querySelector("[data-close]");
    (service.name === "courier" ? $("belt") : box).classList.toggle("shut", !service.open);
    button.disabled = !service.open;
    const left = Math.ceil(service.reopensIn / 1000);
    box.querySelector(".state").textContent = !service.open ? `Closed, back in ${left || 1} s`
      : service.failing ? "Open, but something is failing"
      : service.name === "courier" ? "Working"
      : service.handled ? `Open. Last one took ${seconds(service.tookMs)}` : "Open";
  }
}

for (const button of document.querySelectorAll("[data-close]")) {
  button.addEventListener("click", async () => {
    button.disabled = true;
    try {
      await api(`/api/services/${button.dataset.close}/close`, {});
      $("office-problem").textContent = "";
    } catch (error) {
      $("office-problem").textContent = error.message;
    }
  });
}
$("rush").addEventListener("click", async () => {
  $("rush").disabled = true;
  setTimeout(() => { $("rush").disabled = false; }, 15000);
  try {
    await api("/api/rush", {});
  } catch (error) {
    $("office-problem").textContent = error.message;
  }
});

/* ---------- Start ---------- */

designs = await api("/api/designs");
buildPicker();
const reading = location.pathname.match(/^\/c\/([a-z2-7]+)$/);
if (!crypto.subtle) {
  await paint("vault", "9f3a22c1".repeat(8));
  $("desk").hidden = true;
  $("facts").textContent = "Your browser can only lock messages on a secure page. Open this address with https.";
} else if (reading) {
  addEventListener("hashchange", () => location.reload());
  read(reading[1]);
} else {
  await preview();
  choose(designs[new Date().getDate() % designs.length].id); // a different design to start with each day
}
new EventSource("/api/live").onmessage = (event) => show(JSON.parse(event.data));
