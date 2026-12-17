import {Browser} from "@wailsio/runtime";
import {h, type Kid} from "./dom";

// renderMarkdown turns the Markdown GitHub writes in release notes into page
// elements: headings, bullet lists, paragraphs, **bold**, `code`, [links](url)
// and bare URLs. It builds elements, never HTML strings, so nothing in the
// notes can run as code. Links open in the browser.
export function renderMarkdown(md: string): HTMLElement {
    const out = h("div", {class: "markdown"});
    let list: HTMLElement | null = null;
    let para: string[] = [];
    const flush = () => {
        if (para.length) out.appendChild(h("p", {}, inline(para.join(" "))));
        para = [];
    };
    for (const raw of md.replace(/\r\n/g, "\n").split("\n")) {
        const line = raw.trim();
        const heading = line.match(/^(#{1,6})\s+(.*)$/);
        const item = line.match(/^[*+-]\s+(.*)$/);
        if (!line) {
            flush();
            list = null;
        } else if (heading) {
            flush();
            list = null;
            out.appendChild(h(heading[1].length <= 2 ? "h3" : "h4", {}, inline(heading[2])));
        } else if (item) {
            flush();
            if (!list) {
                list = h("ul", {});
                out.appendChild(list);
            }
            list.appendChild(h("li", {}, inline(item[1])));
        } else {
            list = null;
            para.push(line);
        }
    }
    flush();
    return out;
}

const TOKEN = /\*\*([^*]+)\*\*|`([^`]+)`|\[([^\]]+)\]\((https?:\/\/[^)\s]+)\)|(https?:\/\/[^\s)]+)/g;

// inline handles bold, code and links within one line of text.
function inline(text: string): Kid[] {
    const kids: Kid[] = [];
    let last = 0;
    for (const m of text.matchAll(TOKEN)) {
        if (m.index! > last) kids.push(text.slice(last, m.index));
        if (m[1] !== undefined) kids.push(h("strong", {}, inline(m[1])));
        else if (m[2] !== undefined) kids.push(h("code", {}, m[2]));
        else if (m[3] !== undefined) kids.push(link(m[3], m[4]));
        else kids.push(link(shortURL(m[5]), m[5]));
        last = m.index! + m[0].length;
    }
    if (last < text.length) kids.push(text.slice(last));
    return kids;
}

function link(label: string, url: string): HTMLElement {
    return h("a", {
        href: url, title: url, onclick: (e: Event) => {
            e.preventDefault();
            void Browser.OpenURL(url);
        },
    }, label);
}

// shortURL shows GitHub pull request, issue and compare links the way GitHub
// does ("#5", "v0.2.0...v0.3.0").
function shortURL(url: string): string {
    const m = url.match(/^https:\/\/github\.com\/[^/]+\/[^/]+\/(?:pull|issues)\/(\d+)$/);
    if (m) return `#${m[1]}`;
    const c = url.match(/^https:\/\/github\.com\/[^/]+\/[^/]+\/compare\/(.+)$/);
    if (c) return c[1];
    return url;
}
