import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import {test} from "node:test";
import vm from "node:vm";

const script = readFileSync(new URL("../internal/library/gallery.js", import.meta.url), "utf8");
function gallery({button, reduced = false, elements = {}, globals = {}} = {}) {
  const window = new EventTarget(), grid = new EventTarget(), viewer = new EventTarget();
  Object.assign(window, {innerHeight: 800, scrollY: 0});
  const timers = [], storage = new Map();
  let intersect, reloads = 0;
  const document = Object.assign(new EventTarget(), {
    documentElement: {lang: "en"},
    querySelectorAll: () => [], getElementsByClassName: () => [],
    querySelector: name => elements[name] ?? ({"#back-to-top": button, ".mast": {focus() {}}, ".media-grid": grid, ".viewer": viewer,
      "main[data-browse]": {dataset: {browse: "scope"}}})[name]
  });
  grid.dataset = {};
  window.IntersectionObserver = class {
    constructor(callback) { intersect = callback; }
    observe(img) { intersect([{target: img, isIntersecting: true}]); }
  };
  const location = new URL("https://example.org/?album=A-one");
  location.reload = () => reloads++;
  vm.runInNewContext(script, {window, document, location, URL, URLSearchParams,
    navigator: {onLine:true}, matchMedia: query => ({matches: reduced && query.includes("prefers-reduced-motion")}), IntersectionObserver: window.IntersectionObserver,
    sessionStorage: {getItem: key => storage.get(key), setItem: (key, value) => storage.set(key, value)},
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

test("prepare a full album short link before native sharing and never send the panel URL", async () => {
  const share = {dataset: {share: "/photos/?space=S-one&album=A-one", proof: "sealed"}, hasAttribute: () => false};
  const toggle = {setAttribute() {}}, panel = {}, result = {}, sent = [], requests = [];
  const short = "https://example.org/photos/s/abcdefghijklmnop";
  gallery({
    elements: {"[data-share]": share, "[data-share-toggle]": toggle, "#share": panel, "[data-share-result]": result},
    globals: {AbortSignal, navigator: {share: data => sent.push(data.url)}, fetch: async (url, options) => {
      requests.push([url.pathname, options.method, options.body.get("action"), options.body.get("proof")]);
      return {ok: requests.length === 1, text: async () => short};
    }}
  });
  assert.equal(requests.length, 0);
  const ready = toggle.onclick();
  assert.equal(share.disabled, true);
  await ready;
  assert.deepEqual(requests, [["/photos/", "POST", "prepare-link", "sealed"]]);
  assert.equal(share.disabled, false);
  await share.onclick();
  assert.deepEqual(sent, [short]);
  await toggle.onclick();
  await toggle.onclick();
  assert.equal(share.disabled, true);
  assert.match(result.textContent, /Could not prepare/);
});

test("selection sharing copies the existing short URL without creating another link", async () => {
  const share = {dataset: {share: "/s/abcdefghijklmnop"}, hasAttribute: key => key === "data-selection"};
  const copied = [];
  gallery({
    elements: {"[data-share]": share, "[data-share-toggle]": {setAttribute() {}}, "#share": {querySelector: () => null}, "[data-share-result]": {}},
    globals: {navigator: {clipboard: {writeText: url => copied.push(url)}}}
  });
  await share.onclick();
  assert.deepEqual(copied, ["https://example.org/s/abcdefghijklmnop"]);
});
