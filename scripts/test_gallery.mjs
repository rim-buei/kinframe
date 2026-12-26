import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import {test} from "node:test";
import vm from "node:vm";

const script = readFileSync(new URL("../internal/library/gallery.js", import.meta.url), "utf8");
function gallery() {
  const window = new EventTarget(), grid = new EventTarget(), viewer = new EventTarget();
  const timers = [], storage = new Map();
  let intersect, reloads = 0;
  const document = Object.assign(new EventTarget(), {
    documentElement: {lang: "en"},
    querySelectorAll: () => [], getElementsByClassName: () => [],
    querySelector: name => ({".media-grid": grid, ".viewer": viewer,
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
    navigator: {onLine:true}, matchMedia: () => ({}), IntersectionObserver: window.IntersectionObserver,
    sessionStorage: {getItem: key => storage.get(key), setItem: (key, value) => storage.set(key, value)},
    setTimeout: fn => timers.push(fn)});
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
