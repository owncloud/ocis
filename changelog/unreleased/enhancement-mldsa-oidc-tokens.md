Enhancement: Add ML-DSA signatures for OpenID Connect tokens

Added opt-in post-quantum token signing to the built-in identity provider.
Compatible clients can verify ID tokens and the proxy can authenticate
requests with ML-DSA access tokens using the issuer's published keys.
The default signing algorithm remains PS256.

https://github.com/owncloud/ocis/issues/13699
