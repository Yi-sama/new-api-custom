"""Prepare a hash-named static-only MJ2 release from the current entry points."""
from pathlib import Path
import hashlib
import json
import re
import socket

RELEASE = Path("/var/lib/us2-core-ingress/mj2-versions-20261210-r1")
WEB = Path("/var/lib/us2-core-ingress/ui-20261124-r1/studio-history-source-20261124-r1/video-canvas")
NS = "/video-canvas/history-source-dist-20261124-r1/"
SOURCE = WEB / NS.split("/")[-2]
SHARED = "studio-image-contract-shared-08f3d5b03e68b2a74d19fba8f5037f966363796a40f32811dd1baf744e80865d.js"


def digest(data):
    return hashlib.sha256(data).hexdigest()


def once(text, before, after):
    assert text.count(before) == 1, before[:100]
    return text.replace(before, after, 1)


def main():
    assert socket.gethostname() == "ser336289360532"
    assert Path(__file__).resolve().parent == RELEASE
    assert not (RELEASE / "manifest.json").exists()
    roles = {
        "shared": "image-controls-shared-*.js",
        "catalog": "image-controls-catalog-*.js",
        "panel": "studio-video-ratio-20261204-r1-panel-*.js",
        "generation": "generation-video-prompt-limit-*.js",
        "entry": "workbench-auto-query-*.js",
        "store": "studio-image-contract-store-*.js",
    }
    assets, mappings, originals = {}, {}, {}
    for role, pattern in roles.items():
        files = list(RELEASE.glob(pattern))
        assert len(files) == 1, (role, files)
        path = files[0]
        text = path.read_text(encoding="utf-8")
        if role == "store":
            text = (
                'import { isStudioMidjourney as mj2Recognize, '
                'studioMjResolutionOptions as mj2Sizes, '
                'normalizeStudioParameters as mj2Normalize, '
                'buildStudioParameters as mj2Parameters } from "./' + SHARED + '";\n'
            ) + text
            start = text.index('function ec(u="")')
            end = text.index("function tc(", start)
            text = text[:start] + 'function ec(u=""){return mj2Recognize(u)}' + text[end:]
            start = text.index("function Op(u,o)")
            end = text.index("function nc(", start)
            text = text[:start] + 'function Op(u,o){return mj2Sizes(u,o)}' + text[end:]
            start = text.index("function uy(config, profile, capability) {")
            end = text.index("\nfunction Iy(", start)
            text = text[:start] + (
                "function uy(config, profile, capability) {\n"
                "    return mj2Normalize(config, profile, capability);\n}"
            ) + text[end:]
            start = text.index("function Iy(config, profile, capability) {")
            end = text.index("\nconst cy=", start)
            text = text[:start] + (
                "function Iy(config, profile, capability) {\n"
                "    return mj2Parameters(config, profile, capability);\n}"
            ) + text[end:]
        data = text.encode("utf-8")
        assert "\ufffd" not in text
        checksum = digest(data)
        name = f"mj2-versions-{role}-{checksum}.js"
        (RELEASE / name).write_bytes(data)
        assets[name] = checksum
        mappings[NS + path.name] = NS + name
        originals[role] = path.name
    mappings[NS + SHARED] = mappings[NS + originals["shared"]]
    documents = {}
    for role, path, urls in [
        ("canvas", WEB / "index.html", ["/video-canvas/canvas", "/video-canvas/assets"]),
        ("workbench", WEB / "workbench/index.html", ["/video-canvas/workbench/"]),
    ]:
        before = path.read_bytes()
        text = before.decode("utf-8")
        pattern = r'(<script type="importmap">)(.*?)(</script>)'
        matches = list(re.finditer(pattern, text))
        assert len(matches) == 1
        match = matches[0]
        importmap = json.loads(match[2])
        imports = importmap["imports"]
        for key, value in list(imports.items()):
            if value in mappings:
                imports[key] = mappings[value]
        imports.update(mappings)
        text = text[:match.start(2)] + json.dumps(importmap, ensure_ascii=True, separators=(",", ":")) + text[match.end(2):]
        if role == "workbench":
            text = once(text, 'src="' + NS + originals["entry"] + '"',
                        'src="' + mappings[NS + originals["entry"]] + '"')
        after = text.encode("utf-8")
        (RELEASE / f"{role}.html").write_bytes(after)
        documents[role] = {"path": str(path), "before": digest(before), "after": digest(after), "urls": urls}
    old = (RELEASE / "rollout.py").read_text(encoding="utf-8")
    old = once(old, 'RELEASE = BASE / "studio-image-controls-20261210-r1"',
               'RELEASE = BASE / "mj2-versions-20261210-r1"')
    (RELEASE / "rollout.py").write_text(old, encoding="utf-8")
    manifest = {"release": RELEASE.name, "host": socket.gethostname(), "web": str(WEB),
                "ns": NS, "assets": assets, "documents": documents}
    data = (json.dumps(manifest, indent=2) + "\n").encode("utf-8")
    (RELEASE / "manifest.json").write_bytes(data)
    print(json.dumps({"manifest": digest(data), "assets": len(assets), "documents": list(documents)}))


if __name__ == "__main__":
    main()
