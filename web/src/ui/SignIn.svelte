<script>
  // Signing in: its own page (/signin), and the page a private library shows visitors at any address. One
  // button, and the device asks for the owner's passkey; a week on this device. Where no passkey has been made
  // yet (or all are lost) a setup code, from a command run where Bookshelf runs, makes one.
  import { ui, signIn } from "../lib/app.svelte.js";
  import { hasPasskey, passkeysWork } from "../lib/passkeys.js";
  import { toast } from "../lib/toast.js";

  let { active, onDone } = $props();
  let step = $state(""), known = $state(false), err = $state(""), code = $state(""), busy = $state(false);
  $effect(() => {
    if (!active) return;
    err = ""; code = ""; busy = false;
    if (!passkeysWork) { step = "nowhere"; return; }
    step = "";   // a moment, until the server says whether a passkey was made here
    hasPasskey().then((yes) => { known = yes; step = yes ? "passkey" : "code"; }, (e) => { known = true; step = "passkey"; err = e.message; });
  });
  async function submit(e) {
    e.preventDefault();
    err = "";
    if (step === "code" && !code.trim()) return (err = "Enter the setup code.");
    busy = true;
    try {
      await signIn(step === "code" ? code.trim() : "");
    } catch (e) {
      err = e.message; busy = false;
      return;
    }
    busy = false;
    toast(step === "code" ? "Your passkey is ready, and you’re signed in" : "Signed in");
    onDone();
  }
  const show = (s) => { step = s; err = ""; };
</script>

<section class="signin" id="signin" hidden={!active} aria-labelledby="signin-h">
  {#if active}
    {#if ui.gated}
      <svg class="i" viewBox="0 0 24 24" aria-hidden="true"><rect x="5" y="11" width="14" height="9" rx="2"/><path d="M8 11V8a4 4 0 0 1 8 0v3"/></svg>
      <h2 id="signin-h">This library is private</h2>
    {:else}
      <h2 id="signin-h">{step === "code" ? "Set up your passkey" : "Sign in"}</h2>
    {/if}
    {#if step === "nowhere"}
      <p class="fine">The owner signs in with a passkey, which browsers allow only at a secure address. Open Bookshelf at its <span class="tag">https://</span> address, or at <span class="tag">localhost</span> on the computer it runs on.</p>
    {:else if step}
      <form class="stack" novalidate onsubmit={submit}>
        {#if step === "code"}
          <p class="fine">Run <span class="tag">bookshelf setup-code</span> where Bookshelf runs, then type the code it gives you. In Docker, that is <span class="tag cmd">docker exec bookshelf bookshelf setup-code</span></p>
          <label class="lab">Setup code<input class="inp" name="code" autocomplete="off" autocapitalize="characters" spellcheck="false" data-1p-ignore data-lpignore="true" data-bwignore data-form-type="other" placeholder="XXXX-XXXX-XXXX-XXXX" bind:value={code}></label>
        {/if}
        <button type="submit" class="btn primary" disabled={busy}>{step === "code" ? "Make a passkey" : "Sign in with a passkey"}</button>
        <p class="err" role="alert">{err}</p>
        {#if step === "passkey"}
          <p class="fine">You stay signed in for a week after you last used Bookshelf here. Lost your passkey? <button type="button" class="link" onclick={() => show("code")}>Use a setup code</button></p>
        {:else if known}
          <p class="fine"><button type="button" class="link" onclick={() => show("passkey")}>Sign in with a passkey instead</button></p>
        {/if}
      </form>
    {/if}
  {/if}
</section>
