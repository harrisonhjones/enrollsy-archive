// Minimal Chrome DevTools Protocol client for the demo app's WebView2
// (started with --demo and ENROLLSY_ARCHIVE_DEMO_DEBUG_PORT). Node 22+.
import {writeFileSync} from "node:fs";

export async function connect(port = 9333) {
    const pages = await (await fetch(`http://127.0.0.1:${port}/json`)).json();
    const page = pages.find((p) => p.type === "page");
    if (!page) throw new Error("no page to drive");
    const ws = new WebSocket(page.webSocketDebuggerUrl);
    await new Promise((ok, fail) => { ws.onopen = ok; ws.onerror = fail; });
    let id = 0;
    const waiting = new Map();
    ws.onmessage = (m) => {
        const msg = JSON.parse(m.data);
        const w = waiting.get(msg.id);
        if (!w) return;
        waiting.delete(msg.id);
        msg.error ? w.fail(new Error(msg.error.message)) : w.ok(msg.result);
    };
    const send = (method, params = {}) => new Promise((ok, fail) => {
        waiting.set(++id, {ok, fail});
        ws.send(JSON.stringify({id, method, params}));
    });
    const evaluate = async (expr) => {
        const r = await send("Runtime.evaluate", {expression: expr, awaitPromise: true, returnByValue: true});
        if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description ?? r.exceptionDetails.text);
        return r.result.value;
    };
    return {
        send, evaluate,
        // waitFor polls a page expression until it is truthy.
        async waitFor(expr, ms = 20000) {
            const end = Date.now() + ms;
            while (Date.now() < end) {
                if (await evaluate(`!!(${expr})`)) return;
                await new Promise((r) => setTimeout(r, 200));
            }
            throw new Error(`timed out waiting for ${expr}`);
        },
        async shot(file) {
            const r = await send("Page.captureScreenshot", {format: "png"});
            writeFileSync(file, Buffer.from(r.data, "base64"));
        },
        close: () => ws.close(),
    };
}

// Command line: node scripts/cdp.mjs eval "<js>" | shot <file.png>
if (import.meta.url === `file:///${process.argv[1].replace(/\\/g, "/")}`) {
    const [cmd, arg] = process.argv.slice(2);
    const c = await connect(Number(process.env.PORT ?? 9333));
    if (cmd === "eval") console.log(JSON.stringify(await c.evaluate(arg), null, 1));
    else if (cmd === "shot") await c.shot(arg);
    c.close();
}
