// Signs a test's browser in as the owner: a setup code from the program under test, and a passkey made in
// software with it, so every browser can do it (only Chromium has a virtual one, see passkeys.spec.js).
import { execFile } from "node:child_process";
import { createHash, generateKeyPairSync, randomBytes } from "node:crypto";
import { join } from "node:path";
import { promisify } from "node:util";

export const origin = "http://localhost:18323"; // passkeys work at localhost, never at 127.0.0.1
export const dir = process.env.BOOKSHELF_TEST_DIR; // set in playwright.config.js, for the server and the tests alike
export const binary = process.env.BOOKSHELF_TEST_BINARY || join(dir, process.platform === "win32" ? "bookshelf.exe" : "bookshelf");
export const data = join(dir, "data");

export async function setupCode() {
  const { stdout } = await promisify(execFile)(binary, ["setup-code", "--data-dir", data]);
  return stdout.match(/Setup code: (\S+)/)[1];
}

export async function signIn(page) {
  const headers = { Origin: origin }, code = await setupCode();
  const post = async (path, body) => {
    const res = await page.request.post(path, { headers, data: body });
    if (!res.ok()) throw new Error(`${path}: ${res.status()} ${await res.text()}`);
    return res;
  };
  const { publicKey } = await (await post("/api/passkeys/options", { origin, code })).json();
  const { x, y } = generateKeyPairSync("ec", { namedCurve: "P-256" }).publicKey.export({ format: "jwk" });
  const id = randomBytes(16), hex = (s) => Buffer.from(s, "hex");
  // The site, "the owner was asked", the passkey's id and its public key, in WebAuthn's own CBOR.
  const auth = Buffer.concat([createHash("sha256").update("localhost").digest(), hex("4500000000"), Buffer.alloc(16), hex("0010"), id,
    hex("a5010203262001215820"), Buffer.from(x, "base64url"), hex("225820"), Buffer.from(y, "base64url")]);
  const attestation = Buffer.concat([hex("a363666d74646e6f6e656761747453746d74a068617574684461746158"), Buffer.from([auth.length]), auth]);
  const client = JSON.stringify({ type: "webauthn.create", challenge: publicKey.challenge, origin, crossOrigin: false });
  await post("/api/passkeys", { code, name: "Test", credential: {
    id: id.toString("base64url"), rawId: id.toString("base64url"), type: "public-key", clientExtensionResults: {},
    response: { clientDataJSON: Buffer.from(client).toString("base64url"), attestationObject: attestation.toString("base64url") },
  } });
}
