import {Events} from "@wailsio/runtime";
import {ArchiveService} from "../bindings/enrollsy-archive";

const $ = (id: string) => document.getElementById(id)!;
const progress = new Map<string, string>();

function fmtDate(iso: string): string {
    return iso ? new Date(iso).toLocaleString() : "";
}

async function refresh() {
    const st = await ArchiveService.GetStatus();
    $("setup").hidden = st.configured;
    $("main").hidden = !st.configured;
    $("summary").textContent = st.configured
        ? `${st.children?.length ?? 0} child(ren)`
        : `No settings found at ${st.configPath}`;
    $("dir").textContent = st.archiveDir;
    $("kids").textContent = (st.children ?? []).join(", ") || "none yet";
    $("auth").textContent = st.hasLogin
        ? "Login saved; renews automatically"
        : st.signedIn ? `Token until ${fmtDate(st.tokenExpiry)}` : "Not signed in";
    setSyncing(st.syncing);
}

function setSyncing(on: boolean) {
    ($("sync") as HTMLButtonElement).disabled = on;
    $("cancel").hidden = !on;
}

function renderProgress() {
    $("progress").innerHTML = "";
    for (const text of progress.values()) {
        const li = document.createElement("li");
        li.textContent = text;
        $("progress").appendChild(li);
    }
}

Events.On("sync:progress", (ev) => {
    const p = ev.data;
    progress.set(p.child, p.done
        ? `${p.child}: ${p.new} new (${p.page} page(s) checked)`
        : `${p.child}: checking page ${p.page || "…"}, ${p.new} new so far`);
    renderProgress();
    if (p.line) {
        $("newHead").hidden = false;
        const li = document.createElement("li");
        li.textContent = p.line;
        $("newItems").prepend(li);
    }
});

$("sync").addEventListener("click", async () => {
    progress.clear();
    renderProgress();
    $("error").hidden = true;
    setSyncing(true);
    try {
        await ArchiveService.Sync(false);
    } catch (err) {
        $("error").textContent = String(err);
        $("error").hidden = false;
    } finally {
        await refresh();
    }
});

$("cancel").addEventListener("click", () => ArchiveService.CancelSync());

refresh().catch((err) => {
    $("summary").textContent = String(err);
});
