Bugfix: Retry the WOPI discovery lookup at collaboration startup

The collaboration service now retries fetching the WOPI app's
/hosting/discovery endpoint with exponential backoff when the app is
not ready yet, instead of exiting on the first failed attempt. This
prevents the service from failing to start when an office app such as
OnlyOffice or Collabora is still booting up. The retry budget and
delays can be tuned via COLLABORATION_APP_DISCOVERY_RETRY_* settings.

https://github.com/owncloud/ocis/pull/13721
