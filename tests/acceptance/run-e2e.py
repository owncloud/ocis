#!/usr/bin/env python3
"""
Run Playwright e2e tests against a local OCIS instance.

Usage: E2E_ARGS='--run-part 1' python3 tests/acceptance/run-e2e.py
Optional: TIKA_NEEDED=true, KEYCLOAK_NEEDED=true
Optional: K8S=true, TEST_SERVER_URL=<url> - run against an already-deployed
k8s OCIS instance (see .github/workflows/k8s.yml) instead of starting one
locally. All other *_NEEDED flags are ignored in this mode.
"""

import json
import os
import sys
import shlex
import subprocess
import signal
import tempfile
import threading
import time
import shutil
from pathlib import Path

def wait_for(condition_fn, timeout: int, label: str) -> None:
    deadline = time.time() + timeout
    while not condition_fn():
        if time.time() > deadline:
            print(f"Timeout waiting for {label}", file=sys.stderr)
            sys.exit(1)
        time.sleep(1)


def ocis_healthy(ocis_url: str, use_basic_auth: bool = True) -> bool:
    if use_basic_auth:
        cmd = ["curl", "-sk", "-uadmin:admin",
               f"{ocis_url}/graph/v1.0/users/admin",
               "-w", "%{http_code}", "-o", "/dev/null"]
    else:
        # Keycloak mode: no local admin user, check unauthenticated endpoint
        cmd = ["curl", "-sk",
               f"{ocis_url}/.well-known/openid-configuration",
               "-w", "%{http_code}", "-o", "/dev/null"]
    r = subprocess.run(cmd, capture_output=True, text=True)
    return r.stdout.strip() == "200"


def search_ready(ocis_url: str) -> bool:
    # WebDAV REPORT returning 207 proves auth-basic is registered in the gateway,
    # the search service is alive, and the NATS startup backlog has drained.
    body = (
        '<?xml version="1.0" encoding="UTF-8"?>'
        '<oc:search-files xmlns:oc="http://owncloud.org/ns">'
        '<oc:search><oc:pattern>warmup-probe</oc:pattern><oc:limit>1</oc:limit></oc:search>'
        '</oc:search-files>'
    )
    cmd = [
        "curl", "-sk", "-uadmin:admin",
        "-X", "REPORT",
        "-H", "Content-Type: application/xml",
        "-d", body,
        f"{ocis_url}/dav/spaces",
        "-w", "%{http_code}", "-o", "/dev/null",
    ]
    r = subprocess.run(cmd, capture_output=True, text=True)
    return r.stdout.strip() == "207"


def tika_warm(tika_url: str) -> bool:
    # Force a JVM extraction before tests start so cold-start latency doesn't
    # delay the async upload→index pipeline past the test's poll window.
    cmd = [
        "curl", "-sf",
        "-X", "PUT",
        "-H", "Content-Type: text/plain",
        "-d", "warmup",
        f"{tika_url}/tika",
        "-w", "%{http_code}", "-o", "/dev/null",
    ]
    r = subprocess.run(cmd, capture_output=True, text=True)
    return r.stdout.strip() == "200"


def app_providers_ready(ocis_url: str) -> bool:
    # Collabora and OnlyOffice register asynchronously with the app registry
    # over their WOPI bridge connection; don't start tests until both are up.
    cmd = ["curl", "-sk", "-uadmin:admin", f"{ocis_url}/app/list"]
    r = subprocess.run(cmd, capture_output=True, text=True)
    if r.returncode != 0 or not r.stdout.strip():
        return False
    try:
        data = json.loads(r.stdout)
    except json.JSONDecodeError:
        return False
    names = set()
    for mime in data.get("mime-types", []):
        for provider in mime.get("app_providers", []):
            names.add(provider.get("name"))
    return "Collabora" in names and "OnlyOffice" in names


def load_env_file(path: Path) -> dict:
    """Parse a bash-style env file (export KEY=value) into a dict."""
    env = {}
    for line in path.read_text().splitlines():
        line = line.strip()
        if not line or line.startswith("#") or line.startswith("!"):
            continue
        line = line.removeprefix("export ").strip()
        if "=" in line:
            k, v = line.split("=", 1)
            env[k.strip()] = v.strip()
    return env


def run(cmd: list, env: dict = None, check: bool = True, cwd=None):
    e = {**os.environ, **(env or {})}
    return subprocess.run(cmd, env=e, check=check, cwd=cwd)


def filter_tls_noise(proc):
    # ociswrapper merges oCIS stdout+stderr and re-emits everything on its own
    # stdout, so we must filter both streams when they are piped.  Direct oCIS
    # processes only need stderr filtered (net/http TLS errors go there), but
    # piping stdout as well is harmless and future-proof.
    def _reader(src, dst):
        for line in src:
            if b"TLS handshake error" not in line:
                dst.write(line)
                dst.flush()
    threading.Thread(target=_reader, args=(proc.stderr, sys.stderr.buffer), daemon=True).start()
    if proc.stdout is not None:
        threading.Thread(target=_reader, args=(proc.stdout, sys.stdout.buffer), daemon=True).start()


def main() -> int:
    # The nats service listens on 0.0.0.0, so it requires authentication.
    # All ocis processes of the test get the credentials from the environment.
    os.environ.update({
        "OCIS_NATS_AUTH_USERNAME": "ocis",
        "OCIS_NATS_AUTH_PASSWORD": "some-nats-password",
    })
    e2e_args = os.environ.get("E2E_ARGS", "").strip()
    if not e2e_args:
        print("E2E_ARGS is required, e.g. E2E_ARGS='--run-part 1' python3 run-e2e.py",
              file=sys.stderr)
        return 1

    repo_root = Path(__file__).resolve().parents[2]
    web_dir = repo_root / "web"

    if not (web_dir / "node_modules").exists():
        pkg_manager = json.loads((web_dir / "package.json").read_text()).get("packageManager", "pnpm")
        # --loglevel error suppresses normal npm progress output but still prints errors
        # (network timeouts, registry failures); --silent would hide even failure details
        run(["npm", "install", "--loglevel", "error", "--global", "--force", pkg_manager])
        subprocess.run(["pnpm", "config", "set", "store-dir", "./.pnpm-store"],
                       cwd=web_dir, check=True)
        subprocess.run(["pnpm", "install"], cwd=web_dir, check=True)
        subprocess.run(["pnpm", "exec", "playwright", "install", "--with-deps", "chromium"],
                       cwd=web_dir, check=True)

    vault_storage_needed = (
        os.environ.get("VAULT_STORAGE_NEEDED", "").lower() == "true"
        or os.environ.get("VAULT_MODE", "").lower() == "true"
    )

    if os.environ.get("K8S", "").lower() == "true":
        # oCIS is already running as a Helm-deployed k8s cluster (see
        # .github/workflows/k8s.yml) -- unlike the flow below, there's no local
        # binary to build, init, or start. Just confirm it's up and point
        # Playwright straight at it.
        ocis_url = os.environ["TEST_SERVER_URL"]
        keycloak_needed = os.environ.get("KEYCLOAK_NEEDED", "").lower() == "true"
        if vault_storage_needed:
            wait_for(
                lambda: subprocess.run(
                    ["curl", "-sf", "http://localhost:19205/readyz"], capture_output=True
                ).returncode == 0,
                120,
                "ocis proxy",
            )
        else:
            wait_for(
                lambda: ocis_healthy(ocis_url, use_basic_auth=not keycloak_needed),
                120,
                "ocis",
            )
        print("ocis ready.")

        playwright_env = {
            **os.environ,
            "BASE_URL_OCIS": ocis_url,
            "HEADLESS": "true",
            "RETRY": "3",
            "REPORT_TRACING": "false",
            "BROWSER": "chromium",
        }
        if keycloak_needed:
            playwright_env["KEYCLOAK"] = "true"
        if os.environ.get("MFA_NEEDED", "").lower() == "true":
            playwright_env["MFA"] = "true"
        if os.environ.get("FEDERATED_NEEDED", "").lower() == "true":
            federated_url = os.environ["FED_SERVER_URL"]
            wait_for(lambda: ocis_healthy(federated_url), 120, "ocis-federated")
            print("ocis-federated ready.")
            playwright_env["FEDERATED_BASE_URL_OCIS"] = federated_url
        print(f"Running e2e: {e2e_args}")
        result = subprocess.run(
            ["bash", "run-e2e.sh"] + shlex.split(e2e_args),
            cwd=web_dir / "tests/e2e",
            env=playwright_env,
        )
        return result.returncode

    tika_needed = os.environ.get("TIKA_NEEDED", "").lower() == "true"
    keycloak_needed = os.environ.get("KEYCLOAK_NEEDED", "").lower() == "true"
    mfa_needed = os.environ.get("MFA_NEEDED", "").lower() == "true"
    oidc_needed = os.environ.get("OIDC_NEEDED", "").lower() == "true"
    oidc_iframe_needed = os.environ.get("OIDC_IFRAME_NEEDED", "").lower() == "true"
    collaboration_needed = os.environ.get("COLLABORATION_NEEDED", "").lower() == "true"
    federated_needed = os.environ.get("FEDERATED_NEEDED", "").lower() == "true"
    # MFA mode runs ocis behind keycloak with TOTP enforced
    keycloak_needed = keycloak_needed or mfa_needed or vault_storage_needed

    ocis_bin = repo_root / "ocis/bin/ocis"
    wrapper_bin = repo_root / "tests/ociswrapper/bin/ociswrapper"
    # The federated suite must address the primary as localhost instead of
    # 127.0.0.1: the ocm invite flow bakes this host into invite codes
    # (token@host), and the federated instance authorizes it against
    # tests/config/local/providers.json (shared with run-github.py's apiOcm
    # suite), which only lists localhost:9200.
    ocis_url = "https://localhost:9200" if federated_needed else "https://127.0.0.1:9200"
    ocis_config_dir = Path.home() / ".ocis/config"

    # build ocis + ociswrapper only if not already provided (e.g. via artifact)
    if not ocis_bin.exists():
        run(["make", "-C", str(repo_root / "ocis"), "build"])
    if not wrapper_bin.exists():
        run(["make", "-C", str(repo_root / "tests/ociswrapper"), "build"],
            env={"GOWORK": "off"})

    # init ocis
    run([str(ocis_bin), "init", "--insecure", "true"])
    # tests/config/ci/app-registry.yaml maps its one mimetype to "FakeOffice", the
    # stub used by run-github.py's (Behat) apiCollaboration suite. The app-provider
    # e2e suite drives real Collabora/OnlyOffice containers instead, so it needs its
    # own mapping to those app names, for both the odt and docx mimetypes it exercises.
    app_registry_src = (
        "tests/config/local/app-registry-office-suites.yaml"
        if collaboration_needed
        else "tests/config/ci/app-registry.yaml"
    )
    shutil.copy(
        repo_root / app_registry_src,
        ocis_config_dir / "app-registry.yaml",
    )

    # Trust the self-signed cert system-wide so Chromium and node-fetch
    # don't produce TLS handshake errors that load the server
    ocis_cert = Path.home() / ".ocis/proxy/server.crt"
    if ocis_cert.exists():
        subprocess.run(
            ["sudo", "cp", str(ocis_cert), "/usr/local/share/ca-certificates/ocis.crt"],
            check=True,
        )
        subprocess.run(["sudo", "update-ca-certificates"], check=True)

    # Patch web UI config: replace Drone Docker service name with our URL
    drone_web_cfg = json.loads(
        (repo_root / "tests/config/ci/ocis-config.json").read_text()
    )

    def _patch_urls(obj, old, new):
        if isinstance(obj, dict):
            return {k: _patch_urls(v, old, new) for k, v in obj.items()}
        if isinstance(obj, list):
            return [_patch_urls(v, old, new) for v in obj]
        if isinstance(obj, str):
            return obj.replace(old, new)
        return obj

    gha_web_cfg = _patch_urls(drone_web_cfg, "https://ocis-server:9200", ocis_url)

    # The web UI only loads the apps listed in its config. ocis-config.json predates
    # the playwright suites, so add what specific suites depend on:
    # - "external" is the blueprint app for the office editors: web-runtime builds
    #   the per-provider Collabora/OnlyOffice apps (including their "New file" menu
    #   entries) only when web-app-external itself is loaded.
    # - "ocm" provides the "open-cloud-mesh" federation UI the ocm suite drives.
    #   (The federated instance's own config, tests/config/local/fed-ocis-web.json,
    #   already lists it.)
    if collaboration_needed:
        gha_web_cfg["apps"].append("external")
    if federated_needed:
        gha_web_cfg["apps"].append("ocm")

    # The web client reads its OIDC scope from openIdConnect.scope in this UI
    # config, NOT from the WEB_OIDC_SCOPE server env var, so override it here.
    # - oidc (refresh-token) spec asserts the scope contains `offline_access`.
    # - mfa flow needs `acr` so Keycloak emits the LoA claim used for step-up.
    if oidc_needed:
        gha_web_cfg["openIdConnect"]["scope"] = "openid profile email offline_access"
    if mfa_needed or vault_storage_needed:
        gha_web_cfg["openIdConnect"]["scope"] = "openid profile email acr"

    gha_web_cfg_path = ocis_config_dir / "web-ui-config.json"
    gha_web_cfg_path.write_text(json.dumps(gha_web_cfg, indent=2))

    server_env = {
        **os.environ,
        # core — matches drone ocisServer()
        "OCIS_URL": ocis_url,
        "OCIS_CONFIG_DIR": str(ocis_config_dir),
        "STORAGE_USERS_DRIVER": "ocis",
        "PROXY_ENABLE_BASIC_AUTH": "true",

        "OCIS_LOG_LEVEL": "error",
        "IDM_CREATE_DEMO_USERS": "true",
        "IDM_ADMIN_PASSWORD": "admin",
        "FRONTEND_SEARCH_MIN_LENGTH": "2",
        "OCIS_ASYNC_UPLOADS": "true",
        "OCIS_EVENTS_ENABLE_TLS": "false",
        "NATS_NATS_HOST": "0.0.0.0",
        "NATS_NATS_PORT": "9233",
        "OCIS_JWT_SECRET": "some-ocis-jwt-secret",
        "EVENTHISTORY_STORE": "memory",
        "OCIS_TRANSLATION_PATH": str(repo_root / "tests/config/translations"),
        "WEB_UI_CONFIG_FILE": str(gha_web_cfg_path),
        "THUMBNAILS_TXT_FONTMAP_FILE": str(repo_root / "tests/config/ci/fontsMap.json"),
        # extra_server_environment — matches drone e2eTestPipeline()
        "OCIS_PASSWORD_POLICY_BANNED_PASSWORDS_LIST": str(repo_root / "tests/config/ci/banned-password-list.txt"),
        # Web's e2e tests use simple passwords (e.g. %public%, 123); relax the policy
        # to match web's own CI (tests/actions/.env.ocis) so the client-side check
        # doesn't block them.
        "OCIS_PASSWORD_POLICY_MIN_CHARACTERS": "3",
        "OCIS_PASSWORD_POLICY_MIN_LOWERCASE_CHARACTERS": "0",
        "OCIS_PASSWORD_POLICY_MIN_UPPERCASE_CHARACTERS": "0",
        "OCIS_PASSWORD_POLICY_MIN_DIGITS": "0",
        "OCIS_PASSWORD_POLICY_MIN_SPECIAL_CHARACTERS": "0",
        "GRAPH_AVAILABLE_ROLES": "b1e2218d-eef8-4d4c-b82d-0f1a1b48f3b5,a8d5fe5e-96e3-418d-825b-534dbdf22b99,fb6c3e19-e378-47e5-b277-9732f9de6e21,58c63c02-1d89-4572-916a-870abc5a1b7d,2d00ce52-1fc2-4dbc-8b95-a73b73395f5a,1c996275-f1c9-4e71-abdf-a42f6495e960,312c0871-5ef7-4b3a-85b6-0e4074c64049,aa97fe03-7980-45ac-9e50-b325749fd7e6,63e64e19-8d43-42ec-a738-2b6af2610efa",
        "FRONTEND_CONFIGURABLE_NOTIFICATIONS": "true",
        # app store extension installation (specs/app-store/extensions.spec.ts)
        "WEB_EXTENSIONS_INSTALL_ENABLED": "true",
        "WEB_EXTENSIONS_LOCAL_INSTALL_ENABLED": "true",
        # debug addresses
        "ACTIVITYLOG_DEBUG_ADDR": "0.0.0.0:9197",
        "APP_PROVIDER_DEBUG_ADDR": "0.0.0.0:9165",
        "APP_REGISTRY_DEBUG_ADDR": "0.0.0.0:9243",
        "AUTH_BASIC_DEBUG_ADDR": "0.0.0.0:9147",
        "AUTH_MACHINE_DEBUG_ADDR": "0.0.0.0:9167",
        "AUTH_SERVICE_DEBUG_ADDR": "0.0.0.0:9198",
        "CLIENTLOG_DEBUG_ADDR": "0.0.0.0:9260",
        "EVENTHISTORY_DEBUG_ADDR": "0.0.0.0:9270",
        "FRONTEND_DEBUG_ADDR": "0.0.0.0:9141",
        "GATEWAY_DEBUG_ADDR": "0.0.0.0:9143",
        "GRAPH_DEBUG_ADDR": "0.0.0.0:9124",
        "GROUPS_DEBUG_ADDR": "0.0.0.0:9161",
        "IDM_DEBUG_ADDR": "0.0.0.0:9239",
        "IDP_DEBUG_ADDR": "0.0.0.0:9134",
        "INVITATIONS_DEBUG_ADDR": "0.0.0.0:9269",
        "NATS_DEBUG_ADDR": "0.0.0.0:9234",
        "OCDAV_DEBUG_ADDR": "0.0.0.0:9163",
        "OCM_DEBUG_ADDR": "0.0.0.0:9281",
        "OCS_DEBUG_ADDR": "0.0.0.0:9114",
        "POSTPROCESSING_DEBUG_ADDR": "0.0.0.0:9255",
        "PROXY_DEBUG_ADDR": "0.0.0.0:9205",
        "SEARCH_DEBUG_ADDR": "0.0.0.0:9224",
        "SETTINGS_DEBUG_ADDR": "0.0.0.0:9194",
        "SHARING_DEBUG_ADDR": "0.0.0.0:9151",
        "SSE_DEBUG_ADDR": "0.0.0.0:9139",
        "STORAGE_PUBLICLINK_DEBUG_ADDR": "0.0.0.0:9179",
        "STORAGE_SHARES_DEBUG_ADDR": "0.0.0.0:9156",
        "STORAGE_SYSTEM_DEBUG_ADDR": "0.0.0.0:9217",
        "STORAGE_USERS_DEBUG_ADDR": "0.0.0.0:9159",
        "THUMBNAILS_DEBUG_ADDR": "0.0.0.0:9189",
        "USERLOG_DEBUG_ADDR": "0.0.0.0:9214",
        "USERS_DEBUG_ADDR": "0.0.0.0:9145",
        "WEB_DEBUG_ADDR": "0.0.0.0:9104",
        "WEBDAV_DEBUG_ADDR": "0.0.0.0:9119",
        "WEBFINGER_DEBUG_ADDR": "0.0.0.0:9279",
    }

    if tika_needed:
        server_env.update({
            "FRONTEND_FULL_TEXT_SEARCH_ENABLED": "true",
            "SEARCH_EXTRACTOR_TYPE": "tika",
            "SEARCH_EXTRACTOR_TIKA_TIKA_URL": "http://localhost:9998",
            "SEARCH_EXTRACTOR_CS3SOURCE_INSECURE": "true",
        })

    if keycloak_needed:
        server_env.update({
            "OCIS_EXCLUDE_RUN_SERVICES": "idp",
            "PROXY_AUTOPROVISION_ACCOUNTS": "true",
            # Group sync is opt-in and does not create groups by default; the group
            # sync e2e test relies on both being enabled so Keycloak groups appear.
            "PROXY_AUTOPROVISION_CLAIM_GROUPS": "groups",
            "PROXY_AUTOPROVISION_GROUP_CREATE": "true",
            "PROXY_ROLE_ASSIGNMENT_DRIVER": "oidc",
            "OCIS_OIDC_ISSUER": "https://localhost:8443/realms/oCIS",
            "PROXY_OIDC_REWRITE_WELLKNOWN": "true",
            "WEB_OIDC_CLIENT_ID": "web",
            "PROXY_USER_OIDC_CLAIM": "preferred_username",
            "PROXY_USER_CS3_CLAIM": "username",
            "OCIS_ADMIN_USER_ID": "",
            "GRAPH_ASSIGN_DEFAULT_USER_ROLE": "false",
            "GRAPH_USERNAME_MATCH": "none",
            "PROXY_CSP_CONFIG_FILE_LOCATION": str(repo_root / "tests/config/ci/csp.yaml"),
            "KEYCLOAK_DOMAIN": "localhost:8443",
            "IDM_CREATE_DEMO_USERS": "false",
        })

    if mfa_needed:
        server_env.update({
            "OCIS_MFA_ENABLED": "true",
            "WEB_OIDC_SCOPE": "openid profile email acr",
        })

    if vault_storage_needed:
        server_env.update({
            "OCIS_ENABLE_VAULT_MODE": "true",
            "FRONTEND_ENABLE_VAULT_MODE": "true",
            "OCIS_MFA_ENABLED": "true",
            "WEB_OIDC_SCOPE": "openid profile email acr",
        })

    # The two oidc tests need a short access-token lifetime so token renewal
    # actually triggers within the test window. refreshToken.spec.ts uses a
    # refresh token (offline_access scope); iframeTokenRenewal.spec.ts uses
    # silent iframe renewal (no offline_access).
    if oidc_needed:
        server_env.update({
            "IDP_ACCESS_TOKEN_EXPIRATION": "30",
            "WEB_OIDC_SCOPE": "openid profile email offline_access",
        })
    if oidc_iframe_needed:
        server_env["IDP_ACCESS_TOKEN_EXPIRATION"] = "30"

    if collaboration_needed:
        server_env.update({
            "MICRO_REGISTRY": "nats-js-kv",
            "MICRO_REGISTRY_ADDRESS": "127.0.0.1:9233",
            "FRONTEND_APP_HANDLER_SECURE_VIEW_APP_ADDR": "com.owncloud.api.collaboration.Collabora",
            # These two domains, the page origin, and Collabora's frame_ancestors
            # (workflow) must all use the same host literal: CSP source
            # expressions match by exact host.
            "COLLABORA_DOMAIN": "127.0.0.1:9980",
            "ONLYOFFICE_DOMAIN": "127.0.0.1:443",
            # The default proxy CSP only allows frame-src 'self', so the browser
            # refuses to embed the office editor iframes (different port). The CSP
            # file whitelists ${COLLABORA_DOMAIN}/${ONLYOFFICE_DOMAIN} in frame-src
            # -- without it the editors never load and every office test times out.
            "PROXY_CSP_CONFIG_FILE_LOCATION": str(repo_root / "tests/config/ci/csp.yaml"),
        })

    federated_url = "https://localhost:10200"
    federated_env = None
    if federated_needed:
        # run-github.py's (Behat apiOcm) federation setup already solved this exact
        # problem, so reuse its canonical port-mapping file instead of re-deriving one:
        # only offsetting *_DEBUG_ADDR left the actual service ports (e.g. gateway's
        # GATEWAY_GRPC_ADDR 127.0.0.1:9142) on their defaults, so the federated
        # "ocis server" process crashed trying to bind the same ports the primary
        # instance already held.
        providers_file = str(repo_root / "tests/config/local/providers.json")
        server_env.update({
            "OCIS_ADD_RUN_SERVICES": "ocm",
            "OCIS_ENABLE_OCM": "true",
            "OCM_OCM_INVITE_MANAGER_INSECURE": "true",
            "OCM_OCM_SHARE_PROVIDER_INSECURE": "true",
            "OCM_OCM_STORAGE_PROVIDER_INSECURE": "true",
            "OCM_OCM_PROVIDER_AUTHORIZER_PROVIDERS_FILE": providers_file,
        })

        federated_config_dir = Path.home() / ".ocis-federated/config"
        federated_data_dir = Path.home() / ".ocis-federated"
        federated_env = {**server_env}
        federated_env.update(load_env_file(repo_root / "tests/config/local/.env-federation"))
        # override the file's ${HOME}-prefixed paths (load_env_file doesn't expand
        # shell variables) and anything specific to this script's own layout
        federated_env.update({
            "OCIS_URL": federated_url,
            "OCIS_BASE_DATA_PATH": str(federated_data_dir),
            "OCIS_CONFIG_DIR": str(federated_config_dir),
            "OCM_OCM_PROVIDER_AUTHORIZER_PROVIDERS_FILE": providers_file,
            "MICRO_REGISTRY_ADDRESS": "127.0.0.1:10233",
        })

    procs = []

    print("Starting ocis...")
    if keycloak_needed:
        # external IdP: run ocis server directly (no ociswrapper)
        ocis_proc = subprocess.Popen(
            [str(ocis_bin), "server"],
            env=server_env,
            stderr=subprocess.PIPE,
        )
        filter_tls_noise(ocis_proc)
    else:
        ocis_proc = subprocess.Popen(
            [str(wrapper_bin), "serve",
             "--bin", str(ocis_bin),
             "--url", ocis_url,
             "--admin-username", "admin",
             "--admin-password", "admin"],
            env=server_env,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
        )
        filter_tls_noise(ocis_proc)
    procs.append(ocis_proc)

    def cleanup(*_):
        for p in procs:
            try:
                p.terminate()
            except Exception:
                pass

    signal.signal(signal.SIGTERM, cleanup)
    signal.signal(signal.SIGINT, cleanup)

    tika_url = "http://localhost:9998"

    try:
        wait_for(lambda: ocis_healthy(ocis_url, use_basic_auth=not keycloak_needed), 300, "ocis")
        print("ocis ready.")

        if tika_needed:
            wait_for(lambda: tika_warm(tika_url), 60, "tika warm-up")
            print("tika warm.")

        if not keycloak_needed:
            wait_for(lambda: search_ready(ocis_url), 60, "search service")
            print("search ready.")

        if collaboration_needed:
            # WOPI bridges: one per office app, started only after ocis itself is up
            # so they can register with its gateway. Ported from setup_wopi_collabora
            # / setup_wopi_onlyoffice in tests/actions/setup-services.sh.
            wopi_common = {
                "MICRO_REGISTRY": "nats-js-kv",
                "MICRO_REGISTRY_ADDRESS": "127.0.0.1:9233",
                "COLLABORATION_APP_INSECURE": "true",
                "COLLABORATION_CS3API_DATAGATEWAY_INSECURE": "true",
                "OCIS_JWT_SECRET": "some-ocis-jwt-secret",
                "COLLABORATION_WOPI_SECRET": "some-wopi-secret",
            }
            collabora_env = {
                **os.environ, **wopi_common,
                "COLLABORATION_GRPC_ADDR": "0.0.0.0:9301",
                "COLLABORATION_HTTP_ADDR": "0.0.0.0:9300",
                "COLLABORATION_DEBUG_ADDR": "0.0.0.0:9304",
                "COLLABORATION_APP_NAME": "Collabora",
                "COLLABORATION_APP_ADDR": "https://127.0.0.1:9980",
                "COLLABORATION_APP_ICON": "https://127.0.0.1:9980/favicon.ico",
                "COLLABORATION_WOPI_SRC": "http://127.0.0.1:9300",
            }
            onlyoffice_env = {
                **os.environ, **wopi_common,
                "COLLABORATION_GRPC_ADDR": "0.0.0.0:9303",
                "COLLABORATION_HTTP_ADDR": "0.0.0.0:9302",
                "COLLABORATION_DEBUG_ADDR": "0.0.0.0:9305",
                "COLLABORATION_APP_NAME": "OnlyOffice",
                "COLLABORATION_APP_PRODUCT": "OnlyOffice",
                "COLLABORATION_APP_ADDR": "https://127.0.0.1:443",
                "COLLABORATION_APP_ICON": "https://127.0.0.1/web-apps/apps/documenteditor/main/resources/img/favicon.ico",
                "COLLABORATION_WOPI_SRC": "http://127.0.0.1:9302",
            }
            collab_proc = subprocess.Popen(
                [str(ocis_bin), "collaboration", "server"],
                env=collabora_env,
                stderr=subprocess.PIPE,
            )
            filter_tls_noise(collab_proc)
            procs.append(collab_proc)
            oo_proc = subprocess.Popen(
                [str(ocis_bin), "collaboration", "server"],
                env=onlyoffice_env,
                stderr=subprocess.PIPE,
            )
            filter_tls_noise(oo_proc)
            procs.append(oo_proc)
            wait_for(lambda: app_providers_ready(ocis_url), 150, "Collabora/OnlyOffice app providers")
            print("app providers ready.")

        if federated_needed:
            # Second, independent ocis instance for OCM federation tests. See the
            # federated_env comment above main() for its port-mapping source.
            # OCIS_BASE_DATA_PATH must match federated_env's, or init writes the
            # proxy cert under the default ~/.ocis (colliding with the primary
            # instance's) instead of federated_data_dir, and the server then
            # generates its own untrusted one lazily at startup.
            run([str(ocis_bin), "init", "--insecure", "true"],
                env={
                    "OCIS_CONFIG_DIR": str(federated_config_dir),
                    "OCIS_BASE_DATA_PATH": str(federated_data_dir),
                })
            federated_cert = federated_data_dir / "proxy/server.crt"
            if federated_cert.exists():
                subprocess.run(
                    ["sudo", "cp", str(federated_cert),
                     "/usr/local/share/ca-certificates/ocis-federated.crt"],
                    check=True,
                )
                subprocess.run(["sudo", "update-ca-certificates"], check=True)
            federated_proc = subprocess.Popen(
                [str(ocis_bin), "server"],
                env=federated_env,
                stderr=subprocess.PIPE,
            )
            filter_tls_noise(federated_proc)
            procs.append(federated_proc)
            wait_for(lambda: ocis_healthy(federated_url, use_basic_auth=True), 300, "ocis-federated")
            print("ocis-federated ready.")

        playwright_env = {
            **os.environ,
            "BASE_URL_OCIS": ocis_url,
            "HEADLESS": "true",
            "RETRY": "3",
            "SKIP_A11Y_TESTS": "true",
            # web 12.4: enabling this both sets `use.trace=on` in playwright.config.ts
            # AND triggers actor.ts to call tracing.start(), which double-starts and fails.
            "REPORT_TRACING": "false",
            "NODE_EXTRA_CA_CERTS": str(ocis_cert),
            "BROWSER": "chromium",
        }

        trusted_certs = [ocis_cert]

        if keycloak_needed:
            playwright_env.update({
                "KEYCLOAK": "true",
                "KEYCLOAK_HOST": "localhost:8443",
            })
            keycloak_cert = repo_root / "keycloak-certs/keycloakcrt.pem"
            if keycloak_cert.exists():
                trusted_certs.append(keycloak_cert)

        if mfa_needed:
            playwright_env["MFA"] = "true"

        if vault_storage_needed:
            vault_data_dir = Path.home() / "ocis/storage/users-vault"
            vault_data_dir.mkdir(parents=True, exist_ok=True)
            playwright_env["VAULT_MODE"] = "true"

            vault_env = {
                **server_env,
                "STORAGE_USERS_ENABLE_VAULT_MODE": "true",
                "STORAGE_USERS_SERVICE_NAME": "storage-users-vault",
                "STORAGE_USERS_GRPC_ADDR": "127.0.0.1:19285",
                "STORAGE_USERS_HTTP_ADDR": "127.0.0.1:19286",
                "STORAGE_USERS_DATA_SERVER_URL": "http://127.0.0.1:19286/data",
                "STORAGE_USERS_DEBUG_ADDR": "127.0.0.1:19287",
                "STORAGE_USERS_OCIS_ROOT": str(vault_data_dir),
                "STORAGE_USERS_EVENTS_CONSUMER_GROUP": "vault-dcfs",
                "PROXY_CSP_CONFIG_FILE_LOCATION": str(repo_root / "tests/config/ci/csp.yaml")
            }

            print("Starting storage-users-vault...")

            vault_proc = subprocess.Popen(
                [str(ocis_bin), "storage-users", "server"],
                env=vault_env,
                stderr=subprocess.PIPE,
            )
            filter_tls_noise(vault_proc)
            procs.append(vault_proc)

            wait_for(
                lambda: subprocess.run(
                    ["curl", "-sf", "http://127.0.0.1:19287/healthz"],
                    capture_output=True,
                ).returncode == 0,
                120,
                "storage-users-vault",
            )

            print("vault ready.")

        if federated_needed:
            playwright_env["FEDERATED_BASE_URL_OCIS"] = "localhost:10200"
            trusted_certs.append(federated_cert)

        if len(trusted_certs) > 1:
            # NODE_EXTRA_CA_CERTS takes a single file; concatenate every self-signed
            # cert in play (oCIS, Keycloak, federated instance) so node-fetch/axios
            # calls made directly against any of them are trusted too.
            bundle = tempfile.NamedTemporaryFile(
                mode="w", suffix=".pem", prefix="ocis-ca-bundle-", delete=False)
            for cert in trusted_certs:
                bundle.write(cert.read_text())
            bundle.close()
            playwright_env["NODE_EXTRA_CA_CERTS"] = bundle.name

        print(f"Running e2e: {e2e_args}")
        result = subprocess.run(
            ["bash", "run-e2e.sh"] + shlex.split(e2e_args),
            cwd=web_dir / "tests/e2e",
            env=playwright_env,
        )
        return result.returncode

    finally:
        cleanup()


if __name__ == "__main__":
    sys.exit(main())
