// Every run owns a fresh library. Never connects to a developer's existing Bookshelf.
import { rm } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import { execFileSync, spawn } from "node:child_process";
import { binary, data, dir } from "./owner.mjs";
if (!process.env.BOOKSHELF_TEST_BINARY) execFileSync("go", ["build", "-o", binary, "./cmd/bookshelf"], {
  cwd: fileURLToPath(new URL("../../../", import.meta.url)), stdio: "inherit",
});
const child = spawn(binary, ["--data-dir", data, "--host", "127.0.0.1", "--port", "18323"], { stdio: "inherit" });
for (const signal of ["SIGINT", "SIGTERM"]) process.on(signal, () => child.kill(signal));
child.on("exit", async (code) => { await rm(dir, { recursive: true, force: true }); process.exit(code || 0); });
