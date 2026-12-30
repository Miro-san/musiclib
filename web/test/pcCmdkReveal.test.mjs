import assert from "node:assert/strict";
import test from "node:test";
import { scheduleCmdkReveal } from "../src/components/pc/cmdk/revealTarget.ts";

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
