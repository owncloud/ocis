# Web

The web service embeds and serves the static files for the Infinite Scale Web Client, whose source lives in-tree under [`web/`](https://github.com/owncloud/ocis/tree/master/web).
Note that clients will respond with a connection error if the web service is not available.

The web service also provides a minimal API for branding functionality like changing the logo shown.

## Custom Compiled Web Assets

If you want to use your custom compiled web client assets instead of the embedded ones,
then you can do that by setting the `WEB_ASSET_PATH` variable to point to your compiled files.
See [ownCloud Web / Getting Started](https://owncloud.dev/clients/web/getting-started/) and [ownCloud Web / Setup with oCIS](https://owncloud.dev/clients/web/backend-ocis/) for more details.

## Web UI Configuration

*   Single configuration settings of the embedded web UI can be defined via `WEB_OPTION_xxx` environment variables.
*   A json based configuration file can be used via the `WEB_UI_CONFIG_FILE` environment variable.
*   If a json based configuration file is used, these configurations take precedence over single options set.

### Web UI Options

Besides theming, the behavior of the web UI can be configured via options. See the environment variables `WEB_OPTION_xxx`
for more details.

### Web UI Config File

When defined via the `WEB_UI_CONFIG_FILE` environment variable, the configuration of the web UI can be made
with a [json based](https://github.com/owncloud/ocis/tree/master/web/config) file.

### Embedding Web

Web can be consumed by another application in a stripped down version called “Embed mode”.
This mode is supposed to be used in the context of selecting or sharing resources.

For more details see the developer documentation [ownCloud Web / Embed Mode](https://owncloud.dev/clients/web/embed-mode/).
See the environment variables: `WEB_OPTION_MODE` and `WEB_OPTION_EMBED_TARGET` to configure the embedded mode.

## Web Apps

The administrator of the environment is capable of providing custom web applications to the users.
This feature is useful for organizations that want to provide third party or custom apps to their users.

It's important to note that the feature at the moment is only capable of providing static (js, mjs, e.g.) web applications
and does not support injection of dynamic web applications (custom dynamic backends).

### Loading Themes

Web themes are loaded, if added in the Infinite Scale source code, at build-time from
`<ocis_repo>/services/web/assets/themes`.
This cannot be manipulated at runtime.

Additionally, the administrator can provide custom themes by storing it in the path defined by the environment
variable `WEB_ASSET_THEMES_PATH`.

With the theme root directory defined, the system needs to know which theme to use.
This can be done by setting the `WEB_UI_THEME_PATH` environment variable.

The final theme is composed of the built-in and the custom theme provided by the
administrator via `WEB_ASSET_THEMES_PATH` and `WEB_UI_THEME_PATH`.

For example, Infinite Scale by default contains a built-in ownCloud theme.
If the administrator provides a custom theme via the `WEB_ASSET_THEMES_PATH` directory like,
`WEB_ASSET_THEMES_PATH/owncloud/themes.json`, this one will be used instead of the built-in one.

Some theme keys are mandatory, like the `common.shareRoles` settings.
Such mandatory keys are injected automatically at runtime if not provided.

### Loading Applications

Web applications are loaded, if added in the Infinite Scale source code, at build-time from
`<ocis_repo>/services/web/assets/apps`. This cannot be manipulated at runtime.

Additionally, the administrator can provide custom applications by storing them in the path defined by the environment
variable `WEB_ASSET_APPS_PATH`.

This environment variable defaults to the Infinite Scale base data directory `$OCIS_BASE_DATA_PATH/web/assets/apps`,
but can be redefined with any path set manually.

The final list of available applications is composed of the built-in and the custom applications provided by the
administrator via `WEB_ASSET_APPS_PATH`.

For example, if Infinite Scale contains a built-in extension named `image-viewer-dfx` and the administrator provides a custom application named `image-viewer-obj` via the `WEB_ASSET_APPS_PATH` directory, the user will be able to access both
applications from the WebUI.

### Application Structure

* Applications always have to follow a strict structure.\
Everything else is skipped and not considered as an application.
   *   Each application must be in its own directory accessed via `WEB_ASSET_APPS_PATH`.
   *   Each application directory must contain a `manifest.json` file.
   *   Each application directory can contain a `config.json` file.

* The `manifest.json` file contains the following fields:
   *   `entrypoint` - required\
       The entrypoint of the application like `index.js`, the path is relative to the parent directory.
   *   `config` - optional\
       A list of key-value pairs that are passed to the global web application configuration `apps.yaml`.

### Application Configuration

If a custom configuration is needed, the administrator must provide the required configuration inside the `$OCIS_BASE_DATA_PATH/config/apps.yaml` file.

NOTE: An application manifest should _never_ be changed manually, see [Using Custom Assets](#using-custom-assets) for customisation.

The `apps.yaml` file must contain a list of key-value pairs which gets merged with the `config` field. For example, if the `image-viewer-obj` application contains the following configuration:

```json
{
  "entrypoint": "index.js",
  "config": {
    "maxWidth": 1280,
    "maxHeight": 1280
  }
}
```

The `apps.yaml` file contains the following configuration:

```yaml
image-viewer-obj:
  config:
    maxHeight: 640
    maxSize: 512
```

optional each application can have its own configuration file, which will be loaded by the WEB service.

```json
{
  "config": {
    "maxWidth": 320
  }
}
```

The Merge order is as follows: local.config overwrites > global.config overwrites > manifest.config.
The result will be:

```json
{
  "external_apps": [
    {
      "id": "image-viewer-obj",
      "path": "index.js",
      "config": {
        "maxWidth": 320,
        "maxHeight": 640,
        "maxSize": 512
      }
    }
  ]
}
```

Besides the configuration from the `manifest.json` file,
the `apps.yaml` or the `config.json` file can also contain the following fields:

*   `disabled` - optional\
    Defaults to `false`. If set to `true`, the application will not be loaded.

### Installing Extensions

Admins can install and uninstall web extensions directly from the built-in App Store. Changes are picked up by the WebUI after a browser refresh, a restart of Infinite Scale is not required.

The feature is disabled by default and controlled by two environment variables:

*   `WEB_EXTENSIONS_INSTALL_ENABLED`\
    Shows the **Install** and **Uninstall** buttons in the App Store and enables the installation API. Extensions are downloaded from the marketplaces configured for the App Store, the default is `https://marketplace.owncloud.com/api/ocis/v1/apps.json`. Only HTTPS downloads are allowed. If a version in the marketplace index has a `sha256` checksum, the downloaded archive must match it.
*   `WEB_EXTENSIONS_LOCAL_INSTALL_ENABLED`\
    Additionally allows uploading local extension zip files. Only takes effect when `WEB_EXTENSIONS_INSTALL_ENABLED` is set to `true`.

For a public demo instance, set `WEB_EXTENSIONS_INSTALL_ENABLED=true` and leave `WEB_EXTENSIONS_LOCAL_INSTALL_ENABLED` unset. Users with the `Extensions.Manage` permission can then install marketplace extensions but cannot upload their own code.

Only users with the `Extensions.Manage` permission can install or uninstall extensions. By default, only the Admin role has this permission.

IMPORTANT: An installed extension is JavaScript that runs in the session of every user. Only install extensions you trust.

**Building a zip for upload**

The zip must contain an application as described in [Application Structure](#application-structure), either at the top level of the archive or inside a single top-level folder:

```shell
zip -r my-ext.zip dist/
```

The extension is installed under the name of the single top-level folder in the zip (`draw-io-1.2.0.zip` containing `draw-io/` installs as `draw-io`), so the configuration of the app in `apps.yaml` keeps applying to new versions. Zips without a top-level folder, with a folder name that is not a valid ID, or with a build output folder (`dist`, `build`, `out`), are installed under their file name (`my-ext.zip` installs as `my-ext`). A build output folder is only used as the name if the file name contains nothing usable. The name is lowercased and characters other than letters, numbers and dashes are replaced by dashes. Names of built-in or already installed apps cannot be used. Archives are limited to 50 MiB, 1000 entries and 200 MiB unpacked, macOS metadata (`__MACOSX/`, `.DS_Store`) is not counted.

**Notes**

*   Installed extensions are stored in `WEB_ASSET_APPS_PATH`, next to the extensions provided by the administrator. The folder must be writable by Infinite Scale.
*   When running multiple replicas of the web service, `WEB_ASSET_APPS_PATH` must be on a shared volume. Each replica picks up changes to the folder on the next request, or after at most 30 seconds on filesystems that cache directory attributes like NFS.
*   Uploaded extensions are not matched against marketplace extensions by their marketplace ID, only by name. An uploaded `draw-io` blocks installing `draw-io` from the marketplace until it is uninstalled.
*   Only extensions installed via the App Store can be uninstalled there. Extensions provided by the administrator are never touched.
*   To recover from a broken extension, delete `WEB_ASSET_APPS_PATH/<id>` and refresh the browser.
*   Marketplace indexes and archives are only downloaded via HTTPS. Archives must be hosted on a public address or on the host of the index that lists them, so an internal mirror has to serve its index and archives from the same host and port. Redirects of an index may only lead to public addresses or to the same host and port as the index. When an outgoing proxy is configured (`HTTPS_PROXY`), requests through it are not checked, the proxy has to restrict which hosts are reachable. Networks that translate IPv6 to internal IPv4 addresses with their own NAT64 prefix also need the proxy or an outgoing firewall, such addresses can't be told apart from public ones.
*   Extensions that need additional configuration, for example Content Security Policy entries, app registry entries or an application configuration, still need to be configured by the administrator.
*   When the proxy routes are replaced with custom `policies` in the proxy configuration, they must include a protected route for `/web/extensions` to the `com.owncloud.web.web` service, otherwise the installation API is not reachable.
*   When the default roles are replaced via `SETTINGS_BUNDLES_PATH`, the role that manages extensions needs the `Extensions.Manage` permission, otherwise nobody can install or uninstall extensions.

### Using Custom Assets

Besides the configuration and application registration, in the process of loading the application assets, the system uses a mechanism to load custom assets.

This is useful for cases where just a single asset should be overwritten, like a logo or similar.

Consider the following: Infinite Scale is shipped with a default web app named `image-viewer-dfx` which contains a logo,
but the administrator wants to provide a custom logo for that application.

This can be achieved using the path defined via `WEB_ASSET_APPS_PATH` and adding a custom structure like `WEB_ASSET_APPS_PATH/image-viewer-dfx/`. Here you can add all custom assets to load like `logo.png`. On loading the web app, custom assets defined overwrite default ones.

This also applies for the `manifest.json` file, if the administrator wants to provide a custom one.

## Miscellaneous

Please note that Infinite Scale, in particular the web service, needs a restart to load new applications or changes to the `apps.yaml` file.
