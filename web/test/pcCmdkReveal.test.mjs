import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import {
  buildCopyRevealSelector,
  resolveInitialDetailRevealSelector,
  scheduleCmdkReveal,
} from "../src/components/pc/cmdk/revealTarget.ts";

test("⌘K waits until after Enter, scrolls below chrome and focuses exactly the requested target", () => {
  for (const selector of ['.pc-card-select[data-album-id="a"]', '.pc-detail-view [data-copy-id="c"]']) {
    const events = [];
    let run;
    const target = {
      getBoundingClientRect: () => ({ top: 1400 }),
      focus: (options) => events.push(["focus", options.preventScroll]),
    };
    const viewport = {
      scrollY: 200,
      document: {
        querySelector: (s) => {
          if (s === ".pc-chrome-l1") return { getBoundingClientRect: () => ({ height: 100 }) };
          assert.equal(s, selector);
          return target;
        },
      },
      setTimeout: (fn) => { run = fn; return 42; },
      clearTimeout: (id) => { assert.equal(id, 42); run = null; },
      scrollTo: ({ top }) => events.push(["scroll", top]),
    };
    const complete = () => events.push(["done"]);
    const cancel = scheduleCmdkReveal(selector, complete, viewport);
    assert.deepEqual(events, []);
    cancel();
    assert.equal(run, null);
    scheduleCmdkReveal(selector, complete, viewport);
    run();
    assert.deepEqual(events, [["scroll", 1480], ["focus", true], ["done"]]);
  }
});

test("narrow-viewport reload on detail route with highlightCopyId emits a reveal selector only when ready", () => {
  const detailWithCopy = {
    type: "detail",
    albumId: "kind-of-blue",
    highlightCopyId: "kob-cd-3",
  };
  assert.equal(
    resolveInitialDetailRevealSelector({
      ready: false,
      alreadyTriggered: false,
      isCompactViewport: true,
      hall: "record",
      route: detailWithCopy,
    }),
    null
  );
  assert.equal(
    resolveInitialDetailRevealSelector({
      ready: true,
      alreadyTriggered: true,
      isCompactViewport: true,
      hall: "record",
      route: detailWithCopy,
    }),
    null
  );
  assert.equal(
    resolveInitialDetailRevealSelector({
      ready: true,
      alreadyTriggered: false,
      isCompactViewport: false,
      hall: "record",
      route: detailWithCopy,
    }),
    null
  );
  assert.equal(
    resolveInitialDetailRevealSelector({
      ready: true,
      alreadyTriggered: false,
      isCompactViewport: true,
      hall: "classical",
      route: detailWithCopy,
    }),
    null
  );
  assert.equal(
    resolveInitialDetailRevealSelector({
      ready: true,
      alreadyTriggered: false,
      isCompactViewport: true,
      hall: "record",
      route: { type: "wall" },
    }),
    null
  );
  assert.equal(
    resolveInitialDetailRevealSelector({
      ready: true,
      alreadyTriggered: false,
      isCompactViewport: true,
      hall: "record",
      route: { type: "detail", albumId: "kind-of-blue" },
    }),
    null
  );
  assert.equal(
    resolveInitialDetailRevealSelector({
      ready: true,
      alreadyTriggered: false,
      isCompactViewport: true,
      hall: "record",
      route: detailWithCopy,
    }),
    buildCopyRevealSelector("kob-cd-3")
  );
});

test("revealRipNonce is wired end-to-end so repeated identical rip-path selections re-expand", () => {
  const read = (rel) => readFileSync(new URL(rel, import.meta.url), "utf8");
  const listSrc = read("../src/components/pc/record/RecordCopiesList.tsx");
  const boothSrc = read("../src/components/pc/record/RecordBooth.tsx");
  const detailSrc = read("../src/components/pc/record/RecordDetailView.tsx");
  const appSrc = read("../src/components/pc/PcGalleryApp.tsx");

  assert.match(listSrc, /\[album\.id,\s*revealRipCopyId,\s*revealRipNonce\]/);
  assert.match(boothSrc, /revealRipNonce=\{revealRipNonce\}/);
  assert.match(boothSrc, /\[album\.id,\s*highlightCopyId,\s*revealRipNonce\]/);
  assert.match(detailSrc, /revealRipNonce=\{revealRipNonce\}/);
  assert.match(appSrc, /setRevealRipNonce\(\(n\)\s*=>\s*n\s*\+\s*1\)/);
  assert.match(appSrc, /<RecordBooth[\s\S]*revealRipNonce=\{revealRipNonce\}/);
  assert.match(appSrc, /<RecordDetailView[\s\S]*revealRipNonce=\{revealRipNonce\}/);
});

test("scheduleCmdkReveal blocks stray closing Enter keypress/repeat until keyup or pointerdown", () => {
  const makeTarget = () => {
    const et = new EventTarget();
    return Object.assign(et, {
      getBoundingClientRect: () => ({ top: 600 }),
      focus: () => {},
    });
  };
  const makeKeyEvent = (type, key, repeat = false) => {
    const ev = new Event(type, { cancelable: true });
    Object.defineProperty(ev, "key", { value: key });
    Object.defineProperty(ev, "repeat", { value: repeat });
    return ev;
  };
  const runReveal = (target) => {
    let run;
    const viewport = {
      scrollY: 0,
      document: {
        querySelector: (s) => (s === ".pc-chrome-l1" ? null : target),
      },
      setTimeout: (fn) => { run = fn; return 1; },
      clearTimeout: () => {},
      scrollTo: () => {},
    };
    scheduleCmdkReveal(".pc-card-select", () => {}, viewport);
    run();
  };

  // Case 1: stray Enter keypress & repeat keydown blocked; disarmed on Enter keyup.
  const t1 = makeTarget();
  runReveal(t1);

  const strayPress = makeKeyEvent("keypress", "Enter");
  t1.dispatchEvent(strayPress);
  assert.equal(strayPress.defaultPrevented, true);

  const repeatDown = makeKeyEvent("keydown", "Enter", true);
  t1.dispatchEvent(repeatDown);
  assert.equal(repeatDown.defaultPrevented, true);

  t1.dispatchEvent(makeKeyEvent("keyup", "Enter"));

  const freshDown = makeKeyEvent("keydown", "Enter", false);
  t1.dispatchEvent(freshDown);
  assert.equal(freshDown.defaultPrevented, false);

  const freshPress = makeKeyEvent("keypress", "Enter");
  t1.dispatchEvent(freshPress);
  assert.equal(freshPress.defaultPrevented, false);

  // Case 2: pointerdown disarms guard immediately.
  const t2 = makeTarget();
  runReveal(t2);
  t2.dispatchEvent(new Event("pointerdown"));
  const afterPointerPress = makeKeyEvent("keypress", "Enter");
  t2.dispatchEvent(afterPointerPress);
  assert.equal(afterPointerPress.defaultPrevented, false);
});
