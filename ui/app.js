page.fill = (v) => {
  fillConn(v);
  const mode = v.mode || "internal";
  document.querySelectorAll("input[name=mode]").forEach((r) => (r.checked = r.value === mode));
  $("#library_names").value = v.library_names || "";
  $("#auto").checked = v.auto !== false;
};

page.collect = () => {
  const picked = document.querySelector("input[name=mode]:checked");
  return Object.assign(collectConn(), { mode: picked ? picked.value : "internal", library_names: $("#library_names").value, auto: $("#auto").checked });
};

$("#auto").addEventListener("change", () => save().then(refresh).catch((e) => alert(e.message)));

statusHooks.push((s) => {
  const a = s.auto;
  const box = $("#auto-status");
  if (!a) return;
  if (!a.enabled) {
    box.textContent = "Off: " + a.why + ".";
    return;
  }
  const now = (s.latest && s.latest.now) || new Date().toISOString();
  const parts = [];
  parts.push(a.listening ? "Listening to Plex since " + clock(a.connected_at) + "." : "Not connected to Plex yet" + (a.listen_error ? " (" + a.listen_error + "); retrying." : "; connecting."));
  if (a.last_plex_change) parts.push("Last Plex change " + ago(a.last_plex_change, now) + " ago.");
  if (a.queued_changes > 0) parts.push(a.queued_changes + " change(s) waiting to upload.");
  if (a.queued_full) parts.push("Full check queued (" + a.queued_full + ").");
  box.textContent = parts.join(" ");
});

boot();
