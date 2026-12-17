export function plural(n: number, one: string, many = one + "s"): string {
    return `${n.toLocaleString()} ${n === 1 ? one : many}`;
}

export function initials(...names: string[]): string {
    return names.filter(Boolean).map((n) => n.trim()[0] ?? "").join("").slice(0, 2).toUpperCase() || "?";
}

export function schoolMonogram(name: string): string {
    const skip = new Set(["the", "at", "of", "and", "school", "&"]);
    const words = name.split(/\s+/).filter((w) => w && !skip.has(w.toLowerCase()));
    return initials(...(words.length ? words : [name]));
}

export function relativeTime(iso: string): string {
    if (!iso) return "never";
    const then = new Date(iso).getTime();
    const s = Math.round((Date.now() - then) / 1000);
    if (s < 60) return "just now";
    const m = Math.round(s / 60);
    if (m < 60) return `${m} min ago`;
    const hr = Math.round(m / 60);
    if (hr < 24) return `${hr} hour${hr === 1 ? "" : "s"} ago`;
    const d = Math.round(hr / 24);
    if (d < 14) return `${d} day${d === 1 ? "" : "s"} ago`;
    return longDate(iso);
}

// The archive stores times with the school's offset; show them as written.
function parts(iso: string): Date {
    return new Date(iso.slice(0, 19));
}

export function longDate(iso: string): string {
    return parts(iso).toLocaleDateString(undefined, {weekday: "short", year: "numeric", month: "short", day: "numeric"});
}

export function shortDate(iso: string): string {
    return parts(iso).toLocaleDateString(undefined, {year: "numeric", month: "short", day: "numeric"});
}

export function timeOfDay(iso: string): string {
    return parts(iso).toLocaleTimeString(undefined, {hour: "numeric", minute: "2-digit"});
}

export function monthLabel(iso: string): string {
    return parts(iso).toLocaleDateString(undefined, {year: "numeric", month: "long"});
}

export function dayKey(iso: string): string {
    return iso.slice(0, 10);
}

export function mediaURL(path: string): string {
    return "/media/" + path.split("/").map(encodeURIComponent).join("/");
}

// futureTime describes an upcoming moment: "today at 2:10 AM (in 5 hours)".
export function futureTime(iso: string): string {
    const t = new Date(iso);
    const ms = t.getTime() - Date.now();
    if (ms <= 90_000) return "within a minute";
    const clock = t.toLocaleTimeString(undefined, {hour: "numeric", minute: "2-digit"});
    const day = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
    const days = Math.round((day(t) - day(new Date())) / 86_400_000);
    const when = days === 0 ? `today at ${clock}` : days === 1 ? `tomorrow at ${clock}`
        : `${t.toLocaleDateString(undefined, {weekday: "short", month: "short", day: "numeric"})} at ${clock}`;
    const mins = Math.round(ms / 60_000);
    const inText = mins < 60 ? plural(mins, "minute") : plural(Math.round(mins / 60), "hour");
    return `${when} (in ${inText})`;
}
