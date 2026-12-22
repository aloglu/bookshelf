<script>
  // Settings → About → Passkeys: the owner's passkeys, each with a name of their own choosing, the address it
  // works at and when it was last used. Adding and removing ask for a passkey again, unless one was used in
  // the last few minutes: a browser left signed in isn't enough.
  import { api } from "../lib/api.js";
  import { guard, signOut } from "../lib/app.svelte.js";
  import { makePasskey, passkeysWork, usePasskey } from "../lib/passkeys.js";
  import { shortDate } from "../lib/dates.js";
  import { savedToast, toast } from "../lib/toast.js";

  let list = $state([]), busy = $state(false), removing = $state(""), confirmed = $state(false);
  load();
  async function load() { try { list = await guard(() => api("GET", "/api/passkeys")); } catch (err) { toast(err.message); } }

  async function act(run) {
    busy = true;
    try { await guard(run); } catch (err) { toast(err.message); }
    busy = false;
  }
  // Safari shows a passkey window only in answer to a click, so confirming and making take one each.
  const add = () => act(async () => {
    try {
      await makePasskey();
    } catch (err) {
      if (!err.data?.confirm) throw err;
      await usePasskey();
      confirmed = true;
      return;
    }
    confirmed = false;
    toast("Your new passkey is ready");
    await load();
  });
  const remove = (p) => act(async () => {
    const path = `/api/passkeys/${p.id}`;
    try {
      await api("DELETE", path);
    } catch (err) {
      if (!err.data?.confirm) throw err;
      await usePasskey();
      await api("DELETE", path);
    }
    removing = "";
    toast(`“${p.name}” no longer signs in`);
    await load();
  });
  const rename = (p, input) => act(async () => {
    const name = input.value.trim();
    input.value = p.name;   // until the server has the new one; an empty name keeps the old
    if (!name || name === p.name) return;
    await api("PATCH", `/api/passkeys/${p.id}`, { name });
    savedToast();
    await load();
  });
  // Esc drops a question first (see Settings).
  export function dismiss() {
    if (!removing) return false;
    removing = "";
    return true;
  }
  const out = () => act(signOut);
</script>

<div class="sgroup"><h3>Passkeys</h3>
  <p class="sdesc">Each device or password manager you sign in with. A passkey works only at the address it was made at.</p>
  <div class="srow full"><div class="sctl"><ul class="backups passkeys">
    {#each list as p (p.id)}
      <li>
        <span>
          <input class="inp" aria-label="Name of this passkey" value={p.name} maxlength="60" autocomplete="off" data-1p-ignore data-lpignore="true" data-bwignore data-form-type="other"
            onchange={(e) => rename(p, e.target)} onkeydown={(e) => { if (e.key === "Enter") e.target.blur(); }}>
          <small>{p.site} · {p.current ? "signed in here" : `last used ${shortDate(Date.parse(p.usedAt))}`}</small>
        </span>
        {#if removing === p.id}
          <span class="row-btns"><button type="button" class="btn sm danger solid" disabled={busy} onclick={() => remove(p)}>Remove it</button><button type="button" class="btn sm" disabled={busy} onclick={() => (removing = "")}>Cancel</button></span>
        {:else if list.length > 1}
          <span class="row-btns"><button type="button" class="btn sm" disabled={busy} onclick={() => (removing = p.id)}>Remove</button></span>
        {/if}
      </li>
    {/each}
  </ul></div></div>
  {#if removing}<p class="fine">Removing a passkey signs out every device that signed in with it{list.find((p) => p.id === removing)?.current ? ", this one included" : ""}.</p>{/if}
  {#if confirmed}<p class="fine" role="status">Thank you, it’s you. Now make the new passkey.</p>{/if}
  <div class="srow"><div class="sname"></div><div class="sctl">
    {#if passkeysWork}<button type="button" class="btn sm" class:primary={confirmed} disabled={busy} onclick={add}>{confirmed ? "Make the passkey" : "Add a passkey"}</button>{/if}
    <button type="button" class="btn sm" disabled={busy} onclick={out}>Sign out</button>
  </div></div>
</div>
