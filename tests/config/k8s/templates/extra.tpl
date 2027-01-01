{{- define "ocis.extraVolMounts" -}}
- name: logdir
  mountPath: /logs
{{- if eq .appName "thumbnails" }}
- name: ocis-fonts-ttf
  mountPath: /etc/ocis/fonts
- name: ocis-fonts-map
  mountPath: /etc/ocis/fontsMap.json
  subPath: fontsMap.json
{{- end -}}
{{- if or (eq .appName "notifications") (eq .appName "userlog") }}
- name: ocis-translations
  mountPath: /etc/ocis/translations
{{- end -}}
{{- if and (eq .appName "web") (not .Values.features.vault.enabled) }}
- name: ocis-web-config
  mountPath: /etc/ocis-web-ui
{{- end -}}
{{- end -}}

{{- define "ocis.extraVolumes" -}}
- name: logdir
  hostPath:
    path: /logs
    type: Directory
{{- if eq .appName "thumbnails" }}
- name: ocis-fonts-ttf
  configMap:
    name: ocis-fonts-ttf
- name: ocis-fonts-map
  configMap:
    name: ocis-fonts-map
{{- end -}}
{{- if or (eq .appName "notifications") (eq .appName "userlog") }}
- name: ocis-translations
  configMap:
    name: ocis-translations
    items:
      - key: de_LC_MESSAGES_notifications.po
        path: de/LC_MESSAGES/notifications.po
      - key: es_LC_MESSAGES_notifications.po
        path: es/LC_MESSAGES/notifications.po
      - key: de_LC_MESSAGES_userlog.po
        path: de/LC_MESSAGES/userlog.po
      - key: es_LC_MESSAGES_userlog.po
        path: es/LC_MESSAGES/userlog.po
{{- end -}}
{{- if and (eq .appName "web") (not .Values.features.vault.enabled) }}
- name: ocis-web-config
  configMap:
    name: ocis-web-config
{{- end -}}
{{- end -}}

{{- define "ocis.extraEnvs" -}}
- name: OCIS_LOG_FILE
  value: /logs/ocis.log
{{- if eq .appName "proxy" }}
- name: PROXY_ENABLE_BASIC_AUTH
  value: "true"
{{- end -}}
{{- if eq .appName "thumbnails" }}
- name: THUMBNAILS_TXT_FONTMAP_FILE
  value: /etc/ocis/fontsMap.json
{{- end -}}
{{- if eq .appName "antivirus" }}
- name: ANTIVIRUS_SCANNER_TYPE
  value: clamav
- name: ANTIVIRUS_CLAMAV_SOCKET
  value: "tcp://clamav:3310"
{{- end -}}
{{- if or (eq .appName "notifications") (eq .appName "userlog") }}
- name: OCIS_TRANSLATION_PATH
  value: /etc/ocis/translations
{{- end -}}
{{- if eq .appName "web" }}
- name: WEB_EXTENSIONS_INSTALL_ENABLED
  value: "true"
- name: WEB_EXTENSIONS_LOCAL_INSTALL_ENABLED
  value: "true"
{{- end -}}
{{- if and (eq .appName "web") (not .Values.features.vault.enabled) }}
- name: WEB_UI_CONFIG_FILE
  value: /etc/ocis-web-ui/web-config.json
{{- end -}}
{{- if .Values.features.keycloak.enabled }}
{{- if eq .appName "proxy" }}
- name: PROXY_OIDC_ISSUER
  value: "https://keycloak:8443/realms/oCIS"
- name: PROXY_OIDC_REWRITE_WELLKNOWN
  value: "true"
- name: PROXY_AUTOPROVISION_ACCOUNTS
  value: "true"
- name: PROXY_AUTOPROVISION_CLAIM_GROUPS
  value: groups
- name: PROXY_AUTOPROVISION_GROUP_CREATE
  value: "true"
- name: PROXY_ROLE_ASSIGNMENT_DRIVER
  value: oidc
- name: PROXY_USER_OIDC_CLAIM
  value: preferred_username
- name: PROXY_USER_CS3_CLAIM
  value: username
- name: OCIS_ADMIN_USER_ID
  value: ""
{{- end -}}
{{- if eq .appName "graph" }}
- name: GRAPH_ASSIGN_DEFAULT_USER_ROLE
  value: "false"
- name: GRAPH_USERNAME_MATCH
  value: none
{{- end -}}
{{- if eq .appName "web" }}
- name: WEB_OIDC_CLIENT_ID
  value: web
{{- end -}}
{{- if eq .appName "webfinger" }}
- name: WEBFINGER_OIDC_ISSUER
  value: "https://keycloak:8443/realms/oCIS"
{{- end -}}
{{- if eq .appName "users" }}
- name: USERS_IDP_URL
  value: "https://keycloak:8443/realms/oCIS"
{{- end -}}
{{- if eq .appName "groups" }}
- name: GROUPS_IDP_URL
  value: "https://keycloak:8443/realms/oCIS"
{{- end -}}
{{- if eq .appName "ocs" }}
- name: OCS_IDM_ADDRESS
  value: "https://keycloak:8443/realms/oCIS"
{{- end -}}
{{- if eq .appName "idm" }}
- name: OCIS_OIDC_ISSUER
  value: "https://keycloak:8443/realms/oCIS"
- name: IDM_CREATE_DEMO_USERS
  value: "false"
- name: OCIS_ADMIN_USER_ID
  value: ""
{{- end -}}
{{- end -}}
{{- if and .Values.features.mfa.enabled (not .Values.features.vault.enabled) }}
{{- if or (eq .appName "proxy") (eq .appName "frontend") }}
- name: OCIS_MFA_ENABLED
  value: "true"
{{- end -}}
{{- if eq .appName "web" }}
- name: WEB_OIDC_SCOPE
  value: "openid profile email acr"
{{- end -}}
{{- end -}}
{{- if .Values.features.vault.enabled }}
{{- if eq .appName "proxy" }}
- name: OCIS_ENABLE_VAULT_MODE
  value: "true"
- name: OCIS_MFA_ENABLED
  value: "true"
- name: PROXY_OIDC_ISSUER
  value: "https://keycloak:8443/realms/oCIS"
- name: PROXY_OIDC_REWRITE_WELLKNOWN
  value: "true"
- name: PROXY_AUTOPROVISION_ACCOUNTS
  value: "true"
- name: PROXY_ROLE_ASSIGNMENT_DRIVER
  value: oidc
- name: PROXY_USER_OIDC_CLAIM
  value: preferred_username
- name: PROXY_USER_CS3_CLAIM
  value: username
{{- end -}}
{{- if eq .appName "frontend" }}
- name: OCIS_ENABLE_VAULT_MODE
  value: "true"
- name: OCIS_MFA_ENABLED
  value: "true"
{{- end -}}
{{- if eq .appName "graph" }}
- name: OCIS_ENABLE_VAULT_MODE
  value: "true"
- name: GRAPH_ASSIGN_DEFAULT_USER_ROLE
  value: "false"
- name: GRAPH_USERNAME_MATCH
  value: none
{{- end -}}
{{- if eq .appName "gateway" }}
- name: OCIS_ENABLE_VAULT_MODE
  value: "true"
{{- end -}}
{{- if eq .appName "web" }}
{{/* WEB_OIDC_AUTHORITY intentionally left as the chart default (the oCIS
     domain): PROXY_OIDC_REWRITE_WELLKNOWN transparently proxies the
     well-known document from Keycloak under that same origin, matching
     how the non-k8s vault test setup (run-github.py) configures this. */}}
- name: WEB_OIDC_CLIENT_ID
  value: web
- name: WEB_OIDC_SCOPE
  value: "openid profile email acr"
{{- end -}}
{{- if eq .appName "webfinger" }}
- name: WEBFINGER_OIDC_ISSUER
  value: "https://keycloak:8443/realms/oCIS"
{{- end -}}
{{- if eq .appName "users" }}
- name: USERS_IDP_URL
  value: "https://keycloak:8443/realms/oCIS"
{{- end -}}
{{- if eq .appName "groups" }}
- name: GROUPS_IDP_URL
  value: "https://keycloak:8443/realms/oCIS"
{{- end -}}
{{- if eq .appName "ocs" }}
- name: OCS_IDM_ADDRESS
  value: "https://keycloak:8443/realms/oCIS"
{{- end -}}
{{- if eq .appName "idm" }}
- name: OCIS_OIDC_ISSUER
  value: "https://keycloak:8443/realms/oCIS"
- name: IDM_CREATE_DEMO_USERS
  value: "false"
{{- end -}}
{{- if eq .appName "storageusersvault" }}
{{/* ocis-charts added native support for this service upstream (appName "storageusersvault").
     The native deployment.yaml already sets STORAGE_USERS_ENABLE_VAULT_MODE,
     STORAGE_USERS_SERVICE_NAME and STORAGE_USERS_EVENTS_CONSUMER_GROUP itself. */}}
{{/* Without these overrides this instance falls back to the shared OCIS_CACHE_STORE=nats-js-kv
     used by the regular storage-users service. Since personal-space IDs are just the user's
     opaque ID (identical in both instances), the vault instance's existence check on
     CreateStorageSpace sees a cache hit from whatever the regular instance already created for
     that user and returns AlreadyExists without ever writing its own space - the vault personal
     space then never actually exists on this instance, even though every check claims it does. */}}
- name: STORAGE_USERS_FILEMETADATA_CACHE_STORE
  value: memory
- name: STORAGE_USERS_ID_CACHE_STORE
  value: memory
{{/* services/storage-users/pkg/config/parser/parse.go calls EnsureDefaults() (which forces
     MountID to the vault constant when EnableVaultMode is set) BEFORE envdecode.Decode()
     applies env vars - so EnableVaultMode is still false at that point and the override never
     fires. Without this, MountID falls back to whatever STORAGE_USERS_MOUNT_ID resolves to
     (the "storage-uuid" ConfigMap, shared with the regular storage-users instance), so spaces
     created here come back with the wrong storage id embedded in their space id. That id still
     lists fine (gateway's registry matches on its own static rule, not this value), but any
     later ID-based lookup (e.g. creating a folder inside a newly created project space) fails
     to route back to this instance. Setting it directly here sidesteps the ordering bug
     entirely, since env vars are applied regardless of EnsureDefaults. */}}
- name: STORAGE_USERS_MOUNT_ID
  value: "1a01c2c4-4309-4483-a845-842fd56d8622"
{{- end -}}
{{- end -}}
{{- if and (eq .appName "idp") .Values.shortIdpTokenExpiry.enabled }}
{{/* Shortens the access token lifetime so the oidc/oidc-iframe e2e tests can actually
     observe a token renewal within their wait window - see values.yaml. */}}
- name: IDP_ACCESS_TOKEN_EXPIRATION
  value: "30"
{{- end -}}
{{- end -}}
