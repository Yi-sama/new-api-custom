import type { ViewportTransform } from "@/types/canvas";

export function readReloadViewport(key: string, fallback: ViewportTransform): ViewportTransform {
    if (!key) return fallback;
    try {
        const saved = JSON.parse(sessionStorage.getItem(key) || "null");
        if (saved && Number.isFinite(saved.x) && Number.isFinite(saved.y) && Number.isFinite(saved.k) && saved.k > 0) {
            return { x: saved.x, y: saved.y, k: saved.k };
        }
    } catch { /* Fall back to the project's saved viewport. */ }
    return fallback;
}

export function saveReloadViewport(key: string, viewport: ViewportTransform) {
    if (!key) return;
    try {
        sessionStorage.setItem(key, JSON.stringify(viewport));
    } catch { /* The normal project save remains available. */ }
}
