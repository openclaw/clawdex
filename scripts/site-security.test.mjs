import assert from "node:assert/strict";
import fs from "node:fs";
import test from "node:test";

const html = fs.readFileSync(new URL("../index.html", import.meta.url), "utf8");
const viewer = fs.readFileSync(new URL("./site.js", import.meta.url), "utf8");
const expected = new Map([
  ["https://cdn.jsdelivr.net/npm/highlight.js@11.13.0/styles/atom-one-light.min.css", "sha384-w6Ujm1VWa9HYFqGc89oAPn/DWDi2gUamjNrq9DRvEYm2X3ClItg9Y9xs1ViVo5b5"],
  ["https://cdn.jsdelivr.net/npm/highlight.js@11.13.0/styles/atom-one-dark.min.css", "sha384-oaMLBGEzBOJx3UHwac0cVndtX5fxGQIfnAeFZ35RTgqPcYlbprH9o9PUV/F8Le07"],
  ["https://cdn.jsdelivr.net/npm/marked@18.4.2/lib/marked.umd.js", "sha384-QvXNYvhpa+lukFijvdYPjJP+Qm5GmSdn1bMcP3nmWpGuIacZRn49EQA41RxKqYFT"],
  ["https://cdnjs.cloudflare.com/ajax/libs/highlight.js/11.13.0/highlight.min.js", "sha384-UMsiOjbmGv1ol2vjUtOTDPN71jmOgxg9XMx1COgalJlvYvOoWBCdSHphcif+1FuY"],
  ["https://cdnjs.cloudflare.com/ajax/libs/highlight.js/11.13.0/languages/go.min.js", "sha384-irMI6vxZ9Jnehy1YUhk6t4cyDOjhR9ldTf3CrHlFG4du3Ej5aHi6O7znYf11Y3EW"],
  ["https://cdnjs.cloudflare.com/ajax/libs/highlight.js/11.13.0/languages/dockerfile.min.js", "sha384-pmqPWJYak240zv+s2Br3PDKMxdZxzfZgNuj8gcgLiypcigWIm6vMeuwLiYn3w+lY"],
  ["https://cdn.jsdelivr.net/npm/dompurify@3.5.2/dist/purify.min.js", "sha384-Zde7GXYEqivtf6MDEdlJYlSvFw8HvMuFNe97MxA/ZaALvsMNSB/+vUheqcIZyTlL"],
]);

function attribute(tag, name) {
  return tag.match(new RegExp(`\\b${name}="([^"]+)"`))?.[1] || "";
}

const externalAssets = [
  ...html.matchAll(/<script\b[^>]*\bsrc="https:\/\/[^"]+"[^>]*>/g),
  ...html.matchAll(/<link\b(?=[^>]*\brel="stylesheet")(?=[^>]*\bhref="https:\/\/)[^>]*>/g),
].map((match) => match[0]);

test("pins the exact external asset set", () => {
  assert.equal(externalAssets.length, expected.size);
  const actual = new Map(
    externalAssets.map((tag) => [
      attribute(tag, tag.startsWith("<script") ? "src" : "href"),
      attribute(tag, "integrity"),
    ]),
  );
  assert.deepEqual(actual, expected);
});

test("has no unhashed external scripts or stylesheets", () => {
  for (const tag of externalAssets) {
    assert.match(attribute(tag, "integrity"), /^sha384-[A-Za-z0-9+/]+={0,2}$/);
    assert.equal(attribute(tag, "crossorigin"), "anonymous");
  }
});

test("fails closed when renderer dependencies are unavailable", () => {
  assert.ok(html.includes('<script src="scripts/site.js"></script>'));
  assert.match(viewer, /const missing = \["marked", "hljs", "DOMPurify"\]/);
  assert.match(viewer, /paragraph\.textContent = message/);
  assert.doesNotMatch(viewer, /window\.DOMPurify\s*\?/);
  assert.match(viewer, /DOMPurify\.sanitize\(marked\.parse\(md\)/);
  assert.equal([...viewer.matchAll(/article\.innerHTML/g)].length, 1);
});
