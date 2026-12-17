// Tiny DOM helpers. Text always goes in as text nodes, never as HTML, because
// post captions and names come from the school.

export type Kid = Node | string | number | null | undefined | false | Kid[];
type Props = Record<string, unknown>;

export function h<K extends keyof HTMLElementTagNameMap>(tag: K, props: Props = {}, ...kids: Kid[]): HTMLElementTagNameMap[K] {
    const el = document.createElement(tag);
    for (const [k, v] of Object.entries(props)) {
        if (v === undefined || v === null || v === false) continue;
        if (k === "class") el.className = String(v);
        else if (k.startsWith("on") && typeof v === "function") el.addEventListener(k.slice(2), v as EventListener);
        else if (k in el && typeof v !== "string") (el as unknown as Props)[k] = v;
        else el.setAttribute(k, v === true ? "" : String(v));
    }
    append(el, kids);
    return el;
}

export function append(el: Node, kids: Kid[]) {
    for (const k of kids) {
        if (k === null || k === undefined || k === false) continue;
        if (Array.isArray(k)) append(el, k);
        else el.appendChild(k instanceof Node ? k : document.createTextNode(String(k)));
    }
}

export function clear(el: Element) {
    while (el.firstChild) el.removeChild(el.firstChild);
}

export function icon(name: keyof typeof ICONS, cls = "icon"): SVGSVGElement {
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("class", cls);
    svg.setAttribute("aria-hidden", "true");
    svg.innerHTML = ICONS[name]; // static, trusted markup
    return svg;
}

const S = 'fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"';
const ICONS = {
    photo: `<g ${S}><rect x="3" y="4" width="18" height="16" rx="2"/><circle cx="9" cy="10" r="2"/><path d="m21 16-5-5-9 9"/></g>`,
    video: `<g ${S}><rect x="2" y="5" width="14" height="14" rx="2"/><path d="m16 10 6-3v10l-6-3"/></g>`,
    note: `<g ${S}><path d="M14 3H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9z"/><path d="M14 3v6h6M8 13h8M8 17h5"/></g>`,
    activity: `<g ${S}><circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/></g>`,
    sync: `<g ${S}><path d="M21 12a9 9 0 0 1-15.5 6.2L3 16M3 12a9 9 0 0 1 15.5-6.2L21 8"/><path d="M21 3v5h-5M3 21v-5h5"/></g>`,
    folder: `<g ${S}><path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/></g>`,
    logout: `<g ${S}><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4M16 17l5-5-5-5M21 12H9"/></g>`,
    back: `<g ${S}><path d="M15 18l-6-6 6-6"/></g>`,
    next: `<g ${S}><path d="M9 18l6-6-6-6"/></g>`,
    close: `<g ${S}><path d="M18 6 6 18M6 6l12 12"/></g>`,
    check: `<g ${S}><path d="M20 6 9 17l-5-5"/></g>`,
    alert: `<g ${S}><circle cx="12" cy="12" r="9"/><path d="M12 8v4M12 16h.01"/></g>`,
    clock: `<g ${S}><circle cx="12" cy="12" r="9"/><path d="M12 3.5v1M12 19.5v1M3.5 12h1M19.5 12h1M12 7.5V12l3.5 2"/></g>`,
    gear: `<g ${S}><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/></g>`,
    open: `<g ${S}><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6M15 3h6v6M10 14 21 3"/></g>`,
    sun: `<g ${S}><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/></g>`,
    moon: `<g ${S}><path d="M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z"/></g>`,
    monitor: `<g ${S}><rect x="2" y="3" width="20" height="14" rx="2"/><path d="M8 21h8M12 17v4"/></g>`,
};
