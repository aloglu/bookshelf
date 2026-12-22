// Passkeys, in the browser: signing in with one and making one. The server sends what to ask the passkey and
// checks its answer; the browser and the device do the rest. Bytes travel as base64url.
import { api } from "./api.js";

// Browsers offer passkeys only at an https address with a domain name, and at localhost.
const numeric = /^(\[.*\]|[\d.]+)$/.test(location.hostname);
export const passkeysWork = isSecureContext && !!window.PublicKeyCredential && !numeric;

const bytes = (s) => Uint8Array.from(atob(s.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
const text = (buf) => btoa(String.fromCharCode(...new Uint8Array(buf))).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
const origin = location.origin;

// What went wrong, in words. The browser doesn't say whether the owner closed its window or let it run out.
async function ask(run) {
  try {
    return await run();
  } catch (err) {
    if (err.name === "InvalidStateError") throw new Error("This device already has a passkey for this library.");
    if (err.name === "NotAllowedError" || err.name === "AbortError") throw new Error("No passkey was used. Try again when you’re ready.");
    throw new Error("This browser couldn’t use a passkey here.");
  }
}

function answer(cred, fields) {
  const response = {};
  for (const f of fields) if (cred.response[f]) response[f] = text(cred.response[f]);
  if (cred.response.getTransports) response.transports = cred.response.getTransports();
  return { id: cred.id, rawId: text(cred.rawId), type: cred.type, response, clientExtensionResults: cred.getClientExtensionResults() };
}

// Whether a passkey was made at this address.
export const hasPasskey = async () => (await api("POST", "/api/session/options", { origin })).hasPasskey;

export async function usePasskey() {
  const { publicKey: o } = await api("POST", "/api/session/options", { origin });
  const cred = await ask(() => navigator.credentials.get({ publicKey: { ...o, challenge: bytes(o.challenge) } }));
  await api("POST", "/api/session", { credential: answer(cred, ["clientDataJSON", "authenticatorData", "signature", "userHandle"]) });
}

// Makes a passkey: with a setup code (which signs in as well), or as the owner who has just used one.
export async function makePasskey(code = "") {
  const { publicKey: o } = await api("POST", "/api/passkeys/options", { origin, code });
  const cred = await ask(() => navigator.credentials.create({ publicKey: {
    ...o, challenge: bytes(o.challenge), user: { ...o.user, id: bytes(o.user.id) },
    excludeCredentials: (o.excludeCredentials || []).map((c) => ({ ...c, id: bytes(c.id) })),
  } }));
  await api("POST", "/api/passkeys", { code, name: device(), credential: answer(cred, ["clientDataJSON", "attestationObject"]) });
}

// A first name for a passkey: the kind of device it was made on. The owner can change it.
function device() {
  const ua = navigator.userAgent;
  if (/iPhone/.test(ua)) return "iPhone";
  if (/iPad/.test(ua) || (/Macintosh/.test(ua) && navigator.maxTouchPoints > 1)) return "iPad";
  return [["Android", /Android/], ["Mac", /Macintosh/], ["Windows", /Windows/], ["Chromebook", /CrOS/], ["Linux", /Linux/]].find(([, re]) => re.test(ua))?.[0] || "Passkey";
}
