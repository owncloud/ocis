# oCIS installer

`ocis-installer` sets up ownCloud Infinite Scale (oCIS) on your own server or
computer. A wizard asks a few questions, in the terminal or in the browser,
then starts everything and tells you where to log in.

oCIS runs either **with Docker** (all features) or **without Docker** (basic:
oCIS with HTTPS and email). The installer does not change oCIS: with Docker it
writes a Docker Compose setup with Traefik around the official `owncloud/ocis`
image, the same building blocks as [`deployments/examples`](../examples);
without Docker it runs the official oCIS and Traefik release binaries as
background services.

- [Requirements](#requirements)
- [Get the installer](#get-the-installer)
- [Install oCIS](#install-ocis)
- [Windows](#windows)
- [Behind your own web server (nginx …)](#behind-your-own-web-server)
- [Without Docker](#without-docker)
- [oCIS versions](#ocis-versions)
- [Commands](#commands)
- [Stop, start and remove](#stop-start-and-remove)
- [Change settings later](#change-settings-later)
- [HTTPS certificates](#https-certificates)
- [Files and folders](#files-and-folders)
- [Troubleshooting](#troubleshooting)
- [Limitations](#limitations)
- [Development](#development)

## Requirements

| | |
|---|---|
| Operating system | Linux (amd64 or arm64, e.g. Raspberry Pi 4/5) or macOS. On Windows, use WSL 2 (see [Windows](#windows)). |
| Docker | Docker Engine with the Compose plugin 2.24 or newer, or Docker Desktop on macOS. On Linux the installer offers to install Docker if it is missing. Not needed when you run [without Docker](#without-docker). |
| Memory | about 1 GB for oCIS, plus: office editing 2 GB, full-text search 1 GB, antivirus 1.5 GB, Vault/Keycloak 1 GB |
| Disk | at least 5 GB free, plus space for your files. The first start downloads several GB of images. |

For access **from the internet** you also need:

- a domain name, e.g. `cloud.example.com`, with a DNS "A" record pointing to
  the server's public IP address
- ports 80 and 443 reachable from the internet (forward them on your router if
  the server is at home). Open 9980 (Collabora), 9981 (OnlyOffice) or 8443
  (Keycloak) too if you enable those features.

For a **local network** only, none of this is needed. If the server already
runs **nginx** or another web server on ports 80 and 443, see
[Behind your own web server](#behind-your-own-web-server).

## Get the installer

The installer is a single program. Running it does not need Go; building it
does.

### Build from source

You need [Git](https://git-scm.com/) and [Go 1.25 or newer](https://go.dev/dl/)
(`brew install go` on macOS). The installer has no dependencies, so only its
own folder has to be downloaded:

```bash
git clone --depth 1 --filter=blob:none --sparse https://github.com/owncloud/ocis.git
cd ocis
git sparse-checkout set deployments/installer
cd deployments/installer
go build -o ocis-installer .
```

### Build for another computer

`go build` turns the source code into **one finished program file**. That
file contains everything the installer needs (the setup page and all
configuration templates), so it runs on its own: you only copy this one file,
not the source code, and the other computer does not need Go.

The program has to match the other computer's system. Go builds for any
system from your computer; give each build a name that says what it is for:

| Other computer | Check with `uname -sm` | Command |
|---|---|---|
| Linux server or PC (Intel/AMD) | `Linux x86_64` | `GOOS=linux GOARCH=amd64 go build -o ocis-installer-linux-amd64 .` |
| Linux on ARM (Raspberry Pi, Hetzner CAX, other ARM servers) | `Linux aarch64` | `GOOS=linux GOARCH=arm64 go build -o ocis-installer-linux-arm64 .` |
| Mac with Apple Silicon | `Darwin arm64` | `GOOS=darwin GOARCH=arm64 go build -o ocis-installer-macos-arm64 .` |
| Mac with Intel | `Darwin x86_64` | `GOOS=darwin GOARCH=amd64 go build -o ocis-installer-macos-amd64 .` |

A program for another system does not run on your own computer (and the
other way round: "exec format error").

Copy it to the other computer under the plain name `ocis-installer`, e.g. into
`/usr/local/bin` so it can be run from any folder:

```bash
# on your computer: build for a Linux server (Intel/AMD) and copy it there
GOOS=linux GOARCH=amd64 go build -o ocis-installer-linux-amd64 .
scp ocis-installer-linux-amd64 user@server:/tmp/ocis-installer

# on the server
ssh user@server
sudo install -m 755 /tmp/ocis-installer /usr/local/bin/ocis-installer
sudo ocis-installer            # or: sudo ocis-installer --ui
```

To update the installer itself later, build and copy it the same way; your
installation and settings are not affected.

## Install oCIS

### In the terminal

```bash
./ocis-installer
```

The wizard asks:

1. **How to run**: with Docker (all features) or [without Docker](#without-docker)
   (basic). If Docker is not installed, "without Docker" is preselected.
2. **Access**: from the internet with your own domain, only in your home or
   office network, or [through your own web server](#behind-your-own-web-server)
   such as nginx
3. **Features**: see the table below
4. **Admin password**: choose the password of the user `admin`, or press Enter
   and the installer generates a secure one
5. **Technical details**: which [oCIS version](#ocis-versions) (stable or
   latest), how Traefik is set up, which ports to use, and
   [where your files are stored](#where-your-files-are-stored) on this
   computer

Then it shows a summary, checks the computer, starts the containers and waits
until everything answers. At the end it prints the address, the user `admin`
and the generated password. **Write the password down.** Later runs show the
same initial password again; if you changed it in oCIS, your own password
applies.

oCIS sets the admin password only when it creates the admin account on its
first start. If the data folder already has an account from an earlier
installation (for example after deleting `.env` but keeping `data/`), the
installer does not show the password from `.env`, because it is not the
right one: log in with the password of that installation, or
[reset it](#troubleshooting).

On Linux, run it with `sudo` if your user cannot use Docker. As root it
installs to `/opt/ocis`, otherwise to `~/ocis`. Use `--dir` for another folder.

### In the browser

```bash
./ocis-installer --ui
```

The setup page opens in your browser automatically. If it does not, the
terminal shows a link like `http://localhost:8888/?token=…` to open instead.
The page only opens with that link, because of the token in it. Use
`--no-browser` to only print the link.

The setup page only answers on the computer the installer runs on. On a
server you are connected to over SSH, open it through an SSH tunnel from your
own computer:

```bash
ssh -L 8888:localhost:8888 user@server
# then open http://localhost:8888/?token=… on your computer
```

To open it from another computer on your network instead, start the installer
with `--ui-addr :8888`; the terminal then also shows a link like
`http://192.168.1.20:8888/?token=…`. The page uses plain HTTP, so anyone on
the network who can read that link could change the setup, and it does not
show passwords there; they are printed in the terminal. Click **Finish** at the end
to close the setup page.

### Features

| Feature | What it does | Extra memory |
|---|---|---|
| Office editing | Edit documents in the browser with **Collabora Online** or **OnlyOffice** | ~2 GB |
| Full-text search | Search inside documents, not only file names (Apache Tika) | ~1 GB |
| Antivirus | Scan uploads with ClamAV; infected files are deleted | ~1.5 GB |
| Vault | Extra-protected storage that needs multi-factor login. Adds Keycloak for login. | ~1 GB |
| App Store extensions | Admins can install web extensions from the App Store. Needs an oCIS version that supports it, see [oCIS versions](#ocis-versions). | – |
| Email notifications | Send emails, e.g. about shares, through an existing mail server (SMTP) | – |
| Account edit link | Where the "Edit" button on the account page leads. Set automatically to Keycloak's account page with Vault. | – |

### Traefik setup

Traefik receives all requests and handles HTTPS. You can choose how it learns
where to send them:

| Option | How it works | When to use it |
|---|---|---|
| **Config file** (default) | The installer writes the routes into `traefik/dynamic.yml`. Traefik gets no access to Docker. | Recommended. Safer, because the program facing the internet cannot control Docker. |
| **Container labels** | Routes are labels on the containers. Traefik reads them through the Docker socket. | If you want the same setup as `deployments/examples`. Access to the Docker socket is effectively root access to the server. |

Only the container-labels option mounts the Docker socket
(`/var/run/docker.sock`) into Traefik. Whoever controls the socket can start
containers with any folder of the server inside, so it is as powerful as root
access; if the program facing the internet were ever broken into, the whole
server would be at risk. With the config file, the installer writes the routes
itself and rewrites them on every `apply`, so nothing is lost by leaving the
socket out.

Read more:

- Docker: [Docker daemon attack surface](https://docs.docker.com/engine/security/#docker-daemon-attack-surface)
- Traefik: [Docker provider, Docker API access](https://doc.traefik.io/traefik/reference/install-configuration/providers/docker/#docker-api-access)
- Traefik: [File provider](https://doc.traefik.io/traefik/reference/install-configuration/providers/others/file/)

### Ports

The cloud uses ports 80 (HTTP) and 443 (HTTPS), plus 9980 for Collabora, 9981
for OnlyOffice and 8443 for Keycloak when you enable them. If the check reports
"already in use", another program has the port, often a web server or another
Docker setup. Either stop that program, or use other ports:

- **Terminal:** the wizard finds free ports itself and asks once, e.g. *"Use
  free ports instead (HTTP 80 -> 8080, HTTPS 443 -> 8443)?"*, then checks
  again. For other failed checks it offers *Check again*, *Change the
  settings* or *Quit*, so you never have to go through all questions again.
- **Browser:** change them under **Technical details → Ports** and click
  *Check this computer* again.

The address then includes the port, e.g. `https://ocis.localhost:8443`.

With Let's Encrypt, port 80 cannot be changed, because Let's Encrypt only
checks the domain on port 80.

If the ports are taken by **nginx** or another web server that should keep
running, do not move oCIS to other ports: run it
[behind that web server](#behind-your-own-web-server) instead.

### Try it on your own computer

To try oCIS on your laptop or desktop:

1. Choose **Only in my home or office network**.
2. Enter `ocis.localhost` as the address. Browsers open it on the same
   computer, and the installer makes it work inside the containers too.
3. If ports 80 or 443 are taken, choose e.g. 18080 and 18443.
4. Open the address shown at the end (e.g. `https://ocis.localhost:18443`).
   The browser shows a security warning the first time: choose **Advanced**,
   then **Continue** (see [HTTPS certificates](#https-certificates)).

Without Docker on macOS, enter `localhost` instead of `ocis.localhost` (see
[Without Docker](#without-docker)).

To remove it again: `ocis-installer uninstall --delete-data` (see
[Stop, start and remove](#stop-start-and-remove)).

### Without questions

Every answer can be given as a flag, e.g. for scripts:

```bash
# internet, Let's Encrypt, Collabora and full-text search
./ocis-installer --yes --domain cloud.example.com --letsencrypt \
  --email you@example.com --office collabora --search

# local network, files on a second disk
./ocis-installer --yes --domain 192.168.1.20 --data-dir /mnt/bigdisk/ocis

# on your own computer, next to something that already uses 80 and 443
./ocis-installer --yes --domain ocis.localhost --http-port 18080 --https-port 18443

# behind the nginx that already runs on this server
sudo ./ocis-installer --yes --web-server --domain cloud.example.com

# without Docker (Linux needs sudo)
sudo ./ocis-installer --yes --without-docker --domain cloud.example.com --letsencrypt
```

Run `./ocis-installer --help` for all flags.

## Windows

The installer does not run directly on Windows, but it runs in **WSL 2**
(Windows Subsystem for Linux), which comes with Windows 10 and 11. oCIS then
runs in Docker Desktop's Linux containers, exactly as on a Linux server.

1. **Install WSL 2 with Ubuntu.** Open PowerShell as administrator and run:

   ```powershell
   wsl --install -d Ubuntu
   ```

   Restart Windows when asked, then open **Ubuntu** from the Start menu and
   choose a user name and password.
2. **Install Docker Desktop** from <https://www.docker.com/products/docker-desktop/>.
   In Docker Desktop → Settings → Resources → **WSL integration**, turn it on
   for Ubuntu. Check it in the Ubuntu window: `docker version` must show a
   *Server* part.
3. **Get the Linux installer into Ubuntu.** Build it for Linux
   (`GOOS=linux GOARCH=amd64 go build -o ocis-installer-linux-amd64 .`, or
   `arm64` on Windows on ARM) and copy it into Ubuntu. Windows drives are
   available there under `/mnt/c/...`:

   ```bash
   cp /mnt/c/Users/<you>/Downloads/ocis-installer-linux-amd64 ~/ocis-installer
   chmod +x ~/ocis-installer
   ```

4. **Run it in the Ubuntu window**, with Docker (the default):

   ```bash
   ~/ocis-installer --ui
   ```

   Open the link shown in the terminal in your Windows browser. Docker
   Desktop makes the ports available on Windows too, so the cloud opens at
   the address shown at the end.

Good to know:

- **Store the files inside WSL** (the default, e.g. `/home/<you>/ocis/data`),
  not on a Windows drive under `/mnt/c/...`: Windows drives are much slower
  from Linux and do not support everything oCIS needs.
- **Ports 80 and 443** are often used by Windows services such as IIS. If the
  check reports them as in use, stop that service or choose other ports.
- **Running without Docker** is not possible on Windows: oCIS does not publish
  Windows programs, and WSL does not run system services by default.
- The cloud runs while Docker Desktop runs. Enable "Start Docker Desktop when
  you sign in" in Docker Desktop's settings to keep it available.

## Behind your own web server

> **Setting up a new server?** Choose **From the internet** instead: Traefik
> then gets and renews the HTTPS certificate on its own, with nothing to set
> up. This option is for servers where nginx (or another web server) already
> runs other websites and must keep ports 80 and 443.

If the server already runs nginx (or Apache, Caddy …) for other websites,
nginx keeps ports 80 and 443 and its certificates, and oCIS runs behind it.
Choose **Through my own web server** in the wizard, or use `--web-server`:

```bash
sudo ./ocis-installer --web-server              # wizard, with this option preselected
sudo ./ocis-installer --yes --web-server --domain cloud.example.com --office collabora
```

This works with and without Docker. Running as root installs to `/opt/ocis`;
the paths below assume that.

### What the installer does

1. Runs oCIS **without Traefik** and without its own certificates. Everything
   listens only on this computer:

   | Service | Local address | Public port on nginx |
   |---|---|---|
   | oCIS | `127.0.0.1:9200` | 443 (`HTTPS_PORT`) |
   | Collabora | `127.0.0.1:19980` | 9980 (`COLLABORA_PORT`) |
   | OnlyOffice | `127.0.0.1:19981` | 9981 (`ONLYOFFICE_PORT`) |
   | Keycloak | `127.0.0.1:18080` | 8443 (`KEYCLOAK_PORT`) |

2. Sets the public address (`OCIS_URL`) to `https://cloud.example.com`, so
   logins and links are right.
3. Writes **`/opt/ocis/nginx-ocis.conf`**, ready to use: one `server` block per
   public port, with everything oCIS needs (see below).
4. Checks whether nginx already forwards to oCIS (see
   [How the installer checks nginx](#how-the-installer-checks-nginx)). If not,
   the installation still succeeds and tells you to set up nginx next. The
   path of `nginx-ocis.conf` is always shown at the end.

### Set up nginx

nginx keeps its own certificates; the installer does not create one in this
mode. If the domain has no certificate yet, step 1 gets a free one from Let's
Encrypt with certbot, which then also renews it automatically.

The same steps are at the top of `nginx-ocis.conf`, with your paths filled in:

```bash
# 1. certificate first - the configuration points to it
sudo certbot certonly --nginx -d cloud.example.com
# 2. add the configuration
sudo cp /opt/ocis/nginx-ocis.conf /etc/nginx/conf.d/ocis.conf
# 3. test and reload
sudo nginx -t && sudo systemctl reload nginx
# 4. check the result and connect the office apps
sudo ./ocis-installer apply
```

Step 4 confirms that nginx forwards to oCIS and restarts the office connector,
which looks up Collabora or OnlyOffice through nginx only when it starts.
Without it, office documents fail to open with "Error contacting the
requested application".

If you have no certbot: `sudo apt install certbot python3-certbot-nginx`
(Debian/Ubuntu). With certificates from somewhere else, change the
`ssl_certificate` and `ssl_certificate_key` lines.

### How the installer checks nginx

At the end of every run, the installer sends a request **from this server to
your public address**, through nginx:

- `https://cloud.example.com/status.php` must answer with oCIS's status. Then
  nginx accepts the request with a working certificate and forwards it to
  oCIS.
- With office editing, also `https://cloud.example.com:9980/hosting/discovery`
  (Collabora, or 9981 for OnlyOffice) must answer. If nginx lacks that block,
  the installer says so, because documents would not open.

It cannot see a firewall that blocks visitors from outside (the request comes
from the server itself). If the check passes but the site does not load from
elsewhere, open the ports in the firewall (`ufw`, Hetzner Cloud Firewall …).

**When the configuration changes** (for example after enabling Collabora or
changing a port), the installer says *"The nginx configuration changed"* and
shows the commands to copy it again:

```bash
sudo cp /opt/ocis/nginx-ocis.conf /etc/nginx/conf.d/ocis.conf
sudo nginx -t && sudo systemctl reload nginx
sudo ./ocis-installer apply
```

### What the generated configuration contains

Shortened, for `cloud.example.com`:

```nginx
map $http_upgrade $ocis_connection_upgrade {   # websockets
    default upgrade;
    ''      close;
}

server {
    listen 443 ssl;
    listen [::]:443 ssl;
    server_name cloud.example.com;
    ssl_certificate     /etc/letsencrypt/live/cloud.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/cloud.example.com/privkey.pem;

    client_max_body_size 0;          # uploads of any size
    proxy_buffering off;             # stream uploads and downloads
    proxy_request_buffering off;
    proxy_read_timeout 3600s;        # long-running requests
    proxy_send_timeout 3600s;

    location / {
        proxy_pass http://127.0.0.1:9200;
        proxy_http_version 1.1;
        proxy_set_header Host $http_host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
        proxy_set_header X-Forwarded-Host $http_host;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $ocis_connection_upgrade;
    }
}

# the same block again for each office suite / Keycloak port, e.g.
# listen 9980 ssl;  ->  proxy_pass http://127.0.0.1:19980;

server {                             # http:// to https://
    listen 80;
    server_name cloud.example.com;
    location /.well-known/acme-challenge/ { root /var/www/html; }
    location / { return 301 https://$host$request_uri; }
}
```

### Good to know

- **Port 80 block:** it redirects to HTTPS. Delete it from the file if your
  nginx already has a port 80 block for this domain (certbot often adds one),
  otherwise `nginx -t` warns about a conflicting server name.
- **Firewall:** open 443, and 9980 / 9981 / 8443 if you enable office editing
  or the vault. These public ports can be changed in `.env`; `apply` then
  rewrites `nginx-ocis.conf`, so copy it to nginx again and reload.
- **Changing settings later:** run the wizard or `apply` as usual. When
  `nginx-ocis.conf` changes (ports, domain, office suite), the installer tells
  you to copy it to nginx again.
- **Other HTTPS port:** with `--https-port 8443`, nginx listens on 8443 and
  the address becomes `https://cloud.example.com:8443` (no port 80 block).
- **Your nginx certificate is checked automatically.** You do not need to
  know what kind of certificate you have: on every run the installer connects
  to your web server and checks the certificate the way a browser does. With a
  certificate from Let's Encrypt (certbot) or another provider, nothing
  changes. With a certificate you made yourself, browsers warn about it, and
  the installer sets oCIS up to trust it. If nginx does not answer yet, it
  checks again on the next `apply`. If it can never reach nginx from the
  server, `--web-server-self-signed` forces trusting the certificate.
- **How oCIS reaches itself:** oCIS and the office apps call the public address
  too. With Docker, the containers reach nginx on the host (`host-gateway`);
  without Docker on Linux, the installer adds the domain to `/etc/hosts`.
  nginx must therefore listen on all addresses (`listen 443 ssl;`), not only on
  the public IP.
- **Uninstall:** `ocis-installer uninstall` does not touch nginx. Remove
  `/etc/nginx/conf.d/ocis.conf` yourself and reload nginx.
- **Apache, Caddy, others:** they work the same way. Forward each public port
  to its local address above, pass the `Host` and `X-Forwarded-*` headers,
  allow websockets, and do not limit the upload size.

## Without Docker

If Docker is not available or not wanted, the installer can run oCIS directly:
it downloads the official oCIS and Traefik release binaries from GitHub,
checks their SHA-256 checksums, and starts them as background services that
also start when the computer boots. Traefik handles HTTPS exactly as with
Docker (Let's Encrypt, or the cloud's own certificate in a local network).

| | With Docker | Without Docker |
|---|---|---|
| oCIS with HTTPS (Let's Encrypt or own certificate) | yes | yes |
| Email notifications, account edit link | yes | yes |
| Office editing, full-text search, antivirus, vault | yes | no |
| Runs as | containers | systemd services (Linux), launchd agents (macOS) |
| Needs | Docker | Linux: `sudo`. macOS: nothing extra |

Choose **Without Docker** in the wizard, or use `--without-docker`.

- **Linux**: run the installer with `sudo`. It creates a system user `ocis`
  that runs both services (Traefik may only open ports below 1024, nothing
  else), installs to `/opt/ocis`, and adds the cloud's name to `/etc/hosts`
  pointing to `127.0.0.1`, so oCIS can reach itself. Services:
  `ocis-installer-<folder>-ocis` and `ocis-installer-<folder>-traefik`.
- **macOS**: run it as your user. The services are launchd agents in
  `~/Library/LaunchAgents` (`com.owncloud.ocis-installer.<folder>.*`) and run
  while you are logged in. Logs are in `<install dir>/logs/`. For your own
  computer use `localhost` as the address; names like `ocis.localhost` do
  not work without Docker on macOS.

`update` downloads the newest oCIS release of the chosen
[channel](#ocis-versions) (stable or latest) and restarts. To switch from or to Docker,
run the wizard again and change "How to run"; your files stay in the data
folder, but run `ocis-installer stop` first so both are not running at once.

## oCIS versions

The wizard asks which oCIS version to use; `--channel` does the same on the
command line:

| Choice | Installs | `update` brings | For |
|---|---|---|---|
| **Stable** (default) | the newest tested release (`owncloud/ocis`, e.g. 8.2.4) | fixes and newer releases of the same major version (8.x), never 9.0 | everyone |
| **Latest** | the daily development build of the main branch (`owncloud/ocis-rolling:latest`) | the newest development build | testing new features only |

```bash
./ocis-installer --yes --channel latest ...     # new installation with the development build
./ocis-installer --channel latest                # switch an existing installation (wizard)
ocis-installer update                            # update within the chosen channel
```

Good to know:

- **Latest can break any day.** It is built every night from the code that
  is still being worked on. Never keep important data on it.
- **Latest needs Docker.** The development build is only published as a
  Docker image, so without Docker only Stable is offered.
- **Stable stays on its major version** because a new major version can
  require migration steps. When one is available, `update` says so. To
  switch, read the release notes, then change `OCIS_DOCKER_TAG` (with Docker)
  or `OCIS_BINARY_VERSION` (without Docker) in `.env` and run `apply`.
- **App Store extensions** need an oCIS version that supports them. When you
  switch them on, the installer checks whether the stable version it runs has
  them and tells you if not. The setting is still saved and takes effect once
  oCIS runs a version that has them; as `update` stays on the same major
  version, this can mean moving to a new major version by hand (see above).
  Latest already has them. With extensions on, the installer's CSP also
  allows the draw.io editor (`https://embed.diagrams.net/`) to be embedded.
- **No way back:** oCIS cannot go back to an older version. The development
  build is always ahead of the newest stable release (it reports e.g.
  `9.0.0+be71fb46`), so after using Latest, switching to Stable is refused
  until a stable release of that version is out. The installer explains
  this when you try.
- The version that runs is written to `.env` (`OCIS_INSTALLED_VERSION`).
  Stable versions are looked up in the oCIS releases on GitHub; without
  internet access, `apply` keeps the current version.

## Commands

| Command | What it does |
|---|---|
| `ocis-installer` | Install, or change an existing installation. The wizard shows the current values. |
| `ocis-installer --ui` | The same in the browser |
| `ocis-installer apply` | Apply changes you made by hand in `.env` or `ocis.env`, and restart what changed |
| `ocis-installer update` | Back up the oCIS configuration, download new versions of the chosen [channel](#ocis-versions) and restart |
| `ocis-installer check` | Check Docker, ports, DNS, disk and memory |
| `ocis-installer status` | Show what is running, the address and where the logs are |
| `ocis-installer stop` | Stop oCIS |
| `ocis-installer start` | Start oCIS again |
| `ocis-installer uninstall` | Remove oCIS; asks whether to delete your files too |

All commands take `--dir DIR` if the installation is not in the default folder.

## Stop, start and remove

```bash
ocis-installer stop                       # stop oCIS (it stays installed)
ocis-installer start                      # start it again
ocis-installer uninstall                  # remove it, asks whether to delete the files
ocis-installer uninstall --delete-data --yes   # remove everything, no questions
```

`uninstall` stops oCIS and removes the containers (with Docker) or the
background services and the `/etc/hosts` entry (without Docker). Your files,
users and settings stay in the installation folder unless you choose to
delete them, so a later `ocis-installer apply` brings everything back. A
data folder outside the installation folder (`DATA_DIR`, for example a USB
drive) is never deleted; remove it by hand if you no longer need it. On
Linux without Docker, run these commands with `sudo`.

To do it by hand instead:

| | Stop | Start | Remove |
|---|---|---|---|
| With Docker | `cd ~/ocis && docker compose stop` | `docker compose up -d` | `docker compose down -v`, then delete the folder |
| Linux, without Docker | `sudo systemctl stop 'ocis-installer-*'` | `sudo systemctl start ocis-installer-ocis-ocis ocis-installer-ocis-traefik` | `sudo systemctl disable --now 'ocis-installer-*'`, delete `/etc/systemd/system/ocis-installer-*`, the line marked `ocis-installer` in `/etc/hosts`, and `/opt/ocis` |
| macOS, without Docker | `launchctl bootout gui/$(id -u)/com.owncloud.ocis-installer.ocis.ocis` (and `….traefik`) | `launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.owncloud.ocis-installer.ocis.*.plist` | stop, then delete those plist files and `~/ocis` |

The names above are for the default folder `ocis`; `status` shows the exact
ones.

## Change settings later

There are three ways, from easy to advanced:

1. **Run the wizard again** (`ocis-installer` or `ocis-installer --ui`). It
   finds the existing installation, shows the current values and only changes
   what you change. Your files and users are kept.
2. **Edit `.env`** and run `ocis-installer apply`. Every setting is in there,
   with a comment explaining it, including the office ports and image versions.
3. **Add other oCIS settings** to `ocis.env`, one per line, and run
   `ocis-installer apply`. Any oCIS environment variable works, e.g.
   `PROXY_ENABLE_BASIC_AUTH=true`. The installer never overwrites this file.
   Settings the installer manages take precedence over `ocis.env`; change
   those in `.env` instead, e.g. `LOG_LEVEL=debug` for more log output.

Users, groups, spaces and quotas are managed in the oCIS web UI as usual.

Do not edit `docker-compose.yml` or the files in `traefik/`, `config/` and
`runtime/`: they are generated and overwritten by `apply`.

## HTTPS certificates

This works the same with and without Docker: Let's Encrypt for access from
the internet, a certificate the cloud makes itself for a local network (see
below). **Behind your own
web server**, the installer does not handle certificates at all; nginx uses
its own (e.g. from certbot), see
[Behind your own web server](#behind-your-own-web-server).

**Internet:** Traefik gets a free certificate from Let's Encrypt on the first
start. Let's Encrypt checks that you control the domain by calling it on
port 80, which is why the domain must point to the server and port 80 must be
reachable. The certificate is valid for 90 days and Traefik renews it
automatically. The installer checks DNS before starting and waits until the
certificate is in place. The certificate is stored in the Docker volume
`traefik-certs`, or in `runtime/traefik/certs/` without Docker.

**Local network:** official certificates like Let's Encrypt's are only given
to addresses on the internet, so in a home or office network the cloud makes
its own certificate (a *self-signed* certificate). The connection is just as
encrypted, but your browser does not know this certificate yet.

What that means for you:

- **The first time** you open the cloud, the browser shows a security warning,
  for example *"Your connection is not private"* (Chrome, Edge) or *"Warning:
  Potential Security Risk Ahead"* (Firefox). That is expected. Choose
  **Advanced** and then **Continue to …** (or **Accept the risk and continue**).
  The browser remembers this.
- **Office editing:** Collabora and OnlyOffice run on their own port, which
  the browser treats as a separate site. Open their address once and continue
  there too (the installer shows it at the end, e.g.
  `https://192.168.1.20:9980`). Otherwise documents do not open, because the
  editor is shown inside oCIS where the browser cannot ask you.
- **Desktop and mobile apps** ask once whether to trust the certificate.
  Confirm it.

For a cloud reachable from the internet, use the **Internet** option instead:
then the certificate is official and nobody sees a warning.

## Files and folders

### Where your files are stored

Your files are stored **in a normal folder on this computer**, not inside
Docker. With Docker, that folder is only made available to the containers
(a *bind mount*), so the files stay when oCIS is updated or the containers
are removed. By default it is the `data` folder inside the installation
folder, e.g. `~/ocis/data` (or `/opt/ocis/data` when installed with `sudo`).
The wizard shows the full path and lets you choose another one.

To use **another drive** (a bigger disk, an external drive, a mounted NAS
share), enter a full path during the installation:

| System | Example |
|---|---|
| Linux, second disk | `/mnt/bigdisk/ocis` |
| Linux, USB drive | `/media/usb/ocis` |
| macOS, external drive | `/Volumes/MyDrive/ocis` |

The installer checks the folder before it starts:

- **macOS with Docker Desktop:** Docker Desktop can only use folders it
  shares (by default `/Users`, `/Volumes`, `/private` and `/tmp`). For any
  other folder the check tells you to add it in Docker Desktop → Settings →
  Resources → File sharing.
- **Linux:** for a folder under `/mnt` or `/media`, the check makes sure a
  drive is mounted there; otherwise the files would end up on the system disk.
  Add the drive to `/etc/fstab` so it is mounted when the server starts.

Good to know:

- oCIS stores files in its own structure (with metadata and versions), so
  you cannot browse or change them directly in Finder or a file manager. Use
  the web interface, the desktop and mobile apps, or WebDAV.
- Inside the folder, `ocis-config/` holds oCIS's settings and keys, and
  `ocis-data/` holds the files. Back up both (and `.env`).
- **To move the files later:** run `ocis-installer stop`, move the folder,
  set `DATA_DIR` in `.env` to the new full path, then run
  `ocis-installer apply`.

### Everything in the installation folder

```
~/ocis/                    (/opt/ocis when run as root)
├── .env                   settings and generated secrets (only readable by you)
├── ocis.env               your extra oCIS settings, never overwritten
├── nginx-ocis.conf        generated nginx configuration (behind your own web server)
├── docker-compose.yml     generated (with Docker)
├── traefik/               generated Traefik configuration (with Docker, not behind your own web server)
├── config/                generated configs: web security policy, office suites, Keycloak
├── bin/                   oCIS and Traefik programs (without Docker)
├── runtime/               without Docker: generated service environment, and traefik/ with
│                          Traefik's configuration and certificates
├── logs/                  service logs (without Docker, macOS)
├── data/                  your files, unless you chose another folder (see above)
│   ├── ocis-config/       oCIS settings and keys
│   └── ocis-data/         your files
└── backups/               created by "update"
```

## Troubleshooting

Run `ocis-installer check` first, and `ocis-installer status`, which shows
where the logs are. With Docker:

```bash
cd ~/ocis
docker compose logs -f ocis       # oCIS
docker compose logs -f traefik    # HTTPS and certificates
docker compose ps                 # what is running
```

Without Docker: `sudo journalctl -u 'ocis-installer-*' -f` on Linux,
`tail -f ~/ocis/logs/*.log` on macOS.

| Problem | What to do |
|---|---|
| "port … already in use" | Another program (often a web server or another Docker setup) uses the port. Stop it, or choose other ports in the wizard (see [Ports](#ports)). |
| Setup page does not open | Open the link shown in the terminal. Over SSH, use a tunnel (see [In the browser](#in-the-browser)). |
| "does not point to any server yet" | Add the DNS "A" record at your domain provider. Changes can take a while to spread. |
| Waits forever for the Let's Encrypt certificate | Check that ports 80 and 443 are forwarded to this computer and not blocked by a firewall. See `docker compose logs traefik`. |
| "permission denied" for Docker | Run with `sudo`, or add your user to the `docker` group and log in again. |
| "Docker is not installed" | On Linux, let the installer install it, or choose "without Docker". On macOS, install Docker Desktop, or choose "without Docker". |
| "run the installer with sudo" | Running without Docker on Linux sets up system services; run `sudo ./ocis-installer`. |
| "not reachable yet" behind your own web server | Set up nginx with `nginx-ocis.conf` (see [Behind your own web server](#behind-your-own-web-server)), then run `ocis-installer apply` again. |
| "Collabora is not reachable through your web server" | nginx has no block for the office port. Copy `nginx-ocis.conf` to nginx again, reload, then run `ocis-installer apply`. |
| Office editor shows "Error contacting the requested application" behind nginx | nginx was set up after oCIS started: run `ocis-installer apply`, which restarts the office connector. Check that the office port is open in the firewall. |
| Login fails with "access denied" without Docker | oCIS cannot reach its own address. On macOS use `localhost` or the computer's IP instead of a `*.localhost` name. |
| Browser warns about the certificate ("Your connection is not private") | Expected in a local network. Choose **Advanced**, then **Continue**. See [HTTPS certificates](#https-certificates). |
| "Docker Desktop cannot use …" | The folder for your files is not shared with Docker Desktop. Choose a folder under `/Users` or `/Volumes`, or add it in Docker Desktop → Settings → Resources → File sharing. |
| "… is on the system disk - the drive does not seem to be mounted" | Mount the drive (e.g. `sudo mount /dev/sdb1 /mnt/bigdisk`) and add it to `/etc/fstab`, then run the installer again. |
| Office documents do not open in a local network | Open the office address once (e.g. `https://<address>:9980`) and accept the browser warning there too, then reload oCIS. |
| Office editor does not open | Make sure the office port (9980 or 9981) is reachable. See `docker compose logs collaboration` or `collaboration-oo`. |
| Lost the admin password | Reset it in the installation folder: `docker compose stop ocis`, then `docker compose run --rm --entrypoint ocis ocis idm resetpassword` (it asks for the new password), then `docker compose start ocis`. Without Docker: `ocis-installer stop`, run `bin/ocis idm resetpassword` with `OCIS_CONFIG_DIR` and `OCIS_BASE_DATA_PATH` set as in `runtime/ocis-managed.env`, then `ocis-installer start`. With Keycloak, reset it in the Keycloak admin console (`https://<address>:8443/admin`, password `KEYCLOAK_ADMIN_PASSWORD` in `.env`). |

## Limitations

- The admin password in `.env` is only used on the first start. Change it in
  the web UI or in Keycloak afterwards; `.env` is not updated.
- Keycloak reads its configuration only on the first start. If you change the
  domain later, update the redirect URIs of the `web` client in the Keycloak
  admin console.
- `update` backs up the oCIS configuration only, not your files or the Keycloak
  database. Back those up separately.
- Office editing, Keycloak and the main site share one domain and use
  different ports, so firewalls must allow those ports.
- Without Docker, only oCIS itself and email are available. The services on
  macOS run only while you are logged in.

## Development

```bash
cd deployments/installer
go test ./...        # unit tests, plus "docker compose config" for every feature combination
go vet ./...
go build -o ocis-installer .
```

- Separate Go module, standard library only, not part of the oCIS build.
- `stack.go` turns the settings into services and routes; `render.go` writes
  `docker-compose.yml`, the Traefik files and the other configs.
- `tui.go` is the terminal wizard; `webui.go` and `web/` are the browser
  wizard; `browser.go` opens the setup page.
- `binary.go` is the runtime without Docker: downloads with checksum checks,
  systemd units and launchd agents, stop/start/uninstall.
- The Collabora, OnlyOffice and Keycloak configs in `assets/` are copied from
  `deployments/examples/ocis_full`. The Keycloak realm's demo users are removed
  and the admin password is set when it is written.
