import {ArchiveService} from "../bindings/enrollsy-archive";

export type Theme = "system" | "light" | "dark";

export function currentTheme(): Theme {
    const t = document.documentElement.dataset.theme;
    return t === "light" || t === "dark" ? t : "system";
}

// applyTheme switches the page; save also stores it in the settings.
export function applyTheme(t: string, save = false) {
    const theme: Theme = t === "light" || t === "dark" ? t : "system";
    if (theme === "system") delete document.documentElement.dataset.theme;
    else document.documentElement.dataset.theme = theme;
    try {
        localStorage.setItem("theme", theme);
    } catch { /* ignore */ }
    if (save) void ArchiveService.SetTheme(theme);
}
