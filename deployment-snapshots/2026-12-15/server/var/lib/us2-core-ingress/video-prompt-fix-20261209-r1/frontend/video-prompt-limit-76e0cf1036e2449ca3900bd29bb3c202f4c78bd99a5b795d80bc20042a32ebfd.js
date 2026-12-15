export function videoPromptLimit(groups, selection) {
    const separator = selection.indexOf("::");
    const group = groups.find(item => `site:${encodeURIComponent(item.id)}` === selection.slice(0, separator));
    const model = group?.models.find(item => item.id === selection.slice(separator + 2));
    return model?.prompt_max_chars || (model?.id === "happywan" ? 5000 : 0);
}

export function videoPromptCount(config, prompt) {
    const system = (config.systemPrompt || "").trim();
    return Array.from(system ? `${system}\n\n${prompt}` : prompt).length;
}
