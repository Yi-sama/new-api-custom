import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
const root = process.argv[2];
const read = prefix => fs.readFileSync(path.join(root, fs.readdirSync(root).find(name => name.startsWith(prefix) && name.endsWith(".js"))), "utf8");
const dataUrl = text => "data:text/javascript;base64," + Buffer.from(text).toString("base64");
const sharedSource = read("image-controls-shared-");
const sharedUrl = dataUrl(sharedSource);
const shared = await import(sharedUrl);
const catalogSource = read("image-controls-catalog-").replace(/"\.\/studio-image-contract-shared-[^"]+\.js"/g, JSON.stringify(sharedUrl));
const catalog = await import(dataUrl(catalogSource));
const profile = { aspect_ratios: ["1:1", "16:9"], qualities: ["auto"], counts: [1] };
const normal = "Midjourney2-\u4f4e\u4ef7", fast = "Midjourney2-\u5feb\u901f";
const expected = ["8.2", "8.1", "7", "6.1", "6", "5.2", "5.1", "niji-8", "niji-7", "niji-6", "niji-6v", "niji-5v"];
const cases = [];
for (const id of [normal, fast]) {
  const model = { id, capabilities: ["image"], parameters: { image: profile } };
  const versions = expected.filter(v => id !== fast || v !== "niji-6");
  assert.deepEqual(shared.studioMjVersionsForModel(id), versions);
  assert(shared.isStudioMidjourney("site:test::" + id));
  const controls = catalog.imageControls(model, "test");
  assert.deepEqual(controls.find(c => c.key === "mjVersion").options.map(o => o.value), versions);
  assert.deepEqual(controls.find(c => c.key === "n").options.map(o => o.value), [4]);
  assert.equal(catalog.imageReferenceLimit(model), 5);
  for (const version of versions) {
    const config = { model: "site:test::" + id, mjVersion: version, size: "1K", studioAspectRatio: "16:9", count: "4" };
    const canvas = shared.buildStudioParameters(config, profile, "image");
    const workbench = catalog.imageParameters(model, "test", { mjVersion: version, resolution: "1K", aspect_ratio: "16:9", n: 4 });
    for (const [client, parameters] of [["canvas", canvas], ["workbench", workbench]]) {
      assert.equal(parameters.n, undefined);
      assert.equal(parameters.aspect_ratio, "16:9");
      assert.equal(parameters[version.startsWith("niji-") ? "niji_version" : "version"],
                   version.startsWith("niji-") ? version.slice(5) : version);
      const request = shared.prepareStudioMjRequest(id, "A cube", parameters);
      if (["niji-8", "niji-6v", "niji-5v"].includes(version)) {
        assert.equal(request.parameters.version, "8.2");
        assert.equal(request.parameters.niji_version, undefined);
        assert(request.prompt.endsWith("--niji " + version.slice(5)));
      }
      cases.push({ tier: id === fast ? "fast" : "normal", version, client, fields: { model: id, ...request.parameters, prompt: request.prompt } });
    }
  }
  assert.equal(shared.studioMjVersion("invalid", id), "8.2");
  assert.equal(shared.studioMjVersion("8", id), "8.2");
  assert.equal(shared.normalizeStudioParameters({ model: id, mjVersion: "7", count: "1" }, profile, "image").count, "4");
  assert.deepEqual(shared.studioMjResolutionOptions({ model: id, mjVersion: "7" }, profile), ["1K"]);
}
assert.equal(shared.studioMjVersion("niji-6", fast), "8.2");
assert.equal(shared.studioMjVersion("niji-6", normal), "niji-6");
assert.equal(shared.studioMjVersion("8", shared.studioMjModel), "8");
assert.equal(shared.isStudioMidjourney("gpt-image-2"), false);
assert.deepEqual(shared.buildStudioParameters({ model: "gpt-image-2", count: "1" }, profile, "image"), { quality: "auto", n: 1, size: "1024x1024" });

// Exercise the deployed canvas row builder without initializing unrelated app stores.
const panel = read("studio-video-ratio-20261204-r1-panel-");
const rowSource = panel.slice(panel.indexOf("function us(config"), panel.indexOf("\nfunction ds("));
const buildRows = new Function("Ut", "Kn", "Ho", "Xn", "Gn", "qn", "Qn", "eo", "Yn", "Zn", "Un", "isStudioMjVersioned", "studioMjVersionsForModel", "studioImageCountLimit", "cs", rowSource + "; return us;");
const rows = buildRows(() => ({ t: value => value }), () => profile, () => [], shared.normalizeStudioParameters,
  shared.isStudioMidjourney, shared.studioMjResolutionOptions, shared.isStudioMjFullSeries, shared.studioMjVersions,
  shared.isStudioFixedAutoResolution, 4, shared.resolveStudioImageGeometry, shared.isStudioMjVersioned, shared.studioMjVersionsForModel, 15, {});
for (const model of [normal, fast]) {
  const ui = rows({ model, mjVersion: "7" }, "image");
  assert.deepEqual(ui.rows.find(row => row.key === "mjVersion").options.map(o => o.value), shared.studioMjVersionsForModel(model));
  assert.equal(ui.rows.find(row => row.key === "count").options[0].value, "4");
}
console.log(JSON.stringify({ status: "passed", requests: cases.length, cases }));
