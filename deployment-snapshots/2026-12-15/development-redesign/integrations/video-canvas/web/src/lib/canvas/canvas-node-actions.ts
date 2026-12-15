import type { CanvasConnection, CanvasNodeData, CanvasNodeMetadata } from "@/types/canvas";

const CONFIG_FIELDS = [
    "composerContent", "prompt", "generationMode", "generationType", "model", "reasoningEffort",
    "size", "quality", "background", "count", "textCount", "seconds", "vquality", "studioAspectRatio",
    "videoFps", "generateAudio", "watermark", "videoMode", "audioVoice", "audioFormat", "audioSpeed",
    "audioInstructions", "references", "fontSize", "freeResize",
] as const satisfies readonly (keyof CanvasNodeMetadata)[];

export function hasCanvasGenerationConfig(node: CanvasNodeData) {
    return ["image", "video", "text", "audio", "config"].includes(node.type);
}

export function copyCanvasGenerationConfig(metadata: CanvasNodeMetadata = {}): CanvasNodeMetadata {
    return {
        ...Object.fromEntries(CONFIG_FIELDS.filter((key) => metadata[key] !== undefined).map((key) => [key, metadata[key]])),
        ...(metadata.references ? { references: [...metadata.references] } : {}),
        status: "idle",
    };
}

export function savedCanvasMediaInputs(source: CanvasNodeData, nodes: CanvasNodeData[], connections: CanvasConnection[]) {
    if ((source.type !== "video" && source.type !== "image") || !source.metadata?.references?.length) return [];
    const references = new Set(source.metadata.references);
    const linked = new Set(connections.filter((edge) => edge.toNodeId === source.id).map((edge) => edge.fromNodeId));
    return nodes.filter((node) => {
        const key = node.metadata?.storageKey || node.metadata?.content;
        return node.id !== source.id && (node.type === "image" || node.type === "video" || node.type === "audio")
            && !linked.has(node.id) && Boolean(key && references.has(key));
    });
}

export function copyCanvasInputConnections(source: CanvasNodeData, targetId: string, nodes: CanvasNodeData[], connections: CanvasConnection[], nextId: () => string) {
    const inputs = new Set(connections.filter((edge) => edge.toNodeId === source.id).map((edge) => edge.fromNodeId));
    for (const node of savedCanvasMediaInputs(source, nodes, connections)) inputs.add(node.id);
    return [...inputs].map((fromNodeId) => ({ id: nextId(), fromNodeId, toNodeId: targetId }));
}

export function nextCanvasVideoPosition(source: CanvasNodeData, size: { width: number; height: number }, nodes: CanvasNodeData[]) {
    const gap = 96;
    const y = source.position.y;
    let x = source.position.x + source.width + gap;
    const row = nodes
        .filter((node) => node.type !== "group" && node.position.y < y + size.height && node.position.y + node.height > y)
        .sort((a, b) => a.position.x - b.position.x);
    for (const node of row) {
        if (node.position.x >= x + size.width + gap) break;
        x = Math.max(x, node.position.x + node.width + gap);
    }
    return { x, y };
}

export function canvasVideoReplaySource(node: CanvasNodeData | null | undefined) {
    return node?.type === "video" && Boolean(node.metadata?.content) && node.metadata?.status !== "loading"
        && (node.metadata?.prompt !== undefined || Boolean(node.metadata?.videoTaskId || node.metadata?.studioJob));
}

export function canvasContentCopyKind(node: CanvasNodeData | null | undefined) {
    if (!node?.metadata?.content) return;
    const { content } = node.metadata;
    if (node.type === "image" || node.type === "text") return node.type;
    if (node.type === "video") return content.startsWith("blob:") ? "localVideoLink" : "videoLink";
}

export async function copyCanvasNodeContent(node: CanvasNodeData) {
    const kind = canvasContentCopyKind(node);
    if (!kind) return false;
    const content = node.metadata!.content!;
    if (kind === "image") {
        if (!navigator.clipboard?.write || typeof ClipboardItem === "undefined") throw new Error("Image copying is unavailable");
        // Start the clipboard write in the click handler, even when conversion is asynchronous.
        const png = fetch(content).then(async (response) => {
            if (!response.ok) throw new Error("Image could not be read");
            const blob = await response.blob();
            if (blob.type === "image/png") return blob;
            const bitmap = await createImageBitmap(blob);
            try {
                const canvas = document.createElement("canvas");
                canvas.width = bitmap.width;
                canvas.height = bitmap.height;
                const context = canvas.getContext("2d");
                if (!context) throw new Error("Image could not be converted");
                context.drawImage(bitmap, 0, 0);
                return await new Promise<Blob>((resolve, reject) => canvas.toBlob((value) => value ? resolve(value) : reject(new Error("Image could not be converted")), "image/png"));
            } finally {
                bitmap.close();
            }
        });
        await Promise.all([png, navigator.clipboard.write([new ClipboardItem({ "image/png": png })])]);
    } else {
        await navigator.clipboard.writeText(content);
    }
    return true;
}
