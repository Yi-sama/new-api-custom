"use strict";

module.exports = function(code) {
    const replaceOnce = (before, after) => {
        const offset = code.indexOf(before);
        if (offset < 0 || offset !== code.lastIndexOf(before))
            throw new Error("Video geometry anchor must occur exactly once: " + before.slice(0, 100));
        code = code.slice(0, offset) + after + code.slice(offset + before.length);
    };

    const placeholder = "function fitMediaPlaceholder(node, config) {\n    const mode = node.type;";
    replaceOnce(placeholder, `const canvasVideoFrameSources = new Map();
function fitCanvasVideoFrame(node, width, height) {
    if (!Number.isFinite(width) || !Number.isFinite(height) || width <= 0 || height <= 0)
        return node;
    const ratio = width / height;
    if (Math.abs(node.width / node.height - ratio) < 1e-6)
        return node;
    const edge = Math.max(node.width, node.height);
    return fitMediaNodeFrame(node, { width: edge * Math.min(1, ratio), height: edge / Math.max(1, ratio) });
}
function applyCanvasVideoMetadata(node, width, height) {
    if (node.type !== R.Video || !node.metadata?.content ||
        !Number.isFinite(width) || !Number.isFinite(height) || width <= 0 || height <= 0)
        return node;
    const source = canvasVideoFrameSources.get(node.id);
    // Only migrate legacy squares; current-session outputs can follow their real metadata.
    const automatic = source === node.metadata.content ||
        source !== null && Math.abs(node.width / node.height - 1) < 1e-6;
    const fitted = automatic ? fitCanvasVideoFrame(node, width, height) : node;
    if (fitted === node && node.metadata.naturalWidth === width && node.metadata.naturalHeight === height)
        return node;
    return { ...fitted, metadata: { ...node.metadata, naturalWidth: width, naturalHeight: height } };
}
function bindCanvasVideoGeometry(root, setNodes) {
    const sync = event => {
        const video = event.target;
        if (!video?.matches?.("video[data-canvas-video]"))
            return;
        const width = video.videoWidth, height = video.videoHeight;
        if (!width || !height || video.currentSrc && video.currentSrc !== video.src)
            return;
        const id = video.dataset.canvasVideo, source = video.getAttribute("src");
        setNodes(nodes => {
            let changed = false;
            const next = nodes.map(node => {
                if (node.id !== id || node.metadata?.content !== source)
                    return node;
                const updated = applyCanvasVideoMetadata(node, width, height);
                changed ||= updated !== node;
                return updated;
            });
            return changed ? next : nodes;
        });
    };
    root.addEventListener("loadedmetadata", sync, true);
    root.addEventListener("resize", sync, true);
    root.querySelectorAll("video[data-canvas-video]").forEach(video => sync({ target: video }));
    return () => {
        root.removeEventListener("loadedmetadata", sync, true);
        root.removeEventListener("resize", sync, true);
    };
}
${placeholder}
    if (mode === R.Video) {
        if (node.metadata?.content || node.metadata?.storageKey)
            return node;
        let frame = node.metadata?.studioAspectRatio ?? config?.studioAspectRatio;
        if (frame == null) {
            frame = config?.size ?? node.metadata?.size;
            if (config && En) {
                const profile = studioVideoFrameProfile(studioVideoFrameGroups(), config.model, mode);
                const params = ap(config, profile, mode);
                frame = params.aspect_ratio ?? params.size ?? frame;
            }
        }
        const dimensions = parseAspectRatio(frame) ?? parsePixelSize(frame);
        return dimensions && canvasFrameRatioSupported(dimensions.width / dimensions.height)
            ? fitCanvasVideoFrame(node, dimensions.width, dimensions.height) : node;
    }`);

    replaceOnce(`function gc(item, video, extra = {}) {
    const videoSize = Dt(video.width || item.width, video.height || item.height, ds, us);
    return {
        ...fitMediaNodeFrame(item, videoSize),
        metadata: { ...item.metadata, ...Sr(video), ...extra },
    };
}`, `function gc(item, video, extra = {}) {
    canvasVideoFrameSources.set(item.id, video.url);
    return {
        ...fitCanvasVideoFrame(item, video.width, video.height),
        metadata: { ...item.metadata, ...Sr(video), ...extra },
    };
}`);

    replaceOnce(
        "bm=i.useCallback((o,p,m,f)=>{K(k=>k.map($=>$.id===o?",
        "bm=i.useCallback((o,p,m,f)=>{canvasVideoFrameSources.set(o,null);K(k=>k.map($=>$.id===o?"
    );
    replaceOnce(
        "i.useLayoutEffect(()=>{Pe.current=ae,Kt.current=ce",
        `i.useEffect(()=>{
    if(!me||!x.current)return;
    const cleanup=bindCanvasVideoGeometry(x.current,K);
    return()=>{cleanup();canvasVideoFrameSources.clear()};
},[d,me]),i.useLayoutEffect(()=>{Pe.current=ae,Kt.current=ce`
    );
    replaceOnce(
        'n.jsx("video",{src:e.metadata.content,controls:!0,className:"h-full w-full rounded-[18px] bg-black object-contain","data-canvas-video":e.id',
        'n.jsx("video",{src:e.metadata.content,controls:!0,preload:"metadata",className:"h-full w-full rounded-[18px] bg-black object-contain","data-canvas-video":e.id'
    );
    replaceOnce(
        'playsInline:true,preload:"none",className:"h-full w-full rounded-[18px] bg-black object-contain","data-canvas-video":nodeId',
        'playsInline:true,preload:"metadata",className:"h-full w-full rounded-[18px] bg-black object-contain","data-canvas-video":nodeId'
    );
    return code;
};
