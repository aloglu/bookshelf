# Troubleshooting

First, look at what Bookshelf says. It explains most problems in plain words.

- **Docker Compose:** `docker compose logs bookshelf` in the folder with
  `compose.yml`.
- **Unraid / Synology:** the container's **Logs**.
- **Without Docker:** the terminal window Bookshelf runs in.

## Bookshelf doesn't start

**"…is another program using port 8080?" / "port is already allocated"**
Another program uses port 8080. Docker: set another host port
(`BOOKSHELF_HOST_PORT=8090` in `.env`). Without Docker: start with
`--port 8090`. Then use that port in the address.

**"PUID and PGID must not be 0" / "PUID must be a number"**
Set `PUID` and `PGID` to a regular user (run `id` to see yours; on Unraid `99`
and `100`). `0` is root and is refused on purpose.

**"give the data folder to …" / "open the library in …: permission denied"**
Bookshelf can't use the data folder. With Docker, check `PUID` and `PGID`:
Bookshelf gives the folder to that user when it starts, so the folder must be
on a disk where that's possible (not a read-only or network share that refuses
ownership changes). Without Docker, make sure your user may write to the folder,
or choose another with `--data-dir`.

**"another Bookshelf is already using this data folder"**
Only one Bookshelf can use a data folder at a time. Stop the other one (an
older container, a second copy of the program, or a test pointed at the same
folder) and start again. To try something out beside your real library, give
the test its own data folder.

**"this library was written by a newer Bookshelf"**
The data folder was used by a newer version. Update Bookshelf (see
[Updating](updating.md)), or restore a backup made with this version.

**macOS: "cannot be opened" / "is damaged"**
See [Without Docker, step 3](without-docker.md#step-3-start-bookshelf).

## It starts, but…

**The page doesn't open from my phone.**
Check that the phone is on the same Wi-Fi, and use the computer's address, not
`localhost`. With Docker, `BOOKSHELF_BIND_ADDRESS=0.0.0.0` must be set (see
[Opening it from other devices](docker.md#opening-it-from-other-devices)). A
firewall on the computer may block the port, and a VPN on the computer may
block devices at home unless it allows "local network" access.

**The sign-in page says the owner signs in at a secure address.**
You opened Bookshelf at a plain address such as `http://192.168.1.20:8080`,
where browsers allow no passkeys. Open its `https://` address, or
`http://localhost:8080` on the computer it runs on (`localhost`, not
`127.0.0.1`). If it has no `https://` address yet, see
[Putting your shelf online](remote-access.md).

**Bookshelf asks for a setup code, but I already have a passkey.**
A passkey works only at the address it was made at. Open that address, or make
a passkey for this one with a [setup code](using-bookshelf.md#signing-in).

**"That setup code isn't right, or it has run out. Make a new one."**
A code works once, for 15 minutes, and only the newest one counts. If you start
Bookshelf with `--data-dir`, give `setup-code` the same folder: it says which
library the code is for.

**"This library doesn't know that passkey. It may have been removed."**
Your device offered a passkey that was removed in Settings, or that belongs to
an earlier library. Delete it on your device, and choose another or use a
[setup code](using-bookshelf.md#signing-in).

**I lost my passkey.**
On the sign-in page, choose **Use a setup code**; see
[Signing in](using-bookshelf.md#signing-in).

**"This change didn't come from Bookshelf's own page."**
Bookshelf refuses changes that come from other sites. If you see this while
using Bookshelf itself, your browser is very old and sits behind a proxy that
changes the address: update the browser.

**"Scan barcode" says the camera only works over https.**
Browsers let a page use the camera only on a secure (`https://`) address or on
the computer Bookshelf runs on. Type the ISBN instead, or give Bookshelf an
https address: see [Putting your shelf online](remote-access.md).

**Looking up an ISBN finds nothing, or says "The book sources couldn't be reached" or "are busy".**
Bookshelf asks Open Library first, then Google Books. Some books (many
non-English editions among them) are in neither; enter those by hand. Google
also allows only a few dozen lookups at a time without a key, and then says it
is busy: wait a minute and try again. If lookups often fail, set an optional
`BOOKSHELF_GOOGLE_API_KEY` (free from the
[Google Cloud console](https://console.cloud.google.com/apis/library/books.googleapis.com)).
The computer running Bookshelf needs internet access for lookups.

**The shelf looks empty to visitors, but I see my books.**
Your books are hidden from the website, or the library is private. Check
**Settings → Visitors**, and **Show on website** on each book's
page (or **Select** several, then **Show**).

## Still stuck?

Open an [issue](https://github.com/aloglu/bookshelf/issues) with what you did,
what you expected, and what Bookshelf's log says.
