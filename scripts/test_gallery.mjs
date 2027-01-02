import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import {test} from "node:test";
import vm from "node:vm";

const script = readFileSync(new URL("../internal/library/gallery.js", import.meta.url), "utf8");
function gallery({storage = new Map(), cards = [], button, reduced = false, elements = {}, globals = {}} = {}) {
  const window = new EventTarget(), grid = new EventTarget(), viewer = new EventTarget();
  Object.assign(window, {innerHeight: 800, scrollY: 0});
  const timers = [];
  let intersect, reloads = 0;
  const document = Object.assign(new EventTarget(), {
    documentElement: {lang: "en"},
    querySelectorAll: () => [], getElementsByClassName: () => cards,
    querySelector: name => elements[name] ?? ({"#back-to-top": button, ".mast": {focus() {}}, ".media-grid": grid, ".viewer": viewer,
      "main[data-browse]": {dataset: {browse: "scope"}}})[name]
  });
  grid.dataset = {};
  grid.querySelectorAll = () => [];
  window.IntersectionObserver = class {
    constructor(callback) { intersect = callback; }
    observe(img) { intersect([{target: img, isIntersecting: true}]); }
  };
  const location = new URL("https://example.org/?album=A-one");
  location.reload = () => reloads++;
  vm.runInNewContext(script, {window, document, location, URL, URLSearchParams,
    navigator: {onLine:true}, matchMedia: query => ({matches: reduced && query.includes("prefers-reduced-motion")}), IntersectionObserver: window.IntersectionObserver,
    sessionStorage: {removeItem: key => storage.delete(key), getItem: key => storage.get(key), setItem: (key, value) => storage.set(key, value)},
    setTimeout: fn => timers.push(fn), ...globals});
  function append() {
    const img = Object.assign(new EventTarget(), {complete:true, naturalWidth:0,
      src:"https://example.org/?album=A-one&file=M-test&view=thumb"});
    grid.dispatchEvent(Object.assign(new Event("media-added"), {detail:{querySelectorAll: () => [img]}}));
    return img;
  }
  return {window, document, viewer, timers, append, reloads: () => reloads};
}

test("retry only broken thumbnails when the viewer closes, with a finite budget", () => {
  const {viewer, timers, append} = gallery();
  viewer.open = true;
  const img = append(), loaded = append();
  loaded.naturalWidth = 160;
  assert.equal(timers.length, 0);
  viewer.open = false;
  viewer.dispatchEvent(new Event("close"));
  for (let i = 0; i < 3; i++) {
    assert.equal(timers.length, 1);
    timers.shift()();
    assert.match(img.src, /file=M-test&view=thumb&retry=/);
    img.dispatchEvent(new Event("error"));
  }
  assert.equal(timers.length, 0);
  assert.ok(!loaded.src.includes("retry"));
});

test("a restored history entry refreshes after a move", () => {
  const {window, document, reloads} = gallery();
  const restore = () => window.dispatchEvent(Object.assign(new Event("pageshow"), {persisted:true}));
  restore();
  assert.equal(reloads(), 0);
  document.dispatchEvent(new Event("media-moved"));
  restore();
  assert.equal(reloads(), 1);
});

test("back to top appears after scrolling and respects reduced motion", () => {
  for (const reduced of [false, true]) {
    const button = {};
    const {window} = gallery({button, reduced});
    assert.equal(button.hidden, true);
    window.scrollY = 1800;
    window.dispatchEvent(new Event("scroll"));
    assert.equal(button.hidden, false);
    let target;
    window.scrollTo = options => { target = options; };
    button.onclick();
    assert.equal(target.top, 0);
    assert.equal(target.behavior, reduced ? "instant" : "smooth");
  }
});

const short = "https://example.org/photos/s/abcdefghijklmnop";
function sharing({selection = false, hash = "", fetch, navigator}) {
  const label = {}, copy = {}, result = {}, toggle = {setAttribute() {}}, panel = {querySelector: () => null};
  const share = {
    dataset: {share: selection ? short : "/photos/?space=S-one&album=A-one", proof: "sealed"},
    hasAttribute: key => selection && key === "data-selection", querySelector: () => label
  };
  const {window} = gallery({
    elements: {"[data-share]": share, "[data-share-toggle]": toggle, "#share": panel,
      "[data-share-result]": result, "[data-copy-share]": copy},
    globals: {scrollY: 0, AbortController, clearTimeout, fetch, navigator, location: new URL("https://example.org/photos/" + hash)}
  });
  return {window, share, toggle, panel, result, copy, label};
}

test("opening the panel never issues a link, even at #share or after a revoke", async () => {
  const requests = [], sent = [];
  const ui = sharing({hash: "#share", navigator: {share: data => sent.push(data.url)}, fetch: async (url, options) => {
    requests.push([url.pathname, options.method, options.body.get("action"), options.body.get("proof")]);
    return {ok: requests.length !== 2, text: async () => short};
  }});
  assert.equal(ui.panel.hidden, false);
  ui.toggle.onclick();
  ui.toggle.onclick();
  assert.equal(requests.length, 0);
  await Promise.all([ui.share.onclick(), ui.share.onclick()]);
  assert.deepEqual(requests, [["/photos/", "POST", "prepare-link", "sealed"]]);
  assert.deepEqual(sent, [short]);
  ui.window.dispatchEvent(new Event("pagehide"));
  assert.equal(requests.length, 1);
  await ui.share.onclick();
  assert.match(ui.result.textContent, /Could not prepare/);
  assert.equal(ui.share.disabled, false);
  assert.deepEqual(sent, [short]);
  await ui.share.onclick();
  assert.deepEqual(sent, [short, short]);
});

test("a fresh tap or copy after activation expires uses the same short link", async () => {
  const sent = [], copied = [], userActivation = {isActive: false};
  let writes = 0;
  const ui = sharing({navigator: {userActivation, share: data => sent.push(data.url),
    clipboard: {writeText: url => copied.push(url)}}, fetch: async () => {
      writes++;
      return {ok: true, text: async () => short};
    }});
  ui.toggle.onclick();
  await ui.share.onclick();
  assert.deepEqual(sent, []);
  assert.equal(ui.copy.hidden, false);
  assert.equal(ui.label.textContent, "Open share sheet");
  await ui.copy.onclick();
  assert.deepEqual(copied, [short]);
  userActivation.isActive = true;
  await ui.share.onclick();
  assert.deepEqual(sent, [short]);
  assert.equal(writes, 1);
});

test("canceling native sharing does not copy the link or issue another one on retry", async () => {
  let writes = 0, shares = 0, copies = 0;
  const ui = sharing({navigator: {
    share: async () => { if (++shares === 1) throw new DOMException("Canceled", "AbortError"); },
    clipboard: {writeText: () => copies++}
  }, fetch: async () => {
    writes++;
    return {ok: true, text: async () => short};
  }});
  ui.toggle.onclick();
  await ui.share.onclick();
  assert.equal(ui.result.hidden, true);
  await ui.share.onclick();
  assert.deepEqual([writes, shares, copies], [1, 2, 0]);
});

test("closing the panel ignores an in-flight response", async () => {
  const sent = [];
  let finish;
  const ui = sharing({navigator: {share: data => sent.push(data.url)}, fetch: () => new Promise(resolve => finish = resolve)});
  ui.toggle.onclick();
  const pending = ui.share.onclick();
  ui.toggle.onclick();
  finish({ok: true, text: async () => short});
  await pending;
  assert.equal(ui.panel.hidden, true);
  assert.deepEqual(sent, []);
});

test("selection sharing copies the existing short URL without creating another link", async () => {
  const copied = [];
  const ui = sharing({selection: true, hash: "#share", navigator: {clipboard: {writeText: url => copied.push(url)}}});
  await ui.share.onclick();
  assert.deepEqual(copied, [short]);
});

test("management copies a collapsed URL and reveals it for manual copy on failure", async () => {
  const details = {open: false};
  const input = {value: short, closest: () => details,
    focus() { assert.ok(details.open); }, select() { this.selected = true; }};
  const button = {hidden: true}, status = {};
  const result = {querySelector: s => ({"input[readonly]": input, button, "[role=status]": status})[s]};
  const document = Object.assign(new EventTarget(), {
    documentElement: {lang: "en"}, getElementsByClassName: () => [], querySelector: () => null,
    querySelectorAll: s => s.includes(".link-result") ? [result] : []
  });
  const copied = [];
  const navigator = {clipboard: {writeText: value => copied.push(value)}};
  gallery({globals: {document, navigator}});
  assert.equal(button.hidden, false);
  await button.onclick();
  assert.deepEqual(copied, [short]);
  assert.equal(details.open, false);
  navigator.clipboard = undefined;
  await button.onclick();
  assert.ok(input.selected);
  assert.match(status.textContent, /Copy the selected link/);
});

function jobPanel(job, replies) {
  const link = {href:"https://example.org/?album=A-one"}, label = {}, count = {};
  const panel = {dataset:{job}, classList:{add(){}}, querySelector:s=>({"a":link,"span":label,"b":count})[s]};
  if (job === "previews") panel.dataset.pending = "M-01 M-02 ";
  const location = new URL(link.href);
  const timers = [], delays = [], requests = [];
  let editing = false, receipt, target;
  location.replace = url => { target = url; };
  const document = Object.assign(new EventTarget(), {
    documentElement:{lang:"en"}, getElementsByClassName:()=>[],
    querySelectorAll:s=>s==="[data-job]"?[panel]:[],
    querySelector:s=>s.includes(".pick input:checked") && editing ? {} : null,
  });
  gallery({globals:{location, document, AbortSignal, crypto,
    sessionStorage:{setItem:(_,v)=>receipt=JSON.parse(v)},
    setTimeout:(fn,ms)=>{timers.push(fn);delays.push(ms);},
    fetch:async url=>{
      requests.push(new URL(url));
      const reply = replies.shift();
      if (!reply) throw Error();
      if (Array.isArray(reply)) return {ok:true, status:reply[0], headers:new Headers({"X-Job-State":reply[1]})};
      return {ok:true, json:async()=>reply, status:reply, headers:new Headers()};
    }
  }});
  return {link, label, count, document, delays, requests, edit:v=>editing=v,
    tick:()=>timers.shift()(), result:()=>({receipt,target})};
}

test("preview status waits for the tab and selection, preserving counts", async () => {
  const p = jobPanel("previews", [{"M-02":"ready","M-01":"uploading"},{"M-01":"duplicate"}]);
  p.document.hidden = true;
  await p.tick();
  assert.equal(p.requests.length,0);
  p.document.hidden = false;
  p.document.dispatchEvent(new Event("visibilitychange"));
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(p.count.textContent,"1");
  p.edit(true);
  await p.tick();
  assert.deepEqual(p.requests[1].searchParams.getAll("watch"),["M-01"]);
  assert.equal(p.result().target,undefined);
  p.edit(false);
  await p.tick();
  const {receipt,target} = p.result();
  assert.equal(new URL(target).searchParams.get("receipt"),receipt.id);
  assert.deepEqual(receipt.counts,{imported:1,duplicates:1});
});

test("a pending entry does not block older previews on the next page", async () => {
  const p = jobPanel("previews", [{"M-02":"uploading"},{"M-01":"ready"},{"M-02":"ready"}]);
  await p.tick();
  await p.tick();
  assert.deepEqual(p.requests[1].searchParams.getAll("watch"),["M-01"]);
  await p.tick();
  assert.equal(p.result().receipt.counts.imported,2);
});

test("background operations back off, notify on completion and reveal refresh on error", async () => {
  for (const [job,done,action] of [["archiving","glacier","archive-done"],["restoring","hot","restore-done"],
    ["export","available","zip-done"],["trash",[204,"deleted"],"trash-done"],["export","failed","export-failed"]]) {
    const p = jobPanel(job,[job==="trash"?202:job,done]);
    assert.equal(p.link.hidden,true);
    await p.tick();
    assert.ok(p.delays[1]>p.delays[0]);
    await p.tick();
    assert.equal(p.result().receipt.action,action);
  }
  const p = jobPanel("export",[]);
  await p.tick();
  assert.equal(p.link.hidden,false);
  assert.equal(p.result().target,undefined);
});

test("job failures name the operation both during editing and after redirect", async () => {
  for (const [job, state, label] of [
    ["archiving","failed",/archive originals/], ["restoring","failed",/restore originals/],
    ["trash",[204,"failed"],/emptying trash/], ["export","failed",/ZIP file/],
    ["previews",{"M-02":"failed","M-01":"ready"},/imported/]
  ]) {
    const p = jobPanel(job, [state]);
    p.edit(true);
    await p.tick();
    assert.match(p.label.textContent, label);
    p.edit(false);
    await p.tick();
    assert.equal(p.result().receipt.action, job + "-failed");
  }
});

test("trash waits for retries and requires explicit completion", async () => {
  const p = jobPanel("trash", [[202,"retrying"], [204,"partial"]]);
  await p.tick();
  assert.match(p.label.textContent, /Retrying/);
  assert.equal(p.result().target, undefined);
  await p.tick();
  assert.equal(p.result().receipt.action, "trash-partial");
  const missing = jobPanel("trash", [204]);
  await missing.tick();
  assert.equal(missing.result().target, undefined);
  assert.equal(missing.link.hidden, false);
});

test("album and selection previews only restore gallery context on the management back link", () => {
  const storage = new Map();
  const base = "https://example.org/?album=A-one";
  const params = "&kind=photo&camera=model%3Ax&start=2026-01-01&end=2026-01-02&galleryAfter=M-one&after=H-one";
  const back = {href: base + "&view=links"};
  gallery({storage, globals: {location: new URL(back.href + params + "&extra=ignore")}});
  for (const suffix of ["&set=abc", ""]) {
    back.href = base + "&view=links";
    const preview = base + suffix + "&from=links";
    const location = new URL(preview);
    gallery({storage, elements: {"[data-back-links]": back}, globals: {location}});
    assert.equal(back.href, base + "&view=links" + params);
    assert.equal(location.href, preview);
  }
});

test("restore the same row only for matching gallery filters", async () => {
  const storage = new Map();
  function open(query, top) {
    const form = Object.assign(new EventTarget(), {elements: {start: {value: ""}, end: {setCustomValidity() {}}}});
    const card = {dataset: {key: "M-one"}, getBoundingClientRect: () => ({top, bottom: top + 200})};
    const location = new URL("https://example.org/?album=A-one&" + query);
    return gallery({storage, cards: [card], elements: {".media-filter form": form},
      globals: {location, scrollY: 500, innerHeight: 800, AbortController}});
  }
  open("kind=photo&camera=unknown", -20).window.dispatchEvent(new Event("pagehide"));
  const other = open("kind=photo", 100);
  other.window.dispatchEvent(new Event("pageshow"));
  assert.equal(other.timers.length, 0);
  const restored = open("camera=unknown&kind=photo", 100);
  let delta;
  restored.window.scrollBy = (_, y) => delta = y;
  restored.window.dispatchEvent(new Event("pageshow"));
  restored.timers.shift()();
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(delta, 120);
});

test("a completed upload clears the old album position", () => {
  const storage = new Map();
  gallery({storage, globals: {scrollY: 500}}).window.dispatchEvent(new Event("pagehide"));
  storage.set("kinframe:receipt:/", JSON.stringify({id: "ok", action: "upload", counts: {imported: 1, duplicates: 0, resetGallery: true}}));
  const location = new URL("https://example.org/?album=A-one&receipt=ok");
  const {window} = gallery({storage, globals: {location, history: {replaceState() {}}}});
  let position;
  window.scrollTo = (_, y) => position = y;
  window.dispatchEvent(new Event("pageshow"));
  assert.equal(position, 0);
  const next = gallery({storage});
  next.window.dispatchEvent(new Event("pageshow"));
  assert.equal(next.timers.length, 0);
});

const saveScript = script.slice(script.indexOf("function formatBytes"), script.indexOf("// Keep user-provided")) + readFileSync(new URL("../internal/library/save.js", import.meta.url), "utf8");
function saves(userAgent, inputs, globals = {}) {
  const skip = {}, primary = {querySelector: () => ({style: {}})};
  const zip = {dataset: {limit: 300 * 1024 * 1024}}, note = {}, label = {};
  const form = Object.assign(new EventTarget(), {querySelector: key => key === "[data-zip-note]" ? note : zip});
  const start = {title: "Save files", form, querySelector: () => label};
  const status = {replaceChildren: (...parts) => status.textContent = parts.join("")};
  const list = {append() {}, replaceChildren() {}};
  const dialog = {
    showModal() { this.open = true; },
    querySelector: key => ({"[role=status]": status, ul: list, "[data-primary]": primary, "[data-skip-batch]": skip})[key] ?? {}
  };
  const document = {
    querySelector: key => ({"#save-files": dialog, "[data-save]": start, "[data-save-current]": new EventTarget()})[key],
    querySelectorAll: key => key === ".pick input:checked" ? inputs : [],
    body: {append() {}}, createElement: () => ({append() {}})
  };
  const location = {href: "https://example.org/", assign(url) { this.download = url; }};
  vm.runInNewContext(saveScript, {document, location, navigator: {userAgent}, URL, AbortController,
    onMedia() {}, localize: en => en, ...globals});
  return {skip, primary, zip, note, start, label, location, dialog, status};
}

function original(size, video = false) {
  const link = {dataset: {}, href: "/?file=M-one&view=original", hasAttribute: key => video && key === "data-video"};
  return {dataset: {name: "file", size: String(size)}, closest: () => ({querySelector: () => link})};
}

test("desktop keeps individual saves available up to and beyond the ZIP limit", () => {
  for (const extra of [0, 1]) {
    const ui = saves("Desktop", [original(150 * 1024 ** 2), original(150 * 1024 ** 2 + extra)]);
    assert.equal(ui.zip.hidden, extra === 1);
    assert.equal(ui.note.hidden, extra === 0);
    assert.equal(ui.start.hidden, false);
    assert.equal(ui.label.textContent, "Save individually");
    ui.start.onclick();
    assert.equal(ui.dialog.open, true);
    assert.equal(ui.status.textContent.includes("314.6 MB"), extra === 1);
  }
});

test("single desktop saves match the media type and download directly", () => {
  for (const video of [true, false]) {
    const ui = saves("Desktop", [original(1234, video)]);
    assert.equal(ui.label.textContent, video ? "Save video" : "Save image");
    assert.equal(ui.zip.hidden, true);
    ui.start.onclick();
    assert.equal(ui.location.download, "https://example.org/?file=M-one&view=download");
  }
});

test("mobile saves stay in the save dialog without ZIP controls or limit notices", () => {
  for (const inputs of [[original(50)], [original(50), original(100)], [original(500 * 1024 ** 2), original(10)]]) {
    const ui = saves("iPhone", inputs);
    assert.equal(ui.zip.hidden, true);
    assert.equal(ui.note.hidden, true);
    ui.start.onclick();
    assert.equal(ui.dialog.open, true);
    assert.equal(ui.location.download, undefined);
  }
});

for (const fail of [true, false]) test("mobile can skip a batch after " + (fail ? "failure" : "cancel"), async () => {
  const ui = saves("iPhone", Array.from({length: 11}, () => original(1)), {
    navigator: {userAgent: "iPhone", canShare: () => true, share: async () => { throw new DOMException("", "AbortError"); }},
    fetch: async () => fail ? {ok: false} : ({ok:true, headers:{get: () => "image/jpeg"}, blob: async () => new Blob(["x"], {type:"image/jpeg"})}),
    File, nameNode: name => name
  });
  ui.start.onclick();
  await new Promise(resolve => setImmediate(resolve));
  if (!fail) await ui.primary.onclick();
  assert.equal(ui.skip.hidden, false);
  ui.skip.onclick();
  await new Promise(resolve => setImmediate(resolve));
  assert.match(ui.status.textContent, /11–11/);
  assert.equal(ui.skip.hidden, true);
});

test("capture labels preserve the camera day, unknown zones and explicit offsets", () => {
  const helpers = script.slice(script.indexOf("const countFormat"), script.indexOf("function formatBytes"));
  for (const lang of ["ja", "en"]) {
    const format = vm.runInNewContext(helpers + "\ncameraTime", {document:{documentElement:{lang}}});
    const date = lang === "ja" ? "2026年12月31日" : "Dec 31, 2026";
    const clock = format("2026-12-31 00:01:02");
    assert.ok(clock.startsWith(date) && clock.endsWith("00:01:02"), clock);
    assert.equal(format("2026-12-31T00:01:02+09:00"), clock+" UTC+09:00");
    assert.equal(format("2026-12-31T00:01:02Z"), clock+" UTC");
    assert.equal(format(""), "");
  }
});

test("date selection fills the remaining slots in display order or clears only that day", () => {
  const start = script.indexOf("function dayTarget");
  const target = vm.runInNewContext(script.slice(start, script.indexOf("\n}", start) + 2) + "\ndayTarget");
  assert.equal(target(1234, 0, 200), 200);
  assert.equal(target(201, 0, 170), 170);
  assert.equal(target(201, 170, 0), 0);
  assert.equal(target(60, 20, 40), 60);
  assert.equal(target(60, 20, 39), 0);
  assert.equal(target(60, 60, 140), 0);
});

test("swipe between photos and videos without hijacking the video controls", () => {
  const bind = vm.runInNewContext(script.slice(script.indexOf("function bindSwipe"), script.indexOf("\n}", script.indexOf("function bindSwipe")) + 2) + "\nbindSwipe", {document: {}, window: {}});
  for (const controls of [true, false]) {
    const media = Object.assign(new EventTarget(), {controls, getBoundingClientRect: () => ({bottom: 400})});
    const steps = [];
    bind(media, step => steps.push(step), {finish() {}});
    function swipe(y, x, dy = 0) {
      media.dispatchEvent(Object.assign(new Event("touchstart"), {touches: [{clientX: 100, clientY: y}]}));
      media.dispatchEvent(Object.assign(new Event("touchend"), {touches: [], changedTouches: [{clientX: x, clientY: y + dy}]}));
    }
    swipe(120, 10);
    swipe(120, 190);
    swipe(120, 120);
    swipe(120, 10, 100);
    swipe(390, 10);
    assert.deepEqual(steps, controls ? [1, -1] : [1, -1, 1]);
  }
});

test("viewer transitions follow navigation, cancel on replacement and respect reduced motion", async () => {
  for (const reduced of [false, true]) {
    const motions = [];
    function medium(controls) {
      return Object.assign(new EventTarget(), {
        controls, hasAttribute(key) { return !!this[key]; }, setAttribute() {},
        removeAttribute(key) { delete this[key]; }, pause() {}, load() {},
        getBoundingClientRect: () => ({bottom: 400}),
        animate(frames, timing) {
          const motion = {frames, timing, cancel() { this.cancelled = true; }};
          motions.push(motion);
          return motion;
        }
      });
    }
    const image = medium(false), video = medium(true);
    const strip = Object.assign(medium(false), {style: {}});
    const neighbor = Object.assign(medium(false), {style: {}});
    const next = {dataset: {step: "1"}};
    const stage = Object.assign(new EventTarget(), {querySelector: () => ({style: {}, removeAttribute() {}})});
    const save = {querySelector: () => ({})}, remove = {}, input = {}, retry = {}, thumb = {style: {}};
    const trash = Object.assign(new EventTarget(), {dataset: {}, querySelector: key => key === "input" ? input : remove});
    const parts = {"[data-save-current]": save, "[data-viewer-trash]": trash, ".photo-stage": stage, img: image, video, "[aria-live]": {}, "[role=alert]": {}, "[data-close]": {},
      "[data-info]": {setAttribute() {}}, ".photo-info": {hidden: true, querySelector() {}}};
    stage.querySelector = key => key === ".swipe-strip" ? strip : key === ".swipe-neighbor" ? neighbor :
      key === "[data-retry]" ? retry : key === ".viewer-placeholder" ? thumb :
      {style: {}, removeAttribute() {}};
    thumb.removeAttribute = () => { delete thumb.src; };
    stage.getBoundingClientRect = () => ({width: 400});
    const viewer = Object.assign(new EventTarget(), {
      dataset: {offset: "1233"}, showModal() { this.open = true; },
      querySelector: key => parts[key], querySelectorAll: () => [next]
    });
    const links = ["photo", "photo", "video"].map((kind, i) => Object.assign(new EventTarget(), {
      querySelector: () => ({naturalWidth: 42, currentSrc: "thumb" + i}),
      closest: () => ({querySelector: () => ({value: "id" + i})}),
      dataset: {kind}, href: String(i), hasAttribute: key => key === "data-video" && kind === "video",
      scrollIntoView() {}
    }));
    const grid = Object.assign(new EventTarget(), {dataset: {}, querySelectorAll: () => links});
    gallery({reduced, elements: {".viewer": viewer, ".media-grid": grid},
      globals: {AbortController, clearTimeout, fetch: async () => ({ok: false})}});
    const flush = () => new Promise(resolve => setImmediate(resolve));
    const key = (key, repeat = false) => viewer.dispatchEvent(Object.assign(new Event("keydown"), {key, repeat}));
    links[0].dispatchEvent(new Event("click", {cancelable: true}));
    const locked = expected => {
      assert.equal(save.disabled, expected);
      assert.equal(remove.disabled, expected);
    };
    key("ArrowLeft");
    await flush();
    image.onload();
    locked(false);
    if (!reduced) {
      stage.dispatchEvent(Object.assign(new Event("touchstart"), {touches: [{clientX: 200, clientY: 80}]}));
      stage.dispatchEvent(Object.assign(new Event("touchmove"), {touches: [{clientX: 164, clientY: 80}]}));
      locked(true);
      stage.dispatchEvent(new Event("touchcancel"));
      motions.pop().onfinish();
      locked(false);
    }
    assert.equal(motions.length, 0);
    next.onclick();
    locked(true);
    if (!reduced) {
      assert.equal(input.value, "id0");
      assert.equal(neighbor.src, "thumb1");
      assert.equal(motions[0].frames[0].transform, "translate3d(0px,0,0)");
      assert.equal(motions[0].frames[1].transform, "translate3d(-408px,0,0)");
      key("ArrowRight", true);
      assert.equal(motions.length, 1);
      motions[0].onfinish();
    }
    assert.equal(input.value, "id1");
    assert.equal(parts["[aria-live]"].textContent, "1,235 / 1,236");
    assert.equal(image.src, undefined);
    const incoming = reduced ? thumb : neighbor;
    assert.equal(incoming.src, "thumb1");
    assert.equal(incoming.hidden, false);
    await flush();
    let decoded;
    image.decode = () => new Promise(resolve => { decoded = resolve; });
    const loading = image.onload();
    locked(true);
    assert.equal(incoming.hidden, false);
    decoded();
    await loading;
    delete image.decode;
    assert.equal(incoming.hidden, true);
    locked(false);
    key("ArrowRight");
    locked(true);
    if (!reduced) {
      assert.equal(thumb.src, "thumb2");
      assert.equal(video.src, undefined);
      motions.at(-1).onfinish();
    }
    assert.equal(video.src, "2");
    assert.equal(thumb.hidden, false);
    assert.equal(video.poster, "thumb2");
    video.readyState = 1;
    video.currentSrc = "2";
    video.dispatchEvent(new Event("loadedmetadata"));
    video.dispatchEvent(new Event("playing"));
    assert.equal(thumb.hidden, true);
    locked(false);
    key("ArrowLeft");
    if (!reduced) {
      assert.equal(motions.at(-1).frames[1].transform, "translate3d(408px,0,0)");
      locked(true);
      motions.at(-1).onfinish();
    }
    await flush();
    assert.equal(image.src, "1");
    image.onload();
    locked(false);
    if (reduced) assert.equal(motions.length, 0);
    else {
      // A second distinct press completes the first slide before reversing.
      key("ArrowRight");
      const interrupted = motions.at(-1);
      key("ArrowLeft");
      interrupted.onfinish();
      assert.equal(input.value, "id2");
      locked(true);
      motions.at(-1).onfinish();
      assert.equal(input.value, "id1");
      await flush();
      image.onload();
    }
    key("ArrowLeft");
    motions.at(-1)?.onfinish();
    await flush();
    image.onerror();
    locked(true);
    assert.equal(retry.hidden, false);
    retry.onclick();
    await flush();
    locked(true);
    image.onload();
    locked(false);
    assert.equal(input.value, "id0");
    viewer.open = false;
    viewer.dispatchEvent(new Event("close"));
    assert.equal(image.onload, null);
    assert.ok(motions.slice(0, -1).every(m => m.cancelled));
  }
});

test("viewer reuses neighboring previews, including video posters, and releases offscreen data", async () => {
  const requests = [], revoked = [], decoded = [], shown = [];
  const links = ["left", "center", "original", "right"].map(href => ({
    href, dataset: {poster: "poster"}, hasAttribute: key => key === "data-video" && href === "original",
    querySelector: () => ({naturalWidth: 120, currentSrc: "thumb:" + href})
  }));
  const connection = {saveData: false};
  let timer;
  const start = script.indexOf("function previewWindow");
  const create = vm.runInNewContext(script.slice(start, script.indexOf("function bindSwipe", start)) + "\npreviewWindow", {
    navigator: {connection}, AbortController,
    setTimeout: fn => { timer = fn; }, clearTimeout: () => { timer = null; },
    fetch: (src, options) => new Promise(resolve => requests.push({src, ...options,
      finish: (ok = true) => resolve({ok, blob: () => ({type: "image/jpeg", src})})})),
    URL: {createObjectURL: blob => "blob:" + blob.src, revokeObjectURL: url => revoked.push(url)},
    Image: class { async decode() { decoded.push(this.src); } }
  });
  const cache = create(links);
  const show = i => { cache.show(i, url => shown.push(url)); cache.warm(i); };
  const flush = () => new Promise(resolve => setImmediate(resolve));
  show(1);
  assert.deepEqual(requests.map(r => r.src), ["center"]);
  requests[0].finish();
  await flush();
  timer();
  assert.deepEqual(requests.map(r => [r.src, r.priority]), [["center", "high"], ["left", "low"], ["poster", "low"]]);
  const peeked = [];
  cache.peek(2, url => peeked.push(url));
  assert.deepEqual(peeked, ["thumb:original"]);
  requests[2].finish();
  await flush();
  assert.deepEqual(peeked, ["thumb:original", "blob:poster"]);
  assert.deepEqual(shown, ["blob:center"]);
  assert.deepEqual(decoded, ["blob:poster"]);
  show(2);
  assert.ok(requests[1].signal.aborted);
  requests[1].finish();
  timer();
  show(3);
  assert.deepEqual(revoked, ["blob:center"]);
  assert.deepEqual(requests.map(r => r.src), ["center", "left", "poster", "right"]);
  connection.saveData = true;
  show(2);
  assert.equal(timer, null);
  cache.clear();
  requests[3].finish();
  await flush();
  assert.ok(requests[3].signal.aborted);
  assert.deepEqual(shown, ["blob:center", "blob:poster", "blob:poster"]);
  assert.deepEqual(revoked, ["blob:center", "blob:poster"]);

  // Returning to an in-flight preview should only update the latest view.
  show(1);
  show(0);
  show(1);
  requests[4].finish(false);
  requests[5].finish();
  await flush();
  assert.equal(requests.length, 6);
  assert.deepEqual(shown.slice(3), ["center"]);
  cache.clear();
});

function settingUI(action) {
  const attrs = new Map([["aria-checked", "false"]]);
  const button = {value: action, setAttribute: (k,v) => attrs.set(k,v)};
  const status = {setAttribute() {}, removeAttribute() {}};
  const input = {value: " Draft ", defaultValue: "Old"};
  const title = {}, info = {dataset: {}}, removal = {dataset: {}};
  const details = {open: false};
  const rule = {querySelector: key => key === "details" ? details : button};
  const section = {querySelector: () => ({focus() {}}), replaceWith(node) { this.rule = node; }};
  const dialog = Object.assign(new EventTarget(), {
    querySelector: key => key === ".album-removal" ? removal : status,
    querySelectorAll: () => [button], contains: () => true, setAttribute() {}, removeAttribute() {}
  });
  const form = {
    matches: () => true, querySelectorAll: () => [], elements: {namedItem: () => input},
    closest: () => section, remove() { this.removed = true; }
  };
  const calls = [];
  const ui = gallery({elements: {h1: title, ".photo-info": info}});
  ui.document.createElement = () => ({content: {querySelector: () => rule}});
  const begin = script.indexOf("function bindSettingSaves");
  const bind = vm.runInNewContext(script.slice(begin, script.indexOf("\n}", begin) + 2) + "\nbindSettingSaves", {
    document: ui.document, localizeTimes: () => {}, location: {reload: () => ui.window.dispatchEvent(new Event("refresh"))},
    clearTimeout, setTimeout: () => {}, AbortSignal, Event, localize: en => en, URLSearchParams,
    FormData: class extends Map { constructor() { super(action.startsWith("rename") ? [["name", input.value]] : []); } },
    fetch: (url, options) => new Promise(resolve => calls.push({body: options.body.toString(), resolve}))
  });
  bind(dialog, {pin:"Album pinned for everyone.", unpin:"Album unpinned for everyone.", rename:"Saved."});
  const submit = () => {
    const event = Object.assign(new Event("submit", {cancelable: true}), {submitter: button});
    Object.defineProperty(event, "target", {value: form});
    assert.equal(ui.document.dispatchEvent(event), false);
  };
  return {attrs, button, status, calls, ui, submit, dialog, input, title, info, removal, form, section, rule, details};
}

test("name saves keep pending edits after failure and update reset defaults on success", async () => {
  for (const action of ["rename", "rename-space"]) {
    const {submit, calls, input, status, title, info, removal, dialog} = settingUI(action);
    submit();
    assert.equal(dialog.dispatchEvent(new Event("cancel", {cancelable:true})), false);
    calls[0].resolve({status: 409});
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(input.value, " Draft ");
    assert.equal(input.defaultValue, "Old");
    assert.match(status.textContent, /Try again/);
    submit();
    calls[1].resolve({status: 204});
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(input.defaultValue, "Draft");
    assert.equal(title.textContent, "Draft");
    assert.equal(info.dataset.album, "Draft");
    assert.equal(removal.dataset.subject, "Draft");
  }
});

test("rule save replaces just the rule and preserves the open editor and name draft", async () => {
  const {submit, calls, section, rule, details, input} = settingUI("auto-archive");
  submit();
  calls[0].resolve({status: 200, text: async () => "<section></section>"});
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(section.rule, rule);
  assert.equal(details.open, true);
  assert.equal(input.value, " Draft ");
  assert.equal(input.defaultValue, "Old");
});

test("cover reset leaves the dialog open and refreshes the gallery only on close", async () => {
  const {submit, calls, dialog, form, ui} = settingUI("unset-cover");
  let refreshes = 0;
  ui.window.addEventListener("refresh", () => refreshes++);
  submit();
  calls[0].resolve({status:204});
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(form.removed, true);
  assert.equal(refreshes, 0);
  dialog.dispatchEvent(new Event("close"));
  assert.equal(refreshes, 1);
});

test("pin switch commits once, keeps its state on failure and refreshes stale history", async () => {
  const {attrs, button, status, calls, ui, submit, input} = settingUI("pin");
  submit();
  submit();
  assert.equal(calls.length, 1);
  assert.equal(calls[0].body, "action=pin&inline=1");
  assert.equal(attrs.get("aria-checked"), "false");
  calls[0].resolve({status: 204});
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(attrs.get("aria-checked"), "true");
  assert.match(status.textContent, /pinned for everyone/);
  assert.equal(input.value, " Draft ");
  ui.window.dispatchEvent(Object.assign(new Event("pageshow"), {persisted:true}));
  assert.equal(ui.reloads(), 1);
  submit();
  assert.equal(calls[1].body, "action=unpin&inline=1");
  calls[1].resolve({status: 409});
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(attrs.get("aria-checked"), "true");
  assert.match(status.textContent, /Try again/);
  submit();
  calls[2].resolve({status: 204});
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(attrs.get("aria-checked"), "false");
  assert.equal(button.value, "pin");
});

test("drag shows the adjacent frame, reverses, snaps back and finishes once on a fast second swipe", () => {
  const helpers = script.slice(script.indexOf("function bindSwipe"), script.indexOf("\n(() => {", script.indexOf("function swipeStrip")));
  const {bindSwipe, swipeStrip} = vm.runInNewContext(helpers + "\n({bindSwipe, swipeStrip})", {window: {}, document: {}});
  const commits = [], pending = [];
  let settle;
  const strip = {style: {}, animate(frames) {
    settle = {frames, cancel() {}};
    return settle;
  }};
  const neighbor = {style: {}, removeAttribute() { delete this.src; }};
  const stage = Object.assign(new EventTarget(), {
    getBoundingClientRect: () => ({width: 320}),
    querySelector: selector => selector === ".swipe-strip" ? strip : selector === ".swipe-neighbor" ? neighbor : {style: {}, removeAttribute() {}}
  });
  const motion = {matches: false};
  const drag = swipeStrip(stage, motion, (step, display) => {
    if (atEdge) return false;
    pending.push(display);
    display(step === 1 ? "next" : "previous");
    return true;
  }, step => commits.push(step));
  let atEdge = false;
  bindSwipe(stage, step => commits.push(step), drag);
  function touch(type, x, y = 100) {
    const point = {clientX: x, clientY: y};
    stage.dispatchEvent(Object.assign(new Event("touch" + type, {cancelable: true}),
      {touches: type === "end" ? [] : [point], changedTouches: [point]}));
  }
  touch("start", 160);
  touch("move", 90);
  assert.equal(strip.style.transform, "translate3d(-70px,0,0)");
  assert.equal(neighbor.style.transform, "translate3d(328px,0,0)");
  assert.equal(neighbor.src, "next");
  touch("move", 185);
  pending[0]("late");
  assert.equal(neighbor.src, "previous");
  touch("end", 185);
  assert.equal(settle.frames[1].transform, "translate3d(0px,0,0)");
  settle.onfinish();
  assert.equal(strip.style.transform, "");
  assert.equal(neighbor.hidden, true);
  touch("start", 180);
  touch("move", 60);
  touch("end", 40);
  assert.deepEqual(commits, []);
  assert.equal(settle.frames[1].transform, "translate3d(-328px,0,0)");
  const previous = settle;
  touch("start", 160);
  touch("move", 260);
  previous.onfinish();
  touch("end", 260);
  settle.onfinish();
  assert.deepEqual(commits, [1, -1]);
  touch("start", 160);
  touch("move", 60);
  touch("cancel", 60);
  settle.onfinish();
  touch("start", 160);
  touch("move", 150, 50);
  touch("end", 10);
  assert.deepEqual(commits, [1, -1]);
  atEdge = true;
  touch("start", 160);
  touch("move", 60);
  assert.equal(neighbor.hidden, true);
  assert.equal(strip.style.transform, "translate3d(-20px,0,0)");
  touch("cancel", 60);
  settle.onfinish();
  atEdge = false;
  motion.matches = true;
  touch("start", 160);
  touch("move", 30);
  assert.equal(strip.style.transform, "");
  touch("end", 30);
  assert.deepEqual(commits, [1, -1, 1]);
});

test("copy review follows the full album and skips repeats across pages", async () => {
  const code = script.slice(script.indexOf("async function reviewCopies"), script.indexOf("\n(() => {", script.indexOf("async function reviewCopies")));
  const review = vm.runInNewContext(code + "\nreviewCopies");
  const calls = [], progress = [];
  const result = await review(async (action, params) => {
    assert.equal(action, "copy-preview");
    calls.push(params.cursor);
    return params.cursor ? {items: [{ID:"c", Hash:"1", Bytes:15}, {ID:"d", Hash:"3", Bytes:21}], next:""}
      : {items: [{ID:"a", Hash:"1", Bytes:15}, {ID:"b", Hash:"2", Bytes:20, Duplicate:true}], next:"M-b"};
  }, null, 2, count => progress.push(count));
  assert.deepEqual(calls, ["", "M-b"]);
  assert.deepEqual(progress, [2,4]);
  assert.deepEqual([...result.ids], ["a","d"]);
  assert.equal(result.count, 4);
  assert.equal(result.bytes, 36);

  const ids = Array.from({length:200}, (_,i) => "M-" + i);
  const batches = [];
  const selected = await review(async (_, {item}) => {
    batches.push(item.length);
    return {items:item.map(ID => ({ID,Hash:ID,Bytes:1}))};
  }, ids, 48, () => {});
  assert.deepEqual(batches, [48,48,48,48,8]);
  assert.deepEqual([...selected.ids], ids);
});
