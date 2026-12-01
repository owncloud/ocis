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
- [Without Docker](#without-docker)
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
| Operating system | Linux (amd64 or arm64, e.g. Raspberry Pi 4/5) or macOS. Windows is not supported; use WSL. |
| Docker | Docker Engine with the Compose plugin 2.24 or newer, or Docker Desktop on macOS. On Linux the installer offers to install Docker if it is missing. Not needed when you run [without Docker](#without-docker). |
| Memory | about 1 GB for oCIS, plus: office editing 2 GB, full-text search 1 GB, antivirus 1.5 GB, Vault/Keycloak 1 GB |
| Disk | at least 5 GB free, plus space for your files. The first start downloads several GB of images. |

For access **from the internet** you also need:

- a domain name, e.g. `cloud.example.com`, with a DNS "A" record pointing to
  the server's public IP address
- ports 80 and 443 reachable from the internet (forward them on your router if
  the server is at home). Open 9980 (Collabora), 9981 (OnlyOffice) or 8443
  (Keycloak) too if you enable those features.

For a **local network** only, none of this is needed.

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

Go can build for other systems. Build on your computer, then copy the file to
the server (e.g. with `scp`):

| Target | Command |
|---|---|
| Linux server or PC (Intel/AMD) | `GOOS=linux GOARCH=amd64 go build -o ocis-installer .` |
| Linux on ARM (Raspberry Pi, ARM servers) | `GOOS=linux GOARCH=arm64 go build -o ocis-installer .` |
| Mac with Apple Silicon | `GOOS=darwin GOARCH=arm64 go build -o ocis-installer .` |
| Mac with Intel | `GOOS=darwin GOARCH=amd64 go build -o ocis-installer .` |

```bash
scp ocis-installer user@server:
ssh user@server
chmod +x ocis-installer
```

## Install oCIS

### In the terminal

```bash
./ocis-installer
```

The wizard asks:

1. **How to run**: with Docker (all features) or [without Docker](#without-docker)
   (basic). If Docker is not installed, "without Docker" is preselected.
2. **Access**: from the internet with your own domain, or only in your home or
   office network
3. **Features**: see the table below
4. **Technical details**: how Traefik is set up, which ports to use, and
   where your files are kept

Then it shows a summary, checks the computer, starts the containers and waits
until everything answers. At the end it prints the address, the user `admin`
and the generated password. **Write the password down**; it is only shown on
the first installation.

On Linux, run it with `sudo` if your user cannot use Docker. As root it
installs to `/opt/ocis`, otherwise to `~/ocis`. Use `--dir` for another folder.

### In the browser

```bash
./ocis-installer --ui
```

The setup page opens in your browser automatically. If it does not, for
example when you are connected to a server over SSH, the terminal shows a link
like `http://192.168.1.20:8888/?token=…` to open instead. The page only opens
with that link, because of the token in it. Use `--no-browser` to only print
the link.

The setup page uses plain HTTP, so it does not show passwords when opened over
the network. To see them in the browser, open the page on the same computer,
or through an SSH tunnel from your own computer:

```bash
ssh -L 8888:localhost:8888 user@server
# then open http://localhost:8888/?token=… on your computer
```

Otherwise the password is printed in the terminal. Click **Finish** at the end
to close the setup page.

### Features

| Feature | What it does | Extra memory |
|---|---|---|
| Office editing | Edit documents in the browser with **Collabora Online** or **OnlyOffice** | ~2 GB |
| Full-text search | Search inside documents, not only file names (Apache Tika) | ~1 GB |
| Antivirus | Scan uploads with ClamAV; infected files are deleted | ~1.5 GB |
| Vault | Extra-protected storage that needs multi-factor login. Adds Keycloak for login. | ~1 GB |
| Email notifications | Send emails, e.g. about shares, through an existing mail server (SMTP) | – |
| Account edit link | Where the "Edit" button on the account page leads. Set automatically to Keycloak's account page with Vault. | – |

### Traefik setup

Traefik receives all requests and handles HTTPS. You can choose how it learns
where to send them:

| Option | How it works | When to use it |
|---|---|---|
| **Config file** (default) | The installer writes the routes into `traefik/dynamic.yml`. Traefik gets no access to Docker. | Recommended. Safer, because the program facing the internet cannot control Docker. |
| **Container labels** | Routes are labels on the containers. Traefik reads them through the Docker socket. | If you want the same setup as `deployments/examples`. Access to the Docker socket is effectively root access to the server. |

### Ports

The cloud uses ports 80 (HTTP) and 443 (HTTPS), plus 9980 for Collabora, 9981
for OnlyOffice and 8443 for Keycloak when you enable them. If the check reports
"already in use", another program has the port, often a web server or another
Docker setup. Either stop that program, or choose other ports in the wizard
(**Technical details → Ports** in the browser, or answer "n" to the ports
question in the terminal). The address then includes the port, e.g.
`https://ocis.localhost:18443`.

With Let's Encrypt, port 80 cannot be changed, because Let's Encrypt only
checks the domain on port 80.

### Try it on your own computer

To try oCIS on your laptop or desktop:

1. Choose **Only in my home or office network**.
2. Enter `ocis.localhost` as the address. Browsers open it on the same
   computer, and the installer makes it work inside the containers too.
3. If ports 80 or 443 are taken, choose e.g. 18080 and 18443.
4. Open the address shown at the end (e.g. `https://ocis.localhost:18443`) and
   accept the certificate warning once.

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

# local network
./ocis-installer --yes --domain 192.168.1.20

# on your own computer, next to something that already uses 80 and 443
./ocis-installer --yes --domain ocis.localhost --http-port 18080 --https-port 18443

# without Docker (Linux needs sudo)
sudo ./ocis-installer --yes --without-docker --domain cloud.example.com --letsencrypt
```

Run `./ocis-installer --help` for all flags.

## Without Docker

If Docker is not available or not wanted, the installer can run oCIS directly:
it downloads the official oCIS and Traefik release binaries from GitHub,
checks their SHA-256 checksums, and starts them as background services that
also start when the computer boots. Traefik handles HTTPS exactly as with
Docker (Let's Encrypt or self-signed).

| | With Docker | Without Docker |
|---|---|---|
| oCIS with HTTPS (Let's Encrypt or self-signed) | yes | yes |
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

`update` downloads the newest oCIS release (or the version in
`OCIS_BINARY_VERSION` in `.env`) and restarts. To switch from or to Docker,
run the wizard again and change "How to run"; your files stay in the data
folder, but run `ocis-installer stop` first so both are not running at once.

## Commands

| Command | What it does |
|---|---|
| `ocis-installer` | Install, or change an existing installation. The wizard shows the current values. |
| `ocis-installer --ui` | The same in the browser |
| `ocis-installer apply` | Apply changes you made by hand in `.env` or `ocis.env`, and restart what changed |
| `ocis-installer update` | Back up the oCIS configuration, download new versions and restart |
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
delete them, so a later `ocis-installer apply` brings everything back. On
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
   `OCIS_LOG_LEVEL=debug`. The installer never overwrites this file.

Users, groups, spaces and quotas are managed in the oCIS web UI as usual.

Do not edit `docker-compose.yml` or the files in `traefik/`, `config/` and
`runtime/`: they are generated and overwritten by `apply`.

## HTTPS certificates

This works the same with and without Docker: Let's Encrypt for access from
the internet, a self-signed certificate for a local network.

**Internet:** Traefik gets a free certificate from Let's Encrypt on the first
start. Let's Encrypt checks that you control the domain by calling it on
port 80, which is why the domain must point to the server and port 80 must be
reachable. The certificate is valid for 90 days and Traefik renews it
automatically. The installer checks DNS before starting and waits until the
certificate is in place. The certificate is stored in the Docker volume
`traefik-certs`, or in `traefik/certs/` without Docker.

**Local network:** Let's Encrypt cannot reach your network, so Traefik uses a
self-signed certificate. The connection is encrypted, but browsers warn about it
once; choose to continue. Desktop and mobile apps may also ask you to accept
the certificate.

## Files and folders

```
~/ocis/                    (/opt/ocis when run as root)
├── .env                   settings and generated secrets (only readable by you)
├── ocis.env               your extra oCIS settings, never overwritten
├── docker-compose.yml     generated (with Docker)
├── traefik/               generated Traefik configuration
├── config/                generated configs: web security policy, office suites, Keycloak
├── bin/                   oCIS and Traefik programs (without Docker)
├── runtime/               generated service environment (without Docker, Linux)
├── logs/                  service logs (without Docker, macOS)
├── data/
│   ├── ocis-config/       oCIS configuration and keys
│   └── ocis-data/         your files
└── backups/               created by "update"
```

The data folder can be changed during the first installation (`DATA_DIR` in
`.env`). To move it later, run `ocis-installer stop`, move the folder, change
`DATA_DIR` and run `ocis-installer apply`.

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
| Login fails with "access denied" without Docker | oCIS cannot reach its own address. On macOS use `localhost` or the computer's IP instead of a `*.localhost` name. |
| Browser warns about the certificate | Expected in a local network. Choose to continue. |
| Office editor does not open | Make sure the office port (9980 or 9981) is reachable. See `docker compose logs collaboration` or `collaboration-oo`. |
| Lost the admin password | Change it in the web UI as another admin. With Keycloak, reset it in the Keycloak admin console (`https://<address>:8443/admin`, password `KEYCLOAK_ADMIN_PASSWORD` in `.env`). |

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
