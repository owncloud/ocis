Bugfix: Return 401 for rejected access tokens

Requests to services using the shared account middleware got an empty 200
response when the x-access-token was invalid or expired, or when its scope did
not cover the requested path. They now get a 401 Unauthorized response.

https://github.com/owncloud/ocis/pull/13785
