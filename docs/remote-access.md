# Putting your shelf online

At home, Bookshelf is reached by an address like `http://192.168.1.20:8080`.
That works only inside your home network, and it is plain HTTP: enough to
browse the shelf, but browsers allow passkeys, and so signing in, only at an
`https://` address (or at `localhost`, on the computer Bookshelf runs on). The
same goes for scanning barcodes with your phone's camera.

**Never forward Bookshelf's port on your router.** Everything would travel
unencrypted, and others along the way could read and change it.

Below are safe ways to give your shelf an `https://` address. A passkey works
only at the address it was made at, so choose the address first, then make your
passkey there (see [Signing in](using-bookshelf.md#signing-in)) and use that
address everywhere, at home too.

## Cloudflare Tunnel: a public address without opening your router

To let anyone see your shelf at an address such as `https://books.example.com`,
a Cloudflare Tunnel publishes Bookshelf without opening any port at home. You
need a domain name managed by Cloudflare (the free plan is enough).

1. In the Cloudflare dashboard, go to **Zero Trust → Networks → Tunnels** and
   create a tunnel. Follow its instructions to install `cloudflared` on the
   machine running Bookshelf (Unraid and Synology have apps or containers for
   it).
2. Add a **public hostname** (for example `books.example.com`) pointing to
   `http://localhost:8080` (or `http://bookshelf:8080` if `cloudflared` runs in
   a container beside Bookshelf).
3. Open `https://books.example.com`.

## Your own reverse proxy

If you already run a web server such as Caddy, nginx or Nginx Proxy Manager
with a domain name, put Bookshelf behind it. With
[Caddy](https://caddyserver.com), which gets HTTPS certificates by itself, this
is the whole configuration:

```caddyfile
books.example.com {
  reverse_proxy localhost:8080
}
```

Use the address of the machine running Bookshelf instead of `localhost` if
Caddy runs elsewhere. Bookshelf itself needs no setting for a proxy.

## Tailscale: just for you

If the shelf is only for you, [Tailscale](https://tailscale.com) connects your
own devices in a private, encrypted network, and Bookshelf stays invisible to
everyone else. It is free for personal use.

1. Install Tailscale on the computer or server running Bookshelf and on your
   phone, and sign in to the same account on both. (Unraid and Synology have
   Tailscale apps; on a Raspberry Pi follow
   [Tailscale's Linux instructions](https://tailscale.com/download/linux).)
2. On the computer running Bookshelf, give it an HTTPS address:

   ```bash
   tailscale serve --bg 8080
   ```

   (If you changed Bookshelf's port, use that number.) Tailscale prints an
   address like `https://your-server.your-tailnet.ts.net`.
3. Open that address on your phone. It works at home and away, as long as
   Tailscale is on.

## Without an https address: from your computer, over SSH

If Bookshelf runs on a server you reach over SSH, you can sign in without
giving it an address. On your own computer, run (with your server's name):

```bash
ssh -L 8080:localhost:8080 you@your-server
```

While that stays connected, `http://localhost:8080` on your computer is the
Bookshelf on the server, and a passkey made there works there. This is handy
for trying things out; it doesn't help on a phone.

## Whichever way you choose

- Make a second passkey, on another device or in a password manager, so losing
  one doesn't lock you out (**Settings → About → Passkeys**).
- Decide what visitors may see in **Settings → Visitors**: a
  private library shows them only a sign-in page.
- Keep backups (see [Backups](backups.md)).
