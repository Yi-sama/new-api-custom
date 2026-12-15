export type RecentAssetVisibility = Record<string, "hidden" | "deleted">;

type RecentAssetStorage = {
    getItem<T>(key: string): Promise<T | null>;
    setItem<T>(key: string, value: T): Promise<T>;
};

const RECENT_VISIBILITY_KEY = "studio:recent-asset-visibility";

export const studioAssetScopeLabels = {
    current: "存入本画布素材",
    shared: "存入个人共享素材",
    sharedTitle: "个人共享素材",
    sharedScope: "当前账号的所有画布 · 仅限本浏览器",
    savedCurrent: "已存入本画布素材",
    savedShared: "已存入个人共享素材",
};

export const studioVideoBackupReminder = "建议 14 天内下载备份";

export function assetMenuActions(kind: "text" | "image" | "video", shared: boolean, stored: boolean) {
    return [
        { key: "preview", label: "预览素材" },
        kind === "text" ? { key: "copy", label: "复制文本" } : { key: "download", label: "下载原文件" },
        { key: "add-to-canvas", label: "加入画布" },
        ...(!shared ? [{ key: "save-shared", label: studioAssetScopeLabels.shared }] : []),
        ...(stored ? [{ key: "edit", label: "编辑素材" }, { key: "remove", label: "移除素材" }] : []),
    ];
}

export async function readRecentAssetVisibility(storage: RecentAssetStorage): Promise<RecentAssetVisibility> {
    return (await storage.getItem<RecentAssetVisibility>(RECENT_VISIBILITY_KEY)) ?? {};
}

export function recentAssetIsVisible(id: string, showHidden: boolean, visibility: RecentAssetVisibility) {
    return showHidden ? visibility[id] === "hidden" : visibility[id] === undefined;
}

export async function changeRecentAssetVisibility(
    storage: RecentAssetStorage,
    lockName: string,
    id: string,
    action: "hide" | "restore" | "delete",
): Promise<RecentAssetVisibility> {
    const update = async () => {
        const current = await readRecentAssetVisibility(storage);
        if (current[id] === "deleted") return current;
        const next = { ...current };
        if (action === "restore") delete next[id];
        else next[id] = action === "hide" ? "hidden" : "deleted";
        await storage.setItem(RECENT_VISIBILITY_KEY, next);
        return next;
    };
    return navigator.locks ? navigator.locks.request(lockName, update) : update();
}
