# Terminals, remote desktops and browser data

See the [README][readme] for downloads, first connection, shortcuts and security warnings. This reference covers protocol behaviour and settings.

## SSH terminals

Open `ssh://user@host:22` from the address bar. Womprat tries the key assigned to the host, then other stored keys, then prompts for a password if key authentication fails. SSH host keys use trust on first use: the first key is pinned in the host profile and a later mismatch is rejected, including expected host-key or host-certificate rotation. Remove and re-add the host only after verifying the new key through a trusted channel. Imported unencrypted private keys are accepted; Womprat stores its protected copy under the platform credential encryption, but it does not encrypt the original source file.

Removing a host clears its local URL, SSH-key association and pinned host key. It does not delete the named private key, which other hosts may share, or remove a device from the Tailscale control plane.

Terminals use xterm.js. Settings offers bundled FiraCode Nerd Font Mono, Cascadia Mono, Consolas and NSimSun/SimSun; the latter three require installed fonts. Cascadia and Consolas fall back to bundled FiraCode before the CJK fonts. Font loading finishes before measuring terminal cells; changing fonts refits existing sessions.

Ordinary control chords go to the remote shell. Use `Ctrl+Shift+T` for a new tab, `Ctrl+Shift+W` to close it and `Ctrl+Shift+L` for the address bar. Next/previous tab use `Ctrl+Shift+PageDown` / `Ctrl+Shift+PageUp`; `Ctrl+Shift+Tab` also selects the next tab when a terminal is active. `Ctrl+Shift+1` ... `Ctrl+Shift+9` select tabs by position. Zoom the terminal font with `Ctrl+Shift++` / `Ctrl+Shift+=` and `Ctrl+Shift+-`; reset with `Ctrl+Shift+0`. Reset uses the configured terminal font size, and ordinary Ctrl-only chords still go to the remote shell. `Ctrl+C` copies selected text; without a selection it sends ETX. The shell's context menu also supports terminal copy and paste on Windows.

## Browser tabs and downloads

External HTTP/HTTPS content uses native WebView2 views on Windows and WebKitGTK views on Linux. Browser zoom uses `Ctrl++` / `Ctrl+=`, `Ctrl+-` and `Ctrl+0` (100% reset), from either page or address-bar focus. Shifted and numeric-keypad variants work too. Each native tab keeps its own zoom; Settings and shell content also accept zoom/reset when focused. Shell pages stay on the authenticated loopback origin. URL, title, favicon, history availability, tab order and loading/error state are synchronised with the shell. Failed navigation offers **Reload**, **Settings** and **Dismiss**.

Press `Ctrl+F` in a browser page or its address bar to find text in that page. Use `Enter` or `Shift+Enter` for the next or previous match and `Esc` to close Find. On Windows, Find uses the current Microsoft Edge WebView2 Runtime. The shortcut is not intercepted in SSH terminals or remote desktops.

Right-click a web link and choose **Open Link in New Tab** or **Open Link in New Window**. A new window displays a single page and shows its origin in the title. It shares the same browser profile and tailnet route as tabs but is not saved with the tab session. To request a certificate exception, open the link in a tab instead.

Links with `target=_blank`, common `window.open()` calls and native popup requests open a Womprat tab by navigating to a URL. Popup POST bodies and opener-window JavaScript relationships are not retained.

The managed downloader accepts HTTP/HTTPS, uses tsnet, saves under the current user's `Downloads` directory, sanitises filenames and chooses an unused name. It validates redirects, accepts URI fragments in redirect `Location` values and creates files exclusively. It stops before following a tenth redirect, allowing up to 9 redirect hops and 10 total requests, and runs one download at a time. Shutdown cancels an active download and waits up to two seconds for its partial-file cleanup; removal errors are logged.

A native-tab download can inherit cookies selected for a same-origin target, including HttpOnly cookies. The browser cookie values remain in Go memory behind a random, one-use ticket that expires after 30 seconds; they are not exposed to page/shell JavaScript, URLs, logs or status responses. During redirects, cookies stay only within the same scheme, host and port. Womprat permanently clears the redirect cookie jar at each cross-origin transition, so cookies from an earlier origin are not restored if a later redirect returns there. Cross-origin links and direct API downloads start without inherited browser cookies.

Settings can clear cache, one cookie domain, all cookies or all browsing data. A domain selector matches the exact host and its subdomains. Windows also supports browser password saving and deletion; Linux browser password saving is not implemented.

### HTTPS certificate exceptions

An eligible untrusted, expired or hostname-mismatched certificate can produce a **Proceed anyway** button after the native browser reports the certificate. Consent is bound to the tab, URL and certificate before approval. Approval then applies to that host/certificate for the shared browser session, including other tabs. Restart to clear approvals; a different certificate needs fresh consent.

Generic load, DNS and connection errors cannot enable the exception. Revoked and client-certificate errors cannot be bypassed. Windows requires an up-to-date WebView2 runtime. Linux reports certificate errors through WebKitGTK. Browser-tab exceptions do not apply to managed downloads; those validate certificates against the OS trust store. For an unknown-authority error, install the issuing CA in the OS trust store; installing a CA does not fix an expired certificate or hostname mismatch. Under Go 1.27, `SSL_CERT_FILE` or `SSL_CERT_DIR` can override platform roots unless `GODEBUG=x509sslcertoverrideplatform=0` is set.

## VNC

Open `vnc://host:5900`. Womprat supports RFB `None` and classic VNC password authentication. Password-required servers open an in-tab dialog; the password is used for that connection and is not saved. Other RFB security extensions are not implemented.

Supported framebuffer encodings are Raw, Hextile, CopyRect, ZRLE, RRE and CoRRE, with cursor, desktop-size, extended-desktop-size, desktop-name and LastRect pseudo-encodings. Raw is offered first for compatibility with the tested servers.

Input includes pointer, wheel, clipboard, keypad keys, F1-F24 and Meta/OS keys. Active keys are released on blur, reconnect and disposal. Reconnects discard callbacks from older connections so they cannot reset a newer session.

## RDP

Open `rdp://user@host:3389`. Enter credentials in the tab; passwords do not belong in the URL. The client advertises WASM-backed NSCodec, RemoteFX, RemoteFX-Image and bitmap decoding; the server determines the negotiated set. H.264 graphics are not implemented.

The initial desktop size uses the visible viewport. Servers with MS-RDPEDISP Display Control can resize the remote desktop as the window changes, without reconnecting. Otherwise Womprat fits the existing framebuffer to the viewport and scales pointer coordinates accordingly. The query options `rfx=off`, `rfx=false`, `rfx=0` or `compat=1` disable the performance codec path for bitmap-only compatibility.

**RDP server certificates are not verified.** TLS encryption, when negotiated, does not authenticate the target. Use RDP across a trusted tailnet and verify the server independently.

## Saved sessions and Recent

**Restore tabs** reopens saved tabs after startup or master-password unlock. It excludes blank tabs and Settings. Browser views are created lazily when selected; a restored terminal prompts or authenticates through the usual SSH path.

Home shows up to 10 Recent cards, derived from saved session tabs. Removing a card retains the open tab and its restore state. The saved dismissal list is capped at 100 keys. Address-bar history is separate: it stores up to 100 submitted addresses or searches for local completion.

## Local storage and diagnostics

Configuration and credentials use Windows user-scoped DPAPI or Linux AES-GCM with a private `.keyfile` in the configuration directory. The master password adds an application access check; it does not change the underlying encryption. Browser profile data is separate. Linux WebKit profile data is not encrypted by Womprat.

Configuration/credential updates write a private temporary file, flush and close it, then replace the previous file. Settings, tab snapshots and host-key pinning serialise their read/modify/write operations. This does not make the state portable between machines; USB-contained state is not implemented.

Debug logging is off by default. Windows writes `womprat-log.txt` beside the executable when enabled, enables developer tools for newly created views and shows an attached console only when Womprat owns it. Linux AppImages mount the executable directory read-only; a writable persistent file log and the Windows developer-tool behaviour are not implemented for that package. Do not rely on the debug toggle to produce an AppImage log.

The HTTP server and proxies bind to loopback. Protected API calls need the session token and the HTTP server rejects foreign Host headers. Local HTTP request headers have a 10-second `ReadHeaderTimeout`. Womprat fails closed if the deterministic `127.0.0.1:1080` SOCKS5 listener cannot be bound, blocks SOCKS5 CONNECT requests while the master password is locked, and checks the loopback host and port of `Origin` on SSH, VNC and RDP WebSocket upgrades when an `Origin` header is present. SOCKS and Linux content proxies do not authenticate local clients; local software can use them explicitly while the application is connected. Windows grants shell clipboard-read permission and denies permission requests whose kind cannot be read. Linux denies native content permission requests.

DNS diagnostics can show nameservers, split-DNS selection, route, transport and response details without changing tailnet policy. Reports expose private hostnames and IP addresses; review them before sharing. [DNS troubleshooting][dns] covers supported resolver transports and result interpretation.

[readme]: ../README.md
[dns]: dns-exit-node.md
