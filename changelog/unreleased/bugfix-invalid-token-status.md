Bugfix: Reject invalid access tokens instead of returning 200

Requests to services using the shared account middleware got an empty 200
response when the x-access-token was invalid or expired, or when its scope did
not cover the requested path. They now get a 401 Unauthorized response for an
invalid or expired token and a 403 Forbidden response for a scope mismatch.

https://github.com/owncloud/ocis/pull/13785
