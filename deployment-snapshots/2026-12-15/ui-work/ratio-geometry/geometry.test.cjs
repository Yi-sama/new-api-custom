"use strict";

const assert = require("node:assert/strict");
const crypto = require("node:crypto");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const { spawnSync } = require("node:child_process");
const transform = require("./geometry.cjs");

const baseline = process.argv[2] || path.join(__dirname, "../media-state/release/canvas-media-state-8dbe9a3463e3fd06251341636bb7de77958ff052efef288e4bf7181b18af28d6.js");
const original = fs.readFileSync(baseline, "utf8");
const hash = value => crypto.createHash("sha256").update(value).digest("hex");
const beforeHash = hash(original);
const patched = transform(original);
const syntax = spawnSync(process.execPath, ["--input-type=module", "--check"], { input: patched, encoding: "utf8" });
assert.equal(syntax.status, 0, syntax.stderr);
assert.throws(() => transform(patched), /exactly once/);
assert.throws(() => transform(original + original), /exactly once/);
assert.throws(() => transform(original.replace('preload:"none"', 'preload:"auto"')), /exactly once/);

const section = code => code.slice(code.indexOf("const canvasFrameMinWidth"), code.indexOf("import { i as studioPromptI18n"));
const complete = patched.slice(patched.indexOf("function gc("), patched.indexOf("function Mw("));
const environment = {
    R: { Image: "image", Video: "video", Audio: "audio" },
    Ft: { image: { width: 420, height: 420 }, video: { width: 420, height: 420 } },
    En: true,
    studioVideoFrameProfile: () => ({}),
    studioVideoFrameGroups: () => [],
    ap: config => ({ aspect_ratio: config.wireRatio, size: config.size }),
    Sr: video => ({ content: video.url, naturalWidth: video.width, naturalHeight: video.height, status: "success" }),
};
const runtime = vm.runInNewContext(`(() => {
    ${section(patched)}
    ${complete}
    return { fitMediaPlaceholder, fitCanvasVideoFrame, applyCanvasVideoMetadata, bindCanvasVideoGeometry, gc, canvasVideoFrameSources };
})()`, environment);
const oldPlaceholder = vm.runInNewContext(`(() => { ${section(original)} return fitMediaPlaceholder; })()`, environment);
const node = (id, metadata = {}, width = 420, height = 420, type = "video") => ({
    id, type, width, height, position: { x: 50, y: 100 }, metadata,
});
const near = (actual, expected) => assert.ok(Math.abs(actual - expected) < 1e-6, `${actual} != ${expected}`);
const centered = (before, after) => {
    near(before.position.x + before.width / 2, after.position.x + after.width / 2);
    near(before.position.y + before.height / 2, after.position.y + after.height / 2);
};
const plain = value => JSON.parse(JSON.stringify(value));

const draft = node("draft", { studioAspectRatio: "9:16" });
const config = { model: "Y2-dola2.5-720-69d17e23-v1", size: "1280x720", wireRatio: "1:1" };
const portrait = runtime.fitMediaPlaceholder(draft, config);
near(portrait.width / portrait.height, 9 / 16);
near(Math.max(portrait.width, portrait.height), 420);
centered(draft, portrait);
assert.strictEqual(runtime.fitMediaPlaceholder(portrait, config), portrait);
const enlarged = { ...portrait, width: portrait.width * 2, height: portrait.height * 2 };
assert.strictEqual(runtime.fitMediaPlaceholder(enlarged, config), enlarged);
const changed = runtime.fitMediaPlaceholder({ ...enlarged, metadata: { studioAspectRatio: "16:9" } }, config);
near(changed.width / changed.height, 16 / 9);
near(Math.max(changed.width, changed.height), 840);
centered(enlarged, changed);
const minimum = runtime.fitMediaPlaceholder(node("small", { studioAspectRatio: "9:16" }, 220, 220), config);
assert.ok(minimum.width >= 220 && minimum.height >= 160);
near(minimum.width / minimum.height, 9 / 16);

for (const ratio of ["1:1", "16:9", "9:16", "4:3", "3:4", "21:9"]) {
    const fitted = runtime.fitMediaPlaceholder(node(ratio), { model: "other-video-model", studioAspectRatio: ratio });
    const [width, height] = ratio.split(":").map(Number);
    near(fitted.width / fitted.height, width / height);
}
for (const ratio of ["auto", "adaptive", "", "0:1", "not-a-ratio", "99:1"]) {
    const input = node(ratio, { studioAspectRatio: ratio }, 640, 360);
    assert.strictEqual(runtime.fitMediaPlaceholder(input, config), input);
}
near(runtime.fitMediaPlaceholder(node("create"), { studioAspectRatio: "9:16" }).width / 420, 9 / 16);
near(runtime.fitMediaPlaceholder(node("pixel"), { size: "720x1280" }).width / 420, 9 / 16);
near(runtime.fitMediaPlaceholder(node("wire"), { wireRatio: "16:9" }).height / 420, 9 / 16);
assert.strictEqual(runtime.fitMediaPlaceholder(portrait), portrait);
for (const metadata of [{ content: "/old.mp4", studioAspectRatio: "9:16" }, { storageKey: "stored-video" }]) {
    const input = node("existing", metadata);
    assert.strictEqual(runtime.fitMediaPlaceholder(input, config), input);
}
for (const metadata of [{}, { size: "1024x1024" }, { studioAspectRatio: "3:4" }, { freeResize: true }, { content: "image.png" }]) {
    const input = node("image", metadata, 500, 300, "image");
    assert.deepEqual(plain(runtime.fitMediaPlaceholder(input, config)), plain(oldPlaceholder(input, config)));
}

const pending = node("new", { studioAspectRatio: "9:16", prompt: "unchanged", seconds: 5 }, 472.5, 840);
const completed = runtime.gc(pending, { url: "/new.mp4", width: 1920, height: 1080 }, { generationStage: "completed" });
near(completed.width / completed.height, 16 / 9);
near(Math.max(completed.width, completed.height), 840);
centered(pending, completed);
assert.equal(completed.metadata.prompt, pending.metadata.prompt);
assert.equal(completed.metadata.seconds, 5);
const noDimensions = runtime.gc(pending, { url: "/stream.mp4" }, { generationStage: "completed" });
near(noDimensions.width, pending.width);
near(noDimensions.height, pending.height);
const realDimensions = runtime.applyCanvasVideoMetadata(noDimensions, 1920, 1080);
near(realDimensions.width / realDimensions.height, 16 / 9);
near(Math.max(realDimensions.width, realDimensions.height), 840);
assert.strictEqual(runtime.applyCanvasVideoMetadata(realDimensions, 1920, 1080), realDimensions);
assert.strictEqual(runtime.applyCanvasVideoMetadata(realDimensions, 0, 1080), realDimensions);
assert.strictEqual(runtime.applyCanvasVideoMetadata(realDimensions, Infinity, 1080), realDimensions);

const oldSquare = node("old-square", { content: "/old.mp4", studioAspectRatio: "9:16" }, 840, 840);
const restored = runtime.applyCanvasVideoMetadata(oldSquare, 1920, 1080);
near(restored.width / restored.height, 16 / 9);
near(restored.width, 840);
centered(oldSquare, restored);
const oldNonSquare = node("old-wide", { content: "/wide.mp4" }, 800, 300);
const untouchedFrame = runtime.applyCanvasVideoMetadata(oldNonSquare, 1920, 1080);
near(untouchedFrame.width, oldNonSquare.width);
near(untouchedFrame.height, oldNonSquare.height);
assert.deepEqual(plain(untouchedFrame.position), plain(oldNonSquare.position));
assert.equal(untouchedFrame.metadata.naturalWidth, 1920);
assert.equal(untouchedFrame.metadata.naturalHeight, 1080);
const image = node("image", { content: "image.png" }, 420, 420, "image");
assert.strictEqual(runtime.applyCanvasVideoMetadata(image, 1920, 1080), image);
const extreme = runtime.applyCanvasVideoMetadata(node("panorama", { content: "/pan.mp4" }), 6000, 500);
near(extreme.width / extreme.height, 12);
near(Math.max(extreme.width, extreme.height), 420);

const resizeStart = patched.indexOf("bm=i.useCallback(");
const resizeEnd = patched.indexOf(",ym=i.useCallback", resizeStart);
let resizedNodes = [node("manual", { content: "/manual.mp4" })];
runtime.canvasVideoFrameSources.set("manual", "/manual.mp4");
const resize = vm.runInNewContext(patched.slice(resizeStart + 3, resizeEnd), {
    i: { useCallback: callback => callback },
    K: update => { resizedNodes = update(resizedNodes); },
    canvasVideoFrameSources: runtime.canvasVideoFrameSources,
});
resize("manual", 840, 840);
const manuallyResized = runtime.applyCanvasVideoMetadata(resizedNodes[0], 1920, 1080);
near(manuallyResized.width, 840);
near(manuallyResized.height, 840);
assert.equal(runtime.canvasVideoFrameSources.get("manual"), null);

const listeners = new Map();
const video = {
    dataset: { canvasVideo: "old-square" }, videoWidth: 1920, videoHeight: 1080,
    src: "https://local.test/old.mp4", currentSrc: "https://local.test/old.mp4",
    matches: selector => selector === "video[data-canvas-video]",
    getAttribute: () => "/old.mp4",
};
const root = {
    addEventListener: (event, callback, capture) => { assert.equal(capture, true); listeners.set(event, callback); },
    removeEventListener: (event, callback, capture) => { assert.equal(capture, true); assert.strictEqual(listeners.get(event), callback); listeners.delete(event); },
    querySelectorAll: selector => { assert.equal(selector, "video[data-canvas-video]"); return [video]; },
};
let nodes = [oldSquare, image, oldNonSquare];
const cleanup = runtime.bindCanvasVideoGeometry(root, update => { nodes = update(nodes); });
near(nodes[0].width / nodes[0].height, 16 / 9);
assert.strictEqual(nodes[1], image);
assert.strictEqual(nodes[2], oldNonSquare);
const stable = nodes;
listeners.get("loadedmetadata")({ target: video });
assert.strictEqual(nodes, stable);
video.videoWidth = 1080;
video.videoHeight = 1920;
video.currentSrc = "https://local.test/stale.mp4";
listeners.get("resize")({ target: video });
assert.strictEqual(nodes, stable);
video.currentSrc = video.src;
video.getAttribute = () => "/different.mp4";
listeners.get("loadedmetadata")({ target: video });
assert.strictEqual(nodes, stable);
cleanup();
assert.equal(listeners.size, 0);

for (const anchor of [
    "fitMediaPlaceholder(f,rn(V,f,o))",
    "fitMediaPlaceholder(k,rn(V,k,f.type))",
    "ct=fitMediaPlaceholder({id:at,type:R.Video",
    'className:"h-full w-full rounded-[18px] bg-black object-contain","data-canvas-video":e.id',
    'preload:"metadata",className:"h-full w-full rounded-[18px] bg-black object-contain","data-canvas-video":nodeId',
]) assert.ok(patched.includes(anchor), anchor);
for (const [start, end] of [
    ["async function lu(", "async function Wx("],
    ["async function _r(", "async function qx("],
    ["async function Lr(", "function ao("],
]) {
    const unchanged = original.slice(original.indexOf(start), original.indexOf(end, original.indexOf(start)));
    assert.ok(unchanged.length > 20);
    assert.ok(patched.includes(unchanged), `${start} was changed`);
}
assert.equal(hash(fs.readFileSync(baseline, "utf8")), beforeHash);
console.log("PASS: transform guards; ESM syntax; selection/create/loading ratios; metadata completion; legacy squares; manual and non-square frames; image parity; event lifecycle; request functions unchanged.");
console.log("Baseline SHA256: " + beforeHash);
