Bugfix: Keep the collaboration app provider registered

The collaboration service registered itself as app provider only once at
startup. The app registry keeps registrations in memory, so after Infinite Scale
restarted the editor disappeared from the "open with" options until the
collaboration service was restarted too, and the collaboration service exited
when the gateway wasn't reachable at startup. The collaboration service now
checks every `COLLABORATION_CS3API_APP_REGISTRATION_INTERVAL` (default `30s`)
that it is still registered, registers again if it is not, and retries failed
registrations instead of exiting.

https://github.com/owncloud/ocis/issues/3832
https://github.com/owncloud/ocis/pull/13778
